package simulator

import (
	"errors"
	"math"
	"reflect"
	"slices"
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

func mustSimulate(t *testing.T, cfg Config, params fsrs.Parameters, seed uint64) Result {
	t.Helper()
	result, err := Simulate(cfg, params, seed)
	if err != nil {
		t.Fatalf("Simulate() error = %v", err)
	}
	return result
}

// runScripted runs a simulation whose draws all return the same value.
func runScripted(cfg Config, params fsrs.Parameters, value float64) Result {
	s := newSimulation(&cfg, &params, func() float64 { return value })
	s.run()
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
	params := fsrs.DefaultParam()

	first := mustSimulate(t, cfg, params, 42)
	if again := mustSimulate(t, cfg, params, 42); !reflect.DeepEqual(first, again) {
		t.Error("the same seed gave different results")
	}
	if other := mustSimulate(t, cfg, params, 43); reflect.DeepEqual(first, other) {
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
	if got := mustSimulate(t, cfg, fsrs.DefaultParam(), 1); !reflect.DeepEqual(got, want) {
		t.Errorf("Simulate() = %+v, want %+v", got, want)
	}
}

func TestSimulateLongerHorizonKeepsEarlierDays(t *testing.T) {
	const short = 40
	cfg := DefaultConfig()
	cfg.DeckSize = 200
	cfg.LearnSpan = short
	params := fsrs.DefaultParam()
	want := mustSimulate(t, cfg, params, 7)
	cfg.LearnSpan = 120
	got := mustSimulate(t, cfg, params, 7)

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
	result := mustSimulate(t, fixedRatingConfig(deck, days), fsrs.DefaultParam(), 3)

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
	params := fsrs.DefaultParam()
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
			state := params.NextState(nil, params.RequestRetention, 0, fsrs.Good)
			lastDay, reviews := 0, uint64(0)
			got := runScripted(cfg, params, tc.draw)
			for day := range days {
				due := day == lastDay+int(max(math.Round(state.Interval), 1))
				if due {
					rating := fsrs.Good
					if !recalled {
						rating = fsrs.Again
					}
					state = params.NextState(&state.Memory, params.RequestRetention, uint64(day-lastDay), rating)
					if !recalled {
						state = params.NextState(&state.Memory, params.RequestRetention, 0, fsrs.Good)
					}
					lastDay = day
					reviews++
				}
				if reviewed := got.ReviewCountPerDay[day] == 1; reviewed != due {
					t.Errorf("day %d: reviewed = %v, want %v", day, reviewed, due)
				}
				want := params.ForgettingCurve(float64(day-lastDay), state.Memory.Stability)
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
		configMax, paramsMax  float64
		retention, wantLatest float64
	}{
		{"config cap", 5, 36500, 0.9, 5},
		{"parameters cap", 36500, 4, 0.9, 4},
		{"fractional cap rounds down", 5.9, 36500, 0.9, 5},
		{"parameters cap below one day", 36500, 0.5, 0.9, 1},
		{"retention of 1 gives daily reviews", 36500, 36500, 1, 1},
		{"tiny retention is still capped", 36500, 36500, 1e-300, 36500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := fsrs.DefaultParam()
			params.MaximumInterval = tc.paramsMax
			params.RequestRetention = tc.retention
			cfg := fixedRatingConfig(1, 60)
			cfg.MaximumInterval = tc.configMax
			// A draw of 0 always recalls, so the interval reaches its cap.
			result := runScripted(cfg, params, 0)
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
	if _, err := Simulate(Config{}, fsrs.DefaultParam(), 1); !errors.Is(err, fsrs.ErrInvalidMaxInterval) {
		t.Errorf("zero Config: error = %v, want ErrInvalidMaxInterval", err)
	}
	params := fsrs.DefaultParam()
	params.RequestRetention = 0
	if _, err := Simulate(DefaultConfig(), params, 1); !errors.Is(err, fsrs.ErrInvalidRetention) {
		t.Errorf("zero RequestRetention: error = %v, want ErrInvalidRetention", err)
	}
}

// One card is learned, recalled and then forgotten. The learning and
// relearning tables, step counts and costs all differ, and each table row
// allows a single rating, so using the wrong one changes the outcome.
func TestSimulateRatingsAndSteps(t *testing.T) {
	const again, hard, good, easy = fsrs.Again, fsrs.Hard, fsrs.Good, fsrs.Easy
	params := fsrs.DefaultParam()
	cfg := DefaultConfig()
	cfg.DeckSize = 1
	cfg.LearnSpan = 1000
	cfg.FirstRatingProb = [4]float64{0.5, 0.5, 0, 0}
	cfg.ReviewRatingProb = [3]float64{0.5, 0, 0.5}
	cfg.LearningStepTransitions = [3][4]float64{{0, 0, 1, 0}, {1, 0, 0, 0}, {0, 0, 1, 0}}
	cfg.RelearningStepTransitions = [3][4]float64{{0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 1, 0}}
	// Unlike the number of steps in params, which must not be used.
	cfg.LearningStepCount = 3
	cfg.RelearningStepCount = 2
	cfg.StateRatingCosts = [3][4]float64{{1, 2, 4, 8}, {16, 32, 64, 128}, {256, 512, 1024, 2048}}

	var draws []float64
	s := newSimulation(&cfg, &params, func() float64 {
		if len(draws) == 0 {
			t.Fatal("drew more values than scripted")
		}
		value := draws[0]
		draws = draws[1:]
		return value
	})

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
			draws = append(draws, params.ForgettingCurve(float64(elapsed), memory.Stability)+tc.recall)
		}
		draws = append(draws, tc.draws...)
		var state fsrs.ItemState
		for i, rating := range tc.ratings {
			days := uint64(0)
			if i == 0 {
				days = uint64(elapsed)
			}
			state = params.NextState(memory, params.RequestRetention, days, rating)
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

func TestSimulateUsesClippedWeights(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DeckSize = 50
	cfg.LearnSpan = 60
	params := fsrs.DefaultParam()
	// Away from a retention of 0.9, intervals depend on the decay weight.
	params.RequestRetention = 0.8
	params.W[20] = 2
	clipped := fsrs.NewFSRS(params).Parameters
	if clipped.W[20] == params.W[20] {
		t.Fatal("W[20] was not clipped, so this test proves nothing")
	}

	got := mustSimulate(t, cfg, params, 5)
	if want := mustSimulate(t, cfg, clipped, 5); !reflect.DeepEqual(got, want) {
		t.Error("out-of-range weights were not clipped")
	}
	// Recall falls to the requested retention within half a day, the rounding
	// error, of the scheduled interval.
	const slack = 0.5 + 1e-9
	for i, card := range got.Cards {
		before := clipped.ForgettingCurve(max(card.Interval-slack, 0), card.Stability)
		after := clipped.ForgettingCurve(card.Interval+slack, card.Stability)
		if after > params.RequestRetention || (card.Interval > 1 && before < params.RequestRetention) {
			t.Errorf("card %d: interval %v does not reach retention %v", i, card.Interval, params.RequestRetention)
		}
	}
}

func TestRunDayStudyOrder(t *testing.T) {
	cfg := fixedRatingConfig(4, 1)
	params := fsrs.DefaultParam()
	var s *simulation
	var order []int
	record := func() {
		for i, card := range s.result.Cards {
			if card.Reps > 0 && !slices.Contains(order, i) {
				order = append(order, i)
			}
		}
	}
	s = newSimulation(&cfg, &params, func() float64 {
		record()
		return 0
	})
	// Card 3 stays new. Cards 1 and 2 share a 0.01 step of difficulty.
	for i, difficulty := range []float64{2.02, 2.009, 2} {
		s.result.Cards[i] = Card{State: fsrs.Review, Stability: 5, Difficulty: difficulty, LastDate: -5, Interval: 5}
	}
	s.dueByDay[0] = []int{2, 0, 1}
	s.nextNew = 3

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
			got := runScripted(cfg, fsrs.DefaultParam(), 0)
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
	params := fsrs.DefaultParam()
	cfg := fixedRatingConfig(2, 3)
	cfg.ReviewLimit = 1
	first := params.NextState(nil, params.RequestRetention, 0, fsrs.Good).Memory

	waiting := runScripted(cfg, params, 0).Cards[1]
	want := Card{State: fsrs.Review, Stability: first.Stability, Difficulty: first.Difficulty, LastDate: 0, Interval: 2, Due: 3, Reps: 1}
	if waiting != want {
		t.Errorf("postponed card = %+v, want %+v", waiting, want)
	}

	cfg.LearnSpan = 4
	reviewed := runScripted(cfg, params, 0).Cards[1]
	memory := params.NextState(&first, params.RequestRetention, 3, fsrs.Good).Memory
	if got := (fsrs.MemoryState{Stability: reviewed.Stability, Difficulty: reviewed.Difficulty}); got != memory || reviewed.LastDate != 3 {
		t.Errorf("reviewed on day %v with memory %+v, want day 3 with %+v", reviewed.LastDate, got, memory)
	}
}

// Every review is forgotten and every interval is one day.
func TestSimulateSuspendAfterLapses(t *testing.T) {
	params := fsrs.DefaultParam()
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
			got := runScripted(cfg, params, math.Nextafter(1, 0))
			if !slices.Equal(got.ReviewCountPerDay, tc.reviewed) {
				t.Errorf("reviewed = %v, want %v", got.ReviewCountPerDay, tc.reviewed)
			}
			want := 0.0
			for i, card := range got.Cards {
				if card.Lapses != tc.lapses {
					t.Errorf("card %d: lapses = %d, want %d", i, card.Lapses, tc.lapses)
				}
				want += params.ForgettingCurve(float64(cfg.LearnSpan-1)-card.LastDate, card.Stability)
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
			for _, card := range runScripted(cfg, fsrs.DefaultParam(), 0).Cards {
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
