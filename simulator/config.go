package simulator

import (
	"fmt"
	"math"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// SimulatorConfig controls a simulation run: deck and horizon sizes, daily
// limits, rating probabilities, and learning-step transition/cost tables.
//
// LearnSpan is a whole number of days; MaximumInterval and the card day
// offsets are fractional days.
//
// A limit of 0 disables it (unlimited): LearnLimit, ReviewLimit, and
// SuspendAfterLapses.
//
// The zero SimulatorConfig is not valid: use DefaultSimulatorConfig and
// check Validate before simulating.
type SimulatorConfig struct {
	// DeckSize is the number of new cards introduced over the simulation.
	DeckSize int `json:"DeckSize"`
	// LearnSpan is the simulation horizon in whole days.
	LearnSpan int `json:"LearnSpan"`
	// MaxCostPerDay caps the total review cost charged to a single day,
	// in seconds.
	MaxCostPerDay float64 `json:"MaxCostPerDay"`
	// MaximumInterval caps the interval (in days) the simulator allows.
	// The effective cap is the smaller of this value and the core
	// Parameters.MaximumInterval (applied by the simulation loop,
	// follow-up change).
	MaximumInterval float64 `json:"MaximumInterval"`
	// FirstRatingProb holds the probability of each first rating
	// (Again, Hard, Good, Easy) for a new card. Entries must sum to 1
	// within 1e-3.
	FirstRatingProb [4]float64 `json:"FirstRatingProb"`
	// ReviewRatingProb holds the review rating probabilities that the
	// simulation loop (follow-up change) will use. Entries must be finite
	// and non-negative; their exact conditioning is pinned with the loop.
	ReviewRatingProb [3]float64 `json:"ReviewRatingProb"`
	// LearnLimit caps new-card reviews per day; 0 means unlimited.
	LearnLimit int `json:"LearnLimit"`
	// ReviewLimit caps review-card reviews per day; 0 means unlimited.
	ReviewLimit int `json:"ReviewLimit"`
	// NewCardsIgnoreReviewLimit exempts new cards from ReviewLimit when true.
	NewCardsIgnoreReviewLimit bool `json:"NewCardsIgnoreReviewLimit"`
	// SuspendAfterLapses suspends a card after this many lapses; 0 disables.
	SuspendAfterLapses int `json:"SuspendAfterLapses"`
	// LearningStepTransitions[row][rating-1] is the probability of the next
	// rating given the previous rating. The row is the previous rating
	// minus 1 (0=Again, 1=Hard, 2=Good; Easy samples no next rating).
	// Each row must sum to 1 within 1e-3.
	LearningStepTransitions [3][4]float64 `json:"LearningStepTransitions"`
	// RelearningStepTransitions is the same previous-rating table for
	// relearning steps.
	RelearningStepTransitions [3][4]float64 `json:"RelearningStepTransitions"`
	// StateRatingCosts[row][rating-1] is the mean review cost in seconds
	// for that rating. Rows are 0=Learning, 1=Review, 2=Relearning; the
	// row is not int(fsrs.State) (New has no row).
	StateRatingCosts [3][4]float64 `json:"StateRatingCosts"`
	// LearningStepCount bounds short-term learning-loop iterations; it does
	// not select or truncate LearningStepTransitions rows.
	LearningStepCount int `json:"LearningStepCount"`
	// RelearningStepCount bounds short-term relearning-loop iterations; it
	// does not select or truncate RelearningStepTransitions rows.
	RelearningStepCount int `json:"RelearningStepCount"`
}

// DefaultSimulatorConfig returns the default simulator configuration,
// mirroring fsrs-rs SimulatorConfig::default.
func DefaultSimulatorConfig() SimulatorConfig {
	return SimulatorConfig{
		DeckSize:                  10000,
		LearnSpan:                 365,
		MaxCostPerDay:             1800,
		MaximumInterval:           36500,
		FirstRatingProb:           [4]float64{0.24, 0.094, 0.495, 0.171},
		ReviewRatingProb:          [3]float64{0.224, 0.631, 0.145},
		LearnLimit:                0,
		ReviewLimit:               0,
		NewCardsIgnoreReviewLimit: true,
		SuspendAfterLapses:        0,
		LearningStepTransitions:   [3][4]float64{{0.3686, 0.0628, 0.5108, 0.0577}, {0.0442, 0.4553, 0.4457, 0.0549}, {0.0519, 0.047, 0.8462, 0.055}},
		RelearningStepTransitions: [3][4]float64{{0.2157, 0.0643, 0.6595, 0.0604}, {0.05, 0.4638, 0.4475, 0.0387}, {0.1057, 0.1434, 0.7266, 0.0244}},
		StateRatingCosts:          [3][4]float64{{19.58, 18.79, 13.78, 10.71}, {19.38, 17.59, 12.38, 8.94}, {16.44, 15.25, 12.32, 8.03}},
		LearningStepCount:         2,
		RelearningStepCount:       1,
	}
}

const probabilitySumTolerance = 1e-3

// Validate checks that the config is within valid ranges: finite values,
// non-negative sizes/limits/costs, step counts in [0, 3], MaximumInterval
// in (0, 36500], FirstRatingProb and the transition rows summing to 1
// within 1e-3, and ReviewRatingProb entries finite and non-negative with
// no sum constraint (its conditioning is pinned with the simulation loop).
// A nil config is invalid.
func (c *SimulatorConfig) Validate() error {
	if c == nil {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: "simulator: invalid SimulatorConfig: must not be nil"}
	}
	if math.IsNaN(c.MaximumInterval) || math.IsInf(c.MaximumInterval, 0) || c.MaximumInterval <= 0 || c.MaximumInterval > 36500 {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidMaxInterval, Message: fmt.Sprintf("simulator: invalid SimulatorConfig.MaximumInterval: must be in (0, 36500], got %v", c.MaximumInterval)}
	}
	if math.IsNaN(c.MaxCostPerDay) || math.IsInf(c.MaxCostPerDay, 0) || c.MaxCostPerDay < 0 {
		return invalidField("MaxCostPerDay", c.MaxCostPerDay)
	}
	for _, f := range []struct {
		name  string
		value int
	}{
		{"DeckSize", c.DeckSize},
		{"LearnSpan", c.LearnSpan},
		{"LearnLimit", c.LearnLimit},
		{"ReviewLimit", c.ReviewLimit},
		{"SuspendAfterLapses", c.SuspendAfterLapses},
	} {
		if f.value < 0 {
			return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid SimulatorConfig.%s: must be >= 0, got %v", f.name, f.value)}
		}
	}
	for _, f := range []struct {
		name  string
		value int
	}{
		{"LearningStepCount", c.LearningStepCount},
		{"RelearningStepCount", c.RelearningStepCount},
	} {
		if f.value < 0 || f.value > 3 {
			return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid SimulatorConfig.%s: must be in [0, 3], got %v", f.name, f.value)}
		}
	}
	if err := checkProbabilities("FirstRatingProb", c.FirstRatingProb[:], true); err != nil {
		return err
	}
	if err := checkProbabilities("ReviewRatingProb", c.ReviewRatingProb[:], false); err != nil {
		return err
	}
	for i := range c.LearningStepTransitions {
		if err := checkProbabilities(fmt.Sprintf("LearningStepTransitions[%d]", i), c.LearningStepTransitions[i][:], true); err != nil {
			return err
		}
	}
	for i := range c.RelearningStepTransitions {
		if err := checkProbabilities(fmt.Sprintf("RelearningStepTransitions[%d]", i), c.RelearningStepTransitions[i][:], true); err != nil {
			return err
		}
	}
	for i := range c.StateRatingCosts {
		for j, v := range c.StateRatingCosts[i] {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				return invalidField(fmt.Sprintf("StateRatingCosts[%d][%d]", i, j), v)
			}
		}
	}
	return nil
}

func invalidField(name string, got float64) error {
	return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid SimulatorConfig.%s: must be finite and >= 0, got %v", name, got)}
}

func checkProbabilities(name string, probs []float64, mustSumToOne bool) error {
	sum := 0.0
	for i, p := range probs {
		if math.IsNaN(p) || math.IsInf(p, 0) || p < 0 {
			return invalidField(fmt.Sprintf("%s[%d]", name, i), p)
		}
		sum += p
	}
	if mustSumToOne && math.Abs(sum-1) > probabilitySumTolerance {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid SimulatorConfig.%s: probabilities must sum to 1, got %v", name, sum)}
	}
	return nil
}
