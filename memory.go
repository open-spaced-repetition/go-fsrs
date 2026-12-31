package fsrs

import (
	"fmt"
	"math"
)

func (s *Scheduler) computeMemoryStates(history ReviewEntries, startingState *MemoryState, returnAll bool) ([]MemoryState, error) {
	if len(history) == 0 {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: "fsrs: history must not be empty"}
	}

	var states []MemoryState
	if returnAll {
		states = make([]MemoryState, 0, len(history)+1)
	}

	cur := startingState
	if startingState != nil && returnAll {
		states = append(states, *cur)
	}
	if cur == nil {
		cur = &MemoryState{}
	}

	for _, review := range history {
		if review.Rating < Again || review.Rating > Easy {
			return nil, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: invalid rating %d, must be 1-4", review.Rating)}
		}
		if review.DeltaT < 0 || math.IsNaN(review.DeltaT) || math.IsInf(review.DeltaT, 0) {
			return nil, &Error{Code: ErrCodeInvalidInput, Message: "fsrs: invalid delta_t, must be a finite non-negative number"}
		}

		next := s.model.Step(cur, review.DeltaT, review.Rating)
		cur = &next
		if returnAll {
			states = append(states, *cur)
		}
	}

	if math.IsNaN(cur.Stability) || math.IsInf(cur.Stability, 0) {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: "fsrs: computed stability is not finite"}
	}
	if math.IsNaN(cur.Difficulty) || math.IsInf(cur.Difficulty, 0) {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: "fsrs: computed difficulty is not finite"}
	}

	if returnAll {
		return states, nil
	}
	return []MemoryState{*cur}, nil
}

// MemoryState computes the final memory state by replaying the review history through the FSRS algorithm.
func (s *Scheduler) MemoryState(history ReviewEntries, startingState *MemoryState) (*MemoryState, error) {
	states, err := s.computeMemoryStates(history, startingState, false)
	if err != nil {
		return nil, err
	}
	return &states[0], nil
}

// HistoricalMemoryStates returns all intermediate memory states, one per review entry.
// When startingState is non-nil, it is included as the first entry, giving
// len(history)+1 entries; otherwise the result has len(history) entries.
// An empty history returns an error.
func (s *Scheduler) HistoricalMemoryStates(history ReviewEntries, startingState *MemoryState) ([]MemoryState, error) {
	return s.computeMemoryStates(history, startingState, true)
}

// NextState computes the resulting memory state and interval for a single
// rating, without steps, rounding, fuzz or MaximumInterval.
// Ratings outside [Again, Easy] return the zero ItemState.
func (s *Scheduler) NextState(current *MemoryState, desiredRetention float64, daysElapsed uint64, grade Rating) ItemState {
	if grade < Again || grade > Easy {
		return ItemState{}
	}
	return s.itemState(s.model.Step(current, float64(daysElapsed), grade), desiredRetention)
}

// NextStates is NextState for all four ratings (Again, Hard, Good, Easy).
func (s *Scheduler) NextStates(current *MemoryState, desiredRetention float64, daysElapsed uint64) NextStates {
	elapsed := float64(daysElapsed)
	retrievability := 0.0
	if !isNewMemory(current) {
		retrievability = s.model.ForgettingCurve(*current, elapsed)
	}
	next := func(grade Rating) ItemState {
		return s.itemState(s.model.stepAfter(current, elapsed, retrievability, grade), desiredRetention)
	}
	return NextStates{Again: next(Again), Hard: next(Hard), Good: next(Good), Easy: next(Easy)}
}

func (s *Scheduler) itemState(memory MemoryState, desiredRetention float64) ItemState {
	return ItemState{Memory: memory, Interval: s.model.NextInterval(memory, desiredRetention)}
}
