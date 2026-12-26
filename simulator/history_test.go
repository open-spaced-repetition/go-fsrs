package simulator

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

var historyCutoff = time.Date(2026, 3, 1, 4, 0, 0, 0, time.UTC)

// answerAt is an answer of 5 seconds, a number of minutes after historyCutoff.
func answerAt(card string, minute int, state fsrs.State, rating fsrs.Rating) ReviewRecord {
	return ReviewRecord{
		CardID: card, Review: historyCutoff.Add(time.Duration(minute) * time.Minute),
		State: state, Rating: rating, Duration: 5 * time.Second,
	}
}

func mustConfigFromHistory(t *testing.T, history []ReviewRecord, cutoff time.Time, smooth bool) Config {
	t.Helper()
	config, err := ConfigFromHistory(history, cutoff, smooth)
	if err != nil {
		t.Fatalf("ConfigFromHistory() error = %v", err)
	}
	if err := config.Validate(); err != nil {
		t.Errorf("the config is not valid: %v", err)
	}
	return config
}

// syntheticHistory generates 90 days of answers before historyCutoff, with
// unusable durations, manual entries and cramming among them.
func syntheticHistory() []ReviewRecord {
	rng := rand.New(rand.NewPCG(130, 0))
	var history []ReviewRecord
	for card := range 40 {
		state := fsrs.New
		for day := card % 7; day < 90; day += 1 + rng.IntN(20) {
			at := historyCutoff.AddDate(0, 0, -90+day).Add(time.Duration(rng.IntN(20*60)) * time.Minute)
			for range 1 + rng.IntN(4) {
				record := ReviewRecord{
					CardID: strconv.Itoa(card), Review: at, State: state,
					Rating:   fsrs.Rating(1 + rng.IntN(4)),
					Duration: time.Duration(rng.IntN(60_000)) * time.Millisecond,
				}
				switch rng.IntN(12) {
				case 0:
					record.Duration = 0
				case 1:
					record.Duration = 20 * time.Minute
				case 2:
					record.Rating = fsrs.Manual
				case 3:
					record.Cramming = true
				}
				history = append(history, record)
				at = at.Add(time.Duration(1+rng.IntN(10)) * time.Minute)
				if state == fsrs.New {
					state = fsrs.Learning
				} else if state == fsrs.Review && record.Rating == fsrs.Again {
					state = fsrs.Relearning
				}
			}
			state = fsrs.Review
		}
	}
	return history
}

