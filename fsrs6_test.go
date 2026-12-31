package fsrs

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func defaultFSRS6(t *testing.T) *FSRS6 {
	t.Helper()
	return fsrs6With(t, nil)
}

// fsrs6With returns a model after edit, which may be nil, changes the default
// config.
func fsrs6With(t *testing.T, edit func(*FSRS6Config)) *FSRS6 {
	t.Helper()
	config := DefaultFSRS6Config()
	if edit != nil {
		edit(&config)
	}
	m, err := NewFSRS6(config)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func errorCode(err error) ErrorCode {
	var fsrsErr *Error
	if errors.As(err, &fsrsErr) {
		return fsrsErr.Code
	}
	return ErrorCode(-1)
}

func TestNewFSRS6Errors(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*FSRS6Config)
		code ErrorCode
	}{
		{"no weights", func(c *FSRS6Config) { *c = FSRS6Config{EnableShortTerm: true} }, ErrCodeInvalidWeightsValue},
		{"NaN weight", func(c *FSRS6Config) { c.Weights[0] = math.NaN() }, ErrCodeInvalidWeightsValue},
		{"NaN decay", func(c *FSRS6Config) { c.Weights[20] = math.NaN() }, ErrCodeInvalidWeightsValue},
		{"negative steps", func(c *FSRS6Config) { c.NumRelearningSteps = -1 }, ErrCodeInvalidSteps},
	} {
		config := DefaultFSRS6Config()
		tc.edit(&config)
		if m, err := NewFSRS6(config); m != nil || errorCode(err) != tc.code {
			t.Errorf("%s: NewFSRS6() = %v, %v, want code %v", tc.name, m, err, tc.code)
		}
	}

	// Validate reports what clipping would fix.
	config := DefaultFSRS6Config()
	config.Weights[20] = 0
	if err := config.Validate(); errorCode(err) != ErrCodeInvalidDecay {
		t.Errorf("zero decay: Validate() = %v, want code %v", err, ErrCodeInvalidDecay)
	}
	m, err := NewFSRS6(config)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Config().Weights[20]; got != 0.1 || config.Weights[20] != 0 {
		t.Errorf("W[20] = %v in the model and %v in the caller's config, want 0.1 and 0", got, config.Weights[20])
	}
}

func TestStep(t *testing.T) {
	m := defaultFSRS6(t)
	state := &MemoryState{Stability: 10, Difficulty: 5}
	for _, rating := range []Rating{Manual, -1, 5} {
		if got := m.Step(state, 1, rating); got != (MemoryState{}) {
			t.Errorf("Step(%v) = %+v, want zero", rating, got)
		}
	}
	for rating := Again; rating <= Easy; rating++ {
		if got, want := m.Step(&MemoryState{}, 3, rating), m.Step(nil, 0, rating); got != want || got == (MemoryState{}) {
			t.Errorf("Step(%v) from zero = %+v, want %+v as for a new card", rating, got, want)
		}
		if got, want := m.Step(state, -2, rating), m.Step(state, 0, rating); got != want {
			t.Errorf("Step(%v) after -2 days = %+v, want %+v as for the same day", rating, got, want)
		}
	}
	if *state != (MemoryState{Stability: 10, Difficulty: 5}) {
		t.Errorf("Step changed its input to %+v", *state)
	}
}

func TestSameDayFormulaNeedsShortTerm(t *testing.T) {
	state := &MemoryState{Stability: 10, Difficulty: 5}
	shortTerm := defaultFSRS6(t).Step(state, 0, Easy).Stability
	longTerm := fsrs6With(t, func(c *FSRS6Config) { c.EnableShortTerm = false })
	// Without the same-day formula, a review at full recall keeps the stability.
	if got := longTerm.Step(state, 0, Easy).Stability; got != 10 || shortTerm <= 10 {
		t.Errorf("stability = %v without EnableShortTerm and %v with it, want 10 and more than 10", got, shortTerm)
	}
}

func TestNextIntervalReachesRetention(t *testing.T) {
	for _, w20 := range []float64{0.1, 0.1542, 0.5, 0.8} {
		m := fsrs6With(t, func(c *FSRS6Config) { c.Weights[20] = w20 })
		for _, stability := range []float64{SMin, 0.212, 1, 10, 100, SMax} {
			state := MemoryState{Stability: stability, Difficulty: 5}
			// Stability is the interval at which recall falls to 0.9.
			if got := m.NextInterval(state, 0.9); math.Abs(got-stability) > 1e-9*stability {
				t.Errorf("w20 %v: NextInterval(%v, 0.9) = %v, want the stability", w20, stability, got)
			}
			for _, retention := range []float64{0.7, 0.8, 0.95, 1} {
				interval := m.NextInterval(state, retention)
				if got := m.ForgettingCurve(state, interval); math.Abs(got-retention) > 1e-9 {
					t.Errorf("w20 %v, stability %v: recall after %v days = %v, want %v", w20, stability, interval, got, retention)
				}
			}
		}
	}
}

