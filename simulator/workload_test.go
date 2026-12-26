package simulator

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

func paramsAt(retention float64) fsrs.Parameters {
	params := fsrs.DefaultParam()
	params.RequestRetention = retention
	return params
}

// withoutSteps turns off the learning steps, which fsrs-rs leaves out of its
// estimate.
func withoutSteps(config Config) Config {
	config.LearningStepCount = 0
	config.RelearningStepCount = 0
	return config
}

func mustEstimate(t *testing.T, config Config, params fsrs.Parameters) float64 {
	t.Helper()
	got, err := ExpectedWorkload(config, params)
	if err != nil {
		t.Fatalf("ExpectedWorkload: %v", err)
	}
	return got
}

func mustEstimateDeck(t *testing.T, config Config, params fsrs.Parameters, existing []Card) float64 {
	t.Helper()
	got, err := ExpectedWorkloadWithExistingCards(config, params, existing)
	if err != nil {
		t.Fatalf("ExpectedWorkloadWithExistingCards: %v", err)
	}
	return got
}

// assertNear compares with fsrs-rs, which computes with 32-bit floats.
func assertNear(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-4*want {
		t.Errorf("%s: got %v, want %v", name, got, want)
	}
}

// The expected values come from fsrs-rs at e289a7a, with the FSRS-6 default
// weights.
func TestExpectedWorkloadMatchesFSRSRS(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		retention float64
		days      int
		want      float64
	}{
		{0.70, 365, 77.85212},
		{0.90, 365, 155.21774},
		{0.99, 365, 899.9768},
		{0.90, 1, 15.11797},
		{0.90, 30, 62.78164},
		{0.90, 1000, 238.68643},
	} {
		config := withoutSteps(DefaultConfig())
		config.LearnSpan = tc.days
		assertNear(t, "new card", mustEstimate(t, config, paramsAt(tc.retention)), tc.want)
	}
}

func TestExpectedWorkloadWithExistingCardsMatchesFSRSRS(t *testing.T) {
	t.Parallel()
	base := withoutSteps(DefaultConfig())
	params := paramsAt(0.9)
	estimator := newWorkloadEstimator(&base, &params)
	for _, tc := range []struct {
		name string
		card Card
		want float64
	}{
		{"mid", Card{Stability: 5, Difficulty: 5, LastDate: -5, Due: 5}, 127.678825},
		{"overdue", Card{Stability: 20, Difficulty: 7, LastDate: -60, Due: -10}, 117.56707},
		{"mature", Card{Stability: 300, Difficulty: 3, LastDate: -100, Due: 200}, 25.338444},
		{"hard", Card{Stability: 2.5, Difficulty: 9.5, LastDate: -3, Due: 0}, 300.37207},
	} {
		assertNear(t, tc.name, estimator.existingCard(&tc.card), tc.want)
	}

	existing := make([]Card, 100)
	for i := range existing {
		existing[i] = Card{
			State:      fsrs.Review,
			Stability:  1 + float64(i),
			Difficulty: 1 + float64(i%10),
			LastDate:   -(1 + float64(i%20)),
			Due:        float64(i % 15),
		}
	}
	deck := base
	deck.DeckSize = 1000
	deck.LearnLimit = 10
	assertNear(t, "deck at 0.80", mustEstimateDeck(t, deck, paramsAt(0.8), existing), 91033.88)
	assertNear(t, "deck at 0.90", mustEstimateDeck(t, deck, paramsAt(0.9), existing), 141133.69)

	// fsrs-rs also charges the first rating of the 10 cards introduced on day
	// 365, which is after the last day.
	deck.DeckSize = 5000
	firstRatings := 0.0
	for i, p := range deck.FirstRatingProb {
		firstRatings += p * deck.StateRatingCosts[learningCosts][i]
	}
	assertNear(t, "more cards than days", mustEstimateDeck(t, deck, paramsAt(0.9), nil), 411566.8-10*firstRatings)
}

// The estimate must follow the simulator with and without steps.
func TestExpectedWorkloadMatchesSimulation(t *testing.T) {
	const tolerance = 0.08
	unlimited := DefaultConfig()
	unlimited.MaxCostPerDay = math.MaxFloat64
	unlimited.DeckSize = 6000
	manySteps := unlimited
	manySteps.LearningStepCount = 3
	manySteps.RelearningStepCount = 2
	capped := unlimited
	capped.MaximumInterval = 20
	onlyRelearning := unlimited
	onlyRelearning.StateRatingCosts[learningCosts] = [4]float64{}
	onlyRelearning.StateRatingCosts[reviewCosts] = [4]float64{}
	longTerm := paramsAt(0.9)
	longTerm.EnableShortTerm = false

	for _, tc := range []struct {
		name   string
		config Config
		params fsrs.Parameters
	}{
		{"default steps at 0.70", unlimited, paramsAt(0.7)},
		{"default steps at 0.90", unlimited, paramsAt(0.9)},
		{"default steps at 0.97", unlimited, paramsAt(0.97)},
		{"more steps", manySteps, paramsAt(0.85)},
		{"only relearning costs", onlyRelearning, paramsAt(0.9)},
		{"maximum interval", capped, paramsAt(0.9)},
		{"long-term scheduler", unlimited, longTerm},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			simulated := mustSummarize(t, tc.config, tc.params, 1, nil).Cost / float64(tc.config.DeckSize)
			got := mustEstimate(t, tc.config, tc.params)
			if math.Abs(got-simulated) > tolerance*simulated {
				t.Errorf("estimated %.2f s, simulated %.2f s", got, simulated)
			}
		})
	}

	t.Run("deck in progress", func(t *testing.T) {
		t.Parallel()
		config := unlimited
		config.DeckSize = 4000
		config.LearnLimit = 5
		existing := make([]Card, 2000)
		for i := range existing {
			existing[i] = Card{State: fsrs.Review, Stability: 1 + float64(i%60), Difficulty: 3 + float64(i%7), LastDate: -float64(1 + i%30), Due: float64(i%40 - 10)}
		}
		simulated := mustSummarize(t, config, paramsAt(0.9), 1, existing).Cost
		got := mustEstimateDeck(t, config, paramsAt(0.9), existing)
		if math.Abs(got-simulated) > tolerance*simulated {
			t.Errorf("estimated %.0f s, simulated %.0f s", got, simulated)
		}
	})
}

