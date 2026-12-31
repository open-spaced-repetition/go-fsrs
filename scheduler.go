package fsrs

import (
	"fmt"
	"math"
	"time"
)

// Scheduler holds the internal state for a single scheduling pass over a card.
// It is created by [Parameters.NewBasicScheduler] or [Parameters.NewLongTermScheduler].
type Scheduler struct {
	parameters *Parameters
	model      FSRS6

	last    Card
	current Card
	now     time.Time
	next    RecordLog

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

// Preview returns the scheduling outcome for all four ratings (Again, Hard,
// Good, Easy) without committing to any single one.
func (s *Scheduler) Preview() RecordLog {
	return RecordLog{
		Again: s.Review(Again),
		Hard:  s.Review(Hard),
		Good:  s.Review(Good),
		Easy:  s.Review(Easy),
	}
}

// Review computes the scheduling outcome for the given rating.
// Ratings outside [Again, Easy] return the zero SchedulingInfo.
func (s *Scheduler) Review(grade Rating) SchedulingInfo {
	if grade < Again || grade > Easy {
		return SchedulingInfo{}
	}
	cardState := s.last.State
	var item SchedulingInfo
	switch cardState {
	case New:
		item = s.impl.newState(grade)
	case Learning, Relearning:
		item = s.impl.learningState(grade)
	case Review:
		item = s.impl.reviewState(grade)
	}
	return item
}

func (s *Scheduler) initSeed() {
	t := s.now
	reps := s.current.Reps
	mul := s.current.Difficulty * s.current.Stability
	s.parameters.seed = fmt.Sprintf("%d_%d_%f", t.UnixMilli(), reps, mul)
}

// fuzzedInterval returns the interval for a stability, with fuzz when enabled.
// It gives the same result as [Parameters.ApplyFuzz], but seeds the generator
// at most once per review.
func (s *Scheduler) fuzzedInterval(stability, elapsedDays float64) float64 {
	raw := s.model.NextInterval(MemoryState{Stability: stability}, s.parameters.RequestRetention)
	interval := capInterval(math.Round(raw), s.parameters.MaximumInterval)
	if !s.parameters.EnableFuzz || interval < minFuzzInterval {
		return interval
	}
	if s.fuzzFactor < 0 {
		s.fuzzFactor = Alea(s.parameters.seed).Double()
	}
	return applyFuzz(interval, elapsedDays, s.parameters.MaximumInterval, s.fuzzFactor)
}

func (s *Scheduler) buildLog(rating Rating) ReviewLog {
	due := s.last.Due
	if !s.last.LastReview.IsZero() {
		due = s.last.LastReview
	}
	return ReviewLog{
		Rating:         rating,
		Due:            due,
		ScheduledDays:  s.current.ScheduledDays,
		Review:         s.now,
		State:          s.current.State,
		Stability:      s.current.Stability,
		Difficulty:     s.current.Difficulty,
		RemainingSteps: s.current.RemainingSteps,
	}
}

func (p *Parameters) newScheduler(card Card, now time.Time, newImpl func(s *Scheduler) implScheduler) *Scheduler {
	localParams := *p

	s := &Scheduler{
		parameters: &localParams,
		model:      localParams.model(),
		next:       make(RecordLog),
		last:       card,
		current:    card,
		now:        now,
		fuzzFactor: -1,
	}

	s.current.LastReview = s.now
	s.current.Reps++
	s.initSeed()

	s.impl = newImpl(s)

	return s
}

func (p *Parameters) scheduler(card Card, now time.Time) *Scheduler {
	if p.EnableShortTerm {
		return p.NewBasicScheduler(card, now)
	} else {
		return p.NewLongTermScheduler(card, now)
	}
}

func (s *Scheduler) nextDs(nextAgain, nextHard, nextGood, nextEasy *Card, difficulty, stability, retrievability float64) {
	nextAgain.Difficulty = s.model.nextDifficulty(difficulty, Again)
	nextAgain.Stability = s.model.nextForgetStability(difficulty, stability, retrievability)

	nextHard.Difficulty = s.model.nextDifficulty(difficulty, Hard)
	nextHard.Stability = s.model.nextRecallStability(difficulty, stability, retrievability, Hard)

	nextGood.Difficulty = s.model.nextDifficulty(difficulty, Good)
	nextGood.Stability = s.model.nextRecallStability(difficulty, stability, retrievability, Good)

	nextEasy.Difficulty = s.model.nextDifficulty(difficulty, Easy)
	nextEasy.Stability = s.model.nextRecallStability(difficulty, stability, retrievability, Easy)
}

func (s *Scheduler) elapsedDays() float64 {
	if s.last.State == New || s.last.LastReview.IsZero() {
		return 0
	}
	return float64(dateDiffInDays(s.last.LastReview, s.now))
}
