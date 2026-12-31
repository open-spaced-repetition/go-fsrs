package simulator

import (
	"math"
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

const (
	learningRow   = 0
	relearningRow = 2
)

// scriptedDraws returns a draw source that makes the transition table select
// the given ratings in order, and a function reporting how many were drawn.
// Drawing past the script fails the test.
func scriptedDraws(t *testing.T, transitions *[3][4]float64, first fsrs.Rating, ratings ...fsrs.Rating) (func() float64, func() int) {
	t.Helper()
	previous := first
	if first == noFirstRating {
		previous = fsrs.Again
	}
	used := 0
	draw := func() float64 {
		if used == len(ratings) {
			t.Fatalf("drew more than the %d scripted ratings", len(ratings))
		}
		row := transitions[previous-1]
		next := ratings[used]
		used++
		total, below := 0.0, 0.0
		for i, w := range row {
			total += w
			if i < int(next-1) {
				below += w
			}
		}
		previous = next
		return (below + row[next-1]/2) / total
	}
	return draw, func() int { return used }
}

func assertClose(t *testing.T, name string, got, want, tolerance float64) {
	t.Helper()
	if !(math.Abs(got-want) <= tolerance*math.Abs(want)) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// The expected values come from test_memory_state_short_term in fsrs-rs. Its
// sampled ratings are scripted here, so the test does not depend on the random
// generator. The tolerance covers fsrs-rs computing in float32.
func TestSimulateStepsMatchesFSRSRS(t *testing.T) {
	const tolerance = 1e-6
	model := newStudyModel(defaultScheduler(t).Model())
	cfg := DefaultConfig()

	afterFirst := func(rating fsrs.Rating) fsrs.MemoryState {
		return model.Step(nil, 0, rating)
	}
	reviewed := fsrs.MemoryState{Stability: 10, Difficulty: 5}
	afterLapse := model.Step(&reviewed, 10, fsrs.Again)

	for _, tc := range []struct {
		name        string
		memory      fsrs.MemoryState
		first       fsrs.Rating
		costs       *[4]float64
		transitions *[3][4]float64
		stepCount   int
		ratings     []fsrs.Rating
		stability   float64
		difficulty  float64
		cost        float64
	}{
		{"Again", afterFirst(fsrs.Again), fsrs.Again, &cfg.StateRatingCosts[learningRow], &cfg.LearningStepTransitions, cfg.LearningStepCount,
			[]fsrs.Rating{fsrs.Again, fsrs.Good, fsrs.Good}, 0.12584424, 8.779163, 66.72},
		{"Hard", afterFirst(fsrs.Hard), fsrs.Hard, &cfg.StateRatingCosts[learningRow], &cfg.LearningStepTransitions, cfg.LearningStepCount,
			[]fsrs.Rating{fsrs.Good, fsrs.Good}, 1.3771622, 5.092413, 46.35},
		{"Good", afterFirst(fsrs.Good), fsrs.Good, &cfg.StateRatingCosts[learningRow], &cfg.LearningStepTransitions, cfg.LearningStepCount,
			[]fsrs.Rating{fsrs.Good}, 2.3065, 2.1112142, 27.56},
		{"Easy", afterFirst(fsrs.Easy), fsrs.Easy, &cfg.StateRatingCosts[learningRow], &cfg.LearningStepTransitions, cfg.LearningStepCount,
			nil, 8.2956, 1, 10.71},
		{"lapse", afterLapse, noFirstRating, &cfg.StateRatingCosts[relearningRow], &cfg.RelearningStepTransitions, cfg.RelearningStepCount,
			[]fsrs.Rating{fsrs.Good}, 1.4311036, 8.3286495, 12.32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draw, used := scriptedDraws(t, tc.transitions, tc.first, tc.ratings...)
			memory, cost := simulateSteps(model, tc.memory, tc.first, tc.costs, tc.transitions, tc.stepCount, draw)
			assertClose(t, "stability", memory.Stability, tc.stability, tolerance)
			assertClose(t, "difficulty", memory.Difficulty, tc.difficulty, tolerance)
			assertClose(t, "cost", cost, tc.cost, tolerance)
			if used() != len(tc.ratings) {
				t.Errorf("drew %d ratings, want %d", used(), len(tc.ratings))
			}
		})
	}
}

func TestSimulateStepsRules(t *testing.T) {
	const (
		again = fsrs.Again
		hard  = fsrs.Hard
		good  = fsrs.Good
		easy  = fsrs.Easy
	)
	model := newStudyModel(defaultScheduler(t).Model())
	longTerm := newStudyModel(schedulerWith(t, func(modelConfig *fsrs.FSRS6Config, _ *fsrs.SchedulerConfig) {
		modelConfig.EnableShortTerm = false
	}).Model())
	// Every rating is reachable from every row, and each has its own power of
	// ten, so the cost spells out which ratings were charged.
	uniform := [3][4]float64{{0.25, 0.25, 0.25, 0.25}, {0.25, 0.25, 0.25, 0.25}, {0.25, 0.25, 0.25, 0.25}}
	costs := [4]float64{1, 10, 100, 1000}
	start := fsrs.MemoryState{Stability: 2, Difficulty: 5}

	for _, tc := range []struct {
		name      string
		model     studyModel
		first     fsrs.Rating
		stepCount int
		ratings   []fsrs.Rating
		cost      float64
	}{
		{"zero steps charge only the first rating", model, again, 0, nil, 1},
		{"zero steps after Good", model, good, 0, nil, 100},
		{"zero steps cost nothing on a lapse", model, noFirstRating, 0, nil, 0},
		{"first Good completes a single step", model, good, 1, nil, 100},
		{"first Hard completes no step", model, hard, 1, []fsrs.Rating{good}, 110},
		{"first Easy ends the steps", model, easy, 5, nil, 1000},
		{"sampled Easy ends the steps", model, again, 5, []fsrs.Rating{easy}, 1001},
		{"Again resets the count", model, again, 2, []fsrs.Rating{good, again, good, good}, 302},
		{"Again after a first Good keeps the lower target", model, good, 2, []fsrs.Rating{again, good}, 201},
		{"Hard neither counts nor resets", model, again, 2, []fsrs.Rating{good, hard, good}, 211},
		{"at most five ratings are drawn", model, again, 2, []fsrs.Rating{again, again, again, again, again}, 6},
		{"lapse charges only the drawn ratings", model, noFirstRating, 1, []fsrs.Rating{again, good}, 101},
		{"long-term skips the steps of a new card", longTerm, again, 2, nil, 1},
		{"long-term skips the steps of a lapse", longTerm, noFirstRating, 1, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := start
			for _, rating := range tc.ratings {
				want = tc.model.Step(&want, 0, rating)
			}
			draw, used := scriptedDraws(t, &uniform, tc.first, tc.ratings...)
			memory, cost := simulateSteps(tc.model, start, tc.first, &costs, &uniform, tc.stepCount, draw)
			if memory != want {
				t.Errorf("memory = %+v, want %+v", memory, want)
			}
			if cost != tc.cost {
				t.Errorf("cost = %v, want %v", cost, tc.cost)
			}
			if used() != len(tc.ratings) {
				t.Errorf("drew %d ratings, want %d", used(), len(tc.ratings))
			}
			if start != (fsrs.MemoryState{Stability: 2, Difficulty: 5}) {
				t.Errorf("starting memory was modified: %+v", start)
			}
		})
	}
}

