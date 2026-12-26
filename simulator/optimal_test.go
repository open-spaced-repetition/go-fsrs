package simulator

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// The expected values come from the search in fsrs-rs, changed to minimize these
// functions with 64-bit floats.
func TestMinimizeMatchesFSRSRS(t *testing.T) {
	// Functions with many valleys reach the rarer branches of the search.
	// These do not depend on rounding errors.
	waves := func(k float64) func(float64) float64 {
		return func(x float64) float64 { return math.Sin(k*x) + math.Cos(k*0.37*x) }
	}
	for _, tc := range []struct {
		name  string
		f     func(float64) float64
		want  float64
		calls int
	}{
		{"parabola", func(x float64) float64 { return (x - 0.83) * (x - 0.83) }, 0.83, 6},
		{"skewed", func(x float64) float64 { return 1/(1-x) + float64(40*max(0.9-x, 0)) }, 0.84596340867389, 5},
		{"rising", func(x float64) float64 { return x }, 0.7, 4},
		{"falling", func(x float64) float64 { return -x }, 0.9367320872310303, 7},
		{"flat", func(float64) float64 { return 1 }, 0.9367320872310303, 7},
		{"two valleys", func(x float64) float64 { return math.Sin(40*x) + x }, 0.7457754030551207, 5},
		{"waves 14", waves(14), 0.7637995359006979, 6},
		{"waves 56", waves(56), 0.8684405158977369, 7},
		{"waves 65", waves(65), 0.74383925145189, 7},
		{"waves 82", waves(82), 0.74383925145189, 6},
		{"waves 94", waves(94), 0.7954915, 6},
		{"waves 341", waves(341), 0.7125469524748574, 6},
	} {
		calls := 0
		got, err := minimize(func(x float64) (float64, error) {
			calls++
			if x < minRetention || x > maxRetention {
				t.Errorf("%s: evaluated %v, outside the bounds", tc.name, x)
			}
			return tc.f(x), nil
		}, minRetention, maxRetention, maxSearchIterations)
		if err != nil {
			t.Errorf("%s: error = %v", tc.name, err)
		}
		assertClose(t, tc.name, got, tc.want, 1e-9)
		if calls != tc.calls {
			t.Errorf("%s: %d evaluations, want %d", tc.name, calls, tc.calls)
		}
	}
}

func TestMinimizeErrors(t *testing.T) {
	parabola := func(x float64) (float64, error) { return (x - 0.83) * (x - 0.83), nil }
	// It converges after 5 steps, which the check before a sixth one notices.
	if got, err := minimize(parabola, minRetention, maxRetention, 5); !errors.Is(err, ErrNoConvergence) || got != 0 {
		t.Errorf("too few iterations: minimize() = %v, %v, want 0 and %v", got, err, ErrNoConvergence)
	}
	if _, err := minimize(parabola, minRetention, maxRetention, 6); err != nil {
		t.Errorf("enough iterations: error = %v", err)
	}

	failure := errors.New("failure")
	for failAt := 1; failAt <= 3; failAt++ {
		calls := 0
		got, err := minimize(func(x float64) (float64, error) {
			if calls++; calls == failAt {
				return 0, failure
			}
			return parabola(x)
		}, minRetention, maxRetention, maxSearchIterations)
		if !errors.Is(err, failure) || got != 0 || calls != failAt {
			t.Errorf("failure at call %d: minimize() = %v, %v after %d calls", failAt, got, err, calls)
		}
	}
}

// fsrs-rs at e289a7a gives 0.70 for the default configuration and for its own
// test, and 0.939 when forgetting is expensive. The random generators differ, so
// the latter, at the bottom of a wide valley, only has to be close.
func TestOptimalRetentionMatchesFSRSRS(t *testing.T) {
	expensive := DefaultConfig()
	expensive.DeckSize = 1000
	expensive.LearnLimit = 10
	expensive.MaxCostPerDay = math.Inf(1)
	expensive.StateRatingCosts[reviewCosts][0] = 600

	// The scenario of test_optimal_retention in fsrs-rs.
	long := DefaultConfig()
	long.DeckSize = 10000
	long.LearnSpan = 1000
	long.LearnLimit = 10
	long.MaxCostPerDay = math.Inf(1)

	for _, tc := range []struct {
		name            string
		cfg             Config
		want, tolerance float64
	}{
		{"default configuration", DefaultConfig(), 0.70, 0.01},
		{"expensive lapses", expensive, 0.939, 0.03},
		{"fsrs-rs test", long, 0.70, 0.01},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := OptimalRetention(context.Background(), tc.cfg, fsrs.DefaultParam(), nil)
			if err != nil {
				t.Fatalf("OptimalRetention() error = %v", err)
			}
			assertClose(t, "retention", got, tc.want, tc.tolerance)
		})
	}
}

