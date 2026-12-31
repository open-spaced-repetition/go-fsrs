package simulator

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// fixedRatingConfig rates every new card and every recalled review Good and
// completes the steps with a single Good, so only recall is left to chance. It
// has no daily limits.
func fixedRatingConfig(deckSize, learnSpan int) Config {
	good := [4]float64{0, 0, 1, 0}
	cfg := DefaultConfig()
	cfg.DeckSize = deckSize
	cfg.LearnSpan = learnSpan
	cfg.FirstRatingProb = good
	cfg.ReviewRatingProb = [3]float64{0, 1, 0}
	cfg.LearningStepTransitions = [3][4]float64{good, good, good}
	cfg.RelearningStepTransitions = [3][4]float64{good, good, good}
	cfg.LearningStepCount = 1
	cfg.RelearningStepCount = 1
	cfg.StateRatingCosts = [3][4]float64{{0, 0, 1, 0}, {100, 0, 10, 0}, {0, 0, 1000, 0}}
	cfg.MaxCostPerDay = math.MaxFloat64
	return cfg
}

func mustSimulate(t *testing.T, cfg Config, scheduler *fsrs.Scheduler, seed uint64) Result {
	t.Helper()
	result, err := Simulate(cfg, scheduler, seed, nil)
	if err != nil {
		t.Fatalf("Simulate() error = %v", err)
	}
	return result
}

// runScripted runs a simulation whose draws all return the same value.
func runScripted(cfg Config, scheduler *fsrs.Scheduler, value float64, existing ...Card) Result {
	s := newSimulation(&cfg, scheduler, func() float64 { return value }, existing)
	s.result.MemorizedCountPerDay = make([]float64, cfg.LearnSpan)
	if err := s.run(context.Background()); err != nil {
		panic(err)
	}
	return s.result
}

func sum(counts []uint64) uint64 {
	total := uint64(0)
	for _, n := range counts {
		total += n
	}
	return total
}

func TestSimulateIsReproducible(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DeckSize = 200
	cfg.LearnSpan = 90
	scheduler := defaultScheduler(t)

	first := mustSimulate(t, cfg, scheduler, 42)
	if again := mustSimulate(t, cfg, scheduler, 42); !reflect.DeepEqual(first, again) {
		t.Error("the same seed gave different results")
	}
	if other := mustSimulate(t, cfg, scheduler, 43); reflect.DeepEqual(first, other) {
		t.Error("different seeds gave the same result")
	}
}

func TestSimulateZeroDays(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DeckSize = 3
	cfg.LearnSpan = 0

	want := Result{
		MemorizedCountPerDay:  []float64{},
		ReviewCountPerDay:     []uint64{},
		LearnCountPerDay:      []uint64{},
		CostPerDay:            []float64{},
		CorrectCountPerDay:    []uint64{},
		IntroducedCountPerDay: []uint64{},
		Cards:                 make([]Card, 3),
	}
	if got := mustSimulate(t, cfg, defaultScheduler(t), 1); !reflect.DeepEqual(got, want) {
		t.Errorf("Simulate() = %+v, want %+v", got, want)
	}
}

func TestSimulateLongerHorizonKeepsEarlierDays(t *testing.T) {
	const short = 40
	cfg := DefaultConfig()
	cfg.DeckSize = 200
	cfg.LearnSpan = short
	scheduler := defaultScheduler(t)
	want := mustSimulate(t, cfg, scheduler, 7)
	cfg.LearnSpan = 120
	got := mustSimulate(t, cfg, scheduler, 7)

	if !slices.Equal(got.MemorizedCountPerDay[:short], want.MemorizedCountPerDay) {
		t.Error("MemorizedCountPerDay changed with a longer horizon")
	}
	if !slices.Equal(got.ReviewCountPerDay[:short], want.ReviewCountPerDay) {
		t.Error("ReviewCountPerDay changed with a longer horizon")
	}
	if !slices.Equal(got.LearnCountPerDay[:short], want.LearnCountPerDay) {
		t.Error("LearnCountPerDay changed with a longer horizon")
	}
	if !slices.Equal(got.CostPerDay[:short], want.CostPerDay) {
		t.Error("CostPerDay changed with a longer horizon")
	}
	if !slices.Equal(got.CorrectCountPerDay[:short], want.CorrectCountPerDay) {
		t.Error("CorrectCountPerDay changed with a longer horizon")
	}
	if !slices.Equal(got.IntroducedCountPerDay[:short], want.IntroducedCountPerDay) {
		t.Error("IntroducedCountPerDay changed with a longer horizon")
	}
}

