package fsrs

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func TestClipWeights(t *testing.T) {
	t.Run("default weights unchanged after clipping", func(t *testing.T) {
		p := defaultParams()
		original := p.Weights
		p.clip()
		for i := range p.Weights {
			if p.Weights[i] != original[i] {
				t.Errorf("W[%d]: clipping changed default weight from %v to %v", i, original[i], p.Weights[i])
			}
		}
	})

	t.Run("extreme weights are clipped to range", func(t *testing.T) {
		p := defaultParams()
		p.Weights[0] = -999
		p.Weights[1] = -1
		p.Weights[2] = 200
		p.Weights[3] = 0
		p.Weights[4] = 0.5
		p.Weights[5] = -5
		p.Weights[6] = 10
		p.Weights[7] = 2.0
		p.Weights[8] = 100.0
		p.Weights[9] = -1.0
		p.Weights[10] = 10.0
		p.Weights[11] = -0.5
		p.Weights[12] = 1.0
		p.Weights[13] = -1.0
		p.Weights[14] = -0.5
		p.Weights[15] = -1.0
		p.Weights[16] = 0.5
		p.Weights[20] = 5.0
		p.clip()
		expected := [21][2]float64{
			{0.001, 100.0},
			{0.001, 100.0},
			{0.001, 100.0},
			{0.001, 100.0},
			{1.0, 10.0},
			{0.001, 4.0},
			{0.001, 4.0},
			{0.001, 0.75},
			{0.0, 4.5},
			{0.0, 0.8},
			{0.001, 3.5},
			{0.001, 5.0},
			{0.001, 0.25},
			{0.001, 0.9},
			{0.0, 4.0},
			{0.0, 1.0},
			{1.0, 6.0},
			{0.0, 2.0},
			{0.0, 2.0},
			{0.01, 0.8},
			{0.1, 0.8},
		}
		for i := range p.Weights {
			if p.Weights[i] < expected[i][0] || p.Weights[i] > expected[i][1] {
				t.Errorf("W[%d]=%v outside range [%v, %v]", i, p.Weights[i], expected[i][0], expected[i][1])
			}
		}
		if p.Weights[0] != 0.001 {
			t.Errorf("W[0]: expected 0.001, got=%v", p.Weights[0])
		}
		if p.Weights[4] != 1.0 {
			t.Errorf("W[4]: expected 1.0 (min), got=%v", p.Weights[4])
		}
		if p.Weights[8] != 4.5 {
			t.Errorf("W[8]: expected 4.5 (max), got=%v", p.Weights[8])
		}
		if p.Weights[20] != 0.8 {
			t.Errorf("W[20]: expected 0.8 (max), got=%v", p.Weights[20])
		}
	})

	t.Run("W20 lower bound raised to 0.1", func(t *testing.T) {
		p := defaultParams()
		p.Weights[20] = 0
		p.clip()
		if p.Weights[20] != 0.1 {
			t.Errorf("W[20]: expected 0.1 (min), got=%v", p.Weights[20])
		}
	})

	t.Run("W19 upper bound clipped to 0.8", func(t *testing.T) {
		p := defaultParams()
		p.Weights[19] = 1.5
		p.clip()
		if p.Weights[19] != 0.8 {
			t.Errorf("W[19]: expected 0.8 (max), got=%v", p.Weights[19])
		}
	})

	t.Run("W17 W18 dynamic ceiling with multiple relearning steps", func(t *testing.T) {
		p := defaultParams()
		p.NumRelearningSteps = 3
		originalW18 := p.Weights[18]
		p.clip()
		// sqrt(-(ln(w11) + ln(2^w13-1) + w14*0.3) / 3)
		if want := 0.490273; math.Abs(p.Weights[17]-want) > 1e-6 {
			t.Errorf("W[17]: got=%v, want the ceiling %v", p.Weights[17], want)
		}
		if p.Weights[18] != originalW18 {
			t.Errorf("W[18]: got=%v, want %v, which is below the ceiling", p.Weights[18], originalW18)
		}
	})
	t.Run("W19 lower bound depends on EnableShortTerm", func(t *testing.T) {
		p := defaultParams()
		p.EnableShortTerm = true
		p.Weights[19] = 0.001
		p.clip()
		if p.Weights[19] < 0.01 {
			t.Errorf("W[19]: expected >= 0.01 with EnableShortTerm, got=%v", p.Weights[19])
		}

		p2 := defaultParams()
		p2.EnableShortTerm = false
		p2.Weights[19] = 0.001
		p2.clip()
		if p2.Weights[19] != 0.001 {
			t.Errorf("W[19]: expected 0.001 without EnableShortTerm, got=%v", p2.Weights[19])
		}
	})

	t.Run("single relearning step uses default ceiling", func(t *testing.T) {
		p := defaultParams()
		p.NumRelearningSteps = 1
		p.Weights[17] = 1.5
		p.Weights[18] = 1.5
		p.clip()
		if p.Weights[17] != 1.5 {
			t.Errorf("W[17]: expected unchanged 1.5, got=%v", p.Weights[17])
		}
		if p.Weights[18] != 1.5 {
			t.Errorf("W[18]: expected unchanged 1.5, got=%v", p.Weights[18])
		}
	})

	t.Run("zero relearning steps uses default ceiling", func(t *testing.T) {
		p := defaultParams()
		p.NumRelearningSteps = 0
		p.Weights[17] = 1.5
		p.Weights[18] = 1.5
		p.clip()
		if p.Weights[17] != 1.5 {
			t.Errorf("W[17]: expected unchanged 1.5, got=%v", p.Weights[17])
		}
	})

	t.Run("dynamic ceiling lower clamp at 0.01", func(t *testing.T) {
		p := defaultParams()
		p.NumRelearningSteps = 2
		p.Weights[11] = 5.0
		p.Weights[13] = 0.9
		p.Weights[14] = 4.0
		p.Weights[17] = 1.5
		p.Weights[18] = 1.5
		p.clip()
		if p.Weights[17] != 0.01 || p.Weights[18] != 0.01 {
			t.Errorf("W[17]/W[18]: got=%v/%v, want 0.01", p.Weights[17], p.Weights[18])
		}
	})

	t.Run("dynamic ceiling uses the clipped W11 W13 W14", func(t *testing.T) {
		// Each row has one weight out of its range, and the ceiling of the
		// nearest value inside it.
		tests := []struct{ w11, w13, w14, want float64 }{
			{-1, 0.5, 1.6483, 1.909796},
			{100, 0.001, 1.6483, 1.607793},
			{1.4835, -0.5, 1.6483, 1.786761},
			{0.001, 3, 1.6483, 1.810671},
			{1.4835, 0.2629, -2, 0.779613},
			{1.4835, 0.2629, 9, 0.088297},
		}
		for _, tt := range tests {
			p := defaultParams()
			p.NumRelearningSteps = 2
			p.Weights[11], p.Weights[13], p.Weights[14] = tt.w11, tt.w13, tt.w14
			p.Weights[17], p.Weights[18] = 2, 2
			p.clip()
			for _, i := range []int{17, 18} {
				if !(math.Abs(p.Weights[i]-tt.want) < 1e-6) {
					t.Errorf("W11=%v W13=%v W14=%v: W[%d]=%v, want %v", tt.w11, tt.w13, tt.w14, i, p.Weights[i], tt.want)
				}
			}
		}
	})
}

