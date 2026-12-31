package fsrs

import (
	"fmt"
	"sort"
	"time"
)

// Reschedule replays a sequence of past reviews against card, reconstructing
// the card's memory state. It returns the full collection of scheduling
// decisions produced during replay and an optional reschedule item that
// captures any change in due date relative to the original card.
// Returns an error if a manual review entry is missing required fields.
func (s *Scheduler) Reschedule(card Card, reviews []ReviewHistory, opts RescheduleOptions) (RescheduleResult, error) {
	if !isValidState(card.State) {
		return RescheduleResult{}, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: invalid card state: %d", card.State)}
	}
	working := reviews
	if opts.SortReviews {
		working = make([]ReviewHistory, len(reviews))
		copy(working, reviews)
		sort.Slice(working, func(i, j int) bool {
			return working[i].Review.Before(working[j].Review)
		})
	}

	if opts.SkipManual {
		filtered := make([]ReviewHistory, 0, len(working))
		for _, r := range working {
			if r.Rating != Manual {
				filtered = append(filtered, r)
			}
		}
		working = filtered
	}

	var startDue time.Time
	if !opts.FirstDue.IsZero() {
		startDue = opts.FirstDue
	} else {
		startDue = card.Due
	}
	curCard := Card{Due: startDue}

	collections := make([]SchedulingInfo, 0, len(working))
	for _, review := range working {
		var item SchedulingInfo
		var err error

		if review.Rating == Manual {
			if review.State == nil {
				return RescheduleResult{}, ErrManualStateRequired
			}
			state := *review.State
			if !isValidState(state) {
				return RescheduleResult{}, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: invalid state: %d", state)}
			}
			item, err = s.handleManualRating(curCard, state, review.Review, review.Stability, review.Difficulty, review.Due)
			if err != nil {
				return RescheduleResult{}, err
			}
		} else {
			item, err = s.Next(curCard, review.Review, review.Rating)
			if err != nil {
				return RescheduleResult{}, err
			}
		}

		collections = append(collections, item)
		curCard = item.Card
	}

	var rescheduleItem *SchedulingInfo
	if len(collections) > 0 {
		var err2 error
		rescheduleItem, err2 = s.calculateManualRecord(card, opts.Now, collections[len(collections)-1], opts.UpdateMemoryState)
		if err2 != nil {
			return RescheduleResult{}, err2
		}
	}

	return RescheduleResult{
		Collections:    collections,
		RescheduleItem: rescheduleItem,
	}, nil
}

func (s *Scheduler) handleManualRating(card Card, state State, reviewed time.Time, stability, difficulty float64, due time.Time) (SchedulingInfo, error) {
	if state == New {
		effectiveDue := reviewed
		if !due.IsZero() {
			effectiveDue = due
		}
		log := ReviewLog{
			Rating:         Manual,
			State:          New,
			Due:            effectiveDue,
			Stability:      card.Stability,
			Difficulty:     card.Difficulty,
			ScheduledDays:  card.ScheduledDays,
			RemainingSteps: card.RemainingSteps,
			Review:         reviewed,
		}
		nextCard := Card{Due: effectiveDue, LastReview: reviewed}
		if effectiveDue.After(reviewed) {
			nextCard.ScheduledDays = dateDiffInDays(reviewed, effectiveDue)
		}
		return SchedulingInfo{Card: nextCard, ReviewLog: log}, nil
	}

	if due.IsZero() {
		return SchedulingInfo{}, ErrManualDueRequired
	}

	scheduledDays := dateDiffInDays(reviewed, due)

	logDue := card.LastReview
	if logDue.IsZero() {
		logDue = card.Due
	}
	log := ReviewLog{
		Rating:         Manual,
		State:          card.State,
		Due:            logDue,
		Stability:      card.Stability,
		Difficulty:     card.Difficulty,
		ScheduledDays:  card.ScheduledDays,
		RemainingSteps: card.RemainingSteps,
		Review:         reviewed,
	}

	stab := stability
	if stab == 0 {
		stab = card.Stability
	}
	diff := difficulty
	if diff == 0 {
		diff = card.Difficulty
	}

	nextCard := card
	nextCard.State = state
	nextCard.Due = due
	nextCard.LastReview = reviewed
	nextCard.Stability = stab
	nextCard.Difficulty = diff
	nextCard.ScheduledDays = scheduledDays
	nextCard.Reps = card.Reps + 1

	return SchedulingInfo{Card: nextCard, ReviewLog: log}, nil
}

func (s *Scheduler) calculateManualRecord(currentCard Card, now time.Time, lastItem SchedulingInfo, updateMemory bool) (*SchedulingInfo, error) {
	rescheduleCard := lastItem.Card

	if currentCard.Due.Equal(rescheduleCard.Due) {
		return nil, nil
	}

	scheduledDays := dateDiffInDays(currentCard.Due, rescheduleCard.Due)

	curCard := currentCard
	curCard.ScheduledDays = scheduledDays

	var stab, diff float64
	if updateMemory {
		stab = rescheduleCard.Stability
		diff = rescheduleCard.Difficulty
	}

	item, err := s.handleManualRating(curCard, rescheduleCard.State, now, stab, diff, rescheduleCard.Due)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
