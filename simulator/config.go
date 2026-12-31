package simulator

import (
	"fmt"
	"math"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// Config controls a simulation run: deck and horizon sizes, daily
// limits, rating probabilities, and learning-step transition/cost tables.
//
// LearnSpan is a whole number of days; MaximumInterval and the card day
// offsets are fractional days.
//
// As in fsrs-rs, a LearnLimit or ReviewLimit of 0 allows no cards of that
// kind. Any limit of at least DeckSize has no effect; use math.MaxInt32 for no
// limit, since a saved math.MaxInt loses precision in JavaScript and does not
// load on 32-bit platforms.
//
// Config holds plain data only, so it stays comparable and can be
// marshaled to JSON. Callbacks, such as a custom review priority or rating
// cost, will be passed to the simulation functions instead of added here.
//
// The zero Config is not valid: use DefaultConfig and
// check Validate before simulating.
type Config struct {
	// DeckSize is the total number of cards in the deck, including any
	// pre-seeded cards; the rest are generated as new cards. It must be
	// positive.
	DeckSize int `json:"DeckSize"`
	// LearnSpan is the simulation horizon in whole days.
	LearnSpan int `json:"LearnSpan"`
	// MaxCostPerDay is the daily cost, in seconds, past which no further
	// new or review cards start that day. The card that crosses it still
	// counts in full. Use math.MaxFloat64 for no cap; math.Inf(1) also
	// works, but encoding/json cannot marshal it.
	MaxCostPerDay float64 `json:"MaxCostPerDay"`
	// MaximumInterval caps the interval (in days) the simulator allows. It
	// must be at least 1, the shortest interval the simulator schedules.
	// The effective cap is the smaller of this value and the core
	// SchedulerConfig.MaximumInterval, rounded down to whole days. The one-day
	// minimum takes precedence when the core value is below 1.
	MaximumInterval float64 `json:"MaximumInterval"`
	// FirstRatingProb holds the probability of each first rating
	// (Again, Hard, Good, Easy) for a new card. Entries must sum to 1
	// within 1e-3.
	FirstRatingProb [4]float64 `json:"FirstRatingProb"`
	// ReviewRatingProb holds the probability of each passing rating
	// (Hard, Good, Easy) given that the card was recalled. Entries must sum
	// to 1 within 1e-3.
	ReviewRatingProb [3]float64 `json:"ReviewRatingProb"`
	// LearnLimit caps new-card reviews per day; 0 introduces no new
	// cards and math.MaxInt32 means unlimited.
	LearnLimit int `json:"LearnLimit"`
	// ReviewLimit caps review-card reviews per day; 0 allows no reviews
	// and math.MaxInt32 means unlimited.
	ReviewLimit int `json:"ReviewLimit"`
	// NewCardsIgnoreReviewLimit exempts new cards from ReviewLimit when true.
	// Otherwise new cards only get what the day's reviews leave of it.
	NewCardsIgnoreReviewLimit bool `json:"NewCardsIgnoreReviewLimit"`
	// SuspendAfterLapses suspends a card after this many lapses; 0 disables.
	// A suspended card is not reviewed again but still counts as memorized in
	// proportion to its recall probability.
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
	// LearningStepCount is the number of Good ratings without an Again in
	// between that completes the learning steps. It is independent of the
	// number of LearningStepTransitions rows. A first rating of Good
	// counts as one step even if an Again follows, as in fsrs-rs. An Easy
	// or five further ratings in the same day also end the steps. The core
	// FSRS6Config.EnableShortTerm must be true; otherwise the steps are
	// skipped, as with a count of 0.
	LearningStepCount int `json:"LearningStepCount"`
	// RelearningStepCount is the same count for relearning steps.
	RelearningStepCount int `json:"RelearningStepCount"`
}

// DefaultConfig returns the default simulator configuration,
// mirroring fsrs-rs SimulatorConfig::default. The daily limits are
// math.MaxInt32 instead of the largest integer, which also means no limit.
func DefaultConfig() Config {
	return Config{
		DeckSize:                  10000,
		LearnSpan:                 365,
		MaxCostPerDay:             1800,
		MaximumInterval:           36500,
		FirstRatingProb:           [4]float64{0.24, 0.094, 0.495, 0.171},
		ReviewRatingProb:          [3]float64{0.224, 0.631, 0.145},
		LearnLimit:                math.MaxInt32,
		ReviewLimit:               math.MaxInt32,
		NewCardsIgnoreReviewLimit: true,
		SuspendAfterLapses:        0,
		LearningStepTransitions:   [3][4]float64{{0.3686, 0.0628, 0.5108, 0.0577}, {0.0442, 0.4553, 0.4457, 0.0549}, {0.0519, 0.047, 0.8462, 0.055}},
		RelearningStepTransitions: [3][4]float64{{0.2157, 0.0643, 0.6595, 0.0604}, {0.05, 0.4638, 0.4475, 0.0387}, {0.1057, 0.1434, 0.7266, 0.0244}},
		StateRatingCosts:          [3][4]float64{{19.58, 18.79, 13.78, 10.71}, {19.38, 17.59, 12.38, 8.94}, {16.44, 15.25, 12.32, 8.03}},
		LearningStepCount:         2,
		RelearningStepCount:       1,
	}
}

// suspends reports whether a card has reached the lapses that suspend it.
func (c *Config) suspends(card *Card) bool {
	return c.SuspendAfterLapses > 0 && card.Lapses >= uint64(c.SuspendAfterLapses)
}

const probabilitySumTolerance = 1e-3

// Validate checks that the config is within valid ranges: a positive
// DeckSize, non-negative spans/limits/step counts, finite non-negative
// rating costs, a non-negative MaxCostPerDay (which may be +Inf),
// MaximumInterval in [1, 36500], and FirstRatingProb, ReviewRatingProb, and
// the transition rows each summing to 1 within 1e-3.
// A nil config is invalid.
func (c *Config) Validate() error {
	if c == nil {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: "simulator: invalid Config: must not be nil"}
	}
	if math.IsNaN(c.MaximumInterval) || c.MaximumInterval < 1 || c.MaximumInterval > 36500 {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidMaxInterval, Message: fmt.Sprintf("simulator: invalid Config.MaximumInterval: must be in [1, 36500], got %v", c.MaximumInterval)}
	}
	if math.IsNaN(c.MaxCostPerDay) || c.MaxCostPerDay < 0 {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid Config.MaxCostPerDay: must be >= 0, got %v", c.MaxCostPerDay)}
	}
	if c.DeckSize <= 0 {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid Config.DeckSize: must be > 0, got %v", c.DeckSize)}
	}
	for _, f := range []struct {
		name  string
		value int
	}{
		{"LearnSpan", c.LearnSpan},
		{"LearnLimit", c.LearnLimit},
		{"ReviewLimit", c.ReviewLimit},
		{"SuspendAfterLapses", c.SuspendAfterLapses},
		{"LearningStepCount", c.LearningStepCount},
		{"RelearningStepCount", c.RelearningStepCount},
	} {
		if f.value < 0 {
			return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid Config.%s: must be >= 0, got %v", f.name, f.value)}
		}
	}
	if err := checkProbabilities("FirstRatingProb", c.FirstRatingProb[:]); err != nil {
		return err
	}
	if err := checkProbabilities("ReviewRatingProb", c.ReviewRatingProb[:]); err != nil {
		return err
	}
	for i := range c.LearningStepTransitions {
		if err := checkProbabilities(fmt.Sprintf("LearningStepTransitions[%d]", i), c.LearningStepTransitions[i][:]); err != nil {
			return err
		}
	}
	for i := range c.RelearningStepTransitions {
		if err := checkProbabilities(fmt.Sprintf("RelearningStepTransitions[%d]", i), c.RelearningStepTransitions[i][:]); err != nil {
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
	return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid Config.%s: must be finite and >= 0, got %v", name, got)}
}

func checkProbabilities(name string, probs []float64) error {
	sum := 0.0
	for i, p := range probs {
		if math.IsNaN(p) || math.IsInf(p, 0) || p < 0 {
			return invalidField(fmt.Sprintf("%s[%d]", name, i), p)
		}
		sum += p
	}
	if math.Abs(sum-1) > probabilitySumTolerance {
		return &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: invalid Config.%s: probabilities must sum to 1, got %v", name, sum)}
	}
	return nil
}
