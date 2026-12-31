package fsrs

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func TestApplyFuzz(t *testing.T) {
	p := DefaultParam()

	t.Run("returns input when fuzz disabled", func(t *testing.T) {
		p.EnableFuzz = false
		got := p.ApplyFuzz(5.0, 0, false)
		if got != 5.0 {
			t.Errorf("expected 5.0, got=%v", got)
		}
	})

	t.Run("returns input when interval below 2.5", func(t *testing.T) {
		got := p.ApplyFuzz(2.3, 0, true)
		if got != 2.3 {
			t.Errorf("expected 2.3, got=%v", got)
		}
	})

	t.Run("fuzz starts at 2.5 days", func(t *testing.T) {
		p.seed = "test-seed-2.5"
		want := applyFuzz(2.5, 0, p.MaximumInterval, Alea(p.seed).Double())
		if got := p.ApplyFuzz(2.5, 0, true); got != want {
			t.Errorf("expected %v, got=%v", want, got)
		}
	})

	t.Run("fuzz result within expected range for interval 3", func(t *testing.T) {
		p.EnableFuzz = true
		p.seed = "test-seed-3"
		minInterval, maxInterval := getFuzzRange(3, 0, p.MaximumInterval)
		got := p.ApplyFuzz(3.0, 0, true)
		if got < float64(minInterval) || got > float64(maxInterval) {
			t.Errorf("expected result in [%d, %d], got=%v", minInterval, maxInterval, got)
		}
	})

	t.Run("fuzz result clamped by maximum interval", func(t *testing.T) {
		p.EnableFuzz = true
		p.MaximumInterval = 5
		p.seed = "test-seed-max"
		got := p.ApplyFuzz(100.0, 0, true)
		if got > 5 {
			t.Errorf("expected result <= 5 (MaximumInterval), got=%v", got)
		}
	})

	t.Run("fuzz result respects elapsed days floor", func(t *testing.T) {
		p.EnableFuzz = true
		p.MaximumInterval = 36500
		p.seed = "test-seed-elapsed"
		interval := 5.0
		elapsedDays := 4.0
		minInterval, maxInterval := getFuzzRange(interval, elapsedDays, p.MaximumInterval)
		got := p.ApplyFuzz(interval, elapsedDays, true)
		if got < float64(minInterval) || got > float64(maxInterval) {
			t.Errorf("expected result in [%d, %d], got=%v", minInterval, maxInterval, got)
		}
	})

	t.Run("fuzz is deterministic for same seed", func(t *testing.T) {
		p.EnableFuzz = true
		p.seed = "deterministic-seed"
		first := p.ApplyFuzz(10.0, 0, true)
		p.seed = "deterministic-seed"
		second := p.ApplyFuzz(10.0, 0, true)
		if first != second {
			t.Errorf("expected deterministic results: first=%v, second=%v", first, second)
		}
	})

	t.Run("fuzz range at large interval", func(t *testing.T) {
		p.EnableFuzz = true
		p.MaximumInterval = 36500
		p.seed = "test-seed-large"
		minInterval, maxInterval := getFuzzRange(100.0, 0, p.MaximumInterval)
		got := p.ApplyFuzz(100.0, 0, true)
		if got < float64(minInterval) || got > float64(maxInterval) {
			t.Errorf("expected result in [%d, %d], got=%v", minInterval, maxInterval, got)
		}
		if maxInterval > 36500 {
			t.Errorf("expected maxInterval <= 36500, got=%d", maxInterval)
		}
	})
}

func TestGetFuzzRange(t *testing.T) {
	t.Run("small interval uses minimal delta", func(t *testing.T) {
		minInterval, maxInterval := getFuzzRange(3, 0, 36500)
		if minInterval > maxInterval {
			t.Errorf("minInterval > maxInterval: %d > %d", minInterval, maxInterval)
		}
		if minInterval < 2 {
			t.Errorf("expected minInterval >= 2, got=%d", minInterval)
		}
	})

	t.Run("clamped by maximum interval", func(t *testing.T) {
		_, maxInterval := getFuzzRange(100000, 0, 10)
		if maxInterval > 10 {
			t.Errorf("expected maxInterval <= 10, got=%d", maxInterval)
		}
	})

	t.Run("elapsed days floor when interval exceeds elapsed", func(t *testing.T) {
		minInterval, _ := getFuzzRange(5, 4, 36500)
		if minInterval < 5 {
			t.Errorf("expected minInterval >= 5 (elapsedDays+1), got=%d", minInterval)
		}
	})

	t.Run("min never exceeds max", func(t *testing.T) {
		for _, tc := range []struct {
			interval    float64
			elapsed     float64
			maxInterval float64
		}{
			{2.5, 0, 36500},
			{7.0, 0, 36500},
			{20.0, 0, 36500},
			{5.0, 10, 36500},
			{3.0, 0, 2},
		} {
			minInterval, maxInterval := getFuzzRange(tc.interval, tc.elapsed, tc.maxInterval)
			if minInterval > maxInterval {
				t.Errorf("interval=%v elapsed=%v maxInterval=%v: minInterval=%d > maxInterval=%d", tc.interval, tc.elapsed, tc.maxInterval, minInterval, maxInterval)
			}
		}
	})
}

