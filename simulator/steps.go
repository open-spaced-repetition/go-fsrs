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
	s := steps{params, costs, transitions, stepCount}
	path := s.start(memory, first)
	for !s.done(&path) {
		s.rate(&path, fsrs.Rating(weightedIndex(transitions[path.rating-1][:], draw())+1))
	}
	return path.memory, path.cost
}

// steps holds the rules of the learning or relearning steps of a day.
type steps struct {
	params      *fsrs.Parameters
	costs       *[4]float64
	transitions *[3][4]float64
	count       int
}

// stepPath is a card partway through its steps.
type stepPath struct {
	memory fsrs.MemoryState
	rating fsrs.Rating
	cost   float64
	// target is how many steps the ratings after the first must complete, and
	// completed how many they have since the last Again.
	target, completed int
	draws             int
}

func (s steps) start(memory fsrs.MemoryState, first fsrs.Rating) stepPath {
	path := stepPath{memory: memory, rating: first, target: s.count}
	if first == noFirstRating {
		path.rating = fsrs.Again
	} else {
		path.cost = s.costs[first-1]
	}
	if path.rating >= fsrs.Good {
		path.target--
	}
	return path
}

func (s steps) done(path *stepPath) bool {
	return !s.params.EnableShortTerm || path.completed >= path.target ||
		path.rating == fsrs.Easy || path.draws == maxStepDraws
}

func (s steps) rate(path *stepPath, rating fsrs.Rating) {
	path.memory = s.params.NextState(&path.memory, s.params.RequestRetention, 0, rating).Memory
	path.cost += s.costs[rating-1]
	path.rating = rating
	path.draws++
	switch rating {
	case fsrs.Again:
		path.completed = 0
	case fsrs.Good, fsrs.Easy:
		path.completed++
	}
}

// walk calls end with the outcome of every possible sequence of ratings, the
// ones simulateSteps samples from, and its probability.
func (s steps) walk(memory fsrs.MemoryState, first fsrs.Rating, end func(memory fsrs.MemoryState, probability, cost float64)) {
	s.walkFrom(s.start(memory, first), 1, end)
}

func (s steps) walkFrom(path stepPath, probability float64, end func(memory fsrs.MemoryState, probability, cost float64)) {
	if s.done(&path) {
		end(path.memory, probability, path.cost)
		return
	}
	for i, p := range s.transitions[path.rating-1] {
		if p > 0 {
			next := path
			s.rate(&next, fsrs.Rating(i+1))
			s.walkFrom(next, probability*p, end)
		}
	}
}