// smallExpensiveConfig has its lowest cost away from the bounds, so that a
// difference in the simulations changes the result.
func smallExpensiveConfig() Config {
	cfg := DefaultConfig()
	cfg.DeckSize = 60
	cfg.LearnSpan = 120
	cfg.LearnLimit = 2
	cfg.StateRatingCosts[reviewCosts][0] = 300
	return cfg
}

func TestOptimalRetentionIsReproducible(t *testing.T) {
	cfg := smallExpensiveConfig()
	existing := []Card{reviewCard("a", 3, -8, -3), reviewCard("b", 7, -2, 4)}
	params := fsrs.DefaultParam()
	want, err := OptimalRetention(context.Background(), cfg, params, existing)
	if err != nil {
		t.Fatalf("OptimalRetention() error = %v", err)
	}
	if want <= minRetention || want >= maxRetention {
		t.Fatalf("retention = %v is not inside the bounds, so this test proves nothing", want)
	}
	// The caller's retention does not matter, not even an invalid one.
	for _, retention := range []float64{0.9, 0.75, 0, math.NaN()} {
		params.RequestRetention = retention
		if got, err := OptimalRetention(context.Background(), cfg, params, existing); err != nil || got != want {
			t.Errorf("RequestRetention %v: OptimalRetention() = %v, %v, want exactly %v", retention, got, err, want)
		}
	}
}

func TestOptimalRetentionUsesInput(t *testing.T) {
	cfg := smallExpensiveConfig()
	existing := make([]Card, 40)
	for i := range existing {
		existing[i] = reviewCard("", float64(1+i%10), -float64(1+i), float64(i%20))
	}
	weights := fsrs.DefaultParam()
	weights.W[20] = 0.5
	results := map[float64]string{}
	for _, tc := range []struct {
		name     string
		params   fsrs.Parameters
		existing []Card
	}{
		{"new deck", fsrs.DefaultParam(), nil},
		{"existing cards", fsrs.DefaultParam(), existing},
		{"other weights", weights, nil},
	} {
		got, err := OptimalRetention(context.Background(), cfg, tc.params, tc.existing)
		if err != nil {
			t.Fatalf("%s: error = %v", tc.name, err)
		}
		if other, ok := results[got]; ok {
			t.Errorf("%s and %s gave the same retention %v", tc.name, other, got)
		}
		results[got] = tc.name
	}
}

func TestOptimalRetentionErrors(t *testing.T) {
	noDays := DefaultConfig()
	noDays.LearnSpan = 0
	invalid := DefaultConfig()
	invalid.DeckSize = 0
	one := DefaultConfig()
	one.DeckSize = 1
	for _, tc := range []struct {
		name     string
		cfg      Config
		existing []Card
	}{
		{"no days", noDays, nil},
		{"invalid config", invalid, nil},
		{"too many cards", one, make([]Card, 2)},
	} {
		got, err := OptimalRetention(context.Background(), tc.cfg, fsrs.DefaultParam(), tc.existing)
		var fsrsErr *fsrs.Error
		if !errors.As(err, &fsrsErr) || fsrsErr.Code != fsrs.ErrCodeInvalidInput || got != 0 {
			t.Errorf("%s: OptimalRetention() = %v, %v, want 0 and code %v", tc.name, got, err, fsrs.ErrCodeInvalidInput)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := OptimalRetention(ctx, DefaultConfig(), fsrs.DefaultParam(), nil); !errors.Is(err, context.Canceled) || got != 0 {
		t.Errorf("cancelled: OptimalRetention() = %v, %v, want 0 and %v", got, err, context.Canceled)
	}
}

func BenchmarkOptimalRetention(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := OptimalRetention(context.Background(), DefaultConfig(), fsrs.DefaultParam(), nil); err != nil {
			b.Fatal(err)
		}
	}
}