// Each row allows a single rating, so the outcome shows which row was used
// whatever the draw.
func TestSimulateStepsFollowsPreviousRatingRow(t *testing.T) {
	model := newStudyModel(defaultScheduler(t).Model())
	transitions := [3][4]float64{{0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}
	costs := [4]float64{1, 10, 100, 1000}
	start := fsrs.MemoryState{Stability: 2, Difficulty: 5}

	for _, tc := range []struct {
		name  string
		first fsrs.Rating
		cost  float64
	}{
		{"new card", fsrs.Again, 1111},
		{"lapse starts from the Again row", noFirstRating, 1110},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, value := range []float64{0, 0.5, math.Nextafter(1, 0)} {
				_, cost := simulateSteps(model, start, tc.first, &costs, &transitions, 5, func() float64 { return value })
				if cost != tc.cost {
					t.Errorf("draw %v: cost = %v, want %v", value, cost, tc.cost)
				}
			}
		})
	}
}

func TestSimulateStepsStabilityFloor(t *testing.T) {
	model := newStudyModel(defaultScheduler(t).Model())
	transitions := [3][4]float64{{1, 0, 0, 0}, {1, 0, 0, 0}, {1, 0, 0, 0}}
	costs := DefaultConfig().StateRatingCosts[learningRow]
	start := fsrs.MemoryState{Stability: fsrs.SMin, Difficulty: 5}

	memory, _ := simulateSteps(model, start, fsrs.Again, &costs, &transitions, 2, func() float64 { return 0 })
	if memory.Stability < fsrs.SMin {
		t.Errorf("stability = %v, want at least %v", memory.Stability, fsrs.SMin)
	}
}
