package simulator

import (
	"fmt"
	"math"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// Card is the simulated card state tracked by a simulation run. Day offsets
// (LastDate, Due, Interval) are fractional days counted from the start of the
// run, so a card last reviewed before it has a negative LastDate.
//
// A card with State fsrs.New is a never-reviewed card. Simulation uses a
// single core parameter set for all cards.
//
// To simulate an existing card in another state, set at least State, Stability,
// Difficulty, LastDate and Due. LastDate must be negative, and Due may be too
// when the card is overdue.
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

// validate checks an existing card supplied by the caller. The simulation
// ignores the memory state and dates of a new card, but every number must be
// finite so that results can be marshaled to JSON.
func (c *Card) validate(index int) error {
	invalid := func(field, want string, got any) error {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid existing card %d: %s must be %s, got %v", index, field, want, got)}
	}
	if c.State < fsrs.New || c.State > fsrs.Relearning {
		return invalid("State", "a valid state", int(c.State))
	}
	for _, f := range []struct {
		name  string
		value float64
	}{
		{"Stability", c.Stability},
		{"Difficulty", c.Difficulty},
		{"LastDate", c.LastDate},
		{"Due", c.Due},
		{"Interval", c.Interval},
	} {
		if math.IsNaN(f.value) || math.IsInf(f.value, 0) {
			return invalid(f.name, "finite", f.value)
		}
	}
	if c.State == fsrs.New {
		return nil
	}
	if c.Stability < fsrs.SMin || c.Stability > fsrs.SMax {
		return invalid("Stability", fmt.Sprintf("in [%v, %v]", fsrs.SMin, fsrs.SMax), c.Stability)
	}
	if c.Difficulty < fsrs.DMin || c.Difficulty > fsrs.DMax {
		return invalid("Difficulty", fmt.Sprintf("in [%v, %v]", fsrs.DMin, fsrs.DMax), c.Difficulty)
	}
	if c.LastDate >= 0 {
		return invalid("LastDate", "negative, before the run starts", c.LastDate)
	}
	return nil
}
