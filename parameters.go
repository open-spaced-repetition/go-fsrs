package fsrs

import (
	"fmt"
	"math"
)

// DefaultLearningSteps returns the default learning step delays in minutes: {1, 10}.
func DefaultLearningSteps() []float64 {
	return []float64{1, 10}
}

// DefaultRelearningSteps returns the default relearning step delay in minutes: {10}.
func DefaultRelearningSteps() []float64 {
	return []float64{10}
}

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
	// seed is populated internally by the Scheduler before fuzz is applied.
	// When calling [Parameters.ApplyFuzz] directly without going through a
	// Scheduler (e.g. [FSRS.Repeat] or [FSRS.Next]), seed will be empty,
	// producing deterministic but predictable fuzz output. To avoid this,
	// always use the Scheduler-based APIs.
	seed string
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
	for i, w := range p.W {
		if math.IsNaN(w) || math.IsInf(w, 0) {
			return &Error{Code: ErrCodeInvalidWeightsValue, Message: fmt.Sprintf("fsrs: invalid weight W[%d]: must be finite", i)}
		}
	}

	if p.W[20] <= 0 {
		return &Error{Code: ErrCodeInvalidDecay, Message: fmt.Sprintf("fsrs: invalid weight W[20]: must be > 0, got %v", p.W[20])}
	}

	if math.IsNaN(p.RequestRetention) || math.IsInf(p.RequestRetention, 0) ||
		p.RequestRetention <= 0 || p.RequestRetention > 1 {
		return &Error{Code: ErrCodeInvalidRetention, Message: fmt.Sprintf("fsrs: invalid RequestRetention: must be in (0, 1], got %v", p.RequestRetention)}
	}

	if math.IsNaN(p.MaximumInterval) || math.IsInf(p.MaximumInterval, 0) ||
		p.MaximumInterval <= 0 || p.MaximumInterval > 36500 {
		return &Error{Code: ErrCodeInvalidMaxInterval, Message: fmt.Sprintf("fsrs: invalid MaximumInterval: must be in (0, 36500], got %v", p.MaximumInterval)}
	}

	for i, s := range p.LearningSteps {
		if math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
			return &Error{Code: ErrCodeInvalidSteps, Message: fmt.Sprintf("fsrs: invalid LearningSteps[%d]: must be finite and >= 0, got %v", i, s)}
		}
	}

	for i, s := range p.RelearningSteps {
		if math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
			return &Error{Code: ErrCodeInvalidSteps, Message: fmt.Sprintf("fsrs: invalid RelearningSteps[%d]: must be finite and >= 0, got %v", i, s)}
		}
	}

	return nil
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(v, hi))
}

func clipParameters(p *Parameters) {
	const initSMax = 100.0
	const initSMin = 0.001

	w17W18Ceiling := 2.0
	numRelearning := len(p.RelearningSteps)
	if numRelearning > 1 {
		w11 := clamp(p.W[11], 0.001, 5.0)
		w13 := clamp(p.W[13], 0.001, 0.9)
		w14 := clamp(p.W[14], 0.0, 4.0)
		value := -(math.Log(w11) +
			math.Log(math.Pow(2.0, w13)-1.0) +
			w14*0.3) /
			float64(numRelearning)
		w17W18Ceiling = clamp(math.Sqrt(math.Max(value, 0)), 0.01, 2.0)
	}

	w19Min := 0.0
	if p.EnableShortTerm {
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

	for i := range p.W {
		p.W[i] = clamp(p.W[i], clampRanges[i][0], clampRanges[i][1])
	}
}

// ForgettingCurve computes the retrievability (probability of recall) given
// the elapsed days since the last review and the card's stability.
func (p *Parameters) ForgettingCurve(elapsedDays float64, stability float64) float64 {
	decay, factor := p.decayAndFactor()
	return forgettingCurve(elapsedDays, stability, decay, factor)
}

func forgettingCurve(elapsedDays, stability, decay, factor float64) float64 {
	return math.Pow(1+factor*elapsedDays/constrainStability(stability), decay)
}

// NextState computes the resulting memory state and interval for a single rating.
// Ratings outside [Again, Easy] return the zero ItemState.
func (p *Parameters) NextState(current *MemoryState, desiredRetention float64, daysElapsed uint64, grade Rating) ItemState {
	if grade < Again || grade > Easy {
		return ItemState{}
	}
	decay, factor := p.decayAndFactor()
	return p.nextStateInner(current, desiredRetention, float64(daysElapsed), grade, decay, factor)
}

// NextStates computes the resulting memory state and interval for all four
// ratings (Again, Hard, Good, Easy).
func (p *Parameters) NextStates(current *MemoryState, desiredRetention float64, daysElapsed uint64) NextStates {
	decay, factor := p.decayAndFactor()
	elapsed := float64(daysElapsed)
	return NextStates{
		Again: p.nextStateInner(current, desiredRetention, elapsed, Again, decay, factor),
		Hard:  p.nextStateInner(current, desiredRetention, elapsed, Hard, decay, factor),
		Good:  p.nextStateInner(current, desiredRetention, elapsed, Good, decay, factor),
		Easy:  p.nextStateInner(current, desiredRetention, elapsed, Easy, decay, factor),
	}
}

func (p *Parameters) nextStateInner(current *MemoryState, desiredRetention, elapsed float64, grade Rating, decay, factor float64) ItemState {
	var newS, newD float64

	if current == nil || current.Stability == 0 {
		newS = p.initStability(grade)
		newD = constrainDifficulty(p.initDifficulty(grade))
	} else {
		newD = p.nextDifficulty(current.Difficulty, grade)
		if elapsed == 0 && p.EnableShortTerm {
			newS = p.shortTermStability(current.Stability, grade)
		} else {
			retrievability := forgettingCurve(elapsed, current.Stability, decay, factor)
			if grade == Again {
				newS = p.nextForgetStability(current.Difficulty, current.Stability, retrievability)
			} else {
				newS = p.nextRecallStability(current.Difficulty, current.Stability, retrievability, grade)
			}
		}
	}

	newS = constrainStability(newS)
	interval := stabilityToInterval(newS, decay, factor, desiredRetention)

	return ItemState{
		Memory:   MemoryState{Stability: newS, Difficulty: newD},
		Interval: interval,
	}
}
