package optimizer

import (
	"fmt"
	"math"
	"slices"
)

// Model represents the FSRS model with trainable parameters
type Model struct {
	W               [NumParams]float64
	EnableShortTerm bool
}

// NewModel creates a new model with the given parameters
func NewModel(params [NumParams]float64) *Model {
	return &Model{W: params, EnableShortTerm: true}
}

// NewModelFromSlice creates a new model from a slice of parameters
func NewModelFromSlice(params []float64) *Model {
	if len(params) != NumParams {
		panic(fmt.Sprintf("optimizer: NewModelFromSlice requires %d parameters, got %d", NumParams, len(params)))
	}
	m := &Model{EnableShortTerm: true}
	copy(m.W[:], params)
	return m
}

// NewDefaultModel creates a model with default parameters
func NewDefaultModel() *Model {
	return NewModel(defaultParameters)
}

// Parameters returns the model parameters as a slice
func (m *Model) Parameters() []float64 {
	result := make([]float64, NumParams)
	copy(result, m.W[:])
	return result
}

// SetParameters sets all parameters from a slice
func (m *Model) SetParameters(params []float64) {
	if len(params) != NumParams {
		panic(fmt.Sprintf("optimizer: SetParameters requires %d parameters, got %d", NumParams, len(params)))
	}
	copy(m.W[:], params)
}

// PowerForgettingCurve calculates retrievability R given time t and stability s
// R = (1 + factor * t/s)^decay
//
// The result uses the package's approximate Exp/Log evaluation (see the
// package documentation on numerical accuracy).
func (m *Model) PowerForgettingCurve(t, s float64) float64 {
	p := newRuntimeParams(m.W, m.EnableShortTerm)
	return curveForward(&p, t, s).retrievability
}

// InitStability returns initial stability for a rating (1-4)
func (m *Model) InitStability(rating int) float64 {
	if rating < 1 || rating > 4 {
		rating = 3 // Default to Good
	}
	return Clamp(math.Max(m.W[rating-1], 0.1), SMin, SMax)
}

// InitDifficulty returns initial difficulty for a rating (1-4)
// D0 = W[4] - exp(W[5] * (rating-1)) + 1
//
// InitDifficulty uses the package's approximate Exp evaluation (see the
// package documentation on numerical accuracy).
func (m *Model) InitDifficulty(rating int) float64 {
	if rating < 1 || rating > 4 {
		rating = 3 // Default to Good, matching InitStability.
	}
	return Clamp(initialDifficultyRaw(&m.W, rating), DMin, DMax)
}

func initialDifficultyRaw(w *[NumParams]float64, rating int) float64 {
	return w[4] - expApprox(w[5]*float64(rating-1)) + 1
}

func zeroShortTermWeights(params []float64) {
	if len(params) < 20 {
		return
	}
	params[17] = 0
	params[18] = 0
	params[19] = 0
}

// Step performs one step of the memory state update.
//
// Step uses the package's approximate Exp/Log evaluation (see the package
// documentation on numerical accuracy).
func (m *Model) Step(deltaT float64, rating int, state MemoryState, isFirst bool) MemoryState {
	nth := 1
	if isFirst {
		nth = 0
	}
	p := newRuntimeParams(m.W, m.EnableShortTerm)
	next, _ := stepForward(&p, state, deltaT, rating, nth)
	return next
}

// Forward processes a complete review sequence and returns the final memory state
func (m *Model) Forward(item FSRSItem) MemoryState {
	p := newRuntimeParams(m.W, m.EnableShortTerm)
	return forwardWithParams(&p, item)
}

func forwardWithParams(p *runtimeParams, item FSRSItem) MemoryState {
	state := MemoryState{}

	for i, review := range item.Reviews {
		state, _ = stepForward(p, state, float64(review.DeltaT), int(review.Rating), i)
	}

	return state
}

// ForwardBatch processes multiple items and returns their final states
func (m *Model) ForwardBatch(items []WeightedFSRSItem) []MemoryState {
	p := newRuntimeParams(m.W, m.EnableShortTerm)
	states := make([]MemoryState, len(items))
	for i, item := range items {
		states[i] = forwardWithParams(&p, item.Item)
	}
	return states
}

// PredictRetrievability predicts the retrievability for each item
// Returns the predicted retrievability at the time of the last review
func (m *Model) PredictRetrievability(item FSRSItem) float64 {
	p := newRuntimeParams(m.W, m.EnableShortTerm)
	return predictRetrievability(&p, item)
}

