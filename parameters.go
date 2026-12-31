package fsrs

// Parameters holds the FSRS scheduler configuration: retention target,
// interval limits, weights, fuzz and short-term settings, and learning steps.
type Parameters struct {
	RequestRetention float64 `json:"RequestRetention"`
	// MaximumInterval is the maximum interval in days that the scheduler
	// assigns to a card through [FSRS.Next] and [FSRS.Repeat], applied after
	// the ordering adjustments. For Review outcomes, ScheduledDays keeps a
	// one-day minimum even when this value is below one day, while Due is
	// clamped to at most this many days from now. Explicit LearningSteps and
	// RelearningSteps are applied as configured and ignore this value.
	// Intervals returned by [Parameters.NextState] and [Parameters.NextStates]
	// are raw and are also not capped.
	//
	// The value must be in the range (0, 36500]; 36500 is the hard upper
	// bound. Values outside this range are rejected by [Parameters.Validate],
	// and [NewFSRS] then replaces all parameters with [DefaultParam].
	MaximumInterval float64 `json:"MaximumInterval"`
	W               Weights `json:"Weights"`
	Decay           float64 `json:"Decay"`
	Factor          float64 `json:"Factor"`
	EnableShortTerm bool    `json:"EnableShortTerm"`
	EnableFuzz      bool    `json:"EnableFuzz"`
	// LearningSteps are the learning step delays in minutes. Only used when
	// EnableShortTerm is true. A step of 1440 minutes or more graduates the
	// card to Review and is not capped by MaximumInterval.
	LearningSteps []float64 `json:"LearningSteps"`
	// RelearningSteps are the relearning step delays in minutes. Only used
	// when EnableShortTerm is true. Steps of 1440 minutes or more are not
	// capped by MaximumInterval.
	RelearningSteps []float64 `json:"RelearningSteps"`
}

// DefaultParam returns a Parameters value initialized with sensible defaults:
// retention 0.9, max interval 36500, default weights, and short-term enabled.
func DefaultParam() Parameters {
	w := DefaultWeights()
	p := Parameters{
		RequestRetention: 0.9,
		MaximumInterval:  36500,
		W:                w,
		EnableShortTerm:  true,
		EnableFuzz:       false,
		LearningSteps:    DefaultLearningSteps(),
		RelearningSteps:  DefaultRelearningSteps(),
	}
	p.Decay, p.Factor = p.decayAndFactor()
	return p
}

// Validate checks that all parameters are within valid ranges. It verifies:
// weights are finite and W[20] > 0, RequestRetention is in (0, 1],
// MaximumInterval is in (0, 36500], and LearningSteps/RelearningSteps
// contain only finite non-negative values.
func (p *Parameters) Validate() error {
	config := p.modelConfig()
	if err := config.Validate(); err != nil {
		return err
	}

	policy := p.schedulerConfig()
	return policy.Validate()
}

// model returns the memory model of the parameters. Unlike [NewFSRS6], it uses
// the weights as they are, apart from the fallback for an invalid decay.
func (p *Parameters) model() FSRS6 {
	decay, factor := p.decayAndFactor()
	return FSRS6{config: p.modelConfig(), decay: decay, factor: factor}
}

func (p *Parameters) modelConfig() FSRS6Config {
	return FSRS6Config{
		Weights:            FSRS6Weights(p.W),
		EnableShortTerm:    p.EnableShortTerm,
		NumRelearningSteps: len(p.RelearningSteps),
	}
}

func clipParameters(p *Parameters) {
	config := p.modelConfig()
	config.clip()
	p.W = Weights(config.Weights)
}

// ForgettingCurve computes the retrievability (probability of recall) given
// the elapsed days since the last review and the card's stability.
func (p *Parameters) ForgettingCurve(elapsedDays float64, stability float64) float64 {
	m := p.model()
	return m.ForgettingCurve(MemoryState{Stability: stability}, elapsedDays)
}

// NextState is [Scheduler.NextState].
func (p *Parameters) NextState(current *MemoryState, desiredRetention float64, daysElapsed uint64, grade Rating) ItemState {
	return p.scheduler().NextState(current, desiredRetention, daysElapsed, grade)
}

// NextStates is [Scheduler.NextStates].
func (p *Parameters) NextStates(current *MemoryState, desiredRetention float64, daysElapsed uint64) NextStates {
	return p.scheduler().NextStates(current, desiredRetention, daysElapsed)
}

// ApplyFuzz is [Scheduler.ApplyFuzz].
func (p *Parameters) ApplyFuzz(interval float64, elapsedDays float64, enableFuzz bool) float64 {
	return p.scheduler().ApplyFuzz(interval, elapsedDays, enableFuzz)
}
