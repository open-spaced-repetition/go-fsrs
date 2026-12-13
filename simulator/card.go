package simulator

import "github.com/open-spaced-repetition/go-fsrs/v4"

// Card is the simulated card state tracked by a simulation run. Day offsets
// (LastDate, Due, Interval) are fractional days, so the same state shape
// serves whole-day (FSRS-6) and fractional-day (FSRS-7) schedules.
//
// A card with State fsrs.New and zero day offsets is a new, never-reviewed
// card. Simulation uses a single core parameter set for all cards.
type Card struct {
	// ID correlates this card with the caller's deck in simulation
	// results. The simulation assigns negative IDs to generated cards
	// (loop follow-up); pre-seeded cards keep caller-assigned IDs, whose
	// uniqueness is the caller's responsibility.
	ID int64 `json:"ID"`
	// State is the card's scheduler state (New, Learning, Review, Relearning).
	State fsrs.State `json:"State"`
	// Stability is the memory stability in days.
	Stability float64 `json:"Stability"`
	// Difficulty is the fsrs difficulty scale (1 easiest to 10 hardest).
	Difficulty float64 `json:"Difficulty"`
	// LastDate is the fractional day of the last review.
	LastDate float64 `json:"LastDate"`
	// Due is the authoritative fractional day the card is next due. The
	// simulation loop (follow-up change) will set Due = LastDate + Interval
	// after scheduling an interval, so ScheduledDue agrees for scheduled
	// cards; learning-step dues are step delays and may differ. Callers
	// supplying cards must keep Due consistent with their intended schedule.
	Due float64 `json:"Due"`
	// Interval is the last scheduled interval in days.
	Interval float64 `json:"Interval"`
	// Reps counts reviews.
	Reps uint64 `json:"Reps"`
	// Lapses counts Again reviews given from the Review state.
	Lapses uint64 `json:"Lapses"`
}

// ScheduledDue returns LastDate + Interval: the due day implied by the last
// review and its scheduled interval. It agrees with Due for scheduled cards
// (see Due).
func (c Card) ScheduledDue() float64 {
	return c.LastDate + c.Interval
}
