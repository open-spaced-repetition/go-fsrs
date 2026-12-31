package simulator

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// withoutSteps turns off the learning steps, which fsrs-rs leaves out of its
// estimate.
func withoutSteps(config Config) Config {
	config.LearningStepCount = 0
	config.RelearningStepCount = 0
	return config
}

// estimatorAt builds the grid, which takes seconds under the race detector with
// coverage. The tests share it between cases: the deck fields of the config can
// change afterwards.
func estimatorAt(t *testing.T, config Config, retention float64) *workloadEstimator {
	t.Helper()
	return newWorkloadEstimator(&config, schedulerAt(t, retention))
}

// assertNear compares with fsrs-rs, which computes with 32-bit floats.
func assertNear(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-4*want {
		t.Errorf("%s: got %v, want %v", name, got, want)
	}
}

// The expected values come from fsrs-rs at e289a7a, with the FSRS-6 default
// weights and no learning steps.
func TestWorkloadMatchesFSRSRS(t *testing.T) {
	t.Parallel()
	config := withoutSteps(DefaultConfig())
	config.LearnSpan = 90
	assertNear(t, "new card at 0.70", estimatorAt(t, config, 0.7).newCard(0), 48.373543)

	e := estimatorAt(t, config, 0.9)
	if got := len(e.stabilities); got != 557 {
		t.Errorf("the grid has %d stabilities, want 557", got)
	}
	assertNear(t, "new card at 0.90", e.newCard(0), 91.882385)
	for _, tc := range []struct {
		name string
		card Card
		want float64
	}{
		{"mid", Card{Stability: 5, Difficulty: 5, LastDate: -5, Due: 5}, 60.50019},
		{"overdue", Card{Stability: 20, Difficulty: 7, LastDate: -60, Due: -10}, 53.137764},
		{"mature", Card{Stability: 300, Difficulty: 3, LastDate: -100, Due: 60}, 15.994137},
		{"hard", Card{Stability: 2.5, Difficulty: 9.5, LastDate: -3, Due: 0}, 150.29602},
	} {
		assertNear(t, tc.name, e.existingCard(&tc.card), tc.want)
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
	e.config.DeckSize = 400
	e.config.LearnLimit = 10
	assertNear(t, "deck", e.deck(existing), 29288.725)

	// fsrs-rs also charges the first rating of the 10 cards introduced on day
	// 90, which is after the last day.
	e.config.DeckSize = 1200
	firstRatings := 0.0
	for i, p := range config.FirstRatingProb {
		firstRatings += p * config.StateRatingCosts[learningCosts][i]
	}
	assertNear(t, "more cards than days", e.deck(nil), 61878.207-10*firstRatings)
}

// The estimate must follow the simulator with and without steps.
func TestExpectedWorkloadMatchesSimulation(t *testing.T) {
	unlimited := DefaultConfig()
	unlimited.MaxCostPerDay = math.MaxFloat64
	unlimited.DeckSize = 3000
	unlimited.LearnSpan = 120

	t.Run("new cards with relearning costs only", func(t *testing.T) {
		t.Parallel()
		config := unlimited
		config.StateRatingCosts[learningCosts] = [4]float64{}
		config.StateRatingCosts[reviewCosts] = [4]float64{}
		config.MaximumInterval = 10
		assertMatchesSimulation(t, config, schedulerAt(t, 0.9), nil)
	})
	t.Run("long-term scheduler", func(t *testing.T) {
		t.Parallel()
		scheduler := schedulerWith(t, func(modelConfig *fsrs.FSRS6Config, config *fsrs.SchedulerConfig) {
			modelConfig.EnableShortTerm = false
			config.RequestRetention = 0.8
		})
		assertMatchesSimulation(t, unlimited, scheduler, nil)
	})
	t.Run("deck in progress", func(t *testing.T) {
		t.Parallel()
		config := unlimited
		config.LearnLimit = 10
		existing := make([]Card, 1500)
		for i := range existing {
			existing[i] = Card{State: fsrs.Review, Stability: 1 + float64(i%60), Difficulty: 3 + float64(i%7), LastDate: -float64(1 + i%30), Due: float64(i%40 - 10)}
		}
		before := slices.Clone(existing)
		assertMatchesSimulation(t, config, schedulerAt(t, 0.9), existing)
		if !slices.Equal(existing, before) {
			t.Error("the existing cards were modified")
		}
	})
}

func assertMatchesSimulation(t *testing.T, config Config, scheduler *fsrs.Scheduler, existing []Card) {
	t.Helper()
	simulated := mustSummarize(t, config, scheduler, 1, existing).Cost
	var got float64
	var err error
	if existing == nil {
		got, err = ExpectedWorkload(config, scheduler)
		got *= float64(config.DeckSize)
	} else {
		got, err = ExpectedWorkloadWithExistingCards(config, scheduler, existing)
	}
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got-simulated) > 0.08*simulated {
		t.Errorf("estimated %.0f s, simulated %.0f s", got, simulated)
	}
}