func TestNewFSRS6ClipsWeights(t *testing.T) {
	p := defaultParams()
	p.Weights[0] = -999
	p.Weights[20] = 5.0
	f := newFSRS6(t, p).Config()
	if f.Weights[0] != 0.001 {
		t.Errorf("W[0]: expected 0.001 after NewFSRS6, got=%v", f.Weights[0])
	}
	if f.Weights[20] != 0.8 {
		t.Errorf("W[20]: expected 0.8 after NewFSRS6, got=%v", f.Weights[20])
	}
}

func TestNewFSRS6DynamicCeiling(t *testing.T) {
	t.Run("multiple relearning steps clips W17 W18", func(t *testing.T) {
		p := defaultParams()
		p.RelearningSteps = []float64{10, 20}
		p.Weights[17] = 2.5
		p.Weights[18] = 2.5
		f := newFSRS6(t, p).Config()

		// w11=1.4835, w13=0.2629, w14=1.6483
		// value = -(ln(1.4835) + ln(2^0.2629-1) + 1.6483*0.3) / 2 ≈ 0.3601
		// ceiling = sqrt(0.3601) ≈ 0.6001
		expectedCeiling := 0.6001
		tolerance := 1e-2
		if math.Abs(f.Weights[17]-expectedCeiling) > tolerance {
			t.Errorf("W[17]: expected ceiling ≈ %v (with sqrt), got=%v", expectedCeiling, f.Weights[17])
		}
		if math.Abs(f.Weights[18]-expectedCeiling) > tolerance {
			t.Errorf("W[18]: expected ceiling ≈ %v (with sqrt), got=%v", expectedCeiling, f.Weights[18])
		}
	})

	t.Run("negative W11 produces a finite ceiling", func(t *testing.T) {
		p := defaultParams()
		p.RelearningSteps = []float64{10, 20}
		p.Weights[11] = -1
		p.Weights[17] = 1.5
		p.Weights[18] = 1.5
		f := newFSRS6(t, p).Config()
		if math.IsNaN(f.Weights[17]) || math.IsInf(f.Weights[17], 0) {
			t.Errorf("W[17]: expected finite after NewFSRS6 with negative W[11], got=%v", f.Weights[17])
		}
		if math.IsNaN(f.Weights[18]) || math.IsInf(f.Weights[18], 0) {
			t.Errorf("W[18]: expected finite after NewFSRS6 with negative W[11], got=%v", f.Weights[18])
		}
		// W[11]=-1 clamped to 0.001 -> value ≈ 4.011 -> sqrt ≈ 2.003 -> clamped to 2.0
		if f.Weights[17] > 2.0 {
			t.Errorf("W[17]: expected <= 2.0, got=%v", f.Weights[17])
		}
	})

	t.Run("single relearning step uses default ceiling of 2.0", func(t *testing.T) {
		p := defaultParams()
		p.RelearningSteps = []float64{10}
		p.Weights[17] = 2.5
		p.Weights[18] = 2.5
		f := newFSRS6(t, p).Config()

		if f.Weights[17] > 2.0 {
			t.Errorf("W[17]: expected <= 2.0 with single step, got=%v", f.Weights[17])
		}
		if f.Weights[18] > 2.0 {
			t.Errorf("W[18]: expected <= 2.0 with single step, got=%v", f.Weights[18])
		}
	})

	t.Run("negative value produces finite ceiling via sqrt guard", func(t *testing.T) {
		p := defaultParams()
		p.RelearningSteps = []float64{10, 20}
		p.Weights[11] = 5.0
		p.Weights[13] = 0.9
		p.Weights[14] = 4.0
		p.Weights[17] = 1.5
		p.Weights[18] = 1.5
		f := newFSRS6(t, p).Config()

		// value = -(ln(5) + ln(2^0.9-1) + 4*0.3) / 2 ≈ -1.333
		// math.Sqrt(math.Max(-1.333, 0)) = sqrt(0) = 0
		// clamp(0, 0.01, 2.0) = 0.01
		if math.IsNaN(f.Weights[17]) || math.IsInf(f.Weights[17], 0) {
			t.Errorf("W[17]: expected finite for negative value, got=%v", f.Weights[17])
		}
		if math.IsNaN(f.Weights[18]) || math.IsInf(f.Weights[18], 0) {
			t.Errorf("W[18]: expected finite for negative value, got=%v", f.Weights[18])
		}
		if f.Weights[17] < 0 || f.Weights[18] < 0 {
			t.Errorf("W[17]=%v, W[18]=%v: expected non-negative", f.Weights[17], f.Weights[18])
		}
	})

	t.Run("W17/W18 ceiling with multiple relearning steps applies square root", func(t *testing.T) {
		p := defaultParams()
		p.RelearningSteps = []float64{10, 20, 30, 40}
		p.Weights[11] = 0.1
		p.Weights[13] = 0.1
		p.Weights[14] = 0.5
		p.Weights[17] = 2.0
		p.Weights[18] = 2.0
		f := newFSRS6(t, p).Config()

		// Manual calculation:
		// w11 = 0.1 -> ln(0.1) ≈ -2.30258509
		// w13 = 0.1 -> ln(2^0.1 - 1) = ln(1.07177346 - 1) = ln(0.07177346) ≈ -2.63422967
		// w14 = 0.5 -> w14 * 0.3 = 0.15
		// sum = -2.30258509 - 2.63422967 + 0.15 = -4.78681476
		// value = -sum / 4 = 1.19670369
		// expected ceiling = sqrt(value) ≈ 1.0939395
		// Without sqrt, the ceiling would be 1.19670369.
		expectedCeiling := 1.0939395
		tolerance := 1e-5
		if math.Abs(f.Weights[17]-expectedCeiling) > tolerance {
			t.Errorf("W[17]: expected ceiling ≈ %v (with sqrt), got=%v", expectedCeiling, f.Weights[17])
		}
		if math.Abs(f.Weights[18]-expectedCeiling) > tolerance {
			t.Errorf("W[18]: expected ceiling ≈ %v (with sqrt), got=%v", expectedCeiling, f.Weights[18])
		}

		// Verify mathematical constraint: w17 * w18 <= value
		rawValue := 1.19670369
		constraintTolerance := 1e-4
		if f.Weights[17]*f.Weights[18] > rawValue+constraintTolerance {
			t.Errorf("W[17]*W[18] = %v, expected <= %v (raw value)", f.Weights[17]*f.Weights[18], rawValue)
		}
	})
}

