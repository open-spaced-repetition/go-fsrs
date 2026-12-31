package fsrs

import (
	"fmt"
	"math"
	"slices"
	"time"
)

// DefaultLearningSteps returns the default learning step delays in minutes: {1, 10}.
func DefaultLearningSteps() []float64 {
	return []float64{1, 10}
}

// DefaultRelearningSteps returns the default relearning step delay in minutes: {10}.
func DefaultRelearningSteps() []float64 {
	return []float64{10}
}

// SchedulerConfig holds the scheduling policy of a [Scheduler]: everything that
// does not depend on the memory model.
//
// The JSON of a v4 Parameters value can be decoded into it.
type SchedulerConfig struct {
	// RequestRetention is the probability of recall, in (0, 1], at which a
	// card becomes due.
	RequestRetention float64 `json:"RequestRetention"`
	// MaximumInterval is the maximum interval in days that the scheduler
	// assigns to a card through [Scheduler.Next] and [Scheduler.Repeat],
	// applied after the ordering adjustments. For Review outcomes,
	// ScheduledDays keeps a one-day minimum even when this value is below one
	// day, while Due is clamped to at most this many days from now. Explicit
	// LearningSteps and RelearningSteps are applied as configured and ignore
	// this value. Intervals returned by [Scheduler.NextState],
	// [Scheduler.NextStates] and [Model] are raw and are also not capped.
	//
	// The value must be in the range (0, 36500].
	MaximumInterval float64 `json:"MaximumInterval"`
	// EnableFuzz spreads the reviews of 2.5 days or more over nearby days.
	EnableFuzz bool `json:"EnableFuzz"`
	// LearningSteps are the learning step delays in minutes. A step of 1440
	// minutes or more graduates the card to Review and is not capped by
	// MaximumInterval. An FSRS-6 model without EnableShortTerm ignores them.
	LearningSteps []float64 `json:"LearningSteps"`
	// RelearningSteps are the relearning step delays in minutes. Steps of 1440
	// minutes or more are not capped by MaximumInterval. An FSRS-6 model
	// without EnableShortTerm ignores them, but its NumRelearningSteps must
	// match their number when either is above one.
	RelearningSteps []float64 `json:"RelearningSteps"`
}

// DefaultSchedulerConfig returns the default policy: retention 0.9, max
// interval 36500, no fuzz, and the default learning and relearning steps.
func DefaultSchedulerConfig() SchedulerConfig {
	return SchedulerConfig{
		RequestRetention: 0.9,
		MaximumInterval:  36500,
		LearningSteps:    DefaultLearningSteps(),
		RelearningSteps:  DefaultRelearningSteps(),
	}
}

// Validate checks that RequestRetention is in (0, 1], MaximumInterval is in
// (0, 36500], and LearningSteps and RelearningSteps contain only finite
// non-negative values.
func (c *SchedulerConfig) Validate() error {
	if !isFinite(c.RequestRetention) || c.RequestRetention <= 0 || c.RequestRetention > 1 {
		return &Error{Code: ErrCodeInvalidRetention, Message: fmt.Sprintf("fsrs: invalid RequestRetention: must be in (0, 1], got %v", c.RequestRetention)}
	}
	if !isFinite(c.MaximumInterval) || c.MaximumInterval <= 0 || c.MaximumInterval > 36500 {
		return &Error{Code: ErrCodeInvalidMaxInterval, Message: fmt.Sprintf("fsrs: invalid MaximumInterval: must be in (0, 36500], got %v", c.MaximumInterval)}
	}
	if err := validateSteps("LearningSteps", c.LearningSteps); err != nil {
		return err
	}
	return validateSteps("RelearningSteps", c.RelearningSteps)
}

func validateSteps(name string, steps []float64) error {
	for i, step := range steps {
		if !isFinite(step) || step < 0 {
			return &Error{Code: ErrCodeInvalidSteps, Message: fmt.Sprintf("fsrs: invalid %s[%d]: must be finite and >= 0, got %v", name, i, step)}
		}
	}
	return nil
}

// Scheduler decides when cards are due. It walks a [Card] through its states
// with the memory predicted by a [Model]. Create it with [NewScheduler]; the
// zero value is unusable. A Scheduler is immutable and safe for concurrent use.
type Scheduler struct {
	model  Model
	config SchedulerConfig
}

// NewScheduler creates a scheduler for a model. It returns an error if the
// config is invalid or does not fit the model.
func NewScheduler(model Model, config SchedulerConfig) (*Scheduler, error) {
	if model == nil {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: "fsrs: the scheduler needs a model"}
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if err := model.checkScheduler(&config); err != nil {
		return nil, err
	}
	return &Scheduler{model: model, config: config.clone()}, nil
}

// clone copies the steps, so that the caller cannot change a scheduler.
func (c SchedulerConfig) clone() SchedulerConfig {
	c.LearningSteps = slices.Clone(c.LearningSteps)
	c.RelearningSteps = slices.Clone(c.RelearningSteps)
	return c
}

// Model returns the memory model of the scheduler.
func (s *Scheduler) Model() Model {
	return s.model
}

// Config returns a copy of the configuration of the scheduler.
func (s *Scheduler) Config() SchedulerConfig {
	return s.config.clone()
}

// Repeat previews the scheduling result for all four ratings (Again, Hard, Good, Easy)
// without modifying any card state. Returns a RecordLog keyed by Rating.
// Returns an error if the card or computed results are invalid.
func (s *Scheduler) Repeat(card Card, now time.Time) (RecordLog, error) {
	if err := validateCard(card, now); err != nil {
		return RecordLog{}, err
	}
	log := s.newReview(card, now).preview()
	for _, rating := range []Rating{Again, Hard, Good, Easy} {
		if err := validateResult(log[rating].Card); err != nil {
			return RecordLog{}, err
		}
	}
	return log, nil
}

// Next applies a single review with the given grade and returns the updated card
// and its review log. Returns an error if the grade, card, or computed result is invalid.
func (s *Scheduler) Next(card Card, now time.Time, grade Rating) (SchedulingInfo, error) {
	if err := validateRating(grade); err != nil {
		return SchedulingInfo{}, err
	}
	if err := validateCard(card, now); err != nil {
		return SchedulingInfo{}, err
	}
	info := s.newReview(card, now).rate(grade)
	if err := validateResult(info.Card); err != nil {
		return SchedulingInfo{}, err
	}
	return info, nil
}

// Retrievability returns the current retrievability (probability of recall) for
// the given card at the specified time. Returns 0 for New cards or cards with no
// LastReview. Returns an error if the card state is invalid or stability is
// non-finite or below SMin.
func (s *Scheduler) Retrievability(card Card, now time.Time) (float64, error) {
	if card.State == New || card.LastReview.IsZero() {
		return 0, nil
	}
	if !isValidState(card.State) {
		return 0, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: invalid card state: %d", card.State)}
	}
	if !isFinite(card.Stability) || card.Stability < SMin {
		return 0, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: invalid stability for retrievability calculation: %v (minimum %v)", card.Stability, SMin)}
	}
	elapsedDays := math.Max(0, dateDiffRaw(card.LastReview, now))
	return s.model.ForgettingCurve(memoryOf(&card), elapsedDays), nil
}