func TestWorkloadDeck(t *testing.T) {
	t.Parallel()
	config := withoutSteps(DefaultConfig())
	config.LearnSpan = 30
	e := estimatorAt(t, config, 0.9)
	review := Card{State: fsrs.Review, Stability: 10, Difficulty: 5, LastDate: -5, Due: 5}
	estimate := func(cards ...Card) float64 { return e.deck(cards) }

	e.config.DeckSize = 20
	e.config.LearnLimit = 2
	empty := estimate()
	if got := estimate(Card{}, Card{Due: 20}); got != empty {
		t.Errorf("existing new cards: got %v, want %v as for generated ones", got, empty)
	}
	e.config.DeckSize++
	if got := estimate(review); got <= empty {
		t.Errorf("one more card in progress: got %v, want more than %v", got, empty)
	}

	// Two cards a day leave 40 of the 100 for after the last day.
	e.config.DeckSize = 100
	studied := 0.0
	for day := range config.LearnSpan {
		studied += 2 * e.newCard(day)
	}
	assertClose(t, "more new cards than days", estimate(), studied, 1e-9)

	e.config.LearnLimit = 0
	one := estimate(review)
	assertClose(t, "two equal cards", estimate(review, review), 2*one, 1e-9)
	if got := estimate(); got != 0 {
		t.Errorf("no reviews and no new cards: got %v, want 0", got)
	}
	// As in Simulate, days are whole: a card due at 5.7 is reviewed on day 5.
	fractional := review
	fractional.LastDate, fractional.Due = -4.3, 5.7
	if got := estimate(fractional); got != one {
		t.Errorf("fractional days: got %v, want %v as for whole ones", got, one)
	}
	simulated := mustSummarize(t, *e.config, schedulerAt(t, 0.9), 1, []Card{fractional})
	if want := mustSummarize(t, *e.config, schedulerAt(t, 0.9), 1, []Card{review}); simulated.Cost != want.Cost {
		t.Errorf("the simulator disagrees: %v and %v", simulated.Cost, want.Cost)
	}
	later := review
	later.Due = float64(config.LearnSpan)
	if got := estimate(later); got != 0 {
		t.Errorf("due after the last day: got %v, want 0", got)
	}
	later.Due--
	if got := estimate(later); got <= 0 {
		t.Errorf("due on the last day: got %v, want more than 0", got)
	}

	e.config.SuspendAfterLapses = 3
	leech := review
	leech.Lapses = 3
	if got := estimate(leech); got != 0 {
		t.Errorf("suspended card: got %v, want 0", got)
	}
	leech.Lapses = 2
	if got := estimate(leech); got != one {
		t.Errorf("card below the suspension limit: got %v, want %v", got, one)
	}
}

