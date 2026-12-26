package simulator

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// ReviewRecord is one answer in a review history, the input of
// ConfigFromHistory. It holds what fsrs.ReviewLog does not record: the card the
// answer belongs to and the time it took.
type ReviewRecord struct {
	// CardID identifies the reviewed card. Answers with the same ID on the
	// same day are read as a sequence of steps.
	CardID string `json:"CardID"`
	// Review is when the card was answered.
	Review time.Time `json:"Review"`
	// State is the card's state before the answer, as in fsrs.ReviewLog. New
	// and Learning mean the same here, since some applications, such as Anki,
	// log the first answer of a card as Learning.
	State fsrs.State `json:"State"`
	// Rating is the answer. Entries rated fsrs.Manual are ignored.
	Rating fsrs.Rating `json:"Rating"`
	// Duration is the time taken to answer. Answers under a millisecond, or
	// of 20 minutes or more, do not count toward the costs, but their ratings
	// do. Leave it zero when unknown.
	Duration time.Duration `json:"Duration"`
	// Cramming marks an answer that did not affect scheduling, such as one
	// from an Anki filtered deck with rescheduling off. It is ignored.
	Cramming bool `json:"Cramming"`
}

const (
	// maxAnswerDuration is the first duration too long to be a real answer.
	maxAnswerDuration = 20 * time.Minute
	// smoothingStrength is the number of answers at which an estimate and its
	// default weigh the same.
	smoothingStrength = 50
)

// ConfigFromHistory returns DefaultConfig with the rating probabilities, step
// transitions and answer costs estimated from a review history, so that a
// simulation reflects how a person studies. It ports extract_simulator_config
// from fsrs-rs. The deck size, horizon and daily limits keep their defaults.
//
// The history can be in any order and is not modified. Answers of a card at the
// same instant are read in the order given. dayCutoff is any instant
// at which a study day ends, for example today at 4:00 in the user's time zone,
// and days are counted from it in periods of 24 hours. The zero time ends the
// days at midnight UTC.
//
// With smooth, each estimate is blended with its default, and the default
// weighs less as the number of answers grows. This is recommended, because
// estimates from few answers are noisy. Without it, a rating that was never
// timed costs 0, and probabilities with no answers to estimate them are equal.
//
// A history with no answers to count returns DefaultConfig. Unlike in fsrs-rs,
// when none of the answers has a usable Duration only the costs keep their
// defaults, and the probabilities are still estimated. An entry with an invalid
// State or Rating is an error.
func ConfigFromHistory(history []ReviewRecord, dayCutoff time.Time, smooth bool) (Config, error) {
	config := DefaultConfig()
	answers := make([]ReviewRecord, 0, len(history))
	for i := range history {
		record := &history[i]
		if err := record.validate(i); err != nil {
			return Config{}, err
		}
		if record.Rating != fsrs.Manual && !record.Cramming {
			answers = append(answers, *record)
		}
	}
	if len(answers) == 0 {
		return config, nil
	}
	estimateCosts(&config, answers, smooth)
	estimateProbabilities(&config, answers, dayCutoff, smooth)
	return config, nil
}

func (r *ReviewRecord) validate(index int) error {
	invalid := func(field string, got int) error {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid review record %d: %s must be valid, got %d", index, field, got)}
	}
	if r.State < fsrs.New || r.State > fsrs.Relearning {
		return invalid("State", int(r.State))
	}
	if r.Rating < fsrs.Manual || r.Rating > fsrs.Easy {
		return invalid("Rating", int(r.Rating))
	}
	return nil
}

// costRow returns the row of Config.StateRatingCosts for an answer.
func (r *ReviewRecord) costRow() int {
	switch r.State {
	case fsrs.Review:
		return reviewCosts
	case fsrs.Relearning:
		return relearningCosts
	default:
		return learningCosts
	}
}

// estimateCosts sets the mean time per state and rating. The costs keep their
// defaults when no answer has a usable time.
func estimateCosts(config *Config, answers []ReviewRecord, smooth bool) {
	var totals, counts [3][4]int64
	timed := false
	for i := range answers {
		answer := &answers[i]
		// Whole milliseconds, the resolution of the logs fsrs-rs reads.
		millis := answer.Duration.Milliseconds()
		if millis <= 0 || answer.Duration >= maxAnswerDuration {
			continue
		}
		row, column := answer.costRow(), answer.Rating-1
		totals[row][column] += millis
		counts[row][column]++
		timed = true
	}
	if !timed {
		return
	}
	for row := range counts {
		for column, count := range counts[row] {
			cost := 0.0
			if count > 0 {
				cost = float64(totals[row][column]/count) / 1000
			}
			if smooth {
				cost = blend(cost, config.StateRatingCosts[row][column], count)
				cost = math.Round(cost*100) / 100
			}
			config.StateRatingCosts[row][column] = cost
		}
	}
}

