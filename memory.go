package fsrs

import (
	"fmt"
	"math"
)

func (f *FSRS) computeMemoryStates(history ReviewEntries, startingState *MemoryState, returnAll bool) ([]MemoryState, error) {
	if len(history) == 0 {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: "fsrs: history must not be empty"}
	}

	model := f.model()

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

		next := model.Step(cur, review.DeltaT, review.Rating)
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
func (f *FSRS) MemoryState(history ReviewEntries, startingState *MemoryState) (*MemoryState, error) {
	states, err := f.computeMemoryStates(history, startingState, false)
	if err != nil {
		return nil, err
	}
	return &states[0], nil
}

// HistoricalMemoryStates returns all intermediate memory states, one per review entry.
// When startingState is non-nil, it is included as the first entry, giving
// len(history)+1 entries; otherwise the result has len(history) entries.
// An empty history returns an error.
func (f *FSRS) HistoricalMemoryStates(history ReviewEntries, startingState *MemoryState) ([]MemoryState, error) {
	return f.computeMemoryStates(history, startingState, true)
}

// MemoryStateFromSM2 converts SM-2 parameters (easeFactor, interval, sm2Retention)
// into an approximate FSRS MemoryState. This is useful when migrating from an
// SM-2-based scheduler to FSRS.
//
// easeFactor must be finite and > 1; interval must be finite and >= 0;
// sm2Retention must be finite and in (0, 1) exclusive.
func (f *FSRS) MemoryStateFromSM2(easeFactor, interval, sm2Retention float64) (*MemoryState, error) {
	model := f.model()
	return model.MemoryStateFromSM2(easeFactor, interval, sm2Retention)
}