// With fixed ratings, each outcome has its own cost, so the daily cost follows
// exactly from the counts: 1 to learn a card, 10 for a recalled one, and 1100
// for a forgotten one (100 for the review and 1000 to relearn it).
func TestSimulateFixedRatingTotals(t *testing.T) {
	const deck, days = 100, 60
	result := mustSimulate(t, fixedRatingConfig(deck, days), defaultScheduler(t), 3)

	for day := range days {
		learned, reviewed, correct := result.LearnCountPerDay[day], result.ReviewCountPerDay[day], result.CorrectCountPerDay[day]
		wantLearned := uint64(0)
		if day == 0 {
			wantLearned = deck
		}
		if learned != wantLearned {
			t.Errorf("day %d: learned %d cards, want %d", day, learned, wantLearned)
		}
		if got := result.IntroducedCountPerDay[day]; got != deck {
			t.Errorf("day %d: introduced %d cards, want %d", day, got, deck)
		}
		want := float64(learned + 10*correct + 1100*(reviewed-correct))
		if got := result.CostPerDay[day]; got != want {
			t.Errorf("day %d: cost = %v, want %v", day, got, want)
		}
	}

	var reps, lapses uint64
	for i, card := range result.Cards {
		reps += card.Reps
		lapses += card.Lapses
		if card.State != fsrs.Review || card.Due != card.ScheduledDue() || card.Due < days {
			t.Errorf("card %d ended as %+v, want it in Review and due after the run", i, card)
		}
	}
	reviews, correct := sum(result.ReviewCountPerDay), sum(result.CorrectCountPerDay)
	if reps != deck+reviews {
		t.Errorf("cards have %d reps, want %d", reps, deck+reviews)
	}
	if lapses != reviews-correct {
		t.Errorf("cards have %d lapses, want %d", lapses, reviews-correct)
	}
	if lapses == 0 || correct == 0 {
		t.Errorf("run had %d lapses and %d correct reviews, want both", lapses, correct)
	}
}

// The expected schedule is built with the core formulas, one review at a time.
func TestSimulateSchedule(t *testing.T) {
	const days = 100
	scheduler := defaultScheduler(t)
	cfg := fixedRatingConfig(1, days)

	for _, tc := range []struct {
		name string
		draw float64
	}{
		{"always recalled", 0},
		{"always forgotten", math.Nextafter(1, 0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recalled := tc.draw == 0
			state := scheduler.NextState(nil, 0.9, 0, fsrs.Good)
			lastDay, reviews := 0, uint64(0)
			got := runScripted(cfg, scheduler, tc.draw)
			for day := range days {
				due := day == lastDay+int(max(math.Round(state.Interval), 1))
				if due {
					rating := fsrs.Good
					if !recalled {
						rating = fsrs.Again
					}
					state = scheduler.NextState(&state.Memory, 0.9, uint64(day-lastDay), rating)
					if !recalled {
						state = scheduler.NextState(&state.Memory, 0.9, 0, fsrs.Good)
					}
					lastDay = day
					reviews++
				}
				if reviewed := got.ReviewCountPerDay[day] == 1; reviewed != due {
					t.Errorf("day %d: reviewed = %v, want %v", day, reviewed, due)
				}
				want := scheduler.Model().ForgettingCurve(state.Memory, float64(day-lastDay))
				if memorized := got.MemorizedCountPerDay[day]; memorized != want {
					t.Errorf("day %d: memorized = %v, want %v", day, memorized, want)
				}
			}
			card := got.Cards[0]
			if memory := (fsrs.MemoryState{Stability: card.Stability, Difficulty: card.Difficulty}); memory != state.Memory {
				t.Errorf("final memory = %+v, want %+v", memory, state.Memory)
			}
			wantLapses := reviews
			if recalled {
				wantLapses = 0
			}
			if reviews == 0 || card.Reps != reviews+1 || card.Lapses != wantLapses {
				t.Errorf("reps, lapses = %d, %d, want %d, %d", card.Reps, card.Lapses, reviews+1, wantLapses)
			}
		})
	}
}

func TestSimulateIntervalBounds(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		configMax, coreMax    float64
		retention, wantLatest float64
	}{
		{"config cap", 5, 36500, 0.9, 5},
		{"scheduler cap", 36500, 4, 0.9, 4},
		{"fractional cap rounds down", 5.9, 36500, 0.9, 5},
		{"scheduler cap below one day", 36500, 0.5, 0.9, 1},
		{"retention of 1 gives daily reviews", 36500, 36500, 1, 1},
		{"tiny retention is still capped", 36500, 36500, 1e-300, 36500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scheduler := schedulerWith(t, func(_ *fsrs.FSRS6Config, config *fsrs.SchedulerConfig) {
				config.MaximumInterval = tc.coreMax
				config.RequestRetention = tc.retention
			})
			cfg := fixedRatingConfig(1, 60)
			cfg.MaximumInterval = tc.configMax
			// A draw of 0 always recalls, so the interval reaches its cap.
			result := runScripted(cfg, scheduler, 0)
			card := result.Cards[0]
			if card.Interval != tc.wantLatest {
				t.Errorf("final interval = %v, want %v", card.Interval, tc.wantLatest)
			}
			if want := card.LastDate + tc.wantLatest; card.Due != want {
				t.Errorf("final due day = %v, want %v", card.Due, want)
			}
			// The first interval is 2 days, so every later one is at the cap.
			studied := 0
			for day, reviews := range result.ReviewCountPerDay {
				if reviews == 0 {
					continue
				}
				want := tc.wantLatest
				if studied == 0 {
					want = min(want, 2)
				}
				if gap := float64(day - studied); gap != want {
					t.Errorf("day %d: reviewed after %v days, want %v", day, gap, want)
				}
				studied = day
			}
			if float64(studied) != card.LastDate {
				t.Errorf("last review on day %d, want %v", studied, card.LastDate)
			}
		})
	}
}