func TestModelClampsStability(t *testing.T) {
	m := defaultFSRS6(t)
	for _, tc := range []struct{ stability, clamped float64 }{
		{0, SMin}, {-1, SMin}, {SMin / 2, SMin}, {1e9, SMax},
	} {
		state, clamped := MemoryState{Stability: tc.stability}, MemoryState{Stability: tc.clamped}
		if got, want := m.ForgettingCurve(state, 30), m.ForgettingCurve(clamped, 30); got != want {
			t.Errorf("ForgettingCurve with stability %v = %v, want %v as for %v", tc.stability, got, want, tc.clamped)
		}
		if got, want := m.NextInterval(state, 0.8), m.NextInterval(clamped, 0.8); got != want {
			t.Errorf("NextInterval with stability %v = %v, want %v as for %v", tc.stability, got, want, tc.clamped)
		}
	}
}

// encoding/json fills a short array with zeros and drops the rest of a long
// one, which would load the weights of another FSRS version without an error.
func TestFSRS6WeightsJSONLength(t *testing.T) {
	for _, n := range []int{0, 17, 19, 20, 22, 35} {
		encoded, err := json.Marshal(make([]float64, n))
		if err != nil {
			t.Fatal(err)
		}
		weights := DefaultFSRS6Weights()
		if err := json.Unmarshal(encoded, &weights); !errors.Is(err, ErrInvalidWeightsLength) {
			t.Errorf("%d weights: error = %v, want %v", n, err, ErrInvalidWeightsLength)
		}
		if weights != DefaultFSRS6Weights() {
			t.Errorf("%d weights: the target was changed", n)
		}
	}
	for _, encoded := range []string{`"text"`, `null`} {
		var weights FSRS6Weights
		if err := json.Unmarshal([]byte(encoded), &weights); err == nil {
			t.Errorf("no error for %s", encoded)
		}
	}
}

func TestFSRS6ConfigJSONRoundTrip(t *testing.T) {
	want := DefaultFSRS6Config()
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got FSRS6Config
	if err := json.Unmarshal(encoded, &got); err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}

// Parameters and the model must agree, whichever is used.
func TestFSRS6MatchesParameters(t *testing.T) {
	p := NewFSRS(DefaultParam()).Parameters
	m := defaultFSRS6(t)
	for _, state := range []*MemoryState{nil, {Stability: 10, Difficulty: 5}} {
		for _, days := range []uint64{0, 1, 30} {
			for rating := Again; rating <= Easy; rating++ {
				memory := m.Step(state, float64(days), rating)
				want := ItemState{Memory: memory, Interval: m.NextInterval(memory, 0.8)}
				if got := p.NextState(state, 0.8, days, rating); got != want {
					t.Errorf("NextState(%v, %d days, %v) = %+v, want %+v", state, days, rating, got, want)
				}
			}
			next := p.NextStates(state, 0.8, days)
			for i, got := range []ItemState{next.Again, next.Hard, next.Good, next.Easy} {
				if want := p.NextState(state, 0.8, days, Rating(i+1)); got != want {
					t.Errorf("NextStates(%v, %d days), rating %d = %+v, want %+v", state, days, i+1, got, want)
				}
			}
		}
	}
	if got, want := p.ForgettingCurve(30, 10), m.ForgettingCurve(MemoryState{Stability: 10}, 30); got != want {
		t.Errorf("ForgettingCurve() = %v, want %v", got, want)
	}
}

// The scheduler adds no steps, rounding or fuzz to what the model computes.
func TestNextStatesMatchTheModel(t *testing.T) {
	s := newScheduler(t, defaultParams())
	m := s.Model()
	for _, state := range []*MemoryState{nil, {Stability: 10, Difficulty: 5}} {
		for _, days := range []uint64{0, 1, 30} {
			next := s.NextStates(state, 0.8, days)
			for i, got := range []ItemState{next.Again, next.Hard, next.Good, next.Easy} {
				rating := Rating(i + 1)
				memory := m.Step(state, float64(days), rating)
				want := ItemState{Memory: memory, Interval: m.NextInterval(memory, 0.8)}
				if got != want {
					t.Errorf("NextStates(%v, %d days), %v = %+v, want %+v", state, days, rating, got, want)
				}
				if got := s.NextState(state, 0.8, days, rating); got != want {
					t.Errorf("NextState(%v, %d days, %v) = %+v, want %+v", state, days, rating, got, want)
				}
			}
		}
	}
}
