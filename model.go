package fsrs

// Model is the memory model of an FSRS version. It predicts how well a card is
// remembered and how each rating changes that, and knows nothing about due
// dates, learning steps or fuzz, which belong to the [Scheduler].
//
// The models of this package are the only implementations: [FSRS6], created
// with [NewFSRS6]. A Model is immutable and safe for concurrent use.
type Model interface {
	// Step returns the memory state after a review. A nil state, or one with
	// zero stability, is a card reviewed for the first time. elapsedDays is
	// the time since the previous review, and negative values count as zero.
	// The scheduler passes whole UTC days, and FSRS-6 uses its same-day
	// formulas only for exactly zero. Ratings outside [Again, Easy] return the
	// zero MemoryState.
	Step(state *MemoryState, elapsedDays float64, rating Rating) MemoryState

	// NextInterval returns the days until the probability of recall falls to
	// desiredRetention, which must be in (0, 1]. The result is neither rounded
	// nor capped.
	NextInterval(state MemoryState, desiredRetention float64) float64

	// ForgettingCurve returns the probability of recall elapsedDays after the
	// last review.
	ForgettingCurve(state MemoryState, elapsedDays float64) float64

	// MemoryStateFromSM2 converts the state of a card scheduled with SM-2 into
	// an approximate memory state.
	MemoryStateFromSM2(easeFactor, interval, sm2Retention float64) (*MemoryState, error)

	// stepAfter is Step for a valid rating and a known probability of recall,
	// so that previews compute the forgetting curve only once.
	stepAfter(state *MemoryState, elapsedDays, retrievability float64, rating Rating) MemoryState

	// checkScheduler reports why the model cannot be used with a config.
	checkScheduler(config *SchedulerConfig) error

	// longTermOnly reports whether the scheduler must skip the learning and
	// relearning steps and give every review an interval of at least one day.
	longTermOnly() bool
}

var _ Model = (*FSRS6)(nil)