// The expected values come from extract_simulator_config in fsrs-rs, given the
// same history. Its results are 32-bit floats.
func TestConfigFromHistoryMatchesFSRSRS(t *testing.T) {
	raw := DefaultConfig()
	raw.FirstRatingProb = [4]float64{0.27027026, 0.21621622, 0.2972973, 0.21621622}
	raw.ReviewRatingProb = [3]float64{0.2882883, 0.34684685, 0.36486486}
	raw.LearningStepTransitions = [3][4]float64{{0.3809524, 0.23809524, 0.1904762, 0.1904762}, {0.33333334, 0.16666667, 0.25, 0.25}, {0.25, 0.125, 0.1875, 0.4375}}
	raw.RelearningStepTransitions = [3][4]float64{{0.23728813, 0.3559322, 0.15254237, 0.2542373}, {0.25, 0.1875, 0.4375, 0.125}, {0.1, 0.3, 0.2, 0.4}}
	raw.StateRatingCosts = [3][4]float64{{30.425, 34.252, 32.806, 28.475}, {26.956, 31.866, 29.741, 31.66}, {25.665, 26.88, 32.29, 30.237}}
	smoothed := DefaultConfig()
	smoothed.FirstRatingProb = [4]float64{0.25287357, 0.14597702, 0.41091955, 0.1902299}
	smoothed.ReviewRatingProb = [3]float64{0.2764706, 0.39908087, 0.32444853}
	smoothed.LearningStepTransitions = [3][4]float64{{0.37225354, 0.11464788, 0.41605633, 0.09697183}, {0.100161284, 0.3994355, 0.40782255, 0.09266129}, {0.099924244, 0.06590909, 0.68651515, 0.14772728}}
	smoothed.RelearningStepTransitions = [3][4]float64{{0.22738533, 0.22215596, 0.38509175, 0.16532111}, {0.09848485, 0.39681816, 0.44507575, 0.059621215}, {0.10475, 0.1695, 0.63883334, 0.087000005}}
	smoothed.StateRatingCosts = [3][4]float64{{22.89, 22.17, 18.61, 15.79}, {24.33, 27.14, 23.8, 24.9}, {19.67, 19.13, 18.23, 15.63}}

	history := syntheticHistory()
	for _, tc := range []struct {
		name   string
		smooth bool
		want   Config
	}{{"raw", false, raw}, {"smooth", true, smoothed}} {
		t.Run(tc.name, func(t *testing.T) {
			got := mustConfigFromHistory(t, history, historyCutoff, tc.smooth)
			compare := func(name string, got, want []float64) {
				t.Helper()
				for i := range want {
					assertClose(t, name+"["+strconv.Itoa(i)+"]", got[i], want[i], 1e-6)
				}
			}
			compare("FirstRatingProb", got.FirstRatingProb[:], tc.want.FirstRatingProb[:])
			compare("ReviewRatingProb", got.ReviewRatingProb[:], tc.want.ReviewRatingProb[:])
			for row := range 3 {
				compare("LearningStepTransitions", got.LearningStepTransitions[row][:], tc.want.LearningStepTransitions[row][:])
				compare("RelearningStepTransitions", got.RelearningStepTransitions[row][:], tc.want.RelearningStepTransitions[row][:])
				compare("StateRatingCosts", got.StateRatingCosts[row][:], tc.want.StateRatingCosts[row][:])
			}
			// The rest of the config keeps its defaults.
			got.FirstRatingProb, got.ReviewRatingProb = tc.want.FirstRatingProb, tc.want.ReviewRatingProb
			got.LearningStepTransitions, got.RelearningStepTransitions = tc.want.LearningStepTransitions, tc.want.RelearningStepTransitions
			got.StateRatingCosts = tc.want.StateRatingCosts
			if got != tc.want {
				t.Errorf("config = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestConfigFromHistoryWithNothingToCount(t *testing.T) {
	cramming := answerAt("a", 0, fsrs.Review, fsrs.Good)
	cramming.Cramming = true
	for name, history := range map[string][]ReviewRecord{
		"nil":      nil,
		"empty":    {},
		"manual":   {answerAt("a", 0, fsrs.Review, fsrs.Manual)},
		"cramming": {cramming},
	} {
		for _, smooth := range []bool{false, true} {
			if got := mustConfigFromHistory(t, history, historyCutoff, smooth); got != DefaultConfig() {
				t.Errorf("%s, smooth %v: config = %+v, want the default", name, smooth, got)
			}
		}
	}
}

func TestConfigFromHistoryIgnoresManualAndCramming(t *testing.T) {
	answers := []ReviewRecord{
		answerAt("a", 0, fsrs.New, fsrs.Again),
		answerAt("a", 10, fsrs.Learning, fsrs.Good),
		answerAt("b", 0, fsrs.Review, fsrs.Again),
		answerAt("b", 10, fsrs.Relearning, fsrs.Good),
	}
	// Each entry comes before, between or after the answers of a card, where
	// counting it would change the first rating or a transition.
	extra := []ReviewRecord{
		answerAt("a", -5, fsrs.Review, fsrs.Easy),
		answerAt("a", 5, fsrs.Learning, fsrs.Hard),
		answerAt("b", 20, fsrs.Review, fsrs.Hard),
	}
	for i := range extra {
		extra[i].Duration = time.Minute
		if extra[i].Cramming = i != 1; !extra[i].Cramming {
			extra[i].Rating = fsrs.Manual
		}
	}
	want := mustConfigFromHistory(t, answers, historyCutoff, false)
	if got := mustConfigFromHistory(t, slices.Concat(answers, extra), historyCutoff, false); got != want {
		t.Errorf("config = %+v, want %+v", got, want)
	}
}

// The same answers can come in any order, and the caller's slice stays as is.
func TestConfigFromHistoryAnyOrder(t *testing.T) {
	history := syntheticHistory()
	want := mustConfigFromHistory(t, history, historyCutoff, false)
	slices.Reverse(history)
	before := slices.Clone(history)
	if got := mustConfigFromHistory(t, history, historyCutoff, false); got != want {
		t.Errorf("config = %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(history, before) {
		t.Error("the caller's history was modified")
	}
}

// Again and Good on the same study day are one step transition, and on two days
// they are two first answers.
func TestConfigFromHistoryStudyDays(t *testing.T) {
	const day = 24 * 60
	for _, tc := range []struct {
		name          string
		first, second int
		sameDay       bool
	}{
		{"start and end of a day", 0, day - 1, true},
		{"next day", day - 1, day, false},
		{"around the cutoff", -1, 0, false},
		{"start and end of a day before the cutoff", -day, -1, true},
		{"two days before the cutoff", -day - 1, -day, false},
	} {
		history := []ReviewRecord{
			answerAt("a", tc.first, fsrs.New, fsrs.Again),
			answerAt("a", tc.second, fsrs.Learning, fsrs.Good),
		}
		// Every transition starts with a count of 1.
		wantFirst, wantAgain := [4]float64{0.5, 0, 0.5, 0}, [4]float64{0.25, 0.25, 0.25, 0.25}
		if tc.sameDay {
			wantFirst, wantAgain = [4]float64{1, 0, 0, 0}, [4]float64{0.2, 0.2, 0.4, 0.2}
		}
		// Any cutoff gives the same days, in any time zone.
		for _, cutoff := range []time.Time{
			historyCutoff,
			historyCutoff.AddDate(0, 0, 30),
			historyCutoff.AddDate(0, 0, -30).In(time.FixedZone("", -3*60*60)),
		} {
			got := mustConfigFromHistory(t, history, cutoff, false)
			if got.FirstRatingProb != wantFirst || got.LearningStepTransitions[0] != wantAgain {
				t.Errorf("%s, cutoff %v: first ratings %v, after Again %v, want %v and %v",
					tc.name, cutoff, got.FirstRatingProb, got.LearningStepTransitions[0], wantFirst, wantAgain)
			}
		}
	}
}

func TestConfigFromHistoryZeroCutoffIsMidnightUTC(t *testing.T) {
	midnight := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	if before, after := studyDay(midnight.Add(-time.Second), time.Time{}), studyDay(midnight, time.Time{}); after != before+1 {
		t.Errorf("days around midnight UTC = %d and %d, want consecutive days", before, after)
	}
}

// A cutoff can be any instant, so its fraction of a second counts too.
func TestStudyDayWithFractionalCutoff(t *testing.T) {
	cutoff := historyCutoff.Add(500 * time.Millisecond)
	for _, tc := range []struct {
		offset time.Duration
		want   int64
	}{
		{-24*time.Hour - 1, -2},
		{-24 * time.Hour, -1},
		{-300 * time.Millisecond, -1},
		{-1, -1},
		{0, 0},
		{700 * time.Millisecond, 0},
		{24*time.Hour - 1, 0},
		{24 * time.Hour, 1},
	} {
		if got := studyDay(cutoff.Add(tc.offset), cutoff); got != tc.want {
			t.Errorf("study day %v from the cutoff = %d, want %d", tc.offset, got, tc.want)
		}
	}
}

// Only times from 1 ms to under 20 minutes count toward the costs. Ratings
// count either way.
func TestConfigFromHistoryDurations(t *testing.T) {
	timed := func(card string, rating fsrs.Rating, duration time.Duration) ReviewRecord {
		record := answerAt(card, 0, fsrs.Review, rating)
		record.Duration = duration
		return record
	}
	const longest = 20*time.Minute - time.Millisecond
	history := []ReviewRecord{
		timed("a", fsrs.Hard, time.Millisecond),
		timed("b", fsrs.Hard, time.Millisecond-1),
		timed("c", fsrs.Good, longest),
		timed("d", fsrs.Good, 20*time.Minute),
		timed("e", fsrs.Easy, 0),
		timed("f", fsrs.Easy, -time.Second),
	}
	got := mustConfigFromHistory(t, history, historyCutoff, false)
	if want := [4]float64{0, 0.001, longest.Seconds(), 0}; got.StateRatingCosts[reviewCosts] != want {
		t.Errorf("review costs = %v, want %v", got.StateRatingCosts[reviewCosts], want)
	}
	third := 1.0 / 3
	if want := [3]float64{third, third, third}; got.ReviewRatingProb != want {
		t.Errorf("ReviewRatingProb = %v, want %v", got.ReviewRatingProb, want)
	}
}

func TestConfigFromHistoryWithoutDurations(t *testing.T) {
	history := []ReviewRecord{{CardID: "a", Review: historyCutoff, State: fsrs.New, Rating: fsrs.Hard}}
	for smooth, wantFirst := range map[bool][4]float64{
		false: {0, 1, 0, 0},
		true:  {12.0 / 51, 5.7 / 51, 24.75 / 51, 8.55 / 51},
	} {
		got := mustConfigFromHistory(t, history, historyCutoff, smooth)
		if want := DefaultConfig().StateRatingCosts; got.StateRatingCosts != want {
			t.Errorf("smooth %v: costs = %v, want the defaults %v", smooth, got.StateRatingCosts, want)
		}
		for i, want := range wantFirst {
			assertClose(t, "FirstRatingProb["+strconv.Itoa(i)+"]", got.FirstRatingProb[i], want, 1e-12)
		}
	}
}

// A single Good answer leaves most estimates without data. As in fsrs-rs, those
// count every outcome once before blending. Costs without data are 0, or the
// defaults when smoothing, which blends only the cost that was timed.
func TestConfigFromHistorySparse(t *testing.T) {
	defaults := DefaultConfig()
	good := []float64{0, 0, 1, 0}
	unseen := []float64{1, 1, 1, 1}
	for _, tc := range []struct {
		state         fsrs.State
		first, review []float64
		costRow       int
	}{
		{fsrs.New, good, unseen[1:], learningCosts},
		{fsrs.Learning, good, unseen[1:], learningCosts},
		{fsrs.Review, unseen, good[1:], reviewCosts},
		// A day that starts in relearning says nothing about either rating.
		{fsrs.Relearning, unseen, unseen[1:], relearningCosts},
	} {
		for _, smooth := range []bool{false, true} {
			got := mustConfigFromHistory(t, []ReviewRecord{answerAt("a", 0, tc.state, fsrs.Good)}, historyCutoff, smooth)
			// Smoothing adds the defaults with the weight of 50 answers.
			strength := 0.0
			if smooth {
				strength = 50
			}
			check := func(name string, got, standard, counts []float64) {
				t.Helper()
				total := 0.0
				for _, count := range counts {
					total += count
				}
				for i := range counts {
					want := (counts[i] + strength*standard[i]) / (total + strength)
					assertClose(t, tc.state.String()+" "+name+"["+strconv.Itoa(i)+"]", got[i], want, 1e-12)
				}
			}
			check("FirstRatingProb", got.FirstRatingProb[:], defaults.FirstRatingProb[:], tc.first)
			check("ReviewRatingProb", got.ReviewRatingProb[:], defaults.ReviewRatingProb[:], tc.review)
			for row := range 3 {
				check("LearningStepTransitions", got.LearningStepTransitions[row][:], defaults.LearningStepTransitions[row][:], unseen)
				check("RelearningStepTransitions", got.RelearningStepTransitions[row][:], defaults.RelearningStepTransitions[row][:], unseen)
			}

			want := [3][4]float64{}
			want[tc.costRow][2] = 5
			if smooth {
				want = defaults.StateRatingCosts
				// (5 + 50 * default) / 51, rounded to cents.
				want[tc.costRow][2] = [3]float64{13.61, 12.24, 12.18}[tc.costRow]
			}
			if got.StateRatingCosts != want {
				t.Errorf("%v, smooth %v: costs = %v, want %v", tc.state, smooth, got.StateRatingCosts, want)
			}
		}
	}
}

// Answers at two instants are interleaved, the later one first, so that sorting
// has to move them. An unstable sort would then mix the ones at each instant; it
// leaves short or already sorted slices alone.
func TestConfigFromHistoryKeepsOrderOfSimultaneousAnswers(t *testing.T) {
	const cycles = 20 // half at each instant
	var history []ReviewRecord
	for range cycles / 2 {
		for _, rating := range []fsrs.Rating{fsrs.Hard, fsrs.Again, fsrs.Good} {
			history = append(history,
				answerAt("a", 1, fsrs.Learning, rating),
				answerAt("a", 0, fsrs.Learning, rating))
		}
	}
	got := mustConfigFromHistory(t, history, historyCutoff, false)
	if want := [4]float64{0, 1, 0, 0}; got.FirstRatingProb != want {
		t.Errorf("FirstRatingProb = %v, want %v", got.FirstRatingProb, want)
	}
	// Each rating is always followed by the next one of the cycle, on top of
	// the initial count of 1. The last Good has no answer after it.
	const seen, last = cycles + 4.0, cycles + 3.0
	want := [3][4]float64{
		{1 / seen, 1 / seen, (cycles + 1) / seen, 1 / seen},
		{(cycles + 1) / seen, 1 / seen, 1 / seen, 1 / seen},
		{1 / last, cycles / last, 1 / last, 1 / last},
	}
	if got.LearningStepTransitions != want {
		t.Errorf("LearningStepTransitions = %v, want %v", got.LearningStepTransitions, want)
	}
}

func TestConfigFromHistoryRejectsInvalidRecords(t *testing.T) {
	// Entries that would be ignored are checked too.
	cramming := answerAt("a", 0, fsrs.Review, fsrs.Easy+1)
	cramming.Cramming = true
	for name, record := range map[string]ReviewRecord{
		"manual entry":    answerAt("a", 0, fsrs.Relearning+1, fsrs.Manual),
		"cramming":        cramming,
		"negative state":  answerAt("a", 0, -1, fsrs.Good),
		"state too high":  answerAt("a", 0, fsrs.Relearning+1, fsrs.Good),
		"negative rating": answerAt("a", 0, fsrs.Review, -1),
		"rating too high": answerAt("a", 0, fsrs.Review, fsrs.Easy+1),
	} {
		_, err := ConfigFromHistory([]ReviewRecord{answerAt("a", 0, fsrs.New, fsrs.Good), record}, historyCutoff, true)
		var fsrsErr *fsrs.Error
		if !errors.As(err, &fsrsErr) || fsrsErr.Code != fsrs.ErrCodeInvalidInput {
			t.Errorf("%s: error = %v, want code %v", name, err, fsrs.ErrCodeInvalidInput)
		} else if !strings.Contains(fsrsErr.Message, "review record 1:") {
			t.Errorf("%s: error = %v, want it to name record 1", name, err)
		}
	}
}

func TestReviewRecordJSONKeys(t *testing.T) {
	assertJSONKeys(t, ReviewRecord{}, "CardID", "Review", "State", "Rating", "Duration", "Cramming")
}
