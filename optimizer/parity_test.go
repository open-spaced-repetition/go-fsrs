package optimizer

import (
	"fmt"
	"math"
	"testing"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
)

func TestForwardParityWithScheduler(t *testing.T) {
	base := defaultParameters
	floorParams := base
	floorParams[0] = 0.05 // below the scheduler's 0.1 init-stability floor

	sClampReviews := []FSRSReview{{Rating: 4, DeltaT: 0}}
	for i := 0; i < 12; i++ {
		// DeltaT=36500 drives the pre-clamp stability past SMax, so the
		// upper clamp in stepForward is exercised against the scheduler.
		sClampReviews = append(sClampReviews, FSRSReview{Rating: 4, DeltaT: 36500})
	}
	sClampReviews = append(sClampReviews, FSRSReview{Rating: 3, DeltaT: 5})

	cases := []struct {
		name            string
		params          [NumParams]float64
		reviews         []FSRSReview
		enableShortTerm bool
	}{
		{
			name:            "first-review",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}},
			enableShortTerm: true,
		},
		{
			name:            "short-term-success",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0}},
			enableShortTerm: true,
		},
		{
			name:            "short-term-lapse",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}},
			enableShortTerm: true,
		},
		{
			name:            "long-term-lapse",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 1}},
			enableShortTerm: true,
		},
		{
			name:            "long-term-success",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 5}},
			enableShortTerm: true,
		},
		{
			name:            "long-term-hard",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 2, DeltaT: 5}},
			enableShortTerm: true,
		},
		{
			name:            "same-day-hard",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 2, DeltaT: 0}},
			enableShortTerm: true,
		},
		{
			name:            "same-day-easy",
			params:          base,
			reviews:         []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 0}},
			enableShortTerm: true,
		},
		{
			name:            "same-day-good-short-term-off",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0}},
			enableShortTerm: false,
		},
		{
			name:            "same-day-lapse-short-term-off",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}},
			enableShortTerm: false,
		},
		{
			name:            "init-stability-floor",
			params:          floorParams,
			reviews:         []FSRSReview{{Rating: 1, DeltaT: 0}},
			enableShortTerm: true,
		},
		{
			name:            "long-interval-clamp",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 36500}},
			enableShortTerm: true,
		},
		{
			name:            "first-easy-init-difficulty-clamp",
			params:          base,
			reviews:         []FSRSReview{{Rating: 4, DeltaT: 0}},
			enableShortTerm: true,
		},
		{
			name:            "long-term-good",
			params:          base,
			reviews:         []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 5}},
			enableShortTerm: true,
		},
		{
			name:            "preclamp-stability-clamp",
			params:          base,
			reviews:         sClampReviews,
			enableShortTerm: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			optModel := NewModel(tc.params)
			optModel.EnableShortTerm = tc.enableShortTerm

			p := fsrs.DefaultParam()
			p.EnableShortTerm = tc.enableShortTerm
			copy(p.W[:], tc.params[:])

			var optState MemoryState
			var schedulerState fsrs.MemoryState

			for i, review := range tc.reviews {
				optState = optModel.Step(float64(review.DeltaT), int(review.Rating), optState, i == 0)

				var current *fsrs.MemoryState
				if i > 0 {
					current = &schedulerState
				}
				got := p.NextState(current, 0.9, uint64(review.DeltaT), fsrs.Rating(review.Rating))
				schedulerState = got.Memory

				compareState(t, i, optState, schedulerState)
			}
		})
	}
}

func TestForwardParityLapseCeiling(t *testing.T) {
	for _, tc := range []struct {
		stability float64
		deltaT    uint64
	}{
		{0.001, 36500},
		{0.1, 1000},
	} {
		for _, enableShortTerm := range []bool{true, false} {
			t.Run(fmt.Sprintf("shortTerm=%v/stability=%v", enableShortTerm, tc.stability), func(t *testing.T) {
				optModel := NewModel(defaultParameters)
				optModel.EnableShortTerm = enableShortTerm

				p := fsrs.DefaultParam()
				p.EnableShortTerm = enableShortTerm

				initial := MemoryState{Stability: tc.stability, Difficulty: 10.0}
				schedulerInitial := fsrs.MemoryState{Stability: initial.Stability, Difficulty: initial.Difficulty}

				optState := optModel.Step(float64(tc.deltaT), 1, initial, false)
				got := p.NextState(&schedulerInitial, 0.9, tc.deltaT, fsrs.Again)

				compareState(t, 0, optState, got.Memory)
			})
		}
	}
}

func compareState(t *testing.T, step int, got MemoryState, want fsrs.MemoryState) {
	t.Helper()

	if !almostEqual(got.Stability, want.Stability, 1e-9) {
		t.Fatalf("step %d: stability = %.12g, want %.12g", step, got.Stability, want.Stability)
	}
	if !almostEqual(got.Difficulty, want.Difficulty, 1e-9) {
		t.Fatalf("step %d: difficulty = %.12g, want %.12g", step, got.Difficulty, want.Difficulty)
	}
}

func almostEqual(a, b, tolerance float64) bool {
	return math.Abs(a-b) <= tolerance*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}
