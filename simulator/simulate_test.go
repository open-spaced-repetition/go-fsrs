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
// completes the steps with a single Good, so only recall is left to chance.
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
	for day := range cfg.LearnSpan {
		s.runDay(day)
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
			if got := runScripted(cfg, params, 0).Cards[0].Interval; got != tc.wantLatest {
				t.Errorf("final interval = %v, want %v", got, tc.wantLatest)
			}
		})
	}
}

func TestStudyOrder(t *testing.T) {
	newCard := Card{}
	easy := Card{State: fsrs.Review, Difficulty: 2}
	alsoEasy := Card{State: fsrs.Review, Difficulty: 2.001}
	hard := Card{State: fsrs.Review, Difficulty: 9}

	for _, tc := range []struct {
		name string
		a, b Card
		want int
	}{
		{"review before new card", hard, newCard, -1},
		{"new card after review", newCard, hard, 1},
		{"easier review first", easy, hard, -1},
		{"difficulty is compared in steps of 0.01", alsoEasy, easy, 0},
		{"new cards tie", newCard, newCard, 0},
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
