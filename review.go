package fsrs

import (
	"fmt"
	"math"
	"time"
)

// review is a single scheduling pass over a card.
type review struct {
	model  *FSRS6
	config *Parameters

	last    Card
	current Card
	now     time.Time
	next    RecordLog

	// elapsedDays is the time since the last review, and retrievability the
	// probability of recall by then. All ratings share them.
	elapsedDays    float64
	retrievability float64

	// fuzzFactor is the review's draw in [0, 1), or negative until an interval
	// needs it. All ratings share the seed, so they share the draw.
	fuzzFactor float64

	impl implScheduler
}

type implScheduler interface {
	newState(Rating) SchedulingInfo
	learningState(Rating) SchedulingInfo
	reviewState(Rating) SchedulingInfo
}

func (f *FSRS) newReview(card Card, now time.Time) *review {
	model := f.model()
	r := &review{
		model:      &model,
		config:     &f.Parameters,
		next:       make(RecordLog),
		last:       card,
		current:    card,
		now:        now,
		fuzzFactor: -1,
	}
	r.current.LastReview = now
	r.current.Reps++

	if card.State != New {
		if !card.LastReview.IsZero() {
			r.elapsedDays = float64(dateDiffInDays(card.LastReview, now))
		}
		r.retrievability = model.ForgettingCurve(memoryOf(&card), r.elapsedDays)
	}

	if !f.EnableShortTerm {
		r.impl = longTermScheduler{r}
	} else {
		r.impl = basicScheduler{r}
	}
	return r
}

// preview returns the scheduling outcome for all four ratings.
func (r *review) preview() RecordLog {
	return RecordLog{
		Again: r.rate(Again),
		Hard:  r.rate(Hard),
		Good:  r.rate(Good),
		Easy:  r.rate(Easy),
	}
}

// rate computes the scheduling outcome for a rating in [Again, Easy].
func (r *review) rate(grade Rating) SchedulingInfo {
	if item, ok := r.next[grade]; ok {
		return item
	}
	switch r.last.State {
	case New:
		return r.impl.newState(grade)
	case Learning, Relearning:
		return r.impl.learningState(grade)
	default:
		return r.impl.reviewState(grade)
	}
}

// memoryOf returns the memory state stored in a card.
func memoryOf(card *Card) MemoryState {
	return MemoryState{Stability: card.Stability, Difficulty: card.Difficulty}
}

// updateMemory gives next, a copy of the reviewed card, its memory after a
// rating.
func (r *review) updateMemory(next *Card, grade Rating) {
	var state *MemoryState
	if r.last.State != New {
		last := memoryOf(&r.last)
		state = &last
	}
	memory := r.model.stepAfter(state, r.elapsedDays, r.retrievability, grade)
	next.Stability = memory.Stability
	next.Difficulty = memory.Difficulty
}

// interval returns the days until the next review of a card, rounded and
// capped, with fuzz when enabled. The generator is seeded at most once per
// review, with its time, its number and the memory before it.
func (r *review) interval(next *Card) float64 {
	raw := r.model.NextInterval(memoryOf(next), r.config.RequestRetention)
	interval := capInterval(math.Round(raw), r.config.MaximumInterval)
	if !r.config.EnableFuzz || interval < minFuzzInterval {
		return interval
	}
	if r.fuzzFactor < 0 {
		seed := fmt.Sprintf("%d_%d_%f", r.now.UnixMilli(), r.current.Reps, r.last.Difficulty*r.last.Stability)
		r.fuzzFactor = Alea(seed).Double()
	}
	return applyFuzz(interval, r.elapsedDays, r.config.MaximumInterval, r.fuzzFactor)
}

func (r *review) buildLog(rating Rating) ReviewLog {
	due := r.last.Due
	if !r.last.LastReview.IsZero() {
		due = r.last.LastReview
	}
	return ReviewLog{
		Rating:         rating,
		Due:            due,
		ScheduledDays:  r.current.ScheduledDays,
		Review:         r.now,
		State:          r.current.State,
		Stability:      r.current.Stability,
		Difficulty:     r.current.Difficulty,
		RemainingSteps: r.current.RemainingSteps,
	}
}