func TestStudyOrder(t *testing.T) {
	easy := Card{State: fsrs.Review, Difficulty: 2}
	alsoEasy := Card{State: fsrs.Review, Difficulty: 2.001}
	hard := Card{State: fsrs.Review, Difficulty: 9}

	for _, tc := range []struct {
		name string
		a, b Card
		want int
	}{
		{"easier review first", easy, hard, -1},
		{"difficulty is compared in steps of 0.01", alsoEasy, easy, 0},
	} {
		if got := compareStudyOrder(&tc.a, &tc.b); got != tc.want {
			t.Errorf("%s: compareStudyOrder() = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestSimulateRejectsInvalidInput(t *testing.T) {
	if _, err := Simulate(Config{}, defaultScheduler(t), 1, nil); !errors.Is(err, fsrs.ErrInvalidMaxInterval) {
		t.Errorf("zero Config: error = %v, want ErrInvalidMaxInterval", err)
	}
	for name, scheduler := range map[string]*fsrs.Scheduler{"nil": nil, "zero": {}} {
		_, simulateErr := Simulate(DefaultConfig(), scheduler, 1, nil)
		_, summaryErr := SimulateSummary(DefaultConfig(), scheduler, 1, nil)
		_, optimalErr := OptimalRetention(context.Background(), DefaultConfig(), scheduler, nil)
		_, workloadErr := ExpectedWorkload(DefaultConfig(), scheduler)
		_, deckErr := ExpectedWorkloadWithExistingCards(DefaultConfig(), scheduler, nil)
		for function, err := range map[string]error{
			"Simulate": simulateErr, "SimulateSummary": summaryErr, "OptimalRetention": optimalErr,
			"ExpectedWorkload": workloadErr, "ExpectedWorkloadWithExistingCards": deckErr,
		} {
			var fsrsErr *fsrs.Error
			if !errors.As(err, &fsrsErr) || fsrsErr.Code != fsrs.ErrCodeInvalidInput {
				t.Errorf("%s with a %s scheduler: error = %v, want code %v", function, name, err, fsrs.ErrCodeInvalidInput)
			}
		}
	}
}

// One card is learned, recalled and then forgotten. The learning and
// relearning tables, step counts and costs all differ, and each table row
// allows a single rating, so using the wrong one changes the outcome.
func TestSimulateRatingsAndSteps(t *testing.T) {
	const again, hard, good, easy = fsrs.Again, fsrs.Hard, fsrs.Good, fsrs.Easy
	scheduler := defaultScheduler(t)
	cfg := DefaultConfig()
	cfg.DeckSize = 1
	cfg.LearnSpan = 1000
	cfg.FirstRatingProb = [4]float64{0.5, 0.5, 0, 0}
	cfg.ReviewRatingProb = [3]float64{0.5, 0, 0.5}
	cfg.LearningStepTransitions = [3][4]float64{{0, 0, 1, 0}, {1, 0, 0, 0}, {0, 0, 1, 0}}
	cfg.RelearningStepTransitions = [3][4]float64{{0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 1, 0}}
	// Unlike the number of steps in the scheduler, which must not be used.
	cfg.LearningStepCount = 3
	cfg.RelearningStepCount = 2
	cfg.StateRatingCosts = [3][4]float64{{1, 2, 4, 8}, {16, 32, 64, 128}, {256, 512, 1024, 2048}}

	var draws []float64
	s := newSimulation(&cfg, scheduler, func() float64 {
		if len(draws) == 0 {
			t.Fatal("drew more values than scripted")
		}
		value := draws[0]
		draws = draws[1:]
		return value
	}, nil)

	var memory *fsrs.MemoryState
	day, elapsed := 0, 0
	for _, tc := range []struct {
		name string
		// recall is added to the retrievability to get the recall draw.
		recall  float64
		draws   []float64
		ratings []fsrs.Rating
		cost    float64
		lapses  uint64
		// counts holds the learned, reviewed, correct and introduced cards.
		// The card counts once, however many ratings it takes that day.
		counts [4]uint64
	}{
		{"learned", 0, []float64{0.75, 0, 0, 0, 0}, []fsrs.Rating{hard, again, good, good, good}, 2 + 1 + 4 + 4 + 4, 0, [4]uint64{1, 0, 0, 1}},
		{"recalled", -0.001, []float64{0.75}, []fsrs.Rating{easy}, 128, 0, [4]uint64{0, 1, 1, 1}},
		// A draw equal to the retrievability already forgets.
		{"forgotten", 0, []float64{0, 0, 0}, []fsrs.Rating{again, hard, good, good}, 16 + 512 + 1024 + 1024, 1, [4]uint64{0, 1, 0, 1}},
	} {
		draws = nil
		if memory != nil {
			draws = append(draws, scheduler.Model().ForgettingCurve(*memory, float64(elapsed))+tc.recall)
		}
		draws = append(draws, tc.draws...)
		var state fsrs.ItemState
		for i, rating := range tc.ratings {
			days := uint64(0)
			if i == 0 {
				days = uint64(elapsed)
			}
			state = scheduler.NextState(memory, 0.9, days, rating)
			memory = &state.Memory
		}

		s.runDay(day)
		card := s.result.Cards[0]
		if len(draws) != 0 {
			t.Fatalf("%s: %d scripted draws left", tc.name, len(draws))
		}
		if got := (fsrs.MemoryState{Stability: card.Stability, Difficulty: card.Difficulty}); got != *memory {
			t.Fatalf("%s: memory = %+v, want %+v", tc.name, got, *memory)
		}
		if got := s.result.CostPerDay[day]; got != tc.cost {
			t.Errorf("%s: cost = %v, want %v", tc.name, got, tc.cost)
		}
		if card.Lapses != tc.lapses {
			t.Errorf("%s: lapses = %d, want %d", tc.name, card.Lapses, tc.lapses)
		}
		counts := [4]uint64{s.result.LearnCountPerDay[day], s.result.ReviewCountPerDay[day], s.result.CorrectCountPerDay[day], s.result.IntroducedCountPerDay[day]}
		if counts != tc.counts {
			t.Errorf("%s: counts = %v, want %v", tc.name, counts, tc.counts)
		}
		elapsed = int(max(math.Round(state.Interval), 1))
		day += elapsed
		if card.Due != float64(day) {
			t.Fatalf("%s: due day = %v, want %d", tc.name, card.Due, day)
		}
	}
}

func TestSimulateReachesRetention(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DeckSize = 50
	cfg.LearnSpan = 60
	// Away from a retention of 0.9, intervals depend on the decay weight.
	const retention = 0.8
	scheduler := schedulerWith(t, func(modelConfig *fsrs.FSRS6Config, config *fsrs.SchedulerConfig) {
		config.RequestRetention = retention
		modelConfig.Weights[20] = 0.6
	})
	got := mustSimulate(t, cfg, scheduler, 5)
	// Recall falls to the requested retention within half a day, the rounding
	// error, of the scheduled interval.
	const slack = 0.5 + 1e-9
	for i, card := range got.Cards {
		before := scheduler.Model().ForgettingCurve(memoryOf(&card), max(card.Interval-slack, 0))
		after := scheduler.Model().ForgettingCurve(memoryOf(&card), card.Interval+slack)
		if after > retention || (card.Interval > 1 && before < retention) {
			t.Errorf("card %d: interval %v does not reach retention %v", i, card.Interval, retention)
		}
	}
}

func TestRunDayStudyOrder(t *testing.T) {
	cfg := fixedRatingConfig(4, 1)
	scheduler := defaultScheduler(t)
	var s *simulation
	var order []int
	record := func() {
		for i, card := range s.result.Cards {
			if card.Reps > 0 && !slices.Contains(order, i) {
				order = append(order, i)
			}
		}
	}
	s = newSimulation(&cfg, scheduler, func() float64 {
		record()
		return 0
	}, nil)
	s.result.MemorizedCountPerDay = make([]float64, 1)
	// Card 3 stays new. Cards 1 and 2 share a 0.01 step of difficulty.
	for i, difficulty := range []float64{2.02, 2.009, 2} {
		s.result.Cards[i] = Card{State: fsrs.Review, Stability: 5, Difficulty: difficulty, LastDate: -5, Interval: 5}
	}
	s.dueByDay[0] = []int{2, 0, 1}

	s.runDay(0)
	record()
	if want := []int{1, 2, 0, 3}; !slices.Equal(order, want) {
		t.Errorf("study order = %v, want %v", order, want)
	}
	// Every card was just studied, so each one counts as fully memorized.
	if got := s.result.MemorizedCountPerDay[0]; got != 4 {
		t.Errorf("memorized = %v, want 4", got)
	}
}

// Every interval is one day and every review is recalled, so each introduced
// card is due every day. Learning costs 1 and a review costs 10.
func TestSimulateDailyLimits(t *testing.T) {
	for _, tc := range []struct {
		name     string
		deck     int
		mutate   func(c *Config)
		learned  []uint64
		reviewed []uint64
		cost     []float64
	}{
		{"no limits", 3, func(c *Config) {},
			[]uint64{3, 0, 0, 0}, []uint64{0, 3, 3, 3}, []float64{3, 30, 30, 30}},
		{"learn limit", 5, func(c *Config) { c.LearnLimit = 2 },
			[]uint64{2, 2, 1, 0}, []uint64{0, 2, 4, 5}, []float64{2, 22, 41, 50}},
		{"learn limit of 0", 5, func(c *Config) { c.LearnLimit = 0 },
			[]uint64{0, 0, 0, 0}, []uint64{0, 0, 0, 0}, []float64{0, 0, 0, 0}},
		{"review limit", 5, func(c *Config) { c.ReviewLimit = 3 },
			[]uint64{5, 0, 0, 0}, []uint64{0, 3, 3, 3}, []float64{5, 30, 30, 30}},
		{"review limit of 0", 5, func(c *Config) { c.ReviewLimit = 0 },
			[]uint64{5, 0, 0, 0}, []uint64{0, 0, 0, 0}, []float64{5, 0, 0, 0}},
		{"new cards ignore the review limit", 10, func(c *Config) { c.LearnLimit, c.ReviewLimit = 2, 3 },
			[]uint64{2, 2, 2, 2}, []uint64{0, 2, 3, 3}, []float64{2, 22, 32, 32}},
		{"new cards count toward the review limit", 10, func(c *Config) {
			c.LearnLimit, c.ReviewLimit, c.NewCardsIgnoreReviewLimit = 2, 3, false
		}, []uint64{2, 1, 0, 0}, []uint64{0, 2, 3, 3}, []float64{2, 21, 30, 30}},
		{"review limit of 0 also stops new cards", 5, func(c *Config) {
			c.ReviewLimit, c.NewCardsIgnoreReviewLimit = 0, false
		}, []uint64{0, 0, 0, 0}, []uint64{0, 0, 0, 0}, []float64{0, 0, 0, 0}},
		// A day at exactly the limit still starts one more card.
		{"cost limit", 20, func(c *Config) { c.MaxCostPerDay = 10 },
			[]uint64{11, 0, 0, 0}, []uint64{0, 2, 2, 2}, []float64{11, 20, 20, 20}},
		{"cost limit of 0 studies one card", 3, func(c *Config) { c.MaxCostPerDay = 0 },
			[]uint64{1, 0, 0, 0}, []uint64{0, 1, 1, 1}, []float64{1, 10, 10, 10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixedRatingConfig(tc.deck, len(tc.learned))
			cfg.MaximumInterval = 1
			tc.mutate(&cfg)
			got := runScripted(cfg, defaultScheduler(t), 0)
			if !slices.Equal(got.LearnCountPerDay, tc.learned) {
				t.Errorf("learned = %v, want %v", got.LearnCountPerDay, tc.learned)
			}
			if !slices.Equal(got.ReviewCountPerDay, tc.reviewed) {
				t.Errorf("reviewed = %v, want %v", got.ReviewCountPerDay, tc.reviewed)
			}
			if !slices.Equal(got.CostPerDay, tc.cost) {
				t.Errorf("cost = %v, want %v", got.CostPerDay, tc.cost)
			}
			introduced := uint64(0)
			for day, learned := range tc.learned {
				introduced += learned
				if got.IntroducedCountPerDay[day] != introduced {
					t.Errorf("day %d: introduced = %d, want %d", day, got.IntroducedCountPerDay[day], introduced)
				}
			}
		})
	}
}

// Two cards are due on day 2, but only one review fits in a day.
func TestSimulatePostponedReview(t *testing.T) {
	scheduler := defaultScheduler(t)
	cfg := fixedRatingConfig(2, 3)
	cfg.ReviewLimit = 1
	first := scheduler.Model().Step(nil, 0, fsrs.Good)

	waiting := runScripted(cfg, scheduler, 0).Cards[1]
	want := Card{State: fsrs.Review, Stability: first.Stability, Difficulty: first.Difficulty, LastDate: 0, Interval: 2, Due: 3, Reps: 1}
	if waiting != want {
		t.Errorf("postponed card = %+v, want %+v", waiting, want)
	}

	cfg.LearnSpan = 4
	reviewed := runScripted(cfg, scheduler, 0).Cards[1]
	memory := scheduler.Model().Step(&first, 3, fsrs.Good)
	if got := (fsrs.MemoryState{Stability: reviewed.Stability, Difficulty: reviewed.Difficulty}); got != memory || reviewed.LastDate != 3 {
		t.Errorf("reviewed on day %v with memory %+v, want day 3 with %+v", reviewed.LastDate, got, memory)
	}
}

// Every review is forgotten and every interval is one day.
func TestSimulateSuspendAfterLapses(t *testing.T) {
	scheduler := defaultScheduler(t)
	for _, tc := range []struct {
		name     string
		limit    int
		reviewed []uint64
		lapses   uint64
	}{
		{"suspended on the second lapse", 2, []uint64{0, 2, 2, 0, 0, 0}, 2},
		{"0 disables suspension", 0, []uint64{0, 2, 2, 2, 2, 2}, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixedRatingConfig(2, len(tc.reviewed))
			cfg.MaximumInterval = 1
			cfg.SuspendAfterLapses = tc.limit
			got := runScripted(cfg, scheduler, math.Nextafter(1, 0))
			if !slices.Equal(got.ReviewCountPerDay, tc.reviewed) {
				t.Errorf("reviewed = %v, want %v", got.ReviewCountPerDay, tc.reviewed)
			}
			want := 0.0
			for i, card := range got.Cards {
				if card.Lapses != tc.lapses {
					t.Errorf("card %d: lapses = %d, want %d", i, card.Lapses, tc.lapses)
				}
				want += scheduler.Model().ForgettingCurve(memoryOf(&card), float64(cfg.LearnSpan-1)-card.LastDate)
			}
			if memorized := got.MemorizedCountPerDay[cfg.LearnSpan-1]; memorized != want {
				t.Errorf("final memorized = %v, want %v", memorized, want)
			}
		})
	}
}

func TestSimulateDueOfRemainingNewCards(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(c *Config)
		want   []float64
	}{
		{"planned after the run", func(c *Config) { c.LearnLimit = 2 }, []float64{2, 2, 3}},
		// Two cards fit in each day: the second one crosses the cost limit.
		{"late cards wait for the next day", func(c *Config) { c.MaxCostPerDay = 1 }, []float64{2, 2, 2}},
		{"never introduced", func(c *Config) { c.LearnLimit = 0 }, []float64{2, 2, 2, 2, 2, 2, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixedRatingConfig(7, 2)
			tc.mutate(&cfg)
			var got []float64
			for _, card := range runScripted(cfg, defaultScheduler(t), 0).Cards {
				if card.State == fsrs.New {
					got = append(got, card.Due)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("due days = %v, want %v", got, tc.want)
			}
		})
	}
}

func mustSummarize(t *testing.T, cfg Config, scheduler *fsrs.Scheduler, seed uint64, existing []Card) SummaryResult {
	t.Helper()
	summary, err := SimulateSummary(cfg, scheduler, seed, existing)
	if err != nil {
		t.Fatalf("SimulateSummary() error = %v", err)
	}
	return summary
}

func reviewCard(id string, difficulty, lastDate, due float64) Card {
	return Card{ID: id, State: fsrs.Review, Stability: 5, Difficulty: difficulty, LastDate: lastDate, Due: due, Interval: 5, Reps: 4, Lapses: 1}
}

func TestSimulateExistingCards(t *testing.T) {
	scheduler := defaultScheduler(t)
	learning := reviewCard("learning", 5, -1, 1)
	learning.State = fsrs.Learning
	relearning := reviewCard("relearning", 5, -4, 1)
	relearning.State = fsrs.Relearning
	existing := []Card{
		{ID: "new", Due: 50},
		reviewCard("overdue", 5, -20, -15),
		reviewCard("due later", 5, -3, 2),
		learning,
		reviewCard("fractional", 5, -0.25, 0.75),
		relearning,
	}
	before := slices.Clone(existing)
	cfg := fixedRatingConfig(7, 3)
	cfg.LearnLimit = 1

	got := runScripted(cfg, scheduler, 0, existing...)
	if !slices.Equal(existing, before) {
		t.Errorf("existing cards were modified: %+v", existing)
	}
	// The card learned on day 0 is also due on day 2.
	if want := []uint64{2, 2, 2}; !slices.Equal(got.ReviewCountPerDay, want) {
		t.Errorf("reviewed = %v, want %v", got.ReviewCountPerDay, want)
	}
	if want := []uint64{1, 1, 0}; !slices.Equal(got.LearnCountPerDay, want) {
		t.Errorf("learned = %v, want %v", got.LearnCountPerDay, want)
	}
	if want := []uint64{6, 7, 7}; !slices.Equal(got.IntroducedCountPerDay, want) {
		t.Errorf("introduced = %v, want %v", got.IntroducedCountPerDay, want)
	}

	for i, want := range []struct {
		id      string
		day     float64
		elapsed uint64
		reps    uint64
	}{
		{"new", 2, 0, 2},
		{"overdue", 0, 20, 5},
		{"due later", 2, 5, 5},
		{"learning", 1, 2, 5},
		{"fractional", 0, 1, 5},
		{"relearning", 1, 5, 5},
		{"", 1, 0, 1},
	} {
		card := got.Cards[i]
		if card.ID != want.id || card.LastDate != want.day || card.Reps != want.reps || card.State != fsrs.Review {
			t.Errorf("card %d = %+v, want ID %q in Review, last studied on day %v, with %d reps", i, card, want.id, want.day, want.reps)
		}
		if want.elapsed == 0 {
			continue
		}
		start := fsrs.MemoryState{Stability: 5, Difficulty: 5}
		memory := scheduler.Model().Step(&start, float64(want.elapsed), fsrs.Good)
		if state := (fsrs.MemoryState{Stability: card.Stability, Difficulty: card.Difficulty}); state != memory {
			t.Errorf("%s: memory = %+v, want %+v", want.id, state, memory)
		}
	}
}

func TestSimulateOverdueCardsHaveNoPriority(t *testing.T) {
	cfg := fixedRatingConfig(2, 1)
	cfg.ReviewLimit = 1
	existing := []Card{reviewCard("overdue", 8, -20, -15), reviewCard("due today", 3, -5, 0)}
	got := runScripted(cfg, defaultScheduler(t), 0, existing...)
	if got.Cards[0].Due != 1 || got.Cards[0].Reps != 4 || got.Cards[1].LastDate != 0 {
		t.Errorf("cards = %+v, want the easier card studied and the overdue one postponed", got.Cards)
	}
}

func TestSimulateExistingCardsWithoutStudy(t *testing.T) {
	scheduler := defaultScheduler(t)
	cfg := fixedRatingConfig(5, 2)
	cfg.LearnLimit = 0
	cfg.SuspendAfterLapses = 1
	existing := []Card{
		// The overdue card is past the lapse limit, so it starts suspended.
		reviewCard("suspended", 5, -20, -15),
		reviewCard("review", 5, -1, 2),
		reviewCard("learning", 5, -0.25, 2.5),
		reviewCard("relearning", 5, -2.5, 2.5),
	}
	for i, lapses := range []uint64{2, 0, 0, 0} {
		existing[i].Lapses = lapses
	}
	existing[2].State = fsrs.Learning
	existing[3].State = fsrs.Relearning

	got := runScripted(cfg, scheduler, 0, existing...)
	if !slices.Equal(got.Cards[:4], existing) {
		t.Errorf("cards = %+v, want them unchanged", got.Cards[:4])
	}
	if want := []uint64{4, 4}; !slices.Equal(got.IntroducedCountPerDay, want) {
		t.Errorf("introduced = %v, want %v", got.IntroducedCountPerDay, want)
	}
	for day, memorized := range got.MemorizedCountPerDay {
		want := 0.0
		// Fractional dates count as whole days since the last review.
		for _, elapsed := range []int{20, 1, 1, 3} {
			want += scheduler.Model().ForgettingCurve(fsrs.MemoryState{Stability: 5}, float64(elapsed+day))
		}
		if memorized != want {
			t.Errorf("day %d: memorized = %v, want %v", day, memorized, want)
		}
	}
}

func TestSimulateDueOfRemainingNewCardsAmongExisting(t *testing.T) {
	cfg := fixedRatingConfig(5, 1)
	cfg.LearnLimit = 1
	existing := []Card{reviewCard("review", 5, -1, 9), {ID: "a"}, {ID: "b"}, reviewCard("review", 5, -1, 9)}
	got := runScripted(cfg, defaultScheduler(t), 0, existing...)
	if got.Cards[1].State != fsrs.Review || got.Cards[2].State != fsrs.New || got.Cards[2].Due != 1 || got.Cards[4].Due != 2 {
		t.Errorf("cards = %+v, want card 1 learned, card 2 due on day 1 and card 4 on day 2", got.Cards)
	}
}

func TestSimulateRejectsInvalidExistingCards(t *testing.T) {
	cfg := fixedRatingConfig(2, 1)
	scheduler := defaultScheduler(t)
	valid := reviewCard("valid", 5, -1, 1)
	if _, err := Simulate(cfg, scheduler, 1, []Card{valid, valid}); err != nil {
		t.Errorf("as many existing cards as DeckSize: error = %v, want nil", err)
	}
	lowest, highest := valid, valid
	lowest.State, lowest.Stability, lowest.Difficulty = fsrs.Learning, fsrs.SMin, fsrs.DMin
	highest.State, highest.Stability, highest.Difficulty = fsrs.Relearning, fsrs.SMax, fsrs.DMax
	lowest.LastDate = -0.25
	if _, err := Simulate(cfg, scheduler, 1, []Card{lowest, highest}); err != nil {
		t.Errorf("values at the exact bounds: error = %v, want nil", err)
	}

	reject := func(name, message string, existing []Card) {
		t.Helper()
		_, err := Simulate(cfg, scheduler, 1, existing)
		_, summaryErr := SimulateSummary(cfg, scheduler, 1, existing)
		for _, err := range []error{err, summaryErr} {
			var ferr *fsrs.Error
			if !errors.As(err, &ferr) || ferr.Code != fsrs.ErrCodeInvalidInput || !strings.Contains(ferr.Message, message) {
				t.Errorf("%s: error = %v, want ErrCodeInvalidInput mentioning %q", name, err, message)
			}
		}
	}
	reject("too many cards", "3 existing cards do not fit in Config.DeckSize 2", []Card{valid, valid, valid})
	for _, tc := range []struct {
		name, field string
		mutate      func(c *Card)
	}{
		{"unknown state", "State", func(c *Card) { c.State = 4 }},
		{"negative state", "State", func(c *Card) { c.State = -1 }},
		{"stability just below the minimum", "Stability", func(c *Card) { c.Stability = math.Nextafter(fsrs.SMin, 0) }},
		{"stability just above the maximum", "Stability", func(c *Card) { c.Stability = math.Nextafter(fsrs.SMax, math.Inf(1)) }},
		{"NaN stability", "Stability", func(c *Card) { c.Stability = math.NaN() }},
		{"difficulty just below the minimum", "Difficulty", func(c *Card) { c.Difficulty = math.Nextafter(fsrs.DMin, 0) }},
		{"difficulty just above the maximum", "Difficulty", func(c *Card) { c.Difficulty = math.Nextafter(fsrs.DMax, math.Inf(1)) }},
		{"NaN difficulty", "Difficulty", func(c *Card) { c.Difficulty = math.NaN() }},
		{"reviewed on the first day", "LastDate", func(c *Card) { c.LastDate = 0 }},
		{"reviewed after the first day", "LastDate", func(c *Card) { c.LastDate = 1 }},
		{"infinite last date", "LastDate", func(c *Card) { c.LastDate = math.Inf(-1) }},
		{"NaN due", "Due", func(c *Card) { c.Due = math.NaN() }},
		{"infinite interval", "Interval", func(c *Card) { c.Interval = math.Inf(1) }},
		{"new card with NaN stability", "Stability", func(c *Card) { c.State, c.Stability = fsrs.New, math.NaN() }},
	} {
		card := valid
		tc.mutate(&card)
		reject(tc.name, "card 0: "+tc.field+" ", []Card{card, valid})
		reject(tc.name, "card 1: "+tc.field+" ", []Card{valid, card})
	}
}

func TestSimulateSummaryMatchesResult(t *testing.T) {
	scheduler := defaultScheduler(t)
	existing := []Card{reviewCard("a", 3, -8, -3), {ID: "b"}, reviewCard("c", 7, -2.5, 4)}
	limited := DefaultConfig()
	limited.DeckSize = 300
	limited.LearnSpan = 80
	limited.LearnLimit = 5
	limited.ReviewLimit = 12
	limited.SuspendAfterLapses = 2
	noDays := limited
	noDays.LearnSpan = 0
	oneDay := limited
	oneDay.LearnSpan = 1

	for _, tc := range []struct {
		name     string
		cfg      Config
		existing []Card
	}{
		{"new deck", limited, nil},
		{"existing cards", limited, existing},
		{"no days", noDays, existing},
		{"one day", oneDay, existing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Simulate(tc.cfg, scheduler, 9, tc.existing)
			if err != nil {
				t.Fatalf("Simulate() error = %v", err)
			}
			want := SummaryResult{
				ReviewCount: sum(result.ReviewCountPerDay),
				LearnCount:  sum(result.LearnCountPerDay),
				Cards:       result.Cards,
			}
			for _, cost := range result.CostPerDay {
				want.Cost += cost
			}
			if days := len(result.MemorizedCountPerDay); days > 0 {
				want.Memorized = result.MemorizedCountPerDay[days-1]
			}
			if got := mustSummarize(t, tc.cfg, scheduler, 9, tc.existing); !reflect.DeepEqual(got, want) {
				t.Errorf("summary = %+v, want %+v", got, want)
			}
		})
	}
}

// A full deck needs no new cards, and spare capacity leaves room for them. The
// caller's array must stay untouched in both cases.
func TestSimulateDoesNotModifyExistingCards(t *testing.T) {
	array := []Card{reviewCard("a", 5, -5, 0), reviewCard("b", 5, -5, 0), {ID: "outside the slice"}}
	before := slices.Clone(array)
	for _, deck := range []int{2, 3} {
		if _, err := Simulate(fixedRatingConfig(deck, 5), defaultScheduler(t), 1, array[:2]); err != nil {
			t.Fatalf("Simulate() error = %v", err)
		}
		if !slices.Equal(array, before) {
			t.Errorf("deck of %d: caller's cards = %+v, want %+v", deck, array, before)
		}
	}
}

// The means and standard deviations per run come from simulate_summary in
// fsrs-rs at e289a7a, over 240 seeds (60 for the limits case). The random
// generators differ, so only averages can be compared.
func TestSimulateSummaryMatchesFSRSRSAverages(t *testing.T) {
	const seeds = 8
	type stat struct{ mean, deviation float64 }

	limits := DefaultConfig()
	limits.LearnLimit = 20
	limits.ReviewLimit = 60
	limits.NewCardsIgnoreReviewLimit = false
	limits.SuspendAfterLapses = 4
	limits.MaximumInterval = 90
	limits.MaxCostPerDay = math.Inf(1)

	withExisting := DefaultConfig()
	withExisting.DeckSize = 6000
	withExisting.LearnLimit = 10
	existing := make([]Card, 4000)
	for i := range existing {
		interval, lastDate := float64(1+i%60), -float64(1+i%75)
		existing[i] = Card{
			State: fsrs.Review, Stability: interval, Difficulty: float64(1 + i%10),
			LastDate: lastDate, Due: lastDate + interval, Interval: interval, Reps: 3,
		}
	}

	for _, tc := range []struct {
		name                              string
		cfg                               Config
		existing                          []Card
		reviews, learned, cost, memorized stat
	}{
		{"default configuration", DefaultConfig(), nil,
			stat{33093.6, 77}, stat{3642.9, 66}, stat{666571, 420}, stat{3463.2, 63}},
		{"limits and suspension", limits, nil,
			stat{19273.3, 34}, stat{2449.4, 27}, stat{397774, 1862}, stat{2233.5, 27}},
		{"existing cards", withExisting, existing,
			stat{38143.0, 94}, stat{1203.5, 65}, stat{660498, 876}, stat{4936.2, 62}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var reviews, learned, cost, memorized float64
			for seed := range uint64(seeds) {
				got := mustSummarize(t, tc.cfg, defaultScheduler(t), seed, tc.existing)
				reviews += float64(got.ReviewCount) / seeds
				learned += float64(got.LearnCount) / seeds
				cost += got.Cost / seeds
				memorized += got.Memorized / seeds
			}
			for _, m := range []struct {
				name string
				got  float64
				want stat
			}{
				{"reviews", reviews, tc.reviews},
				{"learned", learned, tc.learned},
				{"cost", cost, tc.cost},
				{"memorized", memorized, tc.memorized},
			} {
				if tolerance := 4 * m.want.deviation / math.Sqrt(seeds); math.Abs(m.got-m.want.mean) > tolerance {
					t.Errorf("%s = %.1f, want %.1f within %.1f", m.name, m.got, m.want.mean, tolerance)
				}
			}
		})
	}
}
