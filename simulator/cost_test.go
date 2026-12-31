package simulator

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

func TestSampleSize(t *testing.T) {
	// The values between 31 and 364 days come from the formula in fsrs-rs.
	for _, tc := range []struct{ days, want int }{
		{0, 180}, {1, 180}, {30, 180}, {31, 181}, {90, 68}, {180, 34}, {364, 16}, {365, 16},
		// The formula alone would give fewer than 16 from here on.
		{366, 16}, {376, 16}, {730, 16}, {3650, 16},
	} {
		if got := sampleSize(tc.days); got != tc.want {
			t.Errorf("sampleSize(%d) = %d, want %d", tc.days, got, tc.want)
		}
	}
}

func TestAverageCostPerMemorized(t *testing.T) {
	const retention = 0.8
	cfg := DefaultConfig()
	cfg.DeckSize = 100
	cfg.LearnSpan = 90
	scheduler := defaultScheduler(t)
	existing := []Card{reviewCard("a", 3, -8, -3), reviewCard("b", 7, -2, 4)}

	// The reference averages the public summaries one seed at a time.
	atRetention := schedulerAt(t, retention)
	want := 0.0
	seeds := sampleSize(cfg.LearnSpan)
	for seed := range uint64(seeds) {
		summary := mustSummarize(t, cfg, atRetention, seed, existing)
		want += summary.Cost / summary.Memorized
	}
	want /= float64(seeds)

	for _, workers := range []int{-1, 0, 1, 2, 7, seeds + 10} {
		got, err := averageCostPerMemorized(context.Background(), cfg, scheduler, retention, existing, workers)
		if err != nil {
			t.Fatalf("%d workers: error = %v", workers, err)
		}
		if got != want {
			t.Errorf("%d workers: average = %v, want exactly %v", workers, got, want)
		}
	}
}

func TestAverageCostPerMemorizedErrors(t *testing.T) {
	noDays := DefaultConfig()
	noDays.LearnSpan = 0
	noStudy := DefaultConfig()
	noStudy.LearnLimit = 0
	invalid := DefaultConfig()
	invalid.DeckSize = 0

	for _, tc := range []struct {
		name      string
		cfg       Config
		retention float64
		code      fsrs.ErrorCode
	}{
		{"no days", noDays, 0.9, fsrs.ErrCodeInvalidInput},
		{"no cards studied", noStudy, 0.9, fsrs.ErrCodeInvalidInput},
		{"invalid config", invalid, 0.9, fsrs.ErrCodeInvalidInput},
		{"invalid retention", DefaultConfig(), 0, fsrs.ErrCodeInvalidRetention},
	} {
		got, err := averageCostPerMemorized(context.Background(), tc.cfg, defaultScheduler(t), tc.retention, nil, 4)
		var fsrsErr *fsrs.Error
		if !errors.As(err, &fsrsErr) || fsrsErr.Code != tc.code {
			t.Errorf("%s: average = %v, error = %v, want code %v", tc.name, got, err, tc.code)
		}
	}
}

func TestAverageCostPerMemorizedCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := averageCostPerMemorized(ctx, DefaultConfig(), defaultScheduler(t), 0.9, nil, 4); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want %v", err, context.Canceled)
	}
}

// countingContext counts the calls to Err, which a run makes once per day.
type countingContext struct {
	context.Context
	calls atomic.Int64
}

func (c *countingContext) Err() error {
	c.calls.Add(1)
	return c.Context.Err()
}

// A failure applies to every seed, so each worker must stop at its first one
// instead of simulating the remaining seeds.
func TestAverageCostPerMemorizedStopsOnFailure(t *testing.T) {
	const workers = 3
	cfg := DefaultConfig()
	cfg.LearnSpan = 30
	cfg.LearnLimit = 0
	ctx := &countingContext{Context: context.Background()}
	if _, err := averageCostPerMemorized(ctx, cfg, defaultScheduler(t), 0.9, nil, workers); err == nil {
		t.Fatal("error = nil, want one for a deck that is never studied")
	}
	if got, limit := ctx.calls.Load(), int64(workers*cfg.LearnSpan); got > limit {
		t.Errorf("simulated %d days after a failure, want at most %d", got, limit)
	}
}

// cancelAfter is a context that is cancelled once Err was called limit times.
type cancelAfter struct {
	context.Context
	calls, limit int
}

func (c *cancelAfter) Err() error {
	if c.calls++; c.calls > c.limit {
		return context.Canceled
	}
	return nil
}

// A run stops between days instead of finishing, which matters on large decks.
func TestSimulationStopsWhenCancelled(t *testing.T) {
	const days = 10
	cfg := fixedRatingConfig(20, 50)
	cfg.LearnLimit = 1
	scheduler := defaultScheduler(t)
	s := newSimulation(&cfg, scheduler, func() float64 { return 0 }, nil)
	if err := s.run(&cancelAfter{Context: context.Background(), limit: days}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want %v", err, context.Canceled)
	}
	if got := sum(s.result.LearnCountPerDay); got != days {
		t.Errorf("studied %d days before stopping, want %d", got, days)
	}
}

func BenchmarkSimulateSummary(b *testing.B) {
	b.ReportAllocs()
	scheduler := defaultScheduler(b)
	for b.Loop() {
		if _, err := SimulateSummary(DefaultConfig(), scheduler, 1, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAverageCostPerMemorized(b *testing.B) {
	b.ReportAllocs()
	scheduler := defaultScheduler(b)
	for b.Loop() {
		if _, err := averageCostPerMemorized(context.Background(), DefaultConfig(), scheduler, 0.9, nil, runtime.GOMAXPROCS(0)); err != nil {
			b.Fatal(err)
		}
	}
}