// estimateProbabilities sets the first rating and review rating probabilities
// from the first answer of each card on each day, and the step transitions from
// the answers that follow it on the same day.
func estimateProbabilities(config *Config, answers []ReviewRecord, dayCutoff time.Time, smooth bool) {
	var first, review [4]int64
	// As in fsrs-rs, every transition starts with a count of 1, so that none
	// is impossible just because it was not seen.
	var learning, relearning [3][4]int64
	for row := range learning {
		learning[row] = [4]int64{1, 1, 1, 1}
		relearning[row] = [4]int64{1, 1, 1, 1}
	}

	for _, day := range groupByCardAndDay(answers, dayCutoff) {
		rating := day[0].Rating
		switch day[0].costRow() {
		case learningCosts:
			first[rating-1]++
			countTransitions(&learning, day)
		case reviewCosts:
			review[rating-1]++
			if rating == fsrs.Again {
				countTransitions(&relearning, day)
			}
		}
	}

	estimate(config.FirstRatingProb[:], first[:], smooth)
	estimate(config.ReviewRatingProb[:], review[1:], smooth)
	for row := range learning {
		estimate(config.LearningStepTransitions[row][:], learning[row][:], smooth)
		estimate(config.RelearningStepTransitions[row][:], relearning[row][:], smooth)
	}
}

// groupByCardAndDay splits the answers into the ones of each card on each day,
// in chronological order. Answers at the same instant keep their input order.
func groupByCardAndDay(answers []ReviewRecord, dayCutoff time.Time) [][]*ReviewRecord {
	type cardDay struct {
		card string
		day  int64
	}
	indexes := make(map[cardDay]int)
	var groups [][]*ReviewRecord
	for i := range answers {
		answer := &answers[i]
		key := cardDay{answer.CardID, studyDay(answer.Review, dayCutoff)}
		index, ok := indexes[key]
		if !ok {
			index = len(groups)
			indexes[key] = index
			groups = append(groups, nil)
		}
		groups[index] = append(groups[index], answer)
	}
	for _, group := range groups {
		slices.SortStableFunc(group, func(a, b *ReviewRecord) int {
			return a.Review.Compare(b.Review)
		})
	}
	return groups
}

// studyDay numbers the days between cutoffs. The division rounds down, so that
// the days on both sides of dayCutoff stay apart.
func studyDay(review, dayCutoff time.Time) int64 {
	const secondsPerDay = 24 * 60 * 60
	seconds := review.Unix() - dayCutoff.Unix()
	if review.Nanosecond() < dayCutoff.Nanosecond() {
		seconds--
	}
	day := seconds / secondsPerDay
	if seconds%secondsPerDay < 0 {
		day--
	}
	return day
}

// countTransitions counts each pair of consecutive ratings. Easy has no row
// because it ends the steps.
func countTransitions(counts *[3][4]int64, day []*ReviewRecord) {
	for i, next := range day[1:] {
		if previous := day[i].Rating; previous != fsrs.Easy {
			counts[previous-1][next.Rating-1]++
		}
	}
}

// estimate replaces the default probabilities with the observed frequencies, or
// blends them when smooth is set. Without any observation all outcomes count
// once, as in fsrs-rs.
func estimate(probabilities []float64, counts []int64, smooth bool) {
	total := int64(0)
	for _, count := range counts {
		total += count
	}
	if total == 0 {
		counts = []int64{1, 1, 1, 1}[:len(counts)]
		total = int64(len(counts))
	}
	for i, count := range counts {
		frequency := float64(count) / float64(total)
		if smooth {
			frequency = blend(frequency, probabilities[i], total)
		}
		probabilities[i] = frequency
	}
}

// blend averages an estimate from count answers with its default.
func blend(estimated, standard float64, count int64) float64 {
	weight := float64(count) / float64(smoothingStrength+count)
	return weight*estimated + (1-weight)*standard
}