func TestFuzzRanges(t *testing.T) {
	ranges := FuzzRanges()

	if len(ranges) != 3 {
		t.Fatalf("expected 3 fuzz ranges, got %d", len(ranges))
	}

	expected := []fuzzRange{
		{Start: 2.5, End: 7.0, Factor: 0.15},
		{Start: 7.0, End: 20.0, Factor: 0.10},
		{Start: 20.0, End: math.Inf(1), Factor: 0.05},
	}

	for i, r := range ranges {
		if r.Start != expected[i].Start || r.End != expected[i].End || r.Factor != expected[i].Factor {
			t.Errorf("range[%d] got={%.2f,%.2f,%.2f} want={%.2f,%.2f,%.2f}",
				i, r.Start, r.End, r.Factor, expected[i].Start, expected[i].End, expected[i].Factor)
		}
	}

	t.Run("defensive copy", func(t *testing.T) {
		ranges2 := FuzzRanges()
		ranges[0].Start = 999
		if ranges2[0].Start == 999 {
			t.Error("mutating returned slice should not affect internal state")
		}
	})
}

// The schedulers draw the fuzz factor once per review, which must give the
// same intervals as ApplyFuzz, where every call seeds its own generator.
func TestSchedulerFuzzMatchesApplyFuzz(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, newScheduler := range map[string]func(*Parameters, Card, time.Time) *Scheduler{
		"basic":     (*Parameters).NewBasicScheduler,
		"long term": (*Parameters).NewLongTermScheduler,
	} {
		t.Run(name, func(t *testing.T) {
			p := DefaultParam()
			p.EnableFuzz = true
			fuzzed := 0
			for i := range 500 {
				now := start.Add(time.Duration(i) * time.Hour)
				card := Card{
					State:      Review,
					Stability:  0.5 + float64(i),
					Difficulty: 1 + float64(i%10),
					Reps:       uint64(i),
					LastReview: now.AddDate(0, 0, -(i % 40)),
				}
				s := newScheduler(&p, card, now)
				elapsed := s.elapsedDays()
				// Later calls reuse the draw, so check several intervals.
				for _, stability := range []float64{1, 3, 12, 0.5 + float64(i), 400} {
					raw := s.model.NextInterval(MemoryState{Stability: stability}, p.RequestRetention)
					interval := capInterval(math.Round(raw), p.MaximumInterval)
					want := s.parameters.ApplyFuzz(interval, elapsed, true)
					if got := s.fuzzedInterval(stability, elapsed); got != want {
						t.Fatalf("card %d, stability %v: got %v, want %v", i, stability, got, want)
					}
					if want != interval {
						fuzzed++
					}
				}
			}
			if fuzzed == 0 {
				t.Error("no interval was fuzzed")
			}
		})
	}
}

func TestSchedulerDrawsFuzzOnlyWhenNeeded(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	card := Card{State: Review, Stability: 100, Difficulty: 5, Reps: 5, LastReview: now.AddDate(0, 0, -90)}
	for _, tc := range []struct {
		name      string
		fuzz      bool
		stability float64
		drawn     bool
	}{
		{"disabled", false, 100, false},
		{"short interval", true, 1, false},
		{"long interval", true, 100, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := DefaultParam()
			p.EnableFuzz = tc.fuzz
			s := p.NewBasicScheduler(card, now)
			s.fuzzedInterval(tc.stability, 90)
			if drawn := s.fuzzFactor >= 0; drawn != tc.drawn {
				t.Errorf("fuzz factor drawn = %v, want %v", drawn, tc.drawn)
			}
		})
	}
}

