package fsrs

import (
	"fmt"
	"math"
)

// FSRS6Config configures an [FSRS6] model.
//
// The JSON of a v4 Parameters value can be decoded into it, and into a
// [SchedulerConfig] for the remaining fields.
type FSRS6Config struct {
	Weights FSRS6Weights `json:"Weights"`
	// EnableShortTerm selects the same-day formulas for reviews on the day of
	// the previous one. When it is false, the scheduler also ignores
	// LearningSteps and RelearningSteps, and every review schedules the card at
	// least one day ahead, or MaximumInterval if that is shorter.
	EnableShortTerm bool `json:"EnableShortTerm"`
	// NumRelearningSteps is the number of RelearningSteps of the scheduler.
	// With two or more, it lowers the limit of W[17] and W[18], so that the
	// steps do not leave a card with more stability than before the lapse.
	NumRelearningSteps int `json:"NumRelearningSteps"`
}

// DefaultFSRS6Config returns the default weights with the same-day formulas
// enabled, for a scheduler with the default steps.
func DefaultFSRS6Config() FSRS6Config {
	return FSRS6Config{
		Weights:            DefaultFSRS6Weights(),
		EnableShortTerm:    true,
		NumRelearningSteps: len(DefaultRelearningSteps()),
	}
}

// Validate checks that the weights are finite, that W[20] is positive and that
// NumRelearningSteps is not negative. It does not check the ranges that
// [NewFSRS6] clips the weights to.
func (c *FSRS6Config) Validate() error {
	if err := validateFiniteWeights(c.Weights[:]); err != nil {
		return err
	}
	if c.Weights[20] <= 0 {
		return &Error{Code: ErrCodeInvalidDecay, Message: fmt.Sprintf("fsrs: invalid weight W[20]: must be > 0, got %v", c.Weights[20])}
	}
	if c.NumRelearningSteps < 0 {
		return &Error{Code: ErrCodeInvalidSteps, Message: fmt.Sprintf("fsrs: invalid NumRelearningSteps: must be >= 0, got %d", c.NumRelearningSteps)}
	}
	return nil
}

// FSRS6 is the FSRS-6 memory model. Create it with [NewFSRS6]; the zero value
// is unusable.
type FSRS6 struct {
	config FSRS6Config
	// decay and factor shape the forgetting curve. They depend only on W[20].
	decay, factor float64
}

// NewFSRS6 creates an FSRS-6 model. It clips the weights to the ranges that the
// model supports and returns an error if the config is still invalid, or if it
// has no weights, as in a zero FSRS6Config.
func NewFSRS6(config FSRS6Config) (*FSRS6, error) {
	if config.Weights == (FSRS6Weights{}) {
		return nil, &Error{Code: ErrCodeInvalidWeightsValue, Message: "fsrs: the config has no weights; start from DefaultFSRS6Config"}
	}
	config.clip()
	if err := config.Validate(); err != nil {
		return nil, err
	}
	decay := -config.Weights[20]
	return &FSRS6{
		config: config,
		decay:  decay,
		factor: math.Pow(0.9, 1.0/decay) - 1.0,
	}, nil
}

// Config returns the configuration of the model, with the weights clipped.
func (m *FSRS6) Config() FSRS6Config {
	return m.config
}

func (m *FSRS6) checkScheduler(config *SchedulerConfig) error {
	if m == nil || m.decay == 0 {
		return &Error{Code: ErrCodeInvalidInput, Message: "fsrs: the FSRS-6 model must be created with NewFSRS6"}
	}
	// The limit of W[17] and W[18] is the same for no step and for one.
	if steps := len(config.RelearningSteps); max(steps, 1) != max(m.config.NumRelearningSteps, 1) {
		return &Error{Code: ErrCodeInvalidSteps, Message: fmt.Sprintf("fsrs: NumRelearningSteps is %d in the model, but the scheduler has %d RelearningSteps", m.config.NumRelearningSteps, steps)}
	}
	return nil
}

func (m *FSRS6) longTermOnly() bool {
	return !m.config.EnableShortTerm
}

// ForgettingCurve implements [Model].
func (m *FSRS6) ForgettingCurve(state MemoryState, elapsedDays float64) float64 {
	return math.Pow(1+m.factor*elapsedDays/constrainStability(state.Stability), m.decay)
}

// NextInterval implements [Model].
func (m *FSRS6) NextInterval(state MemoryState, desiredRetention float64) float64 {
	return constrainStability(state.Stability) / m.factor * (math.Pow(desiredRetention, 1/m.decay) - 1)
}