func TestExpectedWorkloadExistingCards(t *testing.T) {
	t.Parallel()
	config := withoutSteps(DefaultConfig())
	config.DeckSize = 20
	config.LearnSpan = 30
	config.LearnLimit = 2
	params := paramsAt(0.9)
	review := Card{State: fsrs.Review, Stability: 10, Difficulty: 5, LastDate: -5, Due: 5}
	estimate := func(config Config, cards ...Card) float64 {
		t.Helper()
		return mustEstimateDeck(t, config, params, cards)
	}

	empty := estimate(config)
	if got := estimate(config, Card{}, Card{Due: 20}); got != empty {
		t.Errorf("existing new cards: got %v, want %v as for generated ones", got, empty)
	}
	bigger := config
	bigger.DeckSize++
	if got := estimate(bigger, review); got <= empty {
		t.Errorf("one more card in progress: got %v, want more than %v", got, empty)
	}

	reviewsOnly := config
	reviewsOnly.LearnLimit = 0
	one := estimate(reviewsOnly, review)
	assertClose(t, "two equal cards", estimate(reviewsOnly, review, review), 2*one, 1e-9)
	if got := estimate(reviewsOnly); got != 0 {
		t.Errorf("no reviews and no new cards: got %v, want 0", got)
	}
	later := review
	later.Due = float64(config.LearnSpan)
	if got := estimate(reviewsOnly, later); got != 0 {
		t.Errorf("due after the last day: got %v, want 0", got)
	}
	later.Due--
	if got := estimate(reviewsOnly, later); got <= 0 {
		t.Errorf("due on the last day: got %v, want more than 0", got)
	}

	suspending := reviewsOnly
	suspending.SuspendAfterLapses = 3
	leech := review
	leech.Lapses = 3
	if got := estimate(suspending, leech); got != 0 {
		t.Errorf("suspended card: got %v, want 0", got)
	}
	leech.Lapses = 2
	if got := estimate(suspending, leech); got != one {
		t.Errorf("card below the suspension limit: got %v, want %v", got, one)
	}

	cards := []Card{review, {}, later}
	before := slices.Clone(cards)
	estimate(config, cards...)
	if !slices.Equal(cards, before) {
		t.Error("the existing cards were modified")
	}
}

func TestExpectedWorkloadInput(t *testing.T) {
	config := DefaultConfig()
	config.LearnSpan = 0
	if got := mustEstimate(t, config, paramsAt(0.9)); got != 0 {
		t.Errorf("no days: got %v, want 0", got)
	}
	if got := mustEstimateDeck(t, config, paramsAt(0.9), nil); got != 0 {
		t.Errorf("no days with a deck: got %v, want 0", got)
	}

	invalid := DefaultConfig()
	invalid.DeckSize = 0
	small := DefaultConfig()
	small.DeckSize = 1
	for _, tc := range []struct {
		name     string
		config   Config
		params   fsrs.Parameters
		existing []Card
	}{
		{"config", invalid, paramsAt(0.9), nil},
		{"retention", DefaultConfig(), paramsAt(0), nil},
		{"too many cards", small, paramsAt(0.9), make([]Card, 2)},
		{"card", small, paramsAt(0.9), []Card{{State: fsrs.Review}}},
	} {
		if _, err := ExpectedWorkloadWithExistingCards(tc.config, tc.params, tc.existing); err == nil {
			t.Errorf("%s: no error with existing cards", tc.name)
		}
		if tc.existing == nil {
			if _, err := ExpectedWorkload(tc.config, tc.params); err == nil {
				t.Errorf("%s: no error", tc.name)
			}
		}
	}
}

// walk must describe the distribution that simulateSteps samples from.
func TestStepsWalkMatchesSampling(t *testing.T) {
	const samples = 10_000
	config := DefaultConfig()
	params := fsrs.DefaultParam()
	memory := fsrs.MemoryState{Stability: 3, Difficulty: 6}
	for _, first := range []fsrs.Rating{noFirstRating, fsrs.Again, fsrs.Hard, fsrs.Good, fsrs.Easy} {
		for count := range 4 {
			s := steps{&params, &config.StateRatingCosts[relearningCosts], &config.RelearningStepTransitions, count}
			var total, cost, stability float64
			s.walk(memory, first, func(end fsrs.MemoryState, p, c float64) {
				total += p
				cost += p * c
				stability += p * math.Log(end.Stability)
			})
			draw := rand.New(rand.NewPCG(1, uint64(count))).Float64
			var sampledCost, sampledStability float64
			for range samples {
				end, c := simulateSteps(&params, memory, first, s.costs, s.transitions, count, draw)
				sampledCost += c / samples
				sampledStability += math.Log(end.Stability) / samples
			}
			assertClose(t, "total probability", total, 1, 1e-3)
			assertClose(t, "cost", cost, sampledCost, 0.8)
			assertClose(t, "log stability", stability, sampledStability, 0.05)
		}
	}
}

func BenchmarkExpectedWorkload(b *testing.B) {
	config, params := DefaultConfig(), fsrs.DefaultParam()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ExpectedWorkload(config, params); err != nil {
			b.Fatal(err)
		}
	}
}