// The draw is fixed because Alea can give other values on platforms that fuse
// multiplications and additions, such as arm64.
func TestFuzzedSchedules(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	card := func(state State, stability float64, daysAgo int) Card {
		return Card{State: state, Stability: stability, Difficulty: 5, Reps: 4, LastReview: start.AddDate(0, 0, -daysAgo)}
	}
	for _, tc := range []struct {
		name     string
		longTerm bool
		steps    []float64
		card     Card
		// want holds the days for Again, Hard, Good and Easy with the lowest
		// draw, one in the middle and one of the highest.
		want [3][4]uint64
	}{
		{"basic new", false, nil, Card{}, [3][4]uint64{{1, 1, 2, 6}, {1, 1, 2, 8}, {1, 1, 2, 10}}},
		{"basic learning", false, nil, card(Learning, 20, 21), [3][4]uint64{{2, 40, 56, 89}, {2, 43, 60, 95}, {2, 48, 66, 103}}},
		{"basic relearning", false, nil, card(Relearning, 40, 60), [3][4]uint64{{2, 88, 123, 200}, {3, 94, 130, 210}, {4, 102, 141, 226}}},
		{"basic review", false, nil, card(Review, 60, 70), [3][4]uint64{{2, 118, 159, 250}, {3, 124, 167, 262}, {4, 134, 179, 280}}},
		{"basic review with steps", false, []float64{10}, card(Review, 60, 70), [3][4]uint64{{0, 118, 159, 250}, {0, 124, 167, 262}, {0, 134, 179, 280}}},
		{"basic early review", false, nil, card(Review, 30, 2), [3][4]uint64{{2, 29, 31, 36}, {2, 32, 34, 39}, {2, 37, 39, 44}}},
		{"basic overdue", false, nil, card(Review, 3, 40), [3][4]uint64{{1, 18, 29, 54}, {1, 20, 32, 58}, {1, 24, 37, 64}}},
		{"long-term new", true, nil, Card{}, [3][4]uint64{{1, 2, 3, 6}, {1, 2, 3, 8}, {1, 2, 3, 10}}},
		{"long-term review", true, nil, card(Review, 60, 70), [3][4]uint64{{2, 118, 159, 250}, {3, 124, 167, 262}, {4, 134, 179, 280}}},
		{"long-term early review", true, nil, card(Review, 30, 2), [3][4]uint64{{2, 29, 31, 36}, {2, 32, 34, 39}, {2, 37, 39, 44}}},
		{"long-term overdue", true, nil, card(Review, 3, 40), [3][4]uint64{{1, 18, 29, 54}, {1, 20, 32, 58}, {1, 24, 37, 64}}},
		{"long-term learning", true, nil, card(Learning, 20, 21), [3][4]uint64{{2, 40, 56, 89}, {2, 43, 60, 95}, {2, 48, 66, 103}}},
		// The interval must be longer than the days that already passed.
		{"basic floor for Again", false, nil, card(Review, 60, 2), [3][4]uint64{{3, 58, 60, 64}, {3, 62, 64, 68}, {4, 68, 70, 74}}},
		{"basic floor for Hard", false, nil, card(Review, 3, 14), [3][4]uint64{{1, 15, 20, 36}, {1, 16, 22, 39}, {1, 17, 26, 44}}},
		{"basic floor for Good", false, nil, card(Review, 2, 19), [3][4]uint64{{1, 11, 20, 33}, {1, 13, 22, 36}, {1, 15, 24, 41}}},
		{"basic floor for Easy", false, nil, card(Review, 2, 48), [3][4]uint64{{1, 14, 24, 49}, {1, 16, 26, 51}, {1, 20, 30, 53}}},
		{"long-term floor for Again", true, nil, card(Review, 60, 2), [3][4]uint64{{3, 58, 60, 64}, {3, 62, 64, 68}, {4, 68, 70, 74}}},
		{"long-term floor for Hard", true, nil, card(Review, 3, 14), [3][4]uint64{{1, 15, 20, 36}, {1, 16, 22, 39}, {1, 17, 26, 44}}},
		{"long-term floor for Good", true, nil, card(Review, 2, 19), [3][4]uint64{{1, 11, 20, 33}, {1, 13, 22, 36}, {1, 15, 24, 41}}},
		{"long-term floor for Easy", true, nil, card(Review, 2, 48), [3][4]uint64{{1, 14, 24, 49}, {1, 16, 26, 51}, {1, 20, 30, 53}}},
		{"basic learning floor", false, nil, card(Learning, 2, 19), [3][4]uint64{{1, 11, 20, 33}, {1, 13, 22, 36}, {1, 15, 24, 41}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := DefaultParam()
			p.EnableFuzz = true
			p.EnableShortTerm = !tc.longTerm
			p.LearningSteps, p.RelearningSteps = tc.steps, tc.steps
			for i, draw := range []float64{0, 0.4, 0.99} {
				s := NewFSRS(p).scheduler(tc.card, start)
				s.fuzzFactor = draw
				preview := s.Preview()
				for j, days := range tc.want[i] {
					rating := Rating(j + 1)
					next := preview[rating].Card
					if next.ScheduledDays != days {
						t.Errorf("draw %v, %v: %d days, want %d", draw, rating, next.ScheduledDays, days)
					}
					if due := start.AddDate(0, 0, int(days)); days > 0 && !next.Due.Equal(due) {
						t.Errorf("draw %v, %v: due %v, want %v", draw, rating, next.Due, due)
					}
				}
			}
		})
	}
}

func TestFuzzSeed(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	card := Card{State: Review, Stability: 60, Difficulty: 5, Reps: 4, LastReview: now.AddDate(0, 0, -70)}
	p := DefaultParam()
	p.EnableFuzz = true
	for _, shortTerm := range []bool{true, false} {
		p.EnableShortTerm = shortTerm
		s := NewFSRS(p).scheduler(card, now)
		s.Review(Good)
		seed := fmt.Sprintf("%d_5_300.000000", now.UnixMilli())
		if want := Alea(seed).Double(); s.fuzzFactor != want {
			t.Errorf("EnableShortTerm %v: draw %v, want %v from the seed %q", shortTerm, s.fuzzFactor, want, seed)
		}
	}
}
