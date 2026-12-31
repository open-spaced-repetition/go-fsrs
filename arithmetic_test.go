package fsrs

import (
	"math"
	"reflect"
	"testing"
)

// The scheduler rounds the interval, with one day as the minimum.
func TestSchedulerInterval(t *testing.T) {
	card := NewCard()
	var intervalList []float64
	for i := 1; i <= 10; i++ {
		p := DefaultParam()
		p.RequestRetention = float64(i) / 10
		intervalList = append(intervalList, NewFSRS(p).scheduler().newReview(card, card.Due).interval(&Card{Stability: 1}))
	}
	wantIntervalList := []float64{36500, 34793, 2508, 387, 90, 27, 9, 3, 1, 1}
	if !reflect.DeepEqual(intervalList, wantIntervalList) {
		t.Errorf("expected:%v, got:%v", wantIntervalList, intervalList)
	}
}

func TestDecayAndFactorDerivedFromW20(t *testing.T) {
	p := DefaultParam()
	p.W[20] = 0.2
	p.Decay = -0.5
	p.Factor = math.Pow(0.9, 1.0/p.Decay) - 1.0

	got := p.ForgettingCurve(1, 1)
	wantDecay := -p.W[20]
	wantFactor := math.Pow(0.9, 1.0/wantDecay) - 1.0
	want := math.Pow(1+wantFactor, wantDecay)

	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("ForgettingCurve should use W[20], got=%v want=%v", got, want)
	}
}

func TestInvalidW20ValidationAndFallback(t *testing.T) {
	p := DefaultParam()
	p.W[20] = 0
	if err := p.Validate(); err == nil {
		t.Fatal("expected validation error for invalid W[20]")
	}

	gotDecay, gotFactor := p.decayAndFactor()
	wantDecay, wantFactor := defaultDecayAndFactor()
	if gotDecay != wantDecay || gotFactor != wantFactor {
		t.Fatalf("decayAndFactor should fallback to defaults, got=(%v,%v) want=(%v,%v)", gotDecay, gotFactor, wantDecay, wantFactor)
	}

	pDefault := DefaultParam()
	if got, want := p.NextState(nil, 0.8, 0, Good), pDefault.NextState(nil, 0.8, 0, Good); got != want {
		t.Fatalf("NextState should fallback safely, got=%v want=%v", got, want)
	}
}

func TestStabilityIsClamped(t *testing.T) {
	p := DefaultParam()
	p.W[0] = 1e9
	m := p.model()

	if got := m.initStability(Again); got != SMax {
		t.Fatalf("initStability should clamp to SMax, got=%v", got)
	}

	if got := m.shortTermStability(1e9, Good); got != SMax {
		t.Fatalf("shortTermStability should clamp to SMax, got=%v", got)
	}
}

func TestDecayAndFactorIgnoresUnrelatedValidationFailures(t *testing.T) {
	// A directly-constructed Parameters can carry a fitted W[20] and an invalid
	// field elsewhere. Only the decay inputs decide the fallback (#106).
	p := DefaultParam()
	p.W[20] = 0.2
	p.RequestRetention = 0

	gotDecay, gotFactor := p.decayAndFactor()
	wantDecay := -p.W[20]
	wantFactor := math.Pow(0.9, 1.0/wantDecay) - 1.0

	if gotDecay != wantDecay || gotFactor != wantFactor {
		t.Fatalf("decayAndFactor should use W[20] despite an unrelated invalid field, got=(%v,%v) want=(%v,%v)", gotDecay, gotFactor, wantDecay, wantFactor)
	}

	// The decay inputs themselves still fall back.
	wantD, wantF := defaultDecayAndFactor()
	for _, w20 := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		bad := DefaultParam()
		bad.W[20] = w20
		if d, f := bad.decayAndFactor(); d != wantD || f != wantF {
			t.Fatalf("w20=%v should fall back to the default decay, got=(%v,%v)", w20, d, f)
		}
	}
}

func TestForgettingCurveClampsStability(t *testing.T) {
	p := DefaultParam()
	for _, tc := range []struct{ stability, clamped float64 }{
		{0, SMin}, {-1, SMin}, {SMin / 2, SMin}, {1e9, SMax},
	} {
		got, want := p.ForgettingCurve(30, tc.stability), p.ForgettingCurve(30, tc.clamped)
		if got != want {
			t.Errorf("ForgettingCurve(30, %v) = %v, want %v as for %v", tc.stability, got, want, tc.clamped)
		}
	}
}

// NextState derives the decay from W[20], like ForgettingCurve, and ignores the
// Decay and Factor fields when they are out of date.
func TestNextStateIgnoresStaleDecayFields(t *testing.T) {
	fresh := DefaultParam()
	fresh.W[20] = 0.2
	fresh.Decay, fresh.Factor = fresh.decayAndFactor()
	stale := fresh
	stale.Decay = -0.5
	stale.Factor = math.Pow(0.9, 1.0/stale.Decay) - 1.0

	memory := &MemoryState{Stability: 10, Difficulty: 5}
	if got, want := stale.NextStates(memory, 0.8, 30), fresh.NextStates(memory, 0.8, 30); got != want {
		t.Errorf("NextStates() = %+v, want %+v", got, want)
	}
	for _, rating := range []Rating{Again, Hard, Good, Easy} {
		if got, want := stale.NextState(memory, 0.8, 30, rating), fresh.NextState(memory, 0.8, 30, rating); got != want {
			t.Errorf("NextState(%v) = %+v, want %+v", rating, got, want)
		}
	}
}