func TestNewFSRS6W19EnableShortTerm(t *testing.T) {
	t.Run("EnableShortTerm true raises W19 to 0.01", func(t *testing.T) {
		p := defaultParams()
		p.EnableShortTerm = true
		p.Weights[19] = 0.001
		f := newFSRS6(t, p).Config()
		if f.Weights[19] < 0.01 {
			t.Errorf("W[19]: expected >= 0.01 with EnableShortTerm, got=%v", f.Weights[19])
		}
	})

	t.Run("EnableShortTerm false allows W19 below 0.01", func(t *testing.T) {
		p := defaultParams()
		p.EnableShortTerm = false
		p.Weights[19] = 0.001
		f := newFSRS6(t, p).Config()
		if f.Weights[19] != 0.001 {
			t.Errorf("W[19]: expected 0.001 without EnableShortTerm, got=%v", f.Weights[19])
		}
	})
}

func TestRetrievability(t *testing.T) {
	retrievabilityList := []float64{}
	fsrs := newScheduler(t, defaultParams())
	card := NewCard()
	now := time.Date(2022, 11, 29, 12, 30, 0, 0, time.UTC)
	r, err := fsrs.Retrievability(card, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	retrievabilityList = append(retrievabilityList, roundFloat(r, 4))
	for range 3 {
		{
			rec, err := fsrs.Next(card, now, Good)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			card = rec.Card
		}
		now = card.Due
		r, err := fsrs.Retrievability(card, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		retrievabilityList = append(retrievabilityList, roundFloat(r, 4))
	}
	wantRetrievabilityList := []float64{0, 1, 0.9095, 0.8998}
	if !reflect.DeepEqual(retrievabilityList, wantRetrievabilityList) {
		t.Errorf("expected:%v, got:%v", wantRetrievabilityList, retrievabilityList)
	}
}

func BenchmarkNextStates(b *testing.B) {
	f := newScheduler(b, defaultParams())
	current := &MemoryState{Stability: 51.344814, Difficulty: 7.005062}
	for b.Loop() {
		f.NextStates(current, 0.9, 21)
	}
}

func BenchmarkNextStates_NewCard(b *testing.B) {
	f := newScheduler(b, defaultParams())
	for b.Loop() {
		f.NextStates(nil, 0.9, 0)
	}
}

func TestNextStateInvalidGradeReturnsZero(t *testing.T) {
	f := newScheduler(t, defaultParams())
	current := &MemoryState{Stability: 51.344814, Difficulty: 7.005062}
	for _, grade := range []Rating{Manual, Rating(-1), Rating(5), Rating(99)} {
		if got := f.NextState(nil, 0.9, 0, grade); got != (ItemState{}) {
			t.Errorf("NextState(nil, grade=%v) = %+v, want zero ItemState", grade, got)
		}
		if got := f.NextState(current, 0.9, 21, grade); got != (ItemState{}) {
			t.Errorf("NextState(current, grade=%v) = %+v, want zero ItemState", grade, got)
		}
	}
	for _, grade := range []Rating{Again, Hard, Good, Easy} {
		if got := f.NextState(nil, 0.9, 0, grade); got == (ItemState{}) {
			t.Errorf("NextState(nil, grade=%v) = zero ItemState, want non-zero", grade)
		}
	}
}

func BenchmarkNextState(b *testing.B) {
	f := newScheduler(b, defaultParams())
	current := &MemoryState{Stability: 51.344814, Difficulty: 7.005062}
	for b.Loop() {
		f.NextState(current, 0.9, 21, Good)
	}
}

func BenchmarkForgettingCurve(b *testing.B) {
	m := newFSRS6(b, defaultParams())
	state := MemoryState{Stability: 51.344814, Difficulty: 7.005062}
	for b.Loop() {
		m.ForgettingCurve(state, 21)
	}
}
