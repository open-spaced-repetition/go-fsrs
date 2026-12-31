package fsrs

import (
	"slices"
	"testing"
)

// The scheduler rounds the interval, with one day as the minimum.
func TestSchedulerInterval(t *testing.T) {
	var got []float64
	for i := 1; i <= 10; i++ {
		p := defaultParams()
		p.RequestRetention = float64(i) / 10
		r := newScheduler(t, p).newReview(NewCard(), NewCard().Due)
		got = append(got, r.interval(&Card{Stability: 1}))
	}
	want := []float64{36500, 34793, 2508, 387, 90, 27, 9, 3, 1, 1}
	if !slices.Equal(got, want) {
		t.Errorf("intervals = %v, want %v", got, want)
	}
}

func TestStabilityIsClamped(t *testing.T) {
	m := newFSRS6(t, defaultParams())
	m.config.Weights[0] = 1e9

	if got := m.initStability(Again); got != SMax {
		t.Fatalf("initStability should clamp to SMax, got=%v", got)
	}

	if got := m.shortTermStability(1e9, Good); got != SMax {
		t.Fatalf("shortTermStability should clamp to SMax, got=%v", got)
	}
}