func TestExpectedWorkloadInput(t *testing.T) {
	config := DefaultConfig()
	config.LearnSpan = 0
	if got, err := ExpectedWorkload(config, schedulerAt(t, 0.9)); got != 0 || err != nil {
		t.Errorf("no days: got %v, %v, want 0", got, err)
	}
	if got, err := ExpectedWorkloadWithExistingCards(config, schedulerAt(t, 0.9), nil); got != 0 || err != nil {
		t.Errorf("no days with a deck: got %v, %v, want 0", got, err)
	}

	invalid := DefaultConfig()
	invalid.DeckSize = 0
	small := DefaultConfig()
	small.DeckSize = 1
	for _, tc := range []struct {
		name      string
		config    Config
		scheduler *fsrs.Scheduler
		existing  []Card
	}{
		{"config", invalid, schedulerAt(t, 0.9), nil},
		{"too many cards", small, schedulerAt(t, 0.9), make([]Card, 2)},
		{"card", small, schedulerAt(t, 0.9), []Card{{State: fsrs.Review}}},
	} {
		if _, err := ExpectedWorkloadWithExistingCards(tc.config, tc.scheduler, tc.existing); err == nil {
			t.Errorf("%s: no error with existing cards", tc.name)
		}
		if tc.existing == nil {
			if _, err := ExpectedWorkload(tc.config, tc.scheduler); err == nil {
				t.Errorf("%s: no error", tc.name)
			}
		}
	}
}

func TestStepsWalkCosts(t *testing.T) {
	model := newStudyModel(defaultScheduler(t).Model())
	costs := [4]float64{1, 10, 100, 1000}
	transitions := [3][4]float64{{0.25, 0, 0.75, 0}, {0, 0, 1, 0}, {0, 0.5, 0, 0.5}}
	s := steps{model, &costs, &transitions, 2}
	type end struct{ probability, cost float64 }
	var got []end
	s.walk(fsrs.MemoryState{Stability: 3, Difficulty: 6}, fsrs.Good, func(_ fsrs.MemoryState, p, cost float64) {
		got = append(got, end{p, cost})
	})
	// The first Good completes one of the two steps, and Hard completes none.
	if want := []end{{0.5, 100 + 10 + 100}, {0.5, 100 + 1000}}; !slices.Equal(got, want) {
		t.Errorf("after Good: got %v, want %v", got, want)
	}

	s.count = 1
	got = nil
	s.walk(fsrs.MemoryState{Stability: 3, Difficulty: 6}, noFirstRating, func(_ fsrs.MemoryState, p, cost float64) {
		got = append(got, end{p, cost})
	})
	// The lapse is not charged, and the draws stop after five.
	want := []end{{1.0 / 1024, 5}, {3.0 / 1024, 104}, {3.0 / 256, 103}, {3.0 / 64, 102}, {3.0 / 16, 101}, {3.0 / 4, 100}}
	if !slices.Equal(got, want) {
		t.Errorf("after a lapse: got %v, want %v", got, want)
	}
}

// walk must describe the distribution that simulateSteps samples from.
func TestStepsWalkMatchesSampling(t *testing.T) {
	const samples = 2_000
	config := DefaultConfig()
	model := newStudyModel(defaultScheduler(t).Model())
	memory := fsrs.MemoryState{Stability: 3, Difficulty: 6}
	for _, first := range []fsrs.Rating{noFirstRating, fsrs.Again, fsrs.Hard, fsrs.Good, fsrs.Easy} {
		for count := range 4 {
			s := steps{model, &config.StateRatingCosts[relearningCosts], &config.RelearningStepTransitions, count}
			var total, cost, stability float64
			s.walk(memory, first, func(end fsrs.MemoryState, p, c float64) {
				total += p
				cost += p * c
				stability += p * math.Log(end.Stability)
			})
			draw := rand.New(rand.NewPCG(1, uint64(count))).Float64
			var sampledCost, sampledStability float64
			for range samples {
				end, c := simulateSteps(model, memory, first, s.costs, s.transitions, count, draw)
				sampledCost += c / samples
				sampledStability += math.Log(end.Stability) / samples
			}
			assertClose(t, "total probability", total, 1, 1e-3)
			assertClose(t, "cost", cost, sampledCost, 0.05)
			assertClose(t, "log stability", stability, sampledStability, 0.1)
		}
	}
}

func BenchmarkExpectedWorkload(b *testing.B) {
	config, scheduler := DefaultConfig(), defaultScheduler(b)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ExpectedWorkload(config, scheduler); err != nil {
			b.Fatal(err)
		}
	}
}
