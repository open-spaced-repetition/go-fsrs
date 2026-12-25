package simulator

import "github.com/open-spaced-repetition/go-fsrs/v4"

// Card is the simulated card state tracked by a simulation run. Day offsets
// (LastDate, Due, Interval) are fractional days counted from the start of the
// run, so a card last reviewed before it has a negative LastDate.
//
// A card with State fsrs.New is a never-reviewed card. Simulation uses a
// single core parameter set for all cards.
type Card struct {
	// ID correlates this card with the caller's deck in simulation
	// results, and can hold a UUID or a formatted integer. The simulation
	// never reads it: pre-seeded cards keep the caller's ID, and generated
	// cards have an empty one.
	ID string `json:"ID"`
	// State is the card's scheduler state (New, Learning, Review, Relearning).
	State fsrs.State `json:"State"`
	// Stability is the memory stability in days.
	Stability float64 `json:"Stability"`
	// Difficulty is the fsrs difficulty scale (1 easiest to 10 hardest).
	Difficulty float64 `json:"Difficulty"`
	// LastDate is the fractional day of the last review.
	LastDate float64 `json:"LastDate"`
	// Due is the fractional day the card is next due. Scheduling sets it to
	// LastDate + Interval, and the daily limits can then push it back without
	// changing LastDate or Interval. A suspended card keeps the day it was
	// last scheduled for. Callers supplying cards must keep Due consistent
	// with their intended schedule.
	Due float64 `json:"Due"`
	// Interval is the last scheduled interval in days.
	Interval float64 `json:"Interval"`
	// Reps counts reviews.
	Reps uint64 `json:"Reps"`
	// Lapses counts Again reviews given from the Review state.
	Lapses uint64 `json:"Lapses"`
}

// ScheduledDue returns LastDate + Interval: the due day computed by the last
// scheduling. Due is later than this when the daily limits postponed the card.
func (c Card) ScheduledDue() float64 {
	return c.LastDate + c.Interval
}