func predictRetrievability(p *runtimeParams, item FSRSItem) float64 {
	predictor := prefixPredictor{p: p}
	return predictor.predict(item)
}

// prefixPredictor predicts a run of items, continuing from the previous
// item's memory state when its history is a prefix of the next one. Items
// grouped by card in review order (see GroupRevlogByCard) then cost one step
// each instead of a full replay. Any other order replays from the start, so
// predictions never depend on item order.
type prefixPredictor struct {
	p       *runtimeParams
	history []FSRSReview // reviews already applied to state
	state   MemoryState
}

func (pp *prefixPredictor) predict(item FSRSItem) float64 {
	if len(item.Reviews) < 2 {
		return 0
	}

	last := len(item.Reviews) - 1
	history := item.Reviews[:last]
	done := len(pp.history)
	if done > last || !slices.Equal(pp.history, history[:done]) {
		done = 0
		pp.state = MemoryState{}
	}
	for i := done; i < last; i++ {
		review := history[i]
		pp.state, _ = stepForward(pp.p, pp.state, float64(review.DeltaT), int(review.Rating), i)
	}
	pp.history = history

	if pp.state.Stability == 0 {
		return 0
	}
	return curveForward(pp.p, float64(item.Reviews[last].DeltaT), pp.state.Stability).retrievability
}

// PredictRetrievabilityBatch predicts retrievability for multiple items
func (m *Model) PredictRetrievabilityBatch(items []WeightedFSRSItem) []float64 {
	p := newRuntimeParams(m.W, m.EnableShortTerm)
	predictor := prefixPredictor{p: &p}
	predictions := make([]float64, len(items))
	for i, item := range items {
		predictions[i] = predictor.predict(item.Item)
	}
	return predictions
}

// ClipParameters clips all parameters to valid ranges
// Bounds follow the fsrs-rs reference implementation
func ClipParameters(w []float64, numRelearningSteps int, enableShortTerm bool) []float64 {
	result := make([]float64, len(w))
	copy(result, w)
	clipParametersInPlace(result, numRelearningSteps, enableShortTerm)
	return result
}

func clipParametersInPlace(result []float64, numRelearningSteps int, enableShortTerm bool) {
	// Slices shorter than NumParams are left unclipped: parameterBounds
	// indexes fixed positions. Longer slices clip only the first
	// NumParams entries; any tail is left unchanged.
	if len(result) < NumParams {
		return
	}

	bounds := parameterBounds(result, numRelearningSteps, enableShortTerm)
	for i := 0; i < NumParams; i++ {
		result[i] = Clamp(result[i], bounds[i][0], bounds[i][1])
	}

	// Ensure S0 ordering after the individual bounds.
	for i := 1; i < 4; i++ {
		if result[i] < result[i-1] {
			result[i] = result[i-1]
		}
	}
}

// parameterBounds returns the FSRS-6 clipping ranges. W17/W18 depend on the
// number of relearning steps, and W19 has a non-zero floor only when short-term
// scheduling is enabled.
func parameterBounds(w []float64, numRelearningSteps int, enableShortTerm bool) [NumParams][2]float64 {
	w17w18Ceiling := 2.0
	if numRelearningSteps > 1 {
		w11 := Clamp(w[11], 0.001, 5.0)
		w13 := Clamp(w[13], 0.001, 0.9)
		w14 := Clamp(w[14], 0.0, 4.0)
		pls := math.Log(w11) + math.Log(math.Pow(2, w13)-1) + w14*0.3
		ceiling := math.Sqrt(math.Max(-pls/float64(numRelearningSteps), 0))
		w17w18Ceiling = Clamp(ceiling, 0.01, 2.0)
	}

	w19Min := 0.0
	if enableShortTerm {
		w19Min = 0.01
	}

	return [NumParams][2]float64{
		{SMin, InitSMax}, {SMin, InitSMax}, {SMin, InitSMax}, {SMin, InitSMax},
		{DMin, DMax},
		{0.001, 4.0}, {0.001, 4.0}, {0.001, 0.75},
		{0.0, 4.5}, {0.0, 0.8}, {0.001, 3.5},
		{0.001, 5.0}, {0.001, 0.25}, {0.001, 0.9}, {0.0, 4.0},
		{0.0, 1.0}, {1.0, 6.0},
		{0.0, w17w18Ceiling}, {0.0, w17w18Ceiling}, {w19Min, 0.8},
		{0.1, 0.8},
	}
}