// Step implements [Model].
func (m *FSRS6) Step(state *MemoryState, elapsedDays float64, rating Rating) MemoryState {
	if rating < Again || rating > Easy {
		return MemoryState{}
	}
	if isNewMemory(state) {
		return m.stepAfter(nil, 0, 0, rating)
	}
	elapsedDays = max(elapsedDays, 0)
	return m.stepAfter(state, elapsedDays, m.ForgettingCurve(*state, elapsedDays), rating)
}

func (m *FSRS6) stepAfter(state *MemoryState, elapsedDays, retrievability float64, rating Rating) MemoryState {
	if isNewMemory(state) {
		return MemoryState{
			Stability:  m.initStability(rating),
			Difficulty: constrainDifficulty(m.initDifficulty(rating)),
		}
	}
	next := MemoryState{Difficulty: m.nextDifficulty(state.Difficulty, rating)}
	switch {
	case elapsedDays == 0 && m.config.EnableShortTerm:
		next.Stability = m.shortTermStability(state.Stability, rating)
	case rating == Again:
		next.Stability = m.nextForgetStability(state.Difficulty, state.Stability, retrievability)
	default:
		next.Stability = m.nextRecallStability(state.Difficulty, state.Stability, retrievability, rating)
	}
	return next
}

func isNewMemory(state *MemoryState) bool {
	return state == nil || state.Stability == 0
}

// MemoryStateFromSM2 converts SM-2 parameters (easeFactor, interval, sm2Retention)
// into an approximate FSRS MemoryState. This is useful when migrating from an
// SM-2-based scheduler to FSRS.
//
// easeFactor must be finite and > 1; interval must be finite and >= 0;
// sm2Retention must be finite and in (0, 1) exclusive.
func (m *FSRS6) MemoryStateFromSM2(easeFactor, interval, sm2Retention float64) (*MemoryState, error) {
	if !isFinite(easeFactor) || easeFactor <= 1 {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: invalid easeFactor: %v (must be finite and > 1)", easeFactor)}
	}
	if !isFinite(interval) || interval < 0 {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: invalid interval: %v (must be a finite non-negative number)", interval)}
	}
	if !isFinite(sm2Retention) || sm2Retention <= 0 || sm2Retention >= 1 {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: invalid sm2Retention: %v (must be finite and in (0, 1))", sm2Retention)}
	}

	stability := math.Max(interval, SMin) * m.factor / (math.Pow(sm2Retention, 1/m.decay) - 1)

	w8 := m.config.Weights[8]
	w9 := m.config.Weights[9]
	w10 := m.config.Weights[10]

	difficulty := 11 - (easeFactor-1)/
		(math.Exp(w8)*math.Pow(stability, -w9)*math.Expm1((1-sm2Retention)*w10))

	if !isFinite(stability) || !isFinite(difficulty) {
		return nil, &Error{Code: ErrCodeInvalidInput, Message: fmt.Sprintf("fsrs: computed memory state is not finite (stability=%v, difficulty=%v)", stability, difficulty)}
	}

	return &MemoryState{
		Stability:  constrainStability(stability),
		Difficulty: constrainDifficulty(difficulty),
	}, nil
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(v, hi))
}

// clip limits the weights to the ranges that the model supports.
func (c *FSRS6Config) clip() {
	const initSMax = 100.0
	const initSMin = 0.001

	w17W18Ceiling := 2.0
	if c.NumRelearningSteps > 1 {
		w11 := clamp(c.Weights[11], 0.001, 5.0)
		w13 := clamp(c.Weights[13], 0.001, 0.9)
		w14 := clamp(c.Weights[14], 0.0, 4.0)
		value := -(math.Log(w11) +
			math.Log(math.Pow(2.0, w13)-1.0) +
			w14*0.3) /
			float64(c.NumRelearningSteps)
		w17W18Ceiling = clamp(math.Sqrt(math.Max(value, 0)), 0.01, 2.0)
	}

	w19Min := 0.0
	if c.EnableShortTerm {
		w19Min = 0.01
	}

	clampRanges := [21][2]float64{
		{initSMin, initSMax}, {initSMin, initSMax}, {initSMin, initSMax}, {initSMin, initSMax},
		{1.0, 10.0},
		{0.001, 4.0}, {0.001, 4.0},
		{0.001, 0.75},
		{0.0, 4.5},
		{0.0, 0.8},
		{0.001, 3.5},
		{0.001, 5.0},
		{0.001, 0.25},
		{0.001, 0.9},
		{0.0, 4.0},
		{0.0, 1.0},
		{1.0, 6.0},
		{0.0, w17W18Ceiling}, {0.0, w17W18Ceiling},
		{w19Min, 0.8},
		{0.1, 0.8},
	}

	for i := range c.Weights {
		c.Weights[i] = clamp(c.Weights[i], clampRanges[i][0], clampRanges[i][1])
	}
}
