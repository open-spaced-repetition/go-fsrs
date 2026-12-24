package simulator

import "github.com/open-spaced-repetition/go-fsrs/v4"

// maxStepDraws bounds the ratings sampled for one card in a single day, as
// MAX_STEPS does in fsrs-rs.
const maxStepDraws = 5

// noFirstRating marks a lapse in simulateSteps: the review that failed is
// charged by the caller, so it is not part of the relearning steps.
const noFirstRating fsrs.Rating = 0

// simulateSteps rates a card repeatedly within one day until its learning or
// relearning steps are done, and returns the final memory state and the cost
// in seconds. It ports memory_state_short_term from fsrs-rs.
//
// memory is the state after the first rating of a new card, or after the
// failed review of a lapsed one. For a new card, first is that rating: it is
// charged, and Good or Easy completes one step. For a lapse, first is
// noFirstRating: the cost starts at zero and the previous rating is Again.
//
// The steps end after stepCount Good ratings without an Again in between, on
// an Easy, or after maxStepDraws ratings. Hard neither completes a step nor
// resets the count. As in fsrs-rs, the step completed by a first Good or Easy
// lowers the target for good: a later Again resets only the sampled ratings,
// so Good, Again, Good completes two steps. Each rating calls draw once, for a
// value in [0, 1), and selects from the transitions row of the previous rating.
//
// costs and transitions must come from a valid Config.
//
// Two behaviors differ from fsrs-rs. With EnableShortTerm false the steps are
// skipped, as if stepCount were 0: the long-term scheduler has no steps, and
// NextState would apply the long-term formula to same-day ratings. Stability
// is also floored at fsrs.SMin (0.001) after each rating, while the fsrs-rs
// simulator uses 0.0001.
func simulateSteps(
	params *fsrs.Parameters,
	memory fsrs.MemoryState,
	first fsrs.Rating,
	costs *[4]float64,
	transitions *[3][4]float64,
	stepCount int,
	draw func() float64,
) (fsrs.MemoryState, float64) {
	rating := first
	cost := 0.0
	if first == noFirstRating {
		rating = fsrs.Again
	} else {
		cost = costs[first-1]
	}
	if !params.EnableShortTerm {
		return memory, cost
	}

	remaining := stepCount
	if rating >= fsrs.Good {
		remaining--
	}
	completed := 0
	for range maxStepDraws {
		if completed >= remaining || rating == fsrs.Easy {
			break
		}
		rating = fsrs.Rating(weightedIndex(transitions[rating-1][:], draw()) + 1)
		memory = params.NextState(&memory, params.RequestRetention, 0, rating).Memory
		cost += costs[rating-1]
		switch rating {
		case fsrs.Again:
			completed = 0
		case fsrs.Good, fsrs.Easy:
			completed++
		}
	}
	return memory, cost
}
