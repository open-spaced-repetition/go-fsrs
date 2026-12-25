package optimizer

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Helper function to check approximate equality
func approxEqual(a, b, tolerance float64) bool {
	return math.Abs(a-b) < tolerance
}

func TestFSRSItem(t *testing.T) {
	item := FSRSItem{
		Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 3, DeltaT: 3},
			{Rating: 2, DeltaT: 7},
		},
	}

	t.Run("History", func(t *testing.T) {
		history := item.History()
		want := []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 3}}
		if len(history) != len(want) {
			t.Fatalf("Expected history length %d, got %d", len(want), len(history))
		}
		for i := range want {
			if history[i] != want[i] {
				t.Errorf("history[%d] = %+v, want %+v", i, history[i], want[i])
			}
		}
	})

	t.Run("Current", func(t *testing.T) {
		current := item.Current()
		if current == nil {
			t.Fatal("Expected current to not be nil")
		}
		if current.Rating != 2 || current.DeltaT != 7 {
			t.Errorf("Expected Rating=2, DeltaT=7, got Rating=%d, DeltaT=%d", current.Rating, current.DeltaT)
		}
	})

	t.Run("LongTermReviewCount", func(t *testing.T) {
		count := item.LongTermReviewCount()
		if count != 3 {
			t.Errorf("Expected 3 long-term reviews, got %d", count)
		}
	})

	t.Run("FirstLongTermReview", func(t *testing.T) {
		first := item.FirstLongTermReview()
		if first == nil {
			t.Fatal("Expected first long-term review to not be nil")
		}
		if first.DeltaT != 1 {
			t.Errorf("Expected DeltaT=1, got %d", first.DeltaT)
		}
	})

	t.Run("EmptyAndSingle", func(t *testing.T) {
		empty := FSRSItem{}
		if empty.Current() != nil {
			t.Errorf("empty Current = %+v, want nil", empty.Current())
		}
		if empty.History() != nil {
			t.Errorf("empty History = %v, want nil", empty.History())
		}

		single := FSRSItem{Reviews: []FSRSReview{{Rating: 4, DeltaT: 3}}}
		if single.History() != nil {
			t.Errorf("single History = %v, want nil", single.History())
		}
		if current := single.Current(); current == nil || current.Rating != 4 || current.DeltaT != 3 {
			t.Errorf("single Current = %+v, want rating 4 delta 3", current)
		}
		if first := single.FirstLongTermReview(); first == nil || first.DeltaT != 3 {
			t.Errorf("single FirstLongTermReview = %+v, want DeltaT 3 at index 0", first)
		}
	})
}

func TestDefaultParameters(t *testing.T) {
	if NumParams != 21 {
		t.Fatalf("NumParams = %d, want 21", NumParams)
	}
	want := [NumParams]float64{
		0.212, 1.2931, 2.3065, 8.2956,
		6.4133, 0.8334, 3.0194, 0.001,
		1.8722, 0.1666, 0.796, 1.4835,
		0.0614, 0.2629, 1.6483, 0.6014,
		1.8729, 0.5425, 0.0912, 0.0658,
		0.1542,
	}
	if defaultParameters != want {
		t.Errorf("defaultParameters = %v, want %v", defaultParameters, want)
	}
	wantStdDev := [NumParams]float64{
		6.43, 9.66, 17.58, 27.85, 0.57, 0.28, 0.6, 0.12, 0.39, 0.18,
		0.33, 0.3, 0.09, 0.16, 0.57, 0.25, 1.03, 0.31, 0.32, 0.14, 0.27,
	}
	if paramsStdDev != wantStdDev {
		t.Errorf("paramsStdDev = %v, want %v", paramsStdDev, wantStdDev)
	}
}

func TestModel_PowerForgettingCurve(t *testing.T) {
	model := NewDefaultModel()

	testCases := []struct {
		t, s     float64
		expected float64
	}{
		{0, 1, 1.0},       // At t=0, retrievability is 1
		{1, 1, 0.9},       // At t=s, R should be 0.9 (by design)
		{10, 10, 0.9},     // Scaling property
		{100, 100, 0.9},   // More scaling
		{1, 2, 0.9403443}, // From fsrs-rs tests
		{2, 3, 0.9253786}, // From fsrs-rs tests
		{3, 4, 0.9185229}, // From fsrs-rs tests
	}

	for _, tc := range testCases {
		result := model.PowerForgettingCurve(tc.t, tc.s)
		if !approxEqual(result, tc.expected, 0.001) {
			t.Errorf("PowerForgettingCurve(%f, %f) = %f, expected %f", tc.t, tc.s, result, tc.expected)
		}
	}

	// Custom decay comes from W[20], and out-of-domain inputs follow the
	// shared curveForward semantics (t clamped at 0, s clamped to SMin).
	custom := NewDefaultModel()
	custom.W[20] = 0.5
	decay := -0.5
	factor := math.Pow(0.9, 1.0/decay) - 1.0
	wantCustom := math.Pow(1.0+factor*20.0/10.0, decay)
	if got := custom.PowerForgettingCurve(20, 10); !approxEqual(got, wantCustom, 1e-12) {
		t.Errorf("custom decay: PowerForgettingCurve(20, 10) = %v, want %v", got, wantCustom)
	}
	if got := custom.PowerForgettingCurve(-5, 10); got != 1 {
		t.Errorf("negative t: got %v, want 1 (t clamped to 0)", got)
	}
	wantS0 := math.Pow(1.0+factor*10/SMin, decay)
	if got := custom.PowerForgettingCurve(10, 0); !approxEqual(got, wantS0, 1e-12) {
		t.Errorf("s=0: got %v, want %v (s clamped to SMin)", got, wantS0)
	}
}

func TestModel_InitStability(t *testing.T) {
	model := NewDefaultModel()

	for rating := 1; rating <= 4; rating++ {
		s := model.InitStability(rating)
		expected := defaultParameters[rating-1]
		if !approxEqual(s, expected, 0.0001) {
			t.Errorf("InitStability(%d) = %f, expected %f", rating, s, expected)
		}
	}

	for _, rating := range []int{0, 5, -1} {
		if s := model.InitStability(rating); !approxEqual(s, defaultParameters[2], 0.0001) {
			t.Errorf("InitStability(%d) = %f, expected Good default %f", rating, s, defaultParameters[2])
		}
	}
}

func TestModel_InitDifficulty(t *testing.T) {
	model := NewDefaultModel()

	// Difficulty should decrease with higher ratings
	prevD := 11.0 // Higher than max
	for rating := 1; rating <= 4; rating++ {
		d := model.InitDifficulty(rating)
		if d >= prevD {
			t.Errorf("InitDifficulty should decrease with rating: D(%d)=%f >= D(%d)=%f", rating, d, rating-1, prevD)
		}
		if d < DMin || d > DMax {
			t.Errorf("InitDifficulty(%d) = %f, should be in [%f, %f]", rating, d, DMin, DMax)
		}
		prevD = d
	}

	wantByRating := [4]float64{6.4133, 5.1126, 2.1183, 1}
	for rating := 1; rating <= 4; rating++ {
		if got := model.InitDifficulty(rating); !approxEqual(got, wantByRating[rating-1], 1e-3) {
			t.Errorf("InitDifficulty(%d) = %f, want %f", rating, got, wantByRating[rating-1])
		}
	}

	custom := NewDefaultModel()
	custom.W[4] = 5
	custom.W[5] = 0.5
	wantCustom := Clamp(5-math.Exp(0.5*2)+1, DMin, DMax)
	if got := custom.InitDifficulty(3); !approxEqual(got, wantCustom, 1e-9) {
		t.Errorf("custom InitDifficulty(3) = %f, want %f", got, wantCustom)
	}
}

func TestModel_Forward(t *testing.T) {
	model := NewDefaultModel()

	item := FSRSItem{
		Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, // First review: Good
			{Rating: 3, DeltaT: 1}, // Second review after 1 day
			{Rating: 3, DeltaT: 3}, // Third review after 3 days
		},
	}

	state := model.Forward(item)

	// Stability should be positive and reasonable
	if state.Stability <= 0 {
		t.Errorf("Stability should be > 0, got %f", state.Stability)
	}
	if state.Stability > SMax {
		t.Errorf("Stability should be <= %f, got %f", SMax, state.Stability)
	}

	// Difficulty should be in valid range
	if state.Difficulty < DMin || state.Difficulty > DMax {
		t.Errorf("Difficulty should be in [%f, %f], got %f", DMin, DMax, state.Difficulty)
	}

	if !approxEqual(state.Stability, 19.83347346575959, 1e-9) || !approxEqual(state.Difficulty, 2.104331390846447, 1e-9) {
		t.Errorf("Forward exact state = %+v, want {19.83347346575959 2.104331390846447}", state)
	}

	sameDay := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}
	sameDayState := model.Forward(sameDay)
	if !approxEqual(sameDayState.Stability, 23.883906061791155, 1e-9) || !approxEqual(sameDayState.Difficulty, 1, 1e-9) {
		t.Errorf("Forward same-day state = %+v, want {23.883906061791155 1}", sameDayState)
	}

	// A negative DeltaT is clamped to 0 before branch selection, so it
	// takes the same-day short-term branch exactly like DeltaT=0.
	negState := model.Step(-1, 4, MemoryState{Stability: 10, Difficulty: 5}, false)
	zeroState := model.Step(0, 4, MemoryState{Stability: 10, Difficulty: 5}, false)
	if negState != zeroState {
		t.Errorf("Step(-1, ...) = %+v, want Step(0, ...) = %+v (negative DeltaT clamped)", negState, zeroState)
	}
}

func TestBCELoss(t *testing.T) {
	predicted := []float64{0.9, 0.8, 0.7, 0.6}
	actual := []float64{1.0, 1.0, 0.0, 0.0}
	weights := []float64{1.0, 1.0, 1.0, 1.0}

	loss := BCELoss(predicted, actual, weights, ReductionMean)

	// Loss should be positive
	if loss <= 0 {
		t.Errorf("BCE loss should be > 0, got %f", loss)
	}

	// Perfect predictions should have low loss
	perfectPredicted := []float64{0.999, 0.999, 0.001, 0.001}
	perfectLoss := BCELoss(perfectPredicted, actual, weights, ReductionMean)

	if perfectLoss >= loss {
		t.Errorf("Perfect predictions should have lower loss: %f >= %f", perfectLoss, loss)
	}

	// Clamp extremes stay finite: p=0 and p=1 clamp to [1e-7, 1-1e-7].
	clampLoss := BCELoss([]float64{0, 1}, []float64{1, 0}, nil, ReductionSum)
	if !approxEqual(clampLoss, -2*math.Log(1e-7), 1e-6) {
		t.Errorf("clamp extremes: got %v, want %v", clampLoss, -2*math.Log(1e-7))
	}

	// Reductions with non-uniform weights: losses are ln(2) per item, so
	// sum = 4*ln(2) (weights), mean = sum/2 (count), auto = sum/4 (weight).
	weighted := []float64{1, 3}
	mean := BCELoss([]float64{0.5, 0.5}, []float64{1, 1}, weighted, ReductionMean)
	if !approxEqual(mean, 2*math.Log(2), 1e-12) {
		t.Errorf("ReductionMean = %v, want %v", mean, 2*math.Log(2))
	}
	sum := BCELoss([]float64{0.5, 0.5}, []float64{1, 1}, weighted, ReductionSum)
	if !approxEqual(sum, 4*math.Log(2), 1e-12) {
		t.Errorf("ReductionSum = %v, want %v", sum, 4*math.Log(2))
	}
	auto := BCELoss([]float64{0.5, 0.5}, []float64{1, 1}, weighted, ReductionAuto)
	if !approxEqual(auto, math.Log(2), 1e-12) {
		t.Errorf("ReductionAuto = %v, want %v", auto, math.Log(2))
	}

	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic", name)
			}
		}()
		fn()
	}
	mustPanic("invalid reduction on empty input", func() {
		_ = BCELoss(nil, nil, nil, ReductionType(99))
	})
	mustPanic("invalid reduction on non-empty input", func() {
		_ = BCELoss([]float64{0.5}, []float64{1}, nil, ReductionType(99))
	})
	mustPanic("predicted/actual length mismatch", func() {
		_ = BCELoss([]float64{0.5}, []float64{1, 0}, nil, ReductionMean)
	})
	mustPanic("weights length mismatch", func() {
		_ = BCELoss([]float64{0.5, 0.5}, []float64{1, 1}, []float64{1}, ReductionMean)
	})
}

func TestAdam(t *testing.T) {
	adam := NewAdam(0.1, 3)

	params := []float64{1.0, 2.0, 3.0}
	grad := []float64{0.1, 0.2, 0.3}

	// First step
	newParams := adam.Step(grad, params)

	// Parameters should have moved in the opposite direction of gradients
	for i := range params {
		if newParams[i] >= params[i] {
			t.Errorf("Parameter %d should have decreased: %f >= %f", i, newParams[i], params[i])
		}
	}

	// Exact first-step magnitude: bias-corrected Adam moves ~lr (0.1) per
	// parameter regardless of gradient scale.
	for i, want := range []float64{0.9, 1.9, 2.9} {
		if !approxEqual(newParams[i], want, 1e-6) {
			t.Errorf("first step param %d = %v, want ~%v", i, newParams[i], want)
		}
	}

	// Second step with reversed gradients pins the beta weighting:
	// swapping Beta1/Beta2 defaults changes this step.
	newParams = adam.Step([]float64{0.3, 0.2, 0.1}, newParams)
	for i, want := range []float64{0.80822190220558987, 1.8000000100000002, 2.8128936121571955} {
		if !approxEqual(newParams[i], want, 1e-9) {
			t.Errorf("second step param %d = %v, want %v", i, newParams[i], want)
		}
	}

	// Multiple steps should continue to update
	for step := 0; step < 10; step++ {
		newParams = adam.Step(grad, newParams)
	}

	// After many steps, parameters should have decreased significantly
	for i := range params {
		if newParams[i] >= params[i]-0.1 {
			t.Errorf("After 10 steps, parameter %d should have decreased more: %f", i, newParams[i])
		}
	}

	// Constructor and step validation panic on unusable hyperparameters
	// and length mismatches instead of propagating NaN or silently no-oping.
	mustPanicAdam := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic", name)
			}
		}()
		fn()
	}
	mustPanicAdam("NewAdamWithConfig beta1=1", func() { _ = NewAdamWithConfig(0.1, 1, 0.999, 1e-8, 3) })
	mustPanicAdam("NewAdamWithConfig beta2=1", func() { _ = NewAdamWithConfig(0.1, 0.9, 1, 1e-8, 3) })
	mustPanicAdam("NewAdamWithConfig beta2<0", func() { _ = NewAdamWithConfig(0.1, 0.9, -0.5, 1e-8, 3) })
	mustPanicAdam("NewAdamWithConfig epsilon=0", func() { _ = NewAdamWithConfig(0.1, 0.9, 0.999, 0, 3) })
	mustPanicAdam("NewAdamWithConfig lr<0", func() { _ = NewAdamWithConfig(-0.1, 0.9, 0.999, 1e-8, 3) })
	mustPanicAdam("NewAdamWithConfig lr=NaN", func() { _ = NewAdamWithConfig(math.NaN(), 0.9, 0.999, 1e-8, 3) })
	mustPanicAdam("Adam.Step length mismatch", func() { _ = adam.Step([]float64{0.1}, []float64{1, 2, 3}) })
	mustPanicAdam("SGD.Step length mismatch", func() { _ = NewSGD(0.1, 0.9, 3).Step([]float64{0.1, 0.2}, []float64{1, 2, 3}) })
	mustPanicAdam("NewSGD lr<0", func() { _ = NewSGD(-0.1, 0.9, 3) })
	mustPanicAdam("NewSGD momentum=1", func() { _ = NewSGD(0.1, 1, 3) })
	mustPanicAdam("NewSGD momentum NaN", func() { _ = NewSGD(0.1, math.NaN(), 3) })
	mustPanicAdam("NewSGD momentum<0", func() { _ = NewSGD(0.1, -0.1, 3) })
	mustPanicAdam("NewAdam paramCount<0", func() { _ = NewAdam(0.1, -1) })
	mustPanicAdam("NewSGD paramCount<0", func() { _ = NewSGD(0.1, 0.9, -1) })
	mustPanicAdam("StepWithLR lr=NaN", func() { _ = adam.StepWithLR([]float64{0.1, 0.2, 0.3}, []float64{1, 2, 3}, math.NaN()) })
	mustPanicAdam("Step stored Beta1=1", func() {
		bad := NewAdam(0.1, 3)
		bad.Beta1 = 1
		_ = bad.Step([]float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})
	})
	mustPanicAdam("SGD.Step stored Momentum NaN", func() {
		bad := NewSGD(0.1, 0.9, 3)
		bad.Momentum = math.NaN()
		_ = bad.Step([]float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})
	})
	// Stored LearningRate is revalidated at Step entry: a post-
	// construction NaN/negative LR panics before mutating any state.
	for _, badLR := range []float64{math.NaN(), -0.1} {
		badAdam := NewAdam(0.1, 3)
		badAdam.LearningRate = badLR
		badParams := []float64{1, 2, 3}
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Adam.Step with stored LearningRate=%v did not panic", badLR)
				}
			}()
			_ = badAdam.Step([]float64{0.1, 0.2, 0.3}, badParams)
		}()
		if badAdam.T != 0 {
			t.Errorf("Adam.Step stored LR=%v: T = %d, want unchanged 0", badLR, badAdam.T)
		}
		for i := range badParams {
			if badParams[i] != float64(i+1) {
				t.Errorf("Adam.Step stored LR=%v: params[%d] = %v, want unchanged %v", badLR, i, badParams[i], i+1)
			}
			if badAdam.M[i] != 0 || badAdam.V[i] != 0 {
				t.Errorf("Adam.Step stored LR=%v: state[%d] = (%v, %v), want unchanged zeros", badLR, i, badAdam.M[i], badAdam.V[i])
			}
		}

		badSGD := NewSGD(0.1, 0.9, 3)
		badSGD.LearningRate = badLR
		sgdParams := []float64{1, 2, 3}
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("SGD.Step with stored LearningRate=%v did not panic", badLR)
				}
			}()
			_ = badSGD.Step([]float64{0.1, 0.2, 0.3}, sgdParams)
		}()
		for i := range sgdParams {
			if sgdParams[i] != float64(i+1) {
				t.Errorf("SGD.Step stored LR=%v: params[%d] = %v, want unchanged %v", badLR, i, sgdParams[i], i+1)
			}
			if badSGD.Velocity[i] != 0 {
				t.Errorf("SGD.Step stored LR=%v: Velocity[%d] = %v, want unchanged 0", badLR, i, badSGD.Velocity[i])
			}
		}
	}
	mustPanicAdam("NewAdam lr<0", func() { _ = NewAdam(-0.1, 3) })
	mustPanicAdam("NewAdam lr=NaN", func() { _ = NewAdam(math.NaN(), 3) })
	mustPanicAdam("NewAdamWithConfig beta1 NaN", func() { _ = NewAdamWithConfig(0.1, math.NaN(), 0.999, 1e-8, 3) })
	mustPanicAdam("NewAdamWithConfig beta2 NaN", func() { _ = NewAdamWithConfig(0.1, 0.9, math.NaN(), 1e-8, 3) })
	mustPanicAdam("NewAdamWithConfig epsilon NaN", func() { _ = NewAdamWithConfig(0.1, 0.9, 0.999, math.NaN(), 3) })
	mustPanicAdam("NewAdamWithConfig epsilon<0", func() { _ = NewAdamWithConfig(0.1, 0.9, 0.999, -1e-8, 3) })
	mustPanicAdam("NewAdamWithConfig epsilon=+Inf", func() { _ = NewAdamWithConfig(0.1, 0.9, 0.999, math.Inf(1), 3) })

	// A grad==params!=state mismatch panics before any mutation: T and
	// the moment/velocity buffers stay untouched, not partially updated.
	stateAdam := NewAdam(0.1, 2)
	stateGrad := []float64{0.1, 0.2, 0.3}
	stateParams := []float64{1, 2, 3}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Adam.Step grad==params!=M did not panic")
			}
		}()
		_ = stateAdam.Step(stateGrad, stateParams)
	}()
	if stateAdam.T != 0 {
		t.Errorf("Adam.Step mismatch T = %d, want unchanged 0", stateAdam.T)
	}
	for i := range stateAdam.M {
		if stateAdam.M[i] != 0 || stateAdam.V[i] != 0 {
			t.Errorf("Adam.Step mismatch state[%d] = (%v, %v), want zeros", i, stateAdam.M[i], stateAdam.V[i])
		}
	}
	stateSGD := NewSGD(0.1, 0.9, 2)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("SGD.Step grad==params!=Velocity did not panic")
			}
		}()
		_ = stateSGD.Step(stateGrad, stateParams)
	}()
	for i, v := range stateSGD.Velocity {
		if v != 0 {
			t.Errorf("SGD.Step mismatch Velocity[%d] = %v, want unchanged 0", i, v)
		}
	}

	// A negative stored T panics before incrementing (bc would be 0 or
	// negative, yielding NaN params instead of a panic).
	negTAdam := NewAdam(0.1, 3)
	negTAdam.T = -1
	negParams := []float64{1, 2, 3}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Adam.Step with T=-1 did not panic")
			}
		}()
		_ = negTAdam.Step([]float64{0.1, 0.2, 0.3}, negParams)
	}()
	if negTAdam.T != -1 {
		t.Errorf("Adam.Step T=-1 case T = %d, want unchanged -1", negTAdam.T)
	}
	for i, want := range []float64{1, 2, 3} {
		if negParams[i] != want {
			t.Errorf("Adam.Step T=-1 params[%d] = %v, want unchanged %v", i, negParams[i], want)
		}
	}

	// Step with grad==params==M!=V panics before any mutation.
	vAdam := &Adam{LearningRate: 0.1, Beta1: 0.9, Beta2: 0.999, Epsilon: 1e-8, M: make([]float64, 3), V: make([]float64, 2)}
	vParams := []float64{1, 2, 3}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Adam.Step grad==params==M!=V did not panic")
			}
		}()
		_ = vAdam.Step([]float64{0.1, 0.2, 0.3}, vParams)
	}()
	if vAdam.T != 0 {
		t.Errorf("Adam.Step M!=V case T = %d, want unchanged 0", vAdam.T)
	}
	for i := range vAdam.M {
		if vAdam.M[i] != 0 {
			t.Errorf("Adam.Step M!=V case M[%d] = %v, want unchanged 0", i, vAdam.M[i])
		}
	}
	for i, want := range []float64{1, 2, 3} {
		if vParams[i] != want {
			t.Errorf("Adam.Step M!=V case params[%d] = %v, want unchanged %v", i, vParams[i], want)
		}
	}

	// Reset with mismatched M/V panics before zeroing anything.
	resetBad := &Adam{LearningRate: 0.1, Beta1: 0.9, Beta2: 0.999, Epsilon: 1e-8, M: []float64{7, 8, 9}, V: make([]float64, 2), T: 5}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Adam.Reset with mismatched M/V did not panic")
			}
		}()
		resetBad.Reset()
	}()
	if resetBad.T != 5 || resetBad.M[0] != 7 || resetBad.M[2] != 9 {
		t.Errorf("Adam.Reset mismatch state = (T=%d, M=%v), want unchanged (5, [7 8 9])", resetBad.T, resetBad.M)
	}

	mustPanicAdam("NewAdamWithConfig beta1<0", func() { _ = NewAdamWithConfig(0.1, -0.5, 0.999, 1e-8, 3) })

	// Happy-path custom hyperparameters are stored verbatim and drive the
	// update: swapping Beta1/Beta2 assignments changes the second step.
	custom := NewAdamWithConfig(0.1, 0.8, 0.95, 1e-6, 3)
	if custom.LearningRate != 0.1 || custom.Beta1 != 0.8 || custom.Beta2 != 0.95 || custom.Epsilon != 1e-6 {
		t.Errorf("custom config = lr %v beta1 %v beta2 %v eps %v, want 0.1/0.8/0.95/1e-6", custom.LearningRate, custom.Beta1, custom.Beta2, custom.Epsilon)
	}
	customParams := custom.Step([]float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})
	for i, want := range []float64{0.90000099999000005, 1.9000004999975, 2.9000003333322222} {
		if !approxEqual(customParams[i], want, 1e-9) {
			t.Errorf("custom step1 param %d = %v, want %v", i, customParams[i], want)
		}
	}
	customParams = custom.Step([]float64{0.3, 0.2, 0.1}, customParams)
	for i, want := range []float64{0.80654333325550431, 1.800000999995, 2.8146470819646865} {
		if !approxEqual(customParams[i], want, 1e-9) {
			t.Errorf("custom step2 param %d = %v, want %v", i, customParams[i], want)
		}
	}

	// SGD momentum accumulates into the velocity across steps, and Reset
	// restores fresh-step behavior.
	sgd := NewSGD(0.1, 0.9, 3)
	sgdParams := sgd.Step([]float64{1, 2, 3}, []float64{1, 2, 3})
	for i, want := range []float64{0.9, 1.8, 2.7} {
		if !approxEqual(sgdParams[i], want, 1e-12) {
			t.Errorf("SGD step1 param %d = %v, want %v", i, sgdParams[i], want)
		}
	}
	sgdParams = sgd.Step([]float64{0.3, 0.2, 0.1}, sgdParams)
	for i, want := range []float64{0.78, 1.6, 2.42} {
		if !approxEqual(sgdParams[i], want, 1e-12) {
			t.Errorf("SGD step2 param %d = %v, want %v", i, sgdParams[i], want)
		}
	}
	for i, want := range []float64{1.2, 2, 2.8} {
		if !approxEqual(sgd.Velocity[i], want, 1e-12) {
			t.Errorf("SGD velocity[%d] = %v, want %v", i, sgd.Velocity[i], want)
		}
	}
	sgd.Reset()
	for i, v := range sgd.Velocity {
		if v != 0 {
			t.Errorf("SGD.Reset velocity[%d] = %v, want 0", i, v)
		}
	}
	sgdParams = sgd.Step([]float64{1, 2, 3}, []float64{1, 2, 3})
	for i, want := range []float64{0.9, 1.8, 2.7} {
		if !approxEqual(sgdParams[i], want, 1e-12) {
			t.Errorf("SGD after Reset step param %d = %v, want fresh-step %v", i, sgdParams[i], want)
		}
	}

	// Adam.Reset restores fresh-step behavior.
	resetAdam := NewAdam(0.1, 3)
	resetParams := resetAdam.Step([]float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})
	resetAdam.Step([]float64{0.3, 0.2, 0.1}, resetParams)
	resetAdam.Reset()
	if resetAdam.T != 0 {
		t.Errorf("Adam.Reset T = %d, want 0", resetAdam.T)
	}
	for i := range resetAdam.M {
		if resetAdam.M[i] != 0 || resetAdam.V[i] != 0 {
			t.Errorf("Adam.Reset state[%d] = (%v, %v), want zeros", i, resetAdam.M[i], resetAdam.V[i])
		}
	}
	freshStep := NewAdam(0.1, 3).Step([]float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})
	resetStep := resetAdam.Step([]float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})
	for i := range freshStep {
		if resetStep[i] != freshStep[i] {
			t.Errorf("Adam after Reset step param %d = %v, want fresh-step %v", i, resetStep[i], freshStep[i])
		}
	}

	// StepWithLR restores the stored learning rate even when Step panics.
	restoreAdam := NewAdam(0.1, 3)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("StepWithLR with mismatched lengths did not panic")
			}
		}()
		_ = restoreAdam.StepWithLR([]float64{0.1}, []float64{1, 2, 3}, 0.5)
	}()
	if restoreAdam.LearningRate != 0.1 {
		t.Errorf("StepWithLR left LearningRate = %v after panic, want restored 0.1", restoreAdam.LearningRate)
	}
}

func TestCosineAnnealingLR(t *testing.T) {
	scheduler := NewCosineAnnealingLR(100, 0.1)

	// The first Step() returns InitialLR (step 0), then advances.
	if got := scheduler.Step(); !approxEqual(got, 0.1, 1e-12) {
		t.Errorf("first Step() = %v, want InitialLR 0.1", got)
	}

	// Step() returns CurrentLR at the current step: at step 25 of 100 the
	// cosine value is 0.05*(1+cos(pi/4)), not a linear decay.
	quarter := NewCosineAnnealingLR(100, 0.1)
	for i := 0; i < 25; i++ {
		quarter.Step()
	}
	wantQuarter := 0.05 * (1 + math.Cos(math.Pi*0.25))
	if got := quarter.Step(); !approxEqual(got, wantQuarter, 1e-12) {
		t.Errorf("quarter-step Step() = %v, want %v", got, wantQuarter)
	}

	// Constructors reject unusable hyperparameters.
	mustPanicCosine := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic", name)
			}
		}()
		fn()
	}
	mustPanicCosine("totalSteps=0", func() { _ = NewCosineAnnealingLR(0, 0.1) })
	mustPanicCosine("totalSteps<0", func() { _ = NewCosineAnnealingLR(-3, 0.1) })
	mustPanicCosine("InitialLR NaN", func() { _ = NewCosineAnnealingLR(10, math.NaN()) })
	mustPanicCosine("InitialLR<0", func() { _ = NewCosineAnnealingLR(10, -0.1) })
	mustPanicCosine("CurrentLR MinLR NaN stored", func() {
		s := NewCosineAnnealingLR(10, 0.1)
		s.MinLR = math.NaN()
		_ = s.CurrentLR()
	})
	mustPanicCosine("CurrentLR TotalSteps=0 stored", func() {
		s := &CosineAnnealingLR{InitialLR: 0.1}
		_ = s.CurrentLR()
	})
	mustPanicCosine("CurrentLR CurrentStep<0 stored", func() {
		s := &CosineAnnealingLR{InitialLR: 0.1, TotalSteps: 100, CurrentStep: -25}
		_ = s.CurrentLR()
	})
	mustPanicCosine("CurrentLR MinLR>InitialLR stored", func() {
		s := NewCosineAnnealingLR(10, 0.1)
		s.MinLR = 0.2
		_ = s.CurrentLR()
	})
	mustPanicCosine("CurrentLR InitialLR NaN stored", func() {
		s := NewCosineAnnealingLR(10, 0.1)
		s.InitialLR = math.NaN()
		_ = s.CurrentLR()
	})
	mustPanicCosine("CurrentLR InitialLR +Inf stored", func() {
		s := NewCosineAnnealingLR(10, 0.1)
		s.InitialLR = math.Inf(1)
		_ = s.CurrentLR()
	})

	// Zero is a valid InitialLR boundary: accepted and Step returns 0.
	zeroSched := NewCosineAnnealingLR(10, 0)
	if got := zeroSched.Step(); got != 0 {
		t.Errorf("zero InitialLR Step0 = %v, want 0", got)
	}

	// Past the end the LR stays at MinLR instead of following the cosine
	// back up.
	end := NewCosineAnnealingLR(2, 0.1)
	end.Step()
	end.Step()
	if got := end.Step(); got != 0 {
		t.Errorf("past-end Step() = %v, want MinLR 0", got)
	}
	if got := end.CurrentLR(); got != 0 {
		t.Errorf("past-end CurrentLR() = %v, want MinLR 0", got)
	}

	// A huge finite InitialLR returns itself at step 0 instead of
	// overflowing the cosine coefficient product to +Inf.
	hugeSched := NewCosineAnnealingLR(100, 1.7e308)
	if got := hugeSched.Step(); got != 1.7e308 {
		t.Errorf("huge InitialLR Step0 = %v, want 1.7e308 finite", got)
	}

	// Initial LR should be close to initial
	lr := scheduler.CurrentLR()
	if !approxEqual(lr, 0.1, 0.01) {
		t.Errorf("Initial LR should be ~0.1, got %f", lr)
	}

	// Step through half the schedule
	for i := 0; i < 50; i++ {
		scheduler.Step()
	}

	// At halfway, LR should be around 0.05
	lr = scheduler.CurrentLR()
	if !approxEqual(lr, 0.05, 0.01) {
		t.Errorf("Halfway LR should be ~0.05, got %f", lr)
	}

	// Step to the end
	for i := 0; i < 50; i++ {
		scheduler.Step()
	}

	// At end, LR should be close to 0
	lr = scheduler.CurrentLR()
	if lr > 0.01 {
		t.Errorf("Final LR should be close to 0, got %f", lr)
	}

	// A non-zero MinLR floors the curve: step 0 is InitialLR, the midpoint
	// is MinLR plus half the range, and past-end returns MinLR.
	minSched := NewCosineAnnealingLR(100, 0.1)
	minSched.MinLR = 0.02
	if got := minSched.Step(); !approxEqual(got, 0.1, 1e-12) {
		t.Errorf("MinLR Step0 = %v, want InitialLR 0.1", got)
	}
	for i := 0; i < 49; i++ {
		minSched.Step()
	}
	if got := minSched.CurrentLR(); !approxEqual(got, 0.06, 1e-12) {
		t.Errorf("MinLR midpoint CurrentLR = %v, want 0.06", got)
	}
	for i := 0; i < 50; i++ {
		minSched.Step()
	}
	if got := minSched.CurrentLR(); got != 0.02 {
		t.Errorf("MinLR past-end CurrentLR = %v, want MinLR 0.02", got)
	}
	if got := minSched.Step(); got != 0.02 {
		t.Errorf("MinLR past-end Step = %v, want MinLR 0.02", got)
	}

	// Reset returns the scheduler to step 0 (InitialLR again).
	resetSched := NewCosineAnnealingLR(100, 0.1)
	resetSched.Step()
	resetSched.Step()
	resetSched.Step()
	resetSched.Reset()
	if resetSched.CurrentStep != 0 {
		t.Errorf("Reset CurrentStep = %d, want 0", resetSched.CurrentStep)
	}
	if got := resetSched.Step(); !approxEqual(got, 0.1, 1e-12) {
		t.Errorf("Step after Reset = %v, want InitialLR 0.1", got)
	}
}

func TestNumericalGradient(t *testing.T) {
	// Simple quadratic function: f(x) = x[0]^2 + x[1]^2
	// Gradient: [2*x[0], 2*x[1]]
	f := func(x []float64) float64 {
		return x[0]*x[0] + x[1]*x[1]
	}

	params := []float64{3.0, 4.0}
	grad := numericalGradient(f, params, 1e-7)

	expectedGrad := []float64{6.0, 8.0} // 2*3, 2*4
	if len(grad) != len(expectedGrad) {
		t.Fatalf("numericalGradient length = %d, want %d", len(grad), len(expectedGrad))
	}

	for i := range grad {
		if !approxEqual(grad[i], expectedGrad[i], 0.001) {
			t.Errorf("Gradient[%d] = %f, expected %f", i, grad[i], expectedGrad[i])
		}
	}
}

func TestPrepareTrainingData(t *testing.T) {
	items := []FSRSItem{
		// Item with 1 long-term review -> candidate for init, but the
		// small outlier group is removed by filterOutlier.
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}}},
		// Item with 2 long-term reviews -> goes to train
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}},
		// Item with 3 long-term reviews -> goes to train
		{Reviews: []FSRSReview{{Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 5}, {Rating: 4, DeltaT: 10}}},
	}

	initItems, trainItems := PrepareTrainingData(items)

	if len(initItems) != 0 {
		t.Errorf("Expected 0 init items after outlier filtering, got %d", len(initItems))
	}
	if len(trainItems) != 1 {
		t.Errorf("Expected 1 train item after outlier filtering, got %d", len(trainItems))
	}
}

func TestFilterOutlierUsesPerRatingTotals(t *testing.T) {
	items := make([]FSRSItem, 0, 40)
	for rating := uint32(1); rating <= 2; rating++ {
		for i := 0; i < 10; i++ {
			items = append(items, FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0},
				{Rating: 3, DeltaT: 1},
			}})
		}
		for i := 0; i < 10; i++ {
			items = append(items, FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0},
				{Rating: 3, DeltaT: 1},
				{Rating: 4, DeltaT: 3},
			}})
		}
	}

	initItems, trainItems := PrepareTrainingData(items)

	if len(initItems) != 0 {
		t.Errorf("Expected both small rating groups to be removed, got %d init items", len(initItems))
	}
	if len(trainItems) != 0 {
		t.Errorf("Expected train items in removed buckets to be filtered, got %d train items", len(trainItems))
	}
}

func TestFilterOutlierKeepsEasyLongIntervalGroup(t *testing.T) {
	items := make([]FSRSItem, 0, 60)
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 4, DeltaT: 0},
			{Rating: 3, DeltaT: 200},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 4, DeltaT: 0},
			{Rating: 3, DeltaT: 200},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)
	if len(initItems) != 30 {
		t.Errorf("Expected the Easy 200-day group to survive, got %d init items", len(initItems))
	}
	if len(trainItems) != 30 {
		t.Errorf("Expected the Easy train group to survive, got %d train items", len(trainItems))
	}

	// The same 200-day group for a non-Easy rating exceeds the 100-day limit.
	items = items[:0]
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 0},
			{Rating: 3, DeltaT: 200},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 0},
			{Rating: 3, DeltaT: 200},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems = PrepareTrainingData(items)
	if len(initItems) != 0 {
		t.Errorf("Expected the non-Easy 200-day group to be removed, got %d init items", len(initItems))
	}
	if len(trainItems) != 0 {
		t.Errorf("Expected the removed non-Easy pair to filter train items, got %d", len(trainItems))
	}
}

func TestFilterOutlierKeepsAndRemovesMultipleGroups(t *testing.T) {
	items := make([]FSRSItem, 0, 80)
	for i := 0; i < 10; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 2},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
		}})
	}
	for i := 0; i < 10; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 2},
			{Rating: 4, DeltaT: 3},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)
	if len(initItems) != 30 {
		t.Errorf("Expected the larger 1-day group to survive, got %d init items", len(initItems))
	}
	if len(trainItems) != 30 {
		t.Errorf("Expected only the larger group's train items to survive, got %d", len(trainItems))
	}
}

func TestPrepareTrainingDataKeepsLargeInitGroup(t *testing.T) {
	items := make([]FSRSItem, 0, 60)
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)

	if len(initItems) != 30 {
		t.Errorf("Expected the large init group to survive, got %d items", len(initItems))
	}
	if len(trainItems) != 30 {
		t.Errorf("Expected the train group to survive, got %d items", len(trainItems))
	}
}

func TestClipParametersHandlesOutOfBoundsBeforeCeiling(t *testing.T) {
	params := make([]float64, NumParams)
	copy(params, defaultParameters[:])
	params[11] = -1
	params[13] = -1
	params[14] = -1
	params[17] = 1
	params[18] = 1

	clipped := ClipParameters(params, 2, true)
	for i, value := range clipped {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Errorf("W[%d] = %v, want a finite value", i, value)
		}
	}
	if clipped[17] < 0 || clipped[17] > 2 {
		t.Errorf("W[17] = %v, want [0, 2]", clipped[17])
	}
	if clipped[18] < 0 || clipped[18] > 2 {
		t.Errorf("W[18] = %v, want [0, 2]", clipped[18])
	}

	// Non-saturated ceiling with the W14 pre-clamp applied (W14=-1 clamps
	// to 0 inside parameterBounds): pls uses the clamped W14, so the exact
	// ceiling is sqrt(-pls/2) with pls from log(W11)+log(2^W13-1).
	exactParams := make([]float64, NumParams)
	copy(exactParams, defaultParameters[:])
	exactParams[14] = -1
	exactParams[17] = 1
	exactParams[18] = 1
	exactClipped := ClipParameters(exactParams, 2, true)
	wantCeiling := math.Sqrt(-(math.Log(defaultParameters[11]) + math.Log(math.Pow(2, defaultParameters[13])-1)) / 2)
	if !approxEqual(exactClipped[17], wantCeiling, 1e-9) || !approxEqual(exactClipped[18], wantCeiling, 1e-9) {
		t.Errorf("W[17]/W[18] = %v/%v, want exact ceiling %v", exactClipped[17], exactClipped[18], wantCeiling)
	}
}

func TestClipParametersUsesSchedulerCeilingFloor(t *testing.T) {
	params := make([]float64, NumParams)
	copy(params, defaultParameters[:])
	params[11] = 5.0
	params[13] = 0.9
	params[14] = 4.0
	params[17] = 1.0
	params[18] = 1.0

	clipped := ClipParameters(params, 2, true)
	if !approxEqual(clipped[17], 0.01, 1e-12) {
		t.Errorf("W[17] = %v, want the scheduler ceiling floor 0.01", clipped[17])
	}
	if !approxEqual(clipped[18], 0.01, 1e-12) {
		t.Errorf("W[18] = %v, want the scheduler ceiling floor 0.01", clipped[18])
	}

	// Interior (non-floor) ceiling: defaults with 2 steps give
	// sqrt(-pls/2) strictly inside (0.01, 2).
	interior := make([]float64, NumParams)
	copy(interior, defaultParameters[:])
	interior[17] = 1
	interior[18] = 1
	interiorClipped := ClipParameters(interior, 2, true)
	pls := math.Log(defaultParameters[11]) + math.Log(math.Pow(2, defaultParameters[13])-1) + defaultParameters[14]*0.3
	wantInterior := math.Sqrt(-pls / 2)
	if !approxEqual(interiorClipped[17], wantInterior, 1e-9) || !approxEqual(interiorClipped[18], wantInterior, 1e-9) {
		t.Errorf("W[17]/W[18] = %v/%v, want interior ceiling %v", interiorClipped[17], interiorClipped[18], wantInterior)
	}
}

func TestInitializationUsesDefaultDecay(t *testing.T) {
	// The S0 search intentionally uses the default decay; at t == s the
	// retrievability must be 0.9 by definition.
	for _, stability := range []float64{0.1, 1, 10, 100} {
		got := powerForgettingCurveInit(stability, stability)
		if !approxEqual(got, 0.9, 1e-12) {
			t.Errorf("powerForgettingCurveInit(%v, %v) = %v, want 0.9", stability, stability, got)
		}
	}

	// At t != s the value depends on the decay actually used; pin it to the
	// FSRS-6 default decay (a wrong initDecay still gives 0.9 at t == s).
	for _, tc := range []struct{ t, s float64 }{{2, 1}, {10, 3}, {1, 10}, {365, 30}} {
		decay := -FSRS6DefaultDecay
		factor := math.Pow(0.9, 1.0/decay) - 1.0
		want := math.Pow(1.0+factor*tc.t/tc.s, decay)
		if got := powerForgettingCurveInit(tc.t, tc.s); !approxEqual(got, want, 1e-12) {
			t.Errorf("powerForgettingCurveInit(%v, %v) = %v, want %v", tc.t, tc.s, got, want)
		}
	}
}

func TestComputeParametersShortTermDisabledZeroesWeights(t *testing.T) {
	items := []FSRSItem{
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}},
		{Reviews: []FSRSReview{{Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 5}, {Rating: 4, DeltaT: 10}}},
	}

	result, err := ComputeParameters(trainingInput(items, false))
	if err != nil {
		t.Fatalf("ComputeParameters: %v", err)
	}
	for _, index := range []int{17, 18, 19} {
		if result.Parameters[index] != 0 {
			t.Errorf("W[%d] = %v, want 0 when short-term is disabled", index, result.Parameters[index])
		}
	}

	// Filtered-empty return: a >=64-train fixture whose sequence-length
	// filter (MaxSeqLen=1) empties the set still zeroes W[17:20] on the
	// initialized-params return.
	filteredInput := trainingInput(generateSyntheticData(500), false)
	filteredInput.Config.MaxSeqLen = 1
	filteredResult, err := ComputeParameters(filteredInput)
	if err != nil {
		t.Fatalf("ComputeParameters filtered-empty: %v", err)
	}
	if filteredResult.TrainingInfo != nil {
		t.Fatal("TrainingInfo non-nil, want the filtered-empty return")
	}
	if filteredResult.Metrics != nil {
		t.Error("Metrics non-nil, want nil on the filtered-empty return")
	}
	// The return carries the initialized params (initialized S0, not
	// defaults), with the short-term block zeroed.
	filtItems := generateSyntheticData(500)
	filtInit, filtTrain := PrepareTrainingData(filtItems)
	filtS0, _, err := InitializeStabilityParameters(filtInit, CalculateAverageRecall(append(append([]FSRSItem(nil), filtInit...), filtTrain...)))
	if err != nil {
		t.Fatalf("InitializeStabilityParameters filtered-empty fixture: %v", err)
	}
	for i := 0; i < 4; i++ {
		if !approxEqual(filteredResult.Parameters[i], filtS0[i], 1e-9) {
			t.Errorf("filtered-empty Parameters[%d] = %v, want initialized S0 %v", i, filteredResult.Parameters[i], filtS0[i])
		}
		if !approxEqual(filteredResult.InitialStability[i], filtS0[i], 1e-9) {
			t.Errorf("filtered-empty InitialStability[%d] = %v, want initialized S0 %v", i, filteredResult.InitialStability[i], filtS0[i])
		}
	}
	for i := 4; i < NumParams; i++ {
		want := defaultParameters[i]
		if i >= 17 && i < 20 {
			want = 0
		}
		if !approxEqual(filteredResult.Parameters[i], want, 1e-12) {
			t.Errorf("filtered-empty Parameters[%d] = %v, want %v", i, filteredResult.Parameters[i], want)
		}
	}
	for _, index := range []int{17, 18, 19} {
		if filteredResult.Parameters[index] != 0 {
			t.Errorf("filtered-empty W[%d] = %v, want 0 when short-term is disabled", index, filteredResult.Parameters[index])
		}
	}

	// Enabled counterpart: the same filtered-empty return with
	// short-term enabled keeps the default W[17:20] (not zeroed).
	filteredEnabledInput := trainingInput(generateSyntheticData(500), true)
	filteredEnabledInput.Config.MaxSeqLen = 1
	filteredEnabledResult, err := ComputeParameters(filteredEnabledInput)
	if err != nil {
		t.Fatalf("ComputeParameters filtered-empty enabled: %v", err)
	}
	if filteredEnabledResult.TrainingInfo != nil {
		t.Fatal("enabled filtered-empty: TrainingInfo non-nil, want the filtered-empty return")
	}
	for i := 0; i < 4; i++ {
		if !approxEqual(filteredEnabledResult.Parameters[i], filtS0[i], 1e-9) {
			t.Errorf("enabled filtered-empty Parameters[%d] = %v, want initialized S0 %v", i, filteredEnabledResult.Parameters[i], filtS0[i])
		}
	}
	for _, index := range []int{17, 18, 19} {
		if !approxEqual(filteredEnabledResult.Parameters[index], defaultParameters[index], 1e-12) {
			t.Errorf("enabled filtered-empty W[%d] = %v, want default %v (not zeroed)", index, filteredEnabledResult.Parameters[index], defaultParameters[index])
		}
	}

	// Exactly one retained item must still take the trained return
	// (the filtered-empty check is == 0, not <= 1): 99 items filtered
	// out by MaxSeqLen=3, one len-3 item retained.
	oneRetained := make([]FSRSItem, 0, 100)
	for i := 0; i < 99; i++ {
		oneRetained = append(oneRetained, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}, {Rating: 4, DeltaT: 2}}})
	}
	oneRetained = append(oneRetained, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}})
	oneInput := trainingInput(oneRetained, false)
	oneInput.Config.MaxSeqLen = 3
	oneResult, err := ComputeParameters(oneInput)
	if err != nil {
		t.Fatalf("ComputeParameters exactly-one-retained: %v", err)
	}
	if oneResult.TrainingInfo == nil {
		t.Error("exactly-one-retained: TrainingInfo nil, want the trained return")
	}
	if oneResult.Metrics == nil {
		t.Error("exactly-one-retained: Metrics nil, want the trained return")
	}
	for _, index := range []int{17, 18, 19} {
		if oneResult.Parameters[index] != 0 {
			t.Errorf("exactly-one-retained W[%d] = %v, want 0 when short-term is disabled", index, oneResult.Parameters[index])
		}
	}
}

func TestComputeParametersTrainedShortTermDisabledZeroesWeights(t *testing.T) {
	items := generateSyntheticData(1000)

	result, err := ComputeParameters(trainingInput(items, false))
	if err != nil {
		t.Fatalf("ComputeParameters: %v", err)
	}
	for _, index := range []int{17, 18, 19} {
		if result.Parameters[index] != 0 {
			t.Errorf("W[%d] = %v, want 0 on the trained path when short-term is disabled", index, result.Parameters[index])
		}
	}

	// Trained disabled path with same-day Again reviews must evaluate
	// metrics on the long-term branch (model.EnableShortTerm=false at
	// the final Evaluate), pinning the exact values.
	sameDayItem := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 5}, {Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 3}}}
	sameDayAlt := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 5}, {Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 3}}}
	sameDayItems := make([]FSRSItem, 0, 400)
	for i := 0; i < 200; i++ {
		sameDayItems = append(sameDayItems, sameDayItem, sameDayAlt)
	}
	sameDayResult, err := ComputeParameters(trainingInput(sameDayItems, false))
	if err != nil {
		t.Fatalf("ComputeParameters trained disabled same-day: %v", err)
	}
	if sameDayResult.TrainingInfo == nil {
		t.Fatal("TrainingInfo nil, want the trained path")
	}
	if sameDayResult.Metrics == nil {
		t.Fatal("Metrics nil, want trained disabled metrics")
	}
	for _, index := range []int{17, 18, 19} {
		if sameDayResult.Parameters[index] != 0 {
			t.Errorf("trained disabled same-day W[%d] = %v, want 0", index, sameDayResult.Parameters[index])
		}
	}
	if !trainedApproxEqual(sameDayResult.Metrics.LogLoss, 0.084527344107719754, 1e-9) {
		t.Errorf("trained disabled Metrics.LogLoss = %.17g, want pinned 0.084527344107719754 (long-term path)", sameDayResult.Metrics.LogLoss)
	}
	if !trainedApproxEqual(sameDayResult.Metrics.RMSE, 0.081053472739550145, 1e-9) {
		t.Errorf("trained disabled Metrics.RMSE = %.17g, want pinned 0.081053472739550145", sameDayResult.Metrics.RMSE)
	}
	if !trainedApproxEqual(sameDayResult.Metrics.RMSEBins, 0.08105347273954866, 1e-9) {
		t.Errorf("trained disabled Metrics.RMSEBins = %.17g, want pinned 0.08105347273954866", sameDayResult.Metrics.RMSEBins)
	}
}

func TestTrainFreezesShortTermWeights(t *testing.T) {
	items := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 5}}}, Weight: 1},
	}

	config := DefaultTrainingConfig()
	config.NumEpochs = 1
	config.BatchSize = 2
	config.EnableShortTerm = false

	result, err := Train(items, config)
	if err != nil {
		t.Fatalf("Train: %v", err)
	}
	for _, index := range []int{17, 18, 19} {
		if result.Parameters[index] != 0 {
			t.Errorf("W[%d] = %v, want 0 when short-term is frozen", index, result.Parameters[index])
		}
	}

	// With short-term enabled and same-day reviews, W[17:20] must train
	// away from their defaults (the freeze branch must not fire).
	sameDayItems := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 3}}}, Weight: 1},
	}
	enabledConfig := DefaultTrainingConfig()
	enabledConfig.NumEpochs = 2
	enabledConfig.BatchSize = 2
	enabledConfig.EnableShortTerm = true
	enabledResult, err := Train(sameDayItems, enabledConfig)
	if err != nil {
		t.Fatalf("Train enabled: %v", err)
	}
	for _, index := range []int{17, 18, 19} {
		if enabledResult.Parameters[index] == defaultParameters[index] {
			t.Errorf("W[%d] = %v, want moved from default %v when short-term is enabled", index, enabledResult.Parameters[index], defaultParameters[index])
		}
	}

	// With FreezeInitialStability set, W[0:4] stay exactly at their
	// (ordered, in-bounds) defaults across epochs.
	freezeConfig := DefaultTrainingConfig()
	freezeConfig.NumEpochs = 2
	freezeConfig.BatchSize = 2
	freezeConfig.FreezeInitialStability = true
	freezeResult, err := Train(items, freezeConfig)
	if err != nil {
		t.Fatalf("Train freeze-initial: %v", err)
	}
	for i := 0; i < 4; i++ {
		if freezeResult.Parameters[i] != defaultParameters[i] {
			t.Errorf("W[%d] = %v, want frozen default %v", i, freezeResult.Parameters[i], defaultParameters[i])
		}
	}

	// Disabled short-term with a post-init same-day lapse: the lapse must
	// take the long-term path (runtime params must respect the flag), so
	// W[17:20] stay zero and the result differs from the enabled path.
	lapseItems := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 3}}}, Weight: 1},
	}
	lapseConfig := DefaultTrainingConfig()
	lapseConfig.NumEpochs = 2
	lapseConfig.BatchSize = 2
	lapseConfig.EnableShortTerm = false
	disabledResult, err := Train(lapseItems, lapseConfig)
	if err != nil {
		t.Fatalf("Train disabled same-day lapse: %v", err)
	}
	for _, index := range []int{17, 18, 19} {
		if disabledResult.Parameters[index] != 0 {
			t.Errorf("disabled same-day lapse W[%d] = %v, want 0", index, disabledResult.Parameters[index])
		}
	}
	lapseConfig.EnableShortTerm = true
	enabledLapseResult, err := Train(lapseItems, lapseConfig)
	if err != nil {
		t.Fatalf("Train enabled same-day lapse: %v", err)
	}
	differ := false
	for i := range disabledResult.Parameters {
		if disabledResult.Parameters[i] != enabledLapseResult.Parameters[i] {
			differ = true
			break
		}
	}
	if !differ {
		t.Error("disabled and enabled same-day lapse results identical, want paths to differ (runtime params must respect EnableShortTerm)")
	}
	if disabledResult.BestLoss == enabledLapseResult.BestLoss {
		t.Errorf("disabled and enabled same-day lapse BestLoss identical (%v), want different losses", disabledResult.BestLoss)
	}
	if !trainedApproxEqual(disabledResult.BestLoss, 0.65203304337361123, 1e-12) {
		t.Errorf("disabled same-day lapse BestLoss = %.17g, want pinned 0.65203304337361123 (long-term path)", disabledResult.BestLoss)
	}
	for i, want := range map[int]float64{2: 2.346499994977675, 11: 1.523499997804081, 12: 0.021400001972267095, 20: 0.11420000022103376} {
		if !trainedApproxEqual(disabledResult.Parameters[i], want, 1e-12) {
			t.Errorf("disabled same-day lapse W[%d] = %.17g, want pinned %.17g (long-term path)", i, disabledResult.Parameters[i], want)
		}
	}

	// clipParametersInPlace inside train must use config.NumRelearningSteps
	// (not hardcoded 1) and config.EnableShortTerm (not hardcoded false):
	// with steps=2 the W17/W18 ceiling binds at 0.60045934919383137 (the
	// steps=1 ceiling is 2.0), and W19 is floored at 0.01 only because
	// short-term is enabled.
	clipConfig := DefaultTrainingConfig()
	clipConfig.NumEpochs = 2
	clipConfig.BatchSize = 2
	clipConfig.LearningRate = 2
	clipConfig.EnableShortTerm = true
	clipConfig.NumRelearningSteps = 2
	clipResult, err := Train(sameDayItems, clipConfig)
	if err != nil {
		t.Fatalf("Train clip steps=2: %v", err)
	}
	for _, index := range []int{17, 18} {
		if !approxEqual(clipResult.Parameters[index], 0.60045934919383137, 1e-12) {
			t.Errorf("steps=2 W[%d] = %.17g, want ceiling 0.60045934919383137", index, clipResult.Parameters[index])
		}
	}
	if !approxEqual(clipResult.Parameters[19], 0.01, 1e-12) {
		t.Errorf("steps=2 enabled W19 = %.17g, want floor 0.01", clipResult.Parameters[19])
	}
}

func TestRecencyWeightedItemsTieBreak(t *testing.T) {
	// 16 tied items (above the pdqsort insertion-sort threshold): within the
	// tie, earlier original indices must receive lower weights.
	const n = 16
	items := make([]FSRSItem, n)
	for i := range items {
		items[i] = FSRSItem{Reviews: make([]FSRSReview, 2)}
	}

	weighted := RecencyWeightedItems(items)
	length := float64(n - 1)
	for i := range items {
		want := 0.25 + 0.75*math.Pow(float64(i)/length, 3)
		if !approxEqual(weighted[i].Weight, want, 1e-12) {
			t.Errorf("item %d: weight = %v, want %v", i, weighted[i].Weight, want)
		}
	}
}

func TestRecencyWeightedItemsUsesCubicCurve(t *testing.T) {
	items := []FSRSItem{
		{Reviews: make([]FSRSReview, 5)},
		{Reviews: make([]FSRSReview, 1)},
		{Reviews: make([]FSRSReview, 3)},
		{Reviews: make([]FSRSReview, 2)},
		{Reviews: make([]FSRSReview, 4)},
	}

	weighted := RecencyWeightedItems(items)
	if len(weighted) != len(items) {
		t.Fatalf("got %d weighted items, want %d", len(weighted), len(items))
	}

	// Items are sorted by review count ascending; the cubic recency weight
	// uses the sorted position over max(n-1, 1).
	length := float64(len(items) - 1)
	wantByCount := map[int]float64{
		1: 0.25,
		2: 0.25 + 0.75*math.Pow(1/length, 3),
		3: 0.25 + 0.75*math.Pow(2/length, 3),
		4: 0.25 + 0.75*math.Pow(3/length, 3),
		5: 1.0,
	}

	for i, item := range items {
		want := wantByCount[len(item.Reviews)]
		if !approxEqual(weighted[i].Weight, want, 1e-12) {
			t.Errorf("item %d (reviews=%d): weight = %v, want %v", i, len(item.Reviews), weighted[i].Weight, want)
		}
		if len(weighted[i].Item.Reviews) != len(item.Reviews) {
			t.Errorf("item %d: order changed, got %d reviews, want %d", i, len(weighted[i].Item.Reviews), len(item.Reviews))
		}
	}

	single := RecencyWeightedItems(items[:1])
	if len(single) != 1 || single[0].Weight != 0.25 {
		t.Errorf("single item: got %v, want one item with weight 0.25", single)
	}
}

func TestCalculateAverageRecall(t *testing.T) {
	items := []FSRSItem{
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 1}}}, // Pass
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}}}, // Pass
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 1}}}, // Fail
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 2, DeltaT: 1}}}, // Pass
	}

	avgRecall := CalculateAverageRecall(items)

	// 3 out of 4 passed (rating > 1)
	expected := 0.75
	if !approxEqual(avgRecall, expected, 0.01) {
		t.Errorf("Average recall = %f, expected %f", avgRecall, expected)
	}

	if got := CalculateAverageRecall(nil); got != 0 {
		t.Errorf("empty input: got %v, want 0", got)
	}

	// Items without reviews are skipped, and recall is scored on the current
	// review (a same-day lapse after a long-term pass still counts as fail).
	items = append(items, FSRSItem{})
	items = append(items, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 5}, {Rating: 1, DeltaT: 0}}})
	if got := CalculateAverageRecall(items); !approxEqual(got, 0.6, 1e-12) {
		t.Errorf("with empty and same-day-current items: got %v, want 0.6 (3 passes of 5 scored)", got)
	}
}

func TestClipParameters(t *testing.T) {
	// Create parameters with out-of-range values
	params := make([]float64, NumParams)
	copy(params, defaultParameters[:])

	// Set some invalid values
	params[0] = -1     // Should be clipped to SMin
	params[4] = 15     // D0 should be clipped to 10
	params[7] = 2      // Mean reversion should be clipped to 0.75
	params[19] = 0     // Short-term floor should be 0.01 when enabled
	params[20] = 0.001 // Decay too low

	inputCopy := append([]float64(nil), params...)
	clipped := ClipParameters(params, 1, true)
	for i := range params {
		if params[i] != inputCopy[i] {
			t.Errorf("ClipParameters mutated input[%d]: %v -> %v, want unchanged", i, inputCopy[i], params[i])
		}
	}

	if clipped[0] != SMin {
		t.Errorf("S0 should be clipped to %f, got %f", SMin, clipped[0])
	}
	if clipped[4] != DMax {
		t.Errorf("D0 should be clipped to %f, got %f", DMax, clipped[4])
	}
	if clipped[7] != 0.75 {
		t.Errorf("Mean reversion should be clipped to 0.75, got %f", clipped[7])
	}
	if clipped[19] != 0.01 {
		t.Errorf("W19 should be clipped to 0.01 when short-term is enabled, got %f", clipped[19])
	}
	if clipped[20] != 0.1 {
		t.Errorf("Decay should be clipped to 0.1, got %f", clipped[20])
	}

	// Longer than NumParams: only the first NumParams entries are clipped
	// and the tail is left unchanged (no panic).
	long := make([]float64, NumParams+1)
	copy(long, defaultParameters[:])
	long[0] = -1
	long[NumParams] = 999
	clippedLong := ClipParameters(long, 1, true)
	if len(clippedLong) != NumParams+1 || clippedLong[0] != SMin {
		t.Errorf("long slice: got len %d W[0] %v, want len %d W[0] SMin", len(clippedLong), clippedLong[0], NumParams+1)
	}
	if clippedLong[NumParams] != 999 {
		t.Errorf("long slice tail = %v, want untouched 999", clippedLong[NumParams])
	}

	// Shorter than NumParams: returned unclipped by the explicit guard.
	short := []float64{-5, 99, 0.5}
	clippedShort := ClipParameters(short, 1, true)
	if len(clippedShort) != len(short) || clippedShort[0] != -5 || clippedShort[1] != 99 || clippedShort[2] != 0.5 {
		t.Errorf("short slice = %v, want unclipped %v", clippedShort, short)
	}

	// Unordered S0 values become non-decreasing after clipping.
	unordered := make([]float64, NumParams)
	copy(unordered, defaultParameters[:])
	unordered[0], unordered[1], unordered[2], unordered[3] = 5, 4, 3, 2
	clippedUnordered := ClipParameters(unordered, 1, true)
	for i := 1; i < 4; i++ {
		if clippedUnordered[i] < clippedUnordered[i-1] {
			t.Errorf("S0 not ordered after clip: %v", clippedUnordered[:4])
			break
		}
	}

	// With short-term disabled the W19 floor does not apply.
	noShort := make([]float64, NumParams)
	copy(noShort, defaultParameters[:])
	noShort[19] = 0
	if clippedNoShort := ClipParameters(noShort, 1, false); clippedNoShort[19] != 0 {
		t.Errorf("short-term off W[19] = %v, want 0 (no floor)", clippedNoShort[19])
	}

	// With one relearning step the W17/W18 ceiling is the initial 2.0.
	ceilingParams := make([]float64, NumParams)
	copy(ceilingParams, defaultParameters[:])
	ceilingParams[17] = 3
	ceilingParams[18] = 3
	ceilingClipped := ClipParameters(ceilingParams, 1, true)
	if ceilingClipped[17] != 2 || ceilingClipped[18] != 2 {
		t.Errorf("steps=1 ceiling: W[17]=%v W[18]=%v, want both 2", ceilingClipped[17], ceilingClipped[18])
	}
}

func TestL2Regularization(t *testing.T) {
	w := []float64{1.0, 2.0, 3.0}
	initW := []float64{0.0, 0.0, 0.0}
	stddev := []float64{1.0, 1.0, 1.0}

	penalty := L2Regularization(w, initW, stddev, 1.0, 10, 100)

	// penalty = sum((w - initW)^2 / stddev^2) * gamma * batchSize / totalSize
	// = (1 + 4 + 9) * 1.0 * 10 / 100 = 14 * 0.1 = 1.4
	expected := 1.4
	if !approxEqual(penalty, expected, 0.001) {
		t.Errorf("L2 penalty = %f, expected %f", penalty, expected)
	}

	// Zero-stddev entries are skipped; the remaining term still counts.
	zeroSigma := L2Regularization([]float64{1, 2}, []float64{0, 0}, []float64{0, 1}, 1.0, 10, 100)
	if !approxEqual(zeroSigma, 0.4, 1e-12) {
		t.Errorf("zero stddev: penalty = %f, want 0.4 (only the sigma=1 term)", zeroSigma)
	}

	// Zero totalSize returns 0 instead of dividing by zero.
	if got := L2Regularization(w, initW, stddev, 1.0, 10, 0); got != 0 {
		t.Errorf("zero totalSize: got %v, want 0", got)
	}

	// Mismatched lengths return 0.
	if got := L2Regularization([]float64{1, 2, 3}, []float64{0, 0}, stddev, 1.0, 10, 100); got != 0 {
		t.Errorf("mismatched lengths: got %v, want 0", got)
	}

	// Negative counts return 0 instead of flipping the penalty sign.
	if got := L2Regularization(w, initW, stddev, 1.0, 10, -100); got != 0 {
		t.Errorf("negative totalSize: got %v, want 0", got)
	}
	if got := L2Regularization(w, initW, stddev, 1.0, -10, 100); got != 0 {
		t.Errorf("negative batchSize: got %v, want 0", got)
	}
}

// ============== Integration Tests ==============

// trainingInput builds a ComputeParametersInput with a default config
// carrying the given short-term flag.
func trainingInput(items []FSRSItem, enableShortTerm bool) ComputeParametersInput {
	config := DefaultTrainingConfig()
	config.EnableShortTerm = enableShortTerm
	return ComputeParametersInput{TrainSet: items, Config: &config}
}

// generateSyntheticData creates synthetic review data for testing
func generateSyntheticData(numCards int) []FSRSItem {
	items := make([]FSRSItem, 0, numCards*3)

	// Simple LCG for reproducible random numbers
	seed := uint64(12345)
	random := func() float64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return float64(seed>>33) / float64(1<<31)
	}

	for card := 0; card < numCards; card++ {
		// Each card has 2-5 reviews
		numReviews := 2 + int(random()*4)
		deltaT := uint32(0)

		for review := 1; review < numReviews; review++ {
			reviews := make([]FSRSReview, review+1)

			// First review always has deltaT=0
			reviews[0] = FSRSReview{
				Rating: uint32(1 + int(random()*4)), // 1-4
				DeltaT: 0,
			}

			// Subsequent reviews
			for r := 1; r <= review; r++ {
				deltaT = uint32(1 + int(random()*30)) // 1-30 days
				rating := uint32(2 + int(random()*3)) // 2-4 (mostly pass)
				if random() < 0.1 {
					rating = 1 // 10% failure rate
				}
				reviews[r] = FSRSReview{
					Rating: rating,
					DeltaT: deltaT,
				}
			}

			items = append(items, FSRSItem{Reviews: reviews})
		}
	}

	return items
}

func TestComputeParametersProgressUsesInitialStability(t *testing.T) {
	items := generateSyntheticData(1000)

	initItems, trainItems := PrepareTrainingData(items)
	t.Logf("prepared %d init items and %d train items", len(initItems), len(trainItems))
	allItems := append(append([]FSRSItem(nil), initItems...), trainItems...)
	avgRecall := CalculateAverageRecall(allItems)
	initialS0, _, err := InitializeStabilityParameters(initItems, avgRecall)
	if err != nil {
		t.Fatalf("InitializeStabilityParameters: %v", err)
	}

	config := DefaultTrainingConfig()
	config.FreezeInitialStability = true

	progressCalls := 0
	result, err := ComputeParameters(ComputeParametersInput{
		TrainSet: items,
		Config:   &config,
		ProgressFunc: func(current, total int) {
			progressCalls++
		},
	})
	if err != nil {
		t.Fatalf("ComputeParameters: %v", err)
	}
	if progressCalls == 0 {
		t.Fatal("progress callback was never called")
	}

	expected := make([]float64, NumParams)
	copy(expected, defaultParameters[:])
	copy(expected[:4], initialS0[:])
	expected = ClipParameters(expected, 1, true)

	for i := 0; i < 4; i++ {
		if !approxEqual(result.Parameters[i], expected[i], 1e-9) {
			t.Errorf("S0[%d] = %v, want the clipped initialized value %v", i, result.Parameters[i], expected[i])
		}
	}
}

func TestTrainImprovesOverDefault(t *testing.T) {
	items := generateSyntheticData(1000)
	weightedItems := RecencyWeightedItems(items)

	config := DefaultTrainingConfig()
	config.NumEpochs = 3
	config.BatchSize = 64

	result, err := Train(weightedItems, config)
	if err != nil {
		t.Fatalf("Train: %v", err)
	}

	initW := defaultParameters[:]
	defaultLoss := ComputeTotalLoss(NewDefaultModel(), weightedItems, initW, config.Gamma, len(weightedItems))
	trainedLoss := ComputeTotalLoss(NewModelFromSlice(result.Parameters), weightedItems, initW, config.Gamma, len(weightedItems))
	t.Logf("default total loss = %v, trained total loss = %v", defaultLoss, trainedLoss)

	if !(trainedLoss < defaultLoss) {
		t.Errorf("trained loss %v is not lower than default loss %v", trainedLoss, defaultLoss)
	}

	if result.Epochs != 3 {
		t.Errorf("Epochs = %d, want configured 3", result.Epochs)
	}
	if math.IsNaN(result.FinalLoss) || math.IsInf(result.FinalLoss, 0) {
		t.Errorf("FinalLoss = %v, want finite", result.FinalLoss)
	}
	if math.IsNaN(result.BestLoss) || math.IsInf(result.BestLoss, 0) {
		t.Errorf("BestLoss = %v, want finite", result.BestLoss)
	}
	if result.BestLoss > result.FinalLoss {
		t.Errorf("BestLoss %v > FinalLoss %v, want best <= final", result.BestLoss, result.FinalLoss)
	}

	// Exact pins: deleting the per-epoch mean or the L2 accumulation
	// rescales these values and fails here.
	if !trainedApproxEqual(result.BestLoss, 10.137133089342431, 1e-9) {
		t.Errorf("BestLoss = %.17g, want pinned 10.137133089342431", result.BestLoss)
	}
	if !trainedApproxEqual(result.FinalLoss, 10.137133089342431, 1e-9) {
		t.Errorf("FinalLoss = %.17g, want pinned 10.137133089342431", result.FinalLoss)
	}

	// Contradictory prefixes at lr=2 make the best epoch non-final:
	// always updating bestParams would report the final epoch instead.
	contraItems := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 30}, {Rating: 4, DeltaT: 30}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 30}, {Rating: 1, DeltaT: 30}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 30}, {Rating: 4, DeltaT: 30}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 30}, {Rating: 1, DeltaT: 30}}}, Weight: 1},
	}
	contraConfig := DefaultTrainingConfig()
	contraConfig.NumEpochs = 6
	contraConfig.BatchSize = 1
	contraConfig.LearningRate = 2
	contraConfig.Seed = 3
	contraResult, err := Train(contraItems, contraConfig)
	if err != nil {
		t.Fatalf("Train contradictory: %v", err)
	}
	if !trainedApproxEqual(contraResult.BestLoss, 1.3966194247242809, 1e-9) {
		t.Errorf("contradictory BestLoss = %.17g, want pinned 1.3966194247242809 (best epoch, not final)", contraResult.BestLoss)
	}
	if !trainedApproxEqual(contraResult.FinalLoss, 1.4530439828356436, 1e-9) {
		t.Errorf("contradictory FinalLoss = %.17g, want pinned 1.4530439828356436", contraResult.FinalLoss)
	}
	if contraResult.BestLoss >= contraResult.FinalLoss {
		t.Errorf("contradictory BestLoss %v >= FinalLoss %v, want best epoch before final", contraResult.BestLoss, contraResult.FinalLoss)
	}
	// The returned parameters are the best-epoch snapshot (a copy), not
	// the final epoch's: unconditional bestParams assignment or aliasing
	// model.W would report different (final-epoch) values here.
	wantContraParams := []float64{0.21199999999999999, 1.2930999999999999, 2.4126817797127669, 8.2956000000000003, 6.8091563419085208, 0.49306886314361459, 3.0194000000000001, 0.001, 1.5526957055727053, 0.24096788935341035, 0.41504197225114065, 1.4835, 0.061400000000000003, 0.26290000000000002, 1.6483000000000001, 0.60140000000000005, 1.8729, 0.54249999999999998, 0.091200000000000003, 0.065799999999999997, 0.10000000000000001}
	if len(contraResult.Parameters) != len(wantContraParams) {
		t.Fatalf("contradictory params length = %d, want %d", len(contraResult.Parameters), len(wantContraParams))
	}
	for i, want := range wantContraParams {
		if !trainedApproxEqual(contraResult.Parameters[i], want, 1e-9) {
			t.Errorf("contradictory W[%d] = %.17g, want best-epoch pinned %.17g", i, contraResult.Parameters[i], want)
		}
	}
}

func TestTrainBasic(t *testing.T) {
	// Generate synthetic data
	items := generateSyntheticData(50)

	// Weight items
	weightedItems := RecencyWeightedItems(items)

	// Use quick training config
	config := DefaultTrainingConfig()
	config.NumEpochs = 1
	config.BatchSize = 64

	result, err := Train(weightedItems, config)
	if err != nil {
		t.Fatalf("Training failed: %v", err)
	}

	// Check result is valid
	if result == nil {
		t.Fatal("Training result is nil")
	}

	if len(result.Parameters) != NumParams {
		t.Errorf("Expected %d parameters, got %d", NumParams, len(result.Parameters))
	}

	// Check parameters are valid
	for i, p := range result.Parameters {
		if math.IsNaN(p) {
			t.Errorf("Parameter %d is NaN", i)
		}
		if math.IsInf(p, 0) {
			t.Errorf("Parameter %d is Inf", i)
		}
	}

	// Loss should be positive
	if result.BestLoss <= 0 {
		t.Errorf("Best loss should be > 0, got %f", result.BestLoss)
	}
	if math.IsNaN(result.BestLoss) || math.IsInf(result.BestLoss, 0) {
		t.Errorf("BestLoss = %v, want finite", result.BestLoss)
	}

	// Training must actually move parameters and improve the loss.
	moved := false
	for i := range result.Parameters {
		if result.Parameters[i] != defaultParameters[i] {
			moved = true
			break
		}
	}
	if !moved {
		t.Error("parameters unchanged from defaults after training")
	}
	initW := defaultParameters[:]
	defaultLoss := ComputeTotalLoss(NewDefaultModel(), weightedItems, initW, config.Gamma, len(weightedItems))
	trainedLoss := ComputeTotalLoss(NewModelFromSlice(result.Parameters), weightedItems, initW, config.Gamma, len(weightedItems))
	if !(trainedLoss < defaultLoss) {
		t.Errorf("trained loss %v is not lower than default loss %v", trainedLoss, defaultLoss)
	}

	// TrainWithProgress reports one state per batch with exact counters.
	progressConfig := DefaultTrainingConfig()
	progressConfig.NumEpochs = 2
	progressConfig.BatchSize = 1
	var states []ProgressState
	progressItems := weightedItems[:2]
	if _, err := TrainWithProgress(progressItems, progressConfig, func(state ProgressState) {
		states = append(states, state)
	}); err != nil {
		t.Fatalf("TrainWithProgress: %v", err)
	}
	wantStates := []ProgressState{
		{Epoch: 1, EpochTotal: 2, ItemsProcessed: 1, ItemsTotal: 2},
		{Epoch: 1, EpochTotal: 2, ItemsProcessed: 2, ItemsTotal: 2},
		{Epoch: 2, EpochTotal: 2, ItemsProcessed: 1, ItemsTotal: 2},
		{Epoch: 2, EpochTotal: 2, ItemsProcessed: 2, ItemsTotal: 2},
	}
	if len(states) != len(wantStates) {
		t.Fatalf("progress states = %v, want %v", states, wantStates)
	}
	for i := range wantStates {
		if states[i] != wantStates[i] {
			t.Errorf("progress state %d = %+v, want %+v", i, states[i], wantStates[i])
		}
	}

	// With BatchSize > 1 the per-batch counter advances by the batch size,
	// reaching ItemsTotal at each epoch end.
	wideConfig := DefaultTrainingConfig()
	wideConfig.NumEpochs = 2
	wideConfig.BatchSize = 2
	states = nil
	if _, err := TrainWithProgress(progressItems, wideConfig, func(state ProgressState) {
		states = append(states, state)
	}); err != nil {
		t.Fatalf("TrainWithProgress wide batch: %v", err)
	}
	wantWide := []ProgressState{
		{Epoch: 1, EpochTotal: 2, ItemsProcessed: 2, ItemsTotal: 2},
		{Epoch: 2, EpochTotal: 2, ItemsProcessed: 2, ItemsTotal: 2},
	}
	if len(states) != len(wantWide) {
		t.Fatalf("wide-batch progress states = %v, want %v", states, wantWide)
	}
	for i := range wantWide {
		if states[i] != wantWide[i] {
			t.Errorf("wide-batch progress state %d = %+v, want %+v", i, states[i], wantWide[i])
		}
	}

	// Partial batch: ItemsProcessed advances by the actual batch length
	// (1, then 2 in this seed's visiting order), not by config.BatchSize.
	partialConfig := DefaultTrainingConfig()
	partialConfig.NumEpochs = 2
	partialConfig.BatchSize = 2
	states = nil
	if _, err := TrainWithProgress(weightedItems[:3], partialConfig, func(state ProgressState) {
		states = append(states, state)
	}); err != nil {
		t.Fatalf("TrainWithProgress partial batch: %v", err)
	}
	wantPartial := []ProgressState{
		{Epoch: 1, EpochTotal: 2, ItemsProcessed: 1, ItemsTotal: 3},
		{Epoch: 1, EpochTotal: 2, ItemsProcessed: 3, ItemsTotal: 3},
		{Epoch: 2, EpochTotal: 2, ItemsProcessed: 1, ItemsTotal: 3},
		{Epoch: 2, EpochTotal: 2, ItemsProcessed: 3, ItemsTotal: 3},
	}
	if len(states) != len(wantPartial) {
		t.Fatalf("partial-batch progress states = %v, want %v", states, wantPartial)
	}
	for i := range wantPartial {
		if states[i] != wantPartial[i] {
			t.Errorf("partial-batch progress state %d = %+v, want %+v", i, states[i], wantPartial[i])
		}
	}

	// Exact oracle for a small deterministic run (4 items, lr 0.04,
	// 3 epochs, batch 1): pins the epoch-loss mean, per-epoch shuffle
	// seed, and annealed-lr trajectory — constant-lr, constant-seed, or
	// rescaled-loss mutants all move these values.
	oracleItems := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 5}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 4, DeltaT: 0}, {Rating: 4, DeltaT: 2}, {Rating: 3, DeltaT: 7}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 4}, {Rating: 3, DeltaT: 9}}}, Weight: 1},
	}
	oracleConfig := DefaultTrainingConfig()
	oracleConfig.NumEpochs = 3
	oracleConfig.BatchSize = 1
	oracleConfig.LearningRate = 0.04
	oracleResult, err := Train(oracleItems, oracleConfig)
	if err != nil {
		t.Fatalf("Train oracle: %v", err)
	}
	if !trainedApproxEqual(oracleResult.BestLoss, 0.095275609000171749, 1e-12) {
		t.Errorf("oracle BestLoss = %.17g, want pinned 0.095275609000171749", oracleResult.BestLoss)
	}
	if !trainedApproxEqual(oracleResult.FinalLoss, 0.095275609000171749, 1e-12) {
		t.Errorf("oracle FinalLoss = %.17g, want pinned 0.095275609000171749", oracleResult.FinalLoss)
	}
	wantOracleParams := []float64{0.31951975110238173, 1.3932251519667307, 2.382483507391445, 8.4435281655810801, 6.4152207846048741, 0.83831804325975035, 3.0194000000000001, 0.001, 1.8846238282962748, 0.17400176716835816, 0.80560352878831809, 1.4835, 0.061400000000000003, 0.26290000000000002, 1.6483000000000001, 0.60140000000000005, 1.8698242048556188, 0.54249999999999998, 0.091200000000000003, 0.065799999999999997, 0.16302416583653159}
	if len(oracleResult.Parameters) != len(wantOracleParams) {
		t.Fatalf("oracle params length = %d, want %d", len(oracleResult.Parameters), len(wantOracleParams))
	}
	for i, want := range wantOracleParams {
		if !trainedApproxEqual(oracleResult.Parameters[i], want, 1e-12) {
			t.Errorf("oracle param W[%d] = %.17g, want pinned %.17g", i, oracleResult.Parameters[i], want)
		}
	}

	// Same oracle with BatchSize=2 (2 batches vs 4 items): the epoch-loss
	// divisor is len(batches), not totalSize — the BatchSize=1 case above
	// cannot distinguish them.
	wideOracleConfig := DefaultTrainingConfig()
	wideOracleConfig.NumEpochs = 3
	wideOracleConfig.BatchSize = 2
	wideOracleConfig.LearningRate = 0.04
	wideOracleResult, err := Train(oracleItems, wideOracleConfig)
	if err != nil {
		t.Fatalf("Train wide oracle: %v", err)
	}
	if !trainedApproxEqual(wideOracleResult.BestLoss, 0.19212734579095306, 1e-12) {
		t.Errorf("wide oracle BestLoss = %.17g, want pinned 0.19212734579095306", wideOracleResult.BestLoss)
	}
	if !trainedApproxEqual(wideOracleResult.FinalLoss, 0.19212734579095306, 1e-12) {
		t.Errorf("wide oracle FinalLoss = %.17g, want pinned 0.19212734579095306", wideOracleResult.FinalLoss)
	}
}

func TestTrainWithInitialStability(t *testing.T) {
	items := generateSyntheticData(50)
	weightedItems := RecencyWeightedItems(items)

	initialS0 := [4]float64{0.5, 1.0, 2.0, 5.0}

	config := DefaultTrainingConfig()
	config.NumEpochs = 1
	config.BatchSize = 64

	result, err := TrainWithInitialStability(weightedItems, initialS0, config)
	if err != nil {
		t.Fatalf("Training failed: %v", err)
	}

	if result == nil {
		t.Fatal("Training result is nil")
	}

	// Parameters should have been updated from initial
	if len(result.Parameters) != NumParams {
		t.Errorf("Expected %d parameters, got %d", NumParams, len(result.Parameters))
	}

	// A tiny-learning-rate run keeps W[0:4] at the supplied initialS0.
	tinyConfig := config
	tinyConfig.LearningRate = 1e-9
	tinyResult, err := TrainWithInitialStability(weightedItems, initialS0, tinyConfig)
	if err != nil {
		t.Fatalf("TrainWithInitialStability tiny LR: %v", err)
	}
	for i := 0; i < 4; i++ {
		if !approxEqual(tinyResult.Parameters[i], initialS0[i], 1e-6) {
			t.Errorf("W[%d] = %v, want near initialS0 %v", i, tinyResult.Parameters[i], initialS0[i])
		}
	}

	// A non-finite initial stability is rejected.
	if _, err := TrainWithInitialStability(weightedItems, [4]float64{0.5, math.NaN(), 2, 5}, config); err == nil {
		t.Error("expected an error for NaN initial stability")
	}

	// Boundary-valid S0 at exactly [SMin, InitSMax] with equal neighbours
	// is accepted (bounds are inclusive, ordering is non-decreasing).
	if _, err := TrainWithInitialStability(weightedItems, [4]float64{SMin, SMin, InitSMax, InitSMax}, config); err != nil {
		t.Errorf("boundary-valid initialS0 rejected: %v", err)
	}

	// Gamma-sensitive anchor: with gamma=1000 the L2 pull toward the
	// supplied S0 (the initW anchor) measurably shapes W[0:4]; anchoring
	// L2 at the defaults instead lands elsewhere.
	gammaConfig := config
	gammaConfig.Gamma = 1000
	gammaResult, err := TrainWithInitialStability(weightedItems, initialS0, gammaConfig)
	if err != nil {
		t.Fatalf("TrainWithInitialStability gamma=1000: %v", err)
	}
	for i, want := range []float64{0.55339798316999234, 1.0533673818570248, 1.9466057026477017, 5.0532583004452158} {
		if !approxEqual(gammaResult.Parameters[i], want, 1e-9) {
			t.Errorf("gamma=1000 W[%d] = %.17g, want pinned %v (S0-anchored L2)", i, gammaResult.Parameters[i], want)
		}
	}

	// Out-of-range or unordered initial stabilities are rejected: they
	// would poison the L2 anchor and break the S0 ordering contract.
	for name, s0 := range map[string][4]float64{
		"below SMin":     {0, 1, 2, 5},
		"above InitSMax": {0.5, 1, 2, 101},
		"negative":       {0.5, 1, 2, -1},
		"unordered":      {0.5, 2, 1, 5},
	} {
		if _, err := TrainWithInitialStability(weightedItems, s0, config); err == nil {
			t.Errorf("%s: expected an error for initialS0 %v", name, s0)
		}
	}
}

func TestComputeParametersMinimalData(t *testing.T) {
	// Test with minimal data - should return defaults
	items := []FSRSItem{
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 2}}},
	}

	result, err := ComputeParameters(trainingInput(items, true))

	if err != nil {
		t.Fatalf("ComputeParameters failed: %v", err)
	}

	if result == nil {
		t.Fatal("Result is nil")
	}

	// With minimal data, should return valid parameters
	if len(result.Parameters) != NumParams {
		t.Errorf("Expected %d parameters, got %d", NumParams, len(result.Parameters))
	}
	for i := range result.Parameters {
		if !approxEqual(result.Parameters[i], defaultParameters[i], 1e-12) {
			t.Errorf("minimal-data W[%d] = %v, want default %v", i, result.Parameters[i], defaultParameters[i])
		}
	}
	if result.TrainingInfo != nil {
		t.Error("TrainingInfo should be nil on the minimal-data path")
	}
	if result.Metrics != nil {
		t.Error("Metrics should be nil on the minimal-data path")
	}
	for i := 0; i < 4; i++ {
		if result.InitialStability[i] != defaultParameters[i] {
			t.Errorf("minimal-data InitialStability[%d] = %v, want default %v", i, result.InitialStability[i], defaultParameters[i])
		}
	}

	// The enabled <8 return copies the defaults: mutating the result
	// must not corrupt defaultParameters or a second call.
	wantFirst := defaultParameters[0]
	result.Parameters[0] = 999
	if defaultParameters[0] != wantFirst {
		t.Errorf("defaultParameters[0] = %v after mutating result, want unchanged %v (aliased copy)", defaultParameters[0], wantFirst)
	}
	secondResult, err := ComputeParameters(trainingInput(items, true))
	if err != nil {
		t.Fatalf("ComputeParameters minimal second call: %v", err)
	}
	if secondResult.Parameters[0] != wantFirst {
		t.Errorf("second minimal-data call Parameters[0] = %v, want unchanged %v", secondResult.Parameters[0], wantFirst)
	}
}

func TestComputeParametersSufficientData(t *testing.T) {
	// Generate enough data for full training: 500 synthetic cards leave
	// 167 prepared training items (>= 64), so the full training path runs.
	items := generateSyntheticData(500)

	result, err := ComputeParameters(trainingInput(items, true))

	if err != nil {
		t.Fatalf("ComputeParameters failed: %v", err)
	}

	if result == nil {
		t.Fatal("Result is nil")
	}
	if result.TrainingInfo == nil {
		t.Fatal("TrainingInfo is nil, want the full-training path")
	}
	if result.Metrics == nil {
		t.Fatal("Metrics is nil, want the full-training path")
	}

	// Check parameters
	if len(result.Parameters) != NumParams {
		t.Errorf("Expected %d parameters, got %d", NumParams, len(result.Parameters))
	}
	trained := false
	for i := range result.Parameters {
		if result.Parameters[i] != defaultParameters[i] {
			trained = true
			break
		}
	}
	if !trained {
		t.Error("parameters equal defaults, want trained values")
	}

	// Validate parameters
	err = ValidateParameters(result.Parameters)
	if err != nil {
		t.Errorf("Parameters validation failed: %v", err)
	}

	// S0 should be ordered
	for i := 1; i < 4; i++ {
		if result.Parameters[i] < result.Parameters[i-1] {
			t.Errorf("S0 not ordered: S0[%d]=%f < S0[%d]=%f",
				i, result.Parameters[i], i-1, result.Parameters[i-1])
		}
	}

	// Full-path metrics pinned by value (not just non-nil): evaluating a
	// zero/default model or the init items instead would move these.
	if result.Metrics == nil {
		t.Fatal("Metrics is nil, want pinned full-path metrics")
	}
	// Tolerance 1e-9 (not 1e-12): trained metrics diverge ~1e-10 between
	// amd64 and arm64 (FMA) on macOS CI; the mutants these pins guard
	// (zero/defaults-model metrics) move values by far more.
	if !approxEqual(result.Metrics.LogLoss, 0.46183389302343902, 1e-9) {
		t.Errorf("Metrics.LogLoss = %.17g, want pinned 0.46183389302343902", result.Metrics.LogLoss)
	}
	if !approxEqual(result.Metrics.RMSE, 0.35166989053170011, 1e-9) {
		t.Errorf("Metrics.RMSE = %.17g, want pinned 0.35166989053170011", result.Metrics.RMSE)
	}
	if !approxEqual(result.Metrics.RMSEBins, 0.22860098903838427, 1e-9) {
		t.Errorf("Metrics.RMSEBins = %.17g, want pinned 0.22860098903838427", result.Metrics.RMSEBins)
	}

	// InitialStability carries the initialized S0 on the full path.
	suffInit, suffTrain := PrepareTrainingData(items)
	suffS0, _, err := InitializeStabilityParameters(suffInit, CalculateAverageRecall(append(append([]FSRSItem(nil), suffInit...), suffTrain...)))
	if err != nil {
		t.Fatalf("InitializeStabilityParameters sufficient: %v", err)
	}
	for i := 0; i < 4; i++ {
		if !approxEqual(result.InitialStability[i], suffS0[i], 1e-9) {
			t.Errorf("InitialStability[%d] = %v, want initialized %v", i, result.InitialStability[i], suffS0[i])
		}
	}

	// A non-nil config with MaxSeqLen=0 (all other fields zero) must get
	// the documented 0->64 default before filtering, so training still
	// runs instead of silently returning untrained initialized params.
	zeroMaxInput := ComputeParametersInput{TrainSet: items, Config: &TrainingConfig{EnableShortTerm: true}}
	zeroMaxResult, err := ComputeParameters(zeroMaxInput)
	if err != nil {
		t.Fatalf("ComputeParameters MaxSeqLen=0 config: %v", err)
	}
	if zeroMaxResult.TrainingInfo == nil {
		t.Error("MaxSeqLen=0 config: TrainingInfo nil, want trained (0 must default to 64 before filtering)")
	}
	if zeroMaxResult.Metrics == nil {
		t.Error("MaxSeqLen=0 config: Metrics nil, want trained")
	}

	// MaxSeqLen=0 must default to exactly 64 (not 512), and the as-is
	// zero Gamma/Seed must be kept: with >64-review items in the set,
	// the result must match an explicit MaxSeqLen=64/Gamma=0 run.
	longReviews := make([]FSRSReview, 100)
	longReviews[0] = FSRSReview{Rating: 3, DeltaT: 0}
	for i := 1; i < len(longReviews); i++ {
		longReviews[i] = FSRSReview{Rating: 3, DeltaT: 1}
	}
	mixedLenItems := make([]FSRSItem, 0, 100)
	for i := 0; i < 70; i++ {
		mixedLenItems = append(mixedLenItems, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}})
	}
	for i := 0; i < 30; i++ {
		mixedLenItems = append(mixedLenItems, FSRSItem{Reviews: longReviews})
	}
	zeroCfg := &TrainingConfig{EnableShortTerm: true}
	explicitCfg := &TrainingConfig{EnableShortTerm: true, MaxSeqLen: 64}
	zeroRun, err := ComputeParameters(ComputeParametersInput{TrainSet: mixedLenItems, Config: zeroCfg})
	if err != nil {
		t.Fatalf("ComputeParameters mixed-length zero MaxSeqLen: %v", err)
	}
	explicitRun, err := ComputeParameters(ComputeParametersInput{TrainSet: mixedLenItems, Config: explicitCfg})
	if err != nil {
		t.Fatalf("ComputeParameters mixed-length explicit 64: %v", err)
	}
	if zeroRun.TrainingInfo == nil || explicitRun.TrainingInfo == nil {
		t.Fatal("mixed-length runs did not train (want the 70 short items to train)")
	}
	for i := range zeroRun.Parameters {
		if !approxEqual(zeroRun.Parameters[i], explicitRun.Parameters[i], 1e-12) {
			t.Errorf("MaxSeqLen=0 W[%d] = %v, want explicit-64 result %v", i, zeroRun.Parameters[i], explicitRun.Parameters[i])
		}
	}
	if !approxEqual(zeroRun.Metrics.LogLoss, explicitRun.Metrics.LogLoss, 1e-12) {
		t.Errorf("MaxSeqLen=0 LogLoss = %.17g, want explicit-64 %.17g", zeroRun.Metrics.LogLoss, explicitRun.Metrics.LogLoss)
	}

	// Absolute pin for the explicit-64 run: recency weighting must
	// happen before MaxSeqLen filtering (swapping the order reweights
	// the retained items and moves these values).
	if !approxEqual(explicitRun.Metrics.LogLoss, 0.025411447910342392, 1e-9) {
		t.Errorf("explicit-64 LogLoss = %.17g, want pinned 0.025411447910342392", explicitRun.Metrics.LogLoss)
	}
	if !approxEqual(explicitRun.Metrics.RMSE, 0.029760084671121432, 1e-9) {
		t.Errorf("explicit-64 RMSE = %.17g, want pinned 0.029760084671121432", explicitRun.Metrics.RMSE)
	}
	if !approxEqual(explicitRun.Metrics.RMSEBins, 0.025152081242380282, 1e-9) {
		t.Errorf("explicit-64 RMSEBins = %.17g, want pinned 0.025152081242380282", explicitRun.Metrics.RMSEBins)
	}

	// Order pin: recency weighting runs BEFORE MaxSeqLen filtering, so
	// filtering first (recomputing recency weights over only the
	// retained items) moves these values on a varied fixture with
	// >64-review items at the end (most-recent positions).
	variedItems := generateSyntheticData(500)
	for k := 0; k < 50; k++ {
		longReviews := make([]FSRSReview, 100)
		longReviews[0] = FSRSReview{Rating: uint32(k%4 + 1), DeltaT: 0}
		longReviews[1] = FSRSReview{Rating: 3, DeltaT: uint32(10 + k)}
		for i := 2; i < len(longReviews); i++ {
			longReviews[i] = FSRSReview{Rating: 3, DeltaT: 1}
		}
		variedItems = append(variedItems, FSRSItem{Reviews: longReviews})
	}
	variedRun, err := ComputeParameters(ComputeParametersInput{TrainSet: variedItems, Config: &TrainingConfig{EnableShortTerm: true, MaxSeqLen: 64}})
	if err != nil {
		t.Fatalf("ComputeParameters varied order pin: %v", err)
	}
	if variedRun.Metrics == nil {
		t.Fatal("varied order pin Metrics nil, want trained")
	}
	if !approxEqual(variedRun.Metrics.LogLoss, 0.3834983838731052, 1e-9) {
		t.Errorf("varied LogLoss = %.17g, want pinned 0.3834983838731052 (recency-before-filter order)", variedRun.Metrics.LogLoss)
	}
	if !approxEqual(variedRun.Metrics.RMSE, 0.32055272153756148, 1e-9) {
		t.Errorf("varied RMSE = %.17g, want pinned 0.32055272153756148", variedRun.Metrics.RMSE)
	}
	if !trainedApproxEqual(variedRun.Metrics.RMSEBins, 0.20971282252639797, 1e-9) {
		t.Errorf("varied RMSEBins = %.17g, want pinned 0.20971282252639797", variedRun.Metrics.RMSEBins)
	}

	// MaxSeqLen=64 boundary through ComputeParameters (0 -> 64 default):
	// len==64 items are retained and train; len==65-only items are all
	// filtered and take the initialized return.
	mkLenItems := func(n, reviews int) []FSRSItem {
		out := make([]FSRSItem, 0, n)
		for i := 0; i < n; i++ {
			rs := make([]FSRSReview, reviews)
			rs[0] = FSRSReview{Rating: 3, DeltaT: 0}
			for j := 1; j < reviews; j++ {
				rs[j] = FSRSReview{Rating: 3, DeltaT: 1}
			}
			out = append(out, FSRSItem{Reviews: rs})
		}
		return out
	}
	len64Run, err := ComputeParameters(ComputeParametersInput{TrainSet: mkLenItems(64, 64), Config: &TrainingConfig{EnableShortTerm: true}})
	if err != nil {
		t.Fatalf("ComputeParameters len==64: %v", err)
	}
	if len64Run.TrainingInfo == nil {
		t.Error("len==64 retained: TrainingInfo nil, want trained (64 must be retained)")
	}
	len65Run, err := ComputeParameters(ComputeParametersInput{TrainSet: mkLenItems(64, 65), Config: &TrainingConfig{EnableShortTerm: true}})
	if err != nil {
		t.Fatalf("ComputeParameters len==65: %v", err)
	}
	if len65Run.TrainingInfo != nil {
		t.Error("len==65 only: TrainingInfo non-nil, want initialized-only (65 must be filtered at the 64 default)")
	}
	if len65Run.Metrics != nil {
		t.Error("len==65 only: Metrics non-nil, want initialized-only")
	}

	// Same-day enabled fixtures: a custom NumRelearningSteps=2 must
	// survive (not be forced to 1), and the final metrics must use the
	// enabled short-term model.
	mkSameDayBig := func() []FSRSItem {
		a := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 5}, {Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 3}}}
		b := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 5}, {Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 3}}}
		big := make([]FSRSItem, 0, 400)
		for i := 0; i < 200; i++ {
			big = append(big, a, b)
		}
		return big
	}
	stepsInput := trainingInput(mkSameDayBig(), true)
	stepsInput.Config.NumRelearningSteps = 2
	stepsInput.Config.LearningRate = 2
	stepsInput.Config.NumEpochs = 2
	stepsRun, err := ComputeParameters(stepsInput)
	if err != nil {
		t.Fatalf("ComputeParameters steps=2 same-day: %v", err)
	}
	if !approxEqual(stepsRun.Parameters[18], 0.60045934919383137, 1e-9) {
		t.Errorf("steps=2 W[18] = %.17g, want steps-2 ceiling 0.60045934919383137 (custom steps must survive)", stepsRun.Parameters[18])
	}
	enabledRun, err := ComputeParameters(trainingInput(mkSameDayBig(), true))
	if err != nil {
		t.Fatalf("ComputeParameters enabled same-day: %v", err)
	}
	if enabledRun.Metrics == nil {
		t.Fatal("enabled same-day Metrics nil")
	}
	if !approxEqual(enabledRun.Metrics.LogLoss, 0.026218689970320053, 1e-9) {
		t.Errorf("enabled same-day LogLoss = %.17g, want pinned 0.026218689970320053", enabledRun.Metrics.LogLoss)
	}
	if !approxEqual(enabledRun.Metrics.RMSE, 0.025877964405841818, 1e-9) {
		t.Errorf("enabled same-day RMSE = %.17g, want pinned 0.025877964405841818", enabledRun.Metrics.RMSE)
	}
	if !approxEqual(enabledRun.Metrics.RMSEBins, 0.025877964405843557, 1e-9) {
		t.Errorf("enabled same-day RMSEBins = %.17g, want pinned 0.025877964405843557", enabledRun.Metrics.RMSEBins)
	}
}

func TestComputeParametersWithProgress(t *testing.T) {
	// 500 synthetic cards leave 167 prepared training items, so training
	// (and therefore progress reporting) is actually reached.
	items := generateSyntheticData(500)

	input := trainingInput(items, true)
	input.Config.NumEpochs = 2
	input.Config.BatchSize = 64
	var calls [][2]int
	input.ProgressFunc = func(current, total int) {
		calls = append(calls, [2]int{current, total})
	}
	result, err := ComputeParameters(input)

	if err != nil {
		t.Fatalf("ComputeParameters failed: %v", err)
	}

	if result == nil {
		t.Fatal("Result is nil")
	}
	if result.TrainingInfo == nil {
		t.Fatal("TrainingInfo is nil, want the full-training path")
	}

	// Exact (current, total) sequence over 2 epochs: one call per batch,
	// batches of 39, 64, 64 items in visiting order; second-epoch currents are global
	// (167 + processed), distinguishing Current() from ItemsProcessed.
	wantCalls := [][2]int{{39, 334}, {103, 334}, {167, 334}, {206, 334}, {270, 334}, {334, 334}}
	if len(calls) != len(wantCalls) {
		t.Fatalf("progress calls = %v, want %v", calls, wantCalls)
	}
	for i := range wantCalls {
		if calls[i] != wantCalls[i] {
			t.Errorf("progress call %d = %v, want %v", i, calls[i], wantCalls[i])
		}
	}
}

func TestValidateParameters(t *testing.T) {
	t.Run("valid parameters", func(t *testing.T) {
		err := ValidateParameters(defaultParameters[:])
		if err != nil {
			t.Errorf("Default parameters should be valid: %v", err)
		}
	})

	t.Run("valid exact upper bounds", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		// One-step ceilings: W17/W18 upper bound is 2.0, W19/W20 upper 0.8.
		params[17], params[18], params[19], params[20] = 2.0, 2.0, 0.8, 0.8
		if err := ValidateParameters(params); err != nil {
			t.Errorf("values exactly at upper bounds should be valid, got %v", err)
		}
	})

	t.Run("valid zero short-term block", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[17], params[18], params[19] = 0, 0, 0
		if err := ValidateParameters(params); err != nil {
			t.Errorf("fully zeroed W[17:20] should be valid (disabled contract), got %v", err)
		}
	})

	t.Run("W19 zero alone invalid", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[19] = 0 // W17/W18 keep their non-zero defaults
		if err := ValidateParameters(params); err == nil {
			t.Error("W19=0 with non-zero W17/W18 should be rejected (below the 0.01 floor)")
		}
	})

	t.Run("W18 and W19 zero, W17 default invalid", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[18], params[19] = 0, 0
		if err := ValidateParameters(params); err == nil {
			t.Error("W18=0/W19=0 with non-zero W17 should be rejected (not the all-zero contract)")
		}
	})

	t.Run("W17 and W19 zero, W18 default invalid", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[17], params[19] = 0, 0
		if err := ValidateParameters(params); err == nil {
			t.Error("W17=0/W19=0 with non-zero W18 should be rejected (not the all-zero contract)")
		}
	})

	t.Run("W17/W18 zero, W19 below floor invalid", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[17], params[18], params[19] = 0, 0, 0.005
		if err := ValidateParameters(params); err == nil {
			t.Error("W19=0.005 should be rejected (below the 0.01 floor, not the all-zero contract)")
		}
	})

	t.Run("invalid count", func(t *testing.T) {
		err := ValidateParameters([]float64{1, 2, 3})
		if err == nil {
			t.Error("Should fail with invalid parameter count")
		}
	})

	t.Run("too many parameters", func(t *testing.T) {
		params := append(GetDefaultParameters(), 0.5)
		if err := ValidateParameters(params); err == nil {
			t.Error("Should fail with 22 parameters (exact count required)")
		}
	})

	t.Run("equal S0 neighbours valid", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[1], params[2], params[3] = params[0], params[0], params[0]
		if err := ValidateParameters(params); err != nil {
			t.Errorf("equal S0 neighbours should be valid, got %v", err)
		}
	})

	t.Run("last S0 pair unordered invalid", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[3] = params[2] - 1
		if err := ValidateParameters(params); err == nil {
			t.Error("S0[3] < S0[2] should be rejected")
		}
	})

	t.Run("NaN parameter", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[5] = math.NaN()
		err := ValidateParameters(params)
		if err == nil {
			t.Error("Should fail with NaN parameter")
		}
	})

	t.Run("unordered S0", func(t *testing.T) {
		params := make([]float64, NumParams)
		copy(params, defaultParameters[:])
		params[0] = 10.0 // S0[0] > S0[1]
		params[1] = 1.0
		err := ValidateParameters(params)
		if err == nil {
			t.Error("Should fail with unordered S0")
		}
	})
}

func TestEvaluateParameters(t *testing.T) {
	items := generateSyntheticData(50)

	metrics, err := EvaluateParameters(defaultParameters[:], items)
	if err != nil {
		t.Fatalf("EvaluateParameters failed: %v", err)
	}

	if metrics == nil {
		t.Fatal("Metrics is nil")
	}

	// LogLoss should be positive
	if metrics.LogLoss < 0 {
		t.Errorf("LogLoss should be >= 0, got %f", metrics.LogLoss)
	}

	// RMSE should be in [0, 1]
	if metrics.RMSE < 0 || metrics.RMSE > 1 {
		t.Errorf("RMSE should be in [0, 1], got %f", metrics.RMSE)
	}

	// Exact pins for this fixed fixture (defaults on 50 synthetic cards):
	// a zero-returning computeMetrics, a missing sqrt, or a broken
	// RMSEBins merge all move these values.
	if !approxEqual(metrics.LogLoss, 0.43772456565717688, 1e-12) {
		t.Errorf("LogLoss = %.17g, want pinned 0.43772456565717688", metrics.LogLoss)
	}
	if !approxEqual(metrics.RMSE, 0.36371833469707721, 1e-12) {
		t.Errorf("RMSE = %.17g, want pinned 0.36371833469707721", metrics.RMSE)
	}
	if !approxEqual(metrics.RMSEBins, 0.36818854264465395, 1e-12) {
		t.Errorf("RMSEBins = %.17g, want pinned 0.36818854264465395", metrics.RMSEBins)
	}

	// Short-term-disabled params (W17:20 all zero, the documented output
	// contract) must evaluate on the long-term path: a same-day Again
	// takes the failure branch, not the short-term branch.
	zeroedParams := GetDefaultParameters()
	zeroedParams[17], zeroedParams[18], zeroedParams[19] = 0, 0, 0
	zeroedItems := []FSRSItem{
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 5}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 3}}},
	}
	zeroedMetrics, err := EvaluateParameters(zeroedParams, zeroedItems)
	if err != nil {
		t.Fatalf("EvaluateParameters zeroed short-term: %v", err)
	}
	if !approxEqual(zeroedMetrics.LogLoss, 0.32601652168680562, 1e-12) {
		t.Errorf("zeroed-params LogLoss = %.17g, want pinned 0.32601652168680562 (long-term path)", zeroedMetrics.LogLoss)
	}
	if !approxEqual(zeroedMetrics.RMSE, 0.27889466799488588, 1e-12) {
		t.Errorf("zeroed-params RMSE = %.17g, want pinned 0.27889466799488588 (long-term path)", zeroedMetrics.RMSE)
	}
	if !approxEqual(zeroedMetrics.RMSEBins, 0.27889466799488588, 1e-12) {
		t.Errorf("zeroed-params RMSEBins = %.17g, want pinned 0.27889466799488588 (long-term path)", zeroedMetrics.RMSEBins)
	}

	// A single zero (W17=0, W18/W19 at defaults) is NOT the disabled
	// contract: evaluation stays on the short-term-enabled path.
	singleZeroParams := GetDefaultParameters()
	singleZeroParams[17] = 0
	singleZeroMetrics, err := EvaluateParameters(singleZeroParams, zeroedItems)
	if err != nil {
		t.Fatalf("EvaluateParameters single-zero W17: %v", err)
	}
	if !approxEqual(singleZeroMetrics.LogLoss, 0.15654649018905259, 1e-12) {
		t.Errorf("single-zero W17 LogLoss = %.17g, want pinned 0.15654649018905259 (short-term enabled)", singleZeroMetrics.LogLoss)
	}
	if !approxEqual(singleZeroMetrics.RMSE, 0.14621045085475909, 1e-12) {
		t.Errorf("single-zero W17 RMSE = %.17g, want pinned 0.14621045085475909 (short-term enabled)", singleZeroMetrics.RMSE)
	}

	// W17=W18=0 with W19 at its default is valid but NOT the disabled
	// contract: dropping the params[19]==0 conjunct would wrongly
	// disable short-term. Metrics stay on the enabled path.
	doubleZeroParams := GetDefaultParameters()
	doubleZeroParams[17], doubleZeroParams[18] = 0, 0
	doubleZeroMetrics, err := EvaluateParameters(doubleZeroParams, zeroedItems)
	if err != nil {
		t.Fatalf("EvaluateParameters double-zero W17/W18: %v", err)
	}
	if !approxEqual(doubleZeroMetrics.LogLoss, 0.15654649018905259, 1e-12) {
		t.Errorf("double-zero W17/W18 LogLoss = %.17g, want pinned 0.15654649018905259 (short-term enabled)", doubleZeroMetrics.LogLoss)
	}
	if !approxEqual(doubleZeroMetrics.RMSE, 0.14621045085475909, 1e-12) {
		t.Errorf("double-zero W17/W18 RMSE = %.17g, want pinned 0.14621045085475909 (short-term enabled)", doubleZeroMetrics.RMSE)
	}
}

func TestGetDefaultParameters(t *testing.T) {
	params := GetDefaultParameters()

	if len(params) != NumParams {
		t.Errorf("Expected %d parameters, got %d", NumParams, len(params))
	}

	for i := range params {
		if params[i] != defaultParameters[i] {
			t.Errorf("GetDefaultParameters()[%d] = %v, want default %v", i, params[i], defaultParameters[i])
		}
	}

	// Should be a copy, not the original
	params[0] = 999.0
	if defaultParameters[0] == 999.0 {
		t.Error("GetDefaultParameters should return a copy")
	}
}

func TestGroupRevlogByCard(t *testing.T) {
	entries := []RevlogEntry{
		{CardID: 1, Rating: 3, DeltaDays: 0, ReviewTime: 1000},
		{CardID: 1, Rating: 3, DeltaDays: 1, ReviewTime: 2000},
		{CardID: 1, Rating: 4, DeltaDays: 3, ReviewTime: 3000},
		{CardID: 2, Rating: 2, DeltaDays: 0, ReviewTime: 1000},
		{CardID: 2, Rating: 3, DeltaDays: 2, ReviewTime: 2000},
		{CardID: 2, Rating: 5, DeltaDays: 9, ReviewTime: 2500}, // out of range: skipped
	}

	items := GroupRevlogByCard(entries)

	// Exact ordered output: cards ascending, one prefix item per review
	// after the first, DeltaT from DeltaDays, rating 5 skipped.
	wantRatings := [][]uint32{{3, 3}, {3, 3, 4}, {2, 3}}
	wantDeltaTs := [][]uint32{{0, 1}, {0, 1, 3}, {0, 2}}
	if len(items) != len(wantRatings) {
		t.Fatalf("got %d items, want %d (%v)", len(items), len(wantRatings), items)
	}
	for i, want := range wantRatings {
		if len(items[i].Reviews) != len(want) {
			t.Fatalf("item %d: got %d reviews, want %d", i, len(items[i].Reviews), len(want))
		}
		for j, rating := range want {
			if items[i].Reviews[j].Rating != rating {
				t.Errorf("item %d review %d rating = %d, want %d", i, j, items[i].Reviews[j].Rating, rating)
			}
			if items[i].Reviews[j].DeltaT != wantDeltaTs[i][j] {
				t.Errorf("item %d review %d DeltaT = %d, want %d (from DeltaDays)", i, j, items[i].Reviews[j].DeltaT, wantDeltaTs[i][j])
			}
		}
	}

	// Many cards inserted in descending CardID order: unordered map
	// iteration cannot accidentally yield ascending order for 20 cards.
	var manyEntries []RevlogEntry
	for cardID := int64(20); cardID >= 1; cardID-- {
		rating := uint32(cardID%4 + 1)
		manyEntries = append(manyEntries,
			RevlogEntry{CardID: cardID, Rating: rating, DeltaDays: 0, ReviewTime: cardID * 10},
			RevlogEntry{CardID: cardID, Rating: 3, DeltaDays: 1, ReviewTime: cardID*10 + 1},
		)
	}
	// Prefix independence: mutating/appending one item's reviews must
	// not corrupt later prefixes (no shared backing array).
	items[0].Reviews[0].Rating = 9
	items[0].Reviews = append(items[0].Reviews, FSRSReview{Rating: 1, DeltaT: 99})
	if len(items) > 1 && (items[1].Reviews[0].Rating != 3 || len(items[1].Reviews) != 3) {
		t.Errorf("prefix independence violated: items[1] = %+v after mutating items[0]", items[1].Reviews)
	}

	// First retained review: DeltaT must be forced to 0 even when its
	// DeltaDays is > 0 (e.g. after a skipped Manual row), so it is not
	// counted as a long-term review.
	firstItems := GroupRevlogByCard([]RevlogEntry{
		{CardID: 9, Rating: 0, DeltaDays: 3, ReviewTime: 50},
		{CardID: 9, Rating: 3, DeltaDays: 7, ReviewTime: 100},
		{CardID: 9, Rating: 4, DeltaDays: 2, ReviewTime: 200},
	})
	if len(firstItems) != 1 {
		t.Fatalf("first-retained: got %d items, want 1", len(firstItems))
	}
	if firstItems[0].Reviews[0].DeltaT != 0 {
		t.Errorf("first-retained DeltaT = %d, want 0 (first review is never long-term)", firstItems[0].Reviews[0].DeltaT)
	}
	if got := firstItems[0].LongTermReviewCount(); got != 1 {
		t.Errorf("first-retained LongTermReviewCount = %d, want 1 (only the second review)", got)
	}
	// The pre-first skipped days (3) must not leak into the second
	// review: its DeltaT is exactly its own DeltaDays (2).
	if got := firstItems[0].Reviews[1]; got.Rating != 4 || got.DeltaT != 2 {
		t.Errorf("first-retained second review = (%d,%d), want (4,2)", got.Rating, got.DeltaT)
	}

	manyItems := GroupRevlogByCard(manyEntries)
	if len(manyItems) != 20 {
		t.Fatalf("many-cards: got %d items, want 20", len(manyItems))
	}
	for i, item := range manyItems {
		wantRating := uint32((i+1)%4 + 1)
		if len(item.Reviews) != 2 || item.Reviews[0].Rating != wantRating {
			t.Errorf("many-cards item %d first rating = %d, want %d (ascending CardID %d)", i, item.Reviews[0].Rating, wantRating, i+1)
		}
	}
}

func TestComputeParametersRejectsInvalidRatings(t *testing.T) {
	for _, rating := range []uint32{0, 5} {
		t.Run(fmt.Sprintf("rating=%d", rating), func(t *testing.T) {
			items := []FSRSItem{{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0},
				{Rating: 3, DeltaT: 1},
			}}}
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("ComputeParameters panicked for rating %d: %v", rating, recovered)
				}
			}()
			if _, err := ComputeParameters(trainingInput(items, true)); err == nil {
				t.Fatalf("expected an error for rating %d", rating)
			}
		})
	}
}

func TestTrainRejectsInvalidRatings(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("Train panicked on invalid input: %v", recovered)
		}
	}()

	validItem := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}}}
	expectTrainErr := func(name string, items []WeightedFSRSItem, config TrainingConfig) {
		t.Helper()
		if _, err := Train(items, config); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
	withRating := func(rating uint32) []WeightedFSRSItem {
		return []WeightedFSRSItem{{
			Item: FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0},
				{Rating: 3, DeltaT: 1},
			}},
			Weight: 1,
		}}
	}
	expectTrainErr("rating 0", withRating(0), DefaultTrainingConfig())
	expectTrainErr("rating 5", withRating(5), DefaultTrainingConfig())
	expectTrainErr("empty reviews", []WeightedFSRSItem{{Item: FSRSItem{}, Weight: 1}}, DefaultTrainingConfig())

	// Weights must be finite and non-negative.
	for name, weight := range map[string]float64{"NaN weight": math.NaN(), "Inf weight": math.Inf(1), "negative weight": -1, "oversized weight": 1e308} {
		expectTrainErr(name, []WeightedFSRSItem{{Item: validItem, Weight: weight}}, DefaultTrainingConfig())
	}

	// Invalid training configs are rejected instead of being defaulted.
	badConfig := func(mutate func(*TrainingConfig)) TrainingConfig {
		config := DefaultTrainingConfig()
		mutate(&config)
		return config
	}
	validItems := []WeightedFSRSItem{{Item: validItem, Weight: 1}}
	expectTrainErr("LearningRate NaN", validItems, badConfig(func(c *TrainingConfig) { c.LearningRate = math.NaN() }))
	expectTrainErr("LearningRate over cap", validItems, badConfig(func(c *TrainingConfig) { c.LearningRate = 1e308 }))
	expectTrainErr("Gamma over cap", validItems, badConfig(func(c *TrainingConfig) { c.Gamma = 1e308 }))
	expectTrainErr("Gamma negative", validItems, badConfig(func(c *TrainingConfig) { c.Gamma = -1 }))
	expectTrainErr("NumEpochs negative", validItems, badConfig(func(c *TrainingConfig) { c.NumEpochs = -1 }))
	expectTrainErr("NumEpochs over cap", validItems, badConfig(func(c *TrainingConfig) { c.NumEpochs = 1001 }))
	expectTrainErr("BatchSize negative", validItems, badConfig(func(c *TrainingConfig) { c.BatchSize = -1 }))
	expectTrainErr("MaxSeqLen over cap", validItems, badConfig(func(c *TrainingConfig) { c.MaxSeqLen = 1025 }))
	expectTrainErr("NumRelearningSteps over cap", validItems, badConfig(func(c *TrainingConfig) { c.NumRelearningSteps = 1025 }))
	expectTrainErr("BatchSize over cap", validItems, badConfig(func(c *TrainingConfig) { c.BatchSize = 1000001 }))
	expectTrainErr("MaxSeqLen negative", validItems, badConfig(func(c *TrainingConfig) { c.MaxSeqLen = -1 }))
	expectTrainErr("NumRelearningSteps negative", validItems, badConfig(func(c *TrainingConfig) { c.NumRelearningSteps = -1 }))
	expectTrainErr("Gamma NaN", validItems, badConfig(func(c *TrainingConfig) { c.Gamma = math.NaN() }))
	expectTrainErr("LearningRate<0", validItems, badConfig(func(c *TrainingConfig) { c.LearningRate = -1 }))

	// Exact caps are accepted (the bounds are inclusive): raising a cap
	// or flipping > to >= would reject one of these.
	expectTrainOK := func(name string, items []WeightedFSRSItem, config TrainingConfig) {
		t.Helper()
		if _, err := Train(items, config); err != nil {
			t.Errorf("%s: at-cap value rejected: %v", name, err)
		}
	}
	expectTrainOK("weight at cap", []WeightedFSRSItem{{Item: validItem, Weight: 1_000_000}}, badConfig(func(c *TrainingConfig) { c.NumEpochs = 1 }))
	expectTrainOK("weight zero boundary", []WeightedFSRSItem{{Item: validItem, Weight: 0}}, badConfig(func(c *TrainingConfig) { c.NumEpochs = 1 }))
	expectTrainOK("LearningRate at cap", validItems, badConfig(func(c *TrainingConfig) {
		c.NumEpochs = 1
		c.LearningRate = 1_000_000
	}))
	expectTrainOK("Gamma at cap", validItems, badConfig(func(c *TrainingConfig) {
		c.NumEpochs = 1
		c.Gamma = 1_000_000
	}))
	expectTrainOK("BatchSize at cap", validItems, badConfig(func(c *TrainingConfig) {
		c.NumEpochs = 1
		c.BatchSize = 1_000_000
	}))
	expectTrainOK("NumEpochs at cap", validItems, badConfig(func(c *TrainingConfig) { c.NumEpochs = 1000 }))
	expectTrainOK("MaxSeqLen at cap", validItems, badConfig(func(c *TrainingConfig) {
		c.NumEpochs = 1
		c.MaxSeqLen = 1024
	}))
	expectTrainOK("NumRelearningSteps at cap", validItems, badConfig(func(c *TrainingConfig) {
		c.NumEpochs = 1
		c.NumRelearningSteps = 1024
	}))
	// Just above the float caps is rejected (a raised cap would pass).
	expectTrainErr("weight just over cap", []WeightedFSRSItem{{Item: validItem, Weight: 1_000_001}}, badConfig(func(c *TrainingConfig) { c.NumEpochs = 1 }))
	expectTrainErr("LearningRate just over cap", validItems, badConfig(func(c *TrainingConfig) {
		c.NumEpochs = 1
		c.LearningRate = 1_000_001
	}))
	expectTrainErr("Gamma just over cap", validItems, badConfig(func(c *TrainingConfig) {
		c.NumEpochs = 1
		c.Gamma = 1_000_001
	}))

	// An invalid rating beyond the first review is rejected (the loop
	// must reach every review), both through Train and validateItems.
	badSecond := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 9, DeltaT: 1}}}
	expectTrainErr("rating 9 at index 1", []WeightedFSRSItem{{Item: badSecond, Weight: 1}}, DefaultTrainingConfig())
	if err := validateItems([]FSRSItem{validItem}); err != nil {
		t.Errorf("validateItems(valid) = %v, want nil", err)
	}
	if err := validateItems([]FSRSItem{badSecond}); err == nil {
		t.Error("validateItems with rating 9 at index 1: expected an error")
	}

	// The validators must reach every item, not just the first: a valid
	// first item must not mask an invalid second item.
	badItem := FSRSItem{Reviews: []FSRSReview{{Rating: 9, DeltaT: 0}, {Rating: 3, DeltaT: 1}}}
	if err := validateItems([]FSRSItem{validItem, badItem}); err == nil {
		t.Error("validateItems(valid, invalid): expected an error")
	}
	expectTrainErr("second item invalid rating", []WeightedFSRSItem{
		{Item: validItem, Weight: 1},
		{Item: badItem, Weight: 1},
	}, DefaultTrainingConfig())
}

func TestComputeParametersWithEqualInitAndTrainCountsTrains(t *testing.T) {
	items := make([]FSRSItem, 0, 200)
	for i := 0; i < 100; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
		}})
	}
	for i := 0; i < 100; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}})
	}

	result, err := ComputeParameters(trainingInput(items, true))
	if err != nil {
		t.Fatalf("ComputeParameters: %v", err)
	}
	if result.TrainingInfo == nil {
		t.Error("equal init/train counts skipped training; TrainingInfo is nil")
	}
	if result.Metrics == nil {
		t.Error("equal init/train counts skipped training; Metrics is nil")
	}
}

func TestValidateParametersRejectsOutOfBoundsWeights(t *testing.T) {
	for _, test := range []struct {
		name  string
		index int
		value float64
	}{
		{name: "W5", index: 5, value: -1e9},
		{name: "W16", index: 16, value: 0},
		{name: "W20", index: 20, value: 0},
		{name: "W5 over max", index: 5, value: 1e9},
		{name: "W16 over max", index: 16, value: 1e9},
		{name: "W20 over max", index: 20, value: 1e9},
		{name: "W19 zero only", index: 19, value: 0},
		{name: "W17 over max", index: 17, value: 2.5},
		{name: "W18 over max", index: 18, value: 2.5},
		{name: "W19 over max", index: 19, value: 0.9},
	} {
		t.Run(test.name, func(t *testing.T) {
			params := GetDefaultParameters()
			params[test.index] = test.value
			if err := ValidateParameters(params); err == nil {
				t.Errorf("expected %s = %v to be rejected", test.name, test.value)
			}
		})
	}
}

func TestEvaluateParametersRejectsInvalidInput(t *testing.T) {
	items := []FSRSItem{{Reviews: []FSRSReview{
		{Rating: 3, DeltaT: 0},
		{Rating: 5, DeltaT: 1},
	}}}

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("EvaluateParameters panicked: %v", recovered)
		}
	}()
	if _, err := EvaluateParameters(GetDefaultParameters(), items); err == nil {
		t.Error("expected an error for an invalid rating")
	}

	tooMany := append(GetDefaultParameters(), 0)
	if _, err := EvaluateParameters(tooMany, items); err == nil {
		t.Error("expected an error for a parameter slice longer than 21")
	}

	// Length-21 but invalid parameters must be rejected by the
	// ValidateParameters call, with otherwise-valid items.
	validItems := []FSRSItem{{Reviews: []FSRSReview{
		{Rating: 3, DeltaT: 0},
		{Rating: 3, DeltaT: 1},
	}}}
	nanParams := GetDefaultParameters()
	nanParams[5] = math.NaN()
	if _, err := EvaluateParameters(nanParams, validItems); err == nil {
		t.Error("expected an error for a NaN parameter")
	}
	oobParams := GetDefaultParameters()
	oobParams[5] = 1e9
	if _, err := EvaluateParameters(oobParams, validItems); err == nil {
		t.Error("expected an error for an out-of-bounds parameter")
	}
	if _, err := EvaluateParameters(GetDefaultParameters(), nil); err == nil {
		t.Error("expected an error for empty items")
	}

	// Exactly one valid item evaluates successfully.
	oneMetrics, err := EvaluateParameters(GetDefaultParameters(), validItems)
	if err != nil {
		t.Fatalf("EvaluateParameters one item: %v", err)
	}
	if oneMetrics == nil {
		t.Fatal("EvaluateParameters one item: metrics nil, want non-nil")
	}
}

func TestTrainingConfigValidation(t *testing.T) {
	items := generateSyntheticData(10)
	for _, test := range []struct {
		name   string
		config TrainingConfig
	}{
		{name: "negative epochs", config: TrainingConfig{NumEpochs: -1}},
		{name: "negative batch", config: TrainingConfig{BatchSize: -1}},
		{name: "negative max seq", config: TrainingConfig{MaxSeqLen: -1}},
		{name: "negative gamma", config: TrainingConfig{Gamma: -1}},
		{name: "nan learning rate", config: TrainingConfig{LearningRate: math.NaN()}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := ComputeParametersInput{TrainSet: items, Config: &test.config}
			if _, err := ComputeParameters(input); err == nil {
				t.Errorf("expected an error for %s", test.name)
			}
		})
	}
}

func TestGroupRevlogByCardSkipsManualAndSorts(t *testing.T) {
	entries := []RevlogEntry{
		{CardID: 1, Rating: 4, DeltaDays: 3, ReviewTime: 30},
		{CardID: 1, Rating: 0, DeltaDays: 5, ReviewTime: 10},
		{CardID: 1, Rating: 3, DeltaDays: 0, ReviewTime: 0},
		{CardID: 1, Rating: 3, DeltaDays: 1, ReviewTime: 20},
		// DeltaDays out of ReviewTime order: sorting must follow
		// ReviewTime, so this maps to DeltaT=99 between the 1 and 3.
		{CardID: 1, Rating: 4, DeltaDays: 99, ReviewTime: 25},
	}

	items := GroupRevlogByCard(entries)
	if len(items) != 3 {
		t.Fatalf("got %d items, want 3 after dropping the Manual review", len(items))
	}

	wantRatings := [][]uint32{{3, 3}, {3, 3, 4}, {3, 3, 4, 4}}
	// The Manual row at t=10 (DeltaDays 5) is skipped, so the next
	// retained review accumulates it: DeltaT = 5 + 1 = 6.
	wantDeltaTs := [][]uint32{{0, 6}, {0, 6, 99}, {0, 6, 99, 3}}
	for i, want := range wantRatings {
		if len(items[i].Reviews) != len(want) {
			t.Fatalf("item %d: got %d reviews, want %d", i, len(items[i].Reviews), len(want))
		}
		for j, rating := range want {
			if items[i].Reviews[j].Rating != rating {
				t.Errorf("item %d review %d: rating = %d, want %d", i, j, items[i].Reviews[j].Rating, rating)
			}
			if items[i].Reviews[j].DeltaT != wantDeltaTs[i][j] {
				t.Errorf("item %d review %d: DeltaT = %d, want %d (ReviewTime order, DeltaDays mapped)", i, j, items[i].Reviews[j].DeltaT, wantDeltaTs[i][j])
			}
		}
	}

	// Equal ReviewTimes (16 each at t=10/20/30, interleaved input,
	// well past the pdqsort insertion threshold) keep input order
	// within each timestamp: the within-card sort must be stable.
	var equalEntries []RevlogEntry
	for i := 0; i < 48; i++ {
		equalEntries = append(equalEntries, RevlogEntry{
			CardID:     7,
			Rating:     uint32(i%4 + 1),
			DeltaDays:  uint32(100 + i),
			ReviewTime: int64(10 + (i%3)*10),
		})
	}
	equalItems := GroupRevlogByCard(equalEntries)
	if len(equalItems) != 47 {
		t.Fatalf("equal-time: got %d items, want 47", len(equalItems))
	}
	last := equalItems[len(equalItems)-1]
	if len(last.Reviews) != 48 {
		t.Fatalf("equal-time last item reviews = %d, want 48", len(last.Reviews))
	}
	pos := 0
	for _, tm := range []int64{10, 20, 30} {
		for i := 0; i < 48; i++ {
			if int64(10+(i%3)*10) != tm {
				continue
			}
			wantRating := uint32(i%4 + 1)
			wantDelta := uint32(100 + i)
			if pos == 0 {
				wantDelta = 0 // first retained review DeltaT is forced to 0
			}
			got := last.Reviews[pos]
			if got.Rating != wantRating || got.DeltaT != wantDelta {
				t.Errorf("equal-time review %d = (%d,%d), want (%d,%d) from input %d (stable order)", pos, got.Rating, got.DeltaT, wantRating, wantDelta, i)
			}
			pos++
		}
	}

	// Two consecutive skipped rows: their DeltaDays both accumulate
	// into the next retained review (5 + 7 + 1 = 13).
	twoSkipItems := GroupRevlogByCard([]RevlogEntry{
		{CardID: 11, Rating: 3, DeltaDays: 0, ReviewTime: 0},
		{CardID: 11, Rating: 0, DeltaDays: 5, ReviewTime: 10},
		{CardID: 11, Rating: 5, DeltaDays: 7, ReviewTime: 20},
		{CardID: 11, Rating: 4, DeltaDays: 1, ReviewTime: 30},
	})
	if len(twoSkipItems) != 1 {
		t.Fatalf("two-skip: got %d items, want 1", len(twoSkipItems))
	}
	if got := twoSkipItems[0].Reviews[1]; got.Rating != 4 || got.DeltaT != 13 {
		t.Errorf("two-skip second review = (%d,%d), want (4,13) (skipped days summed)", got.Rating, got.DeltaT)
	}

	// Saturation: accumulated skipped days saturate at max uint32
	// instead of wrapping to a same-day DeltaT.
	satItems := GroupRevlogByCard([]RevlogEntry{
		{CardID: 12, Rating: 3, DeltaDays: 0, ReviewTime: 0},
		{CardID: 12, Rating: 0, DeltaDays: 4294967295, ReviewTime: 10},
		{CardID: 12, Rating: 4, DeltaDays: 1, ReviewTime: 20},
	})
	if len(satItems) != 1 {
		t.Fatalf("saturation: got %d items, want 1", len(satItems))
	}
	if got := satItems[0].Reviews[1]; got.Rating != 4 || got.DeltaT != 4294967295 {
		t.Errorf("saturation second review = (%d,%d), want (4,4294967295) (saturated, not wrapped to 0)", got.Rating, got.DeltaT)
	}
}

func TestComputeParametersRejectsEmptyInput(t *testing.T) {
	if _, err := ComputeParameters(ComputeParametersInput{}); err == nil {
		t.Fatal("expected an error for an empty training set")
	}
}

func TestTrainRejectsEmptyAndFilteredInput(t *testing.T) {
	if _, err := Train(nil, DefaultTrainingConfig()); err == nil {
		t.Fatal("expected an error for an empty training set")
	}

	items := []WeightedFSRSItem{{
		Item: FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 3, DeltaT: 2},
		}},
		Weight: 1,
	}}
	config := DefaultTrainingConfig()
	config.MaxSeqLen = 2
	if _, err := Train(items, config); err == nil {
		t.Fatal("expected an error when every item is filtered by MaxSeqLen")
	}

	// Items with fewer than two reviews cannot be scored and are rejected.
	if _, err := Train([]WeightedFSRSItem{{Item: FSRSItem{}, Weight: 1}}, DefaultTrainingConfig()); err == nil {
		t.Fatal("expected an error for an item with no reviews")
	}
	single := []WeightedFSRSItem{{
		Item:   FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}}},
		Weight: 1,
	}}
	if _, err := Train(single, DefaultTrainingConfig()); err == nil {
		t.Fatal("expected an error for a single-review item")
	}

	// An item with exactly MaxSeqLen reviews is retained (boundary), so
	// training succeeds and moves parameters.
	exactItems := []WeightedFSRSItem{{
		Item:   FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 2}}},
		Weight: 1,
	}}
	exactConfig := DefaultTrainingConfig()
	exactConfig.MaxSeqLen = 2
	exactConfig.NumEpochs = 2
	exactResult, err := Train(exactItems, exactConfig)
	if err != nil {
		t.Fatalf("Train len==MaxSeqLen: %v", err)
	}
	movedExact := false
	for i := range exactResult.Parameters {
		if exactResult.Parameters[i] != defaultParameters[i] {
			movedExact = true
			break
		}
	}
	if !movedExact {
		t.Error("len==MaxSeqLen item was filtered out or never trained (parameters unchanged)")
	}

	// Mixed set: filtering removes only some items (2 of 4). totalSize
	// must be the filtered count — computing it before FilterBySeqLen
	// would corrupt L2 scaling, the LR schedule length, and
	// ProgressState.ItemsTotal, all pinned here.
	mixedItems := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 2}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 5}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 4, DeltaT: 0}, {Rating: 4, DeltaT: 2}, {Rating: 3, DeltaT: 7}, {Rating: 3, DeltaT: 9}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 4}, {Rating: 3, DeltaT: 9}, {Rating: 4, DeltaT: 12}}}, Weight: 1},
	}
	mixedConfig := DefaultTrainingConfig()
	mixedConfig.NumEpochs = 3
	mixedConfig.BatchSize = 1
	mixedConfig.MaxSeqLen = 3
	var lastState ProgressState
	mixedResult, err := TrainWithProgress(mixedItems, mixedConfig, func(state ProgressState) {
		lastState = state
	})
	if err != nil {
		t.Fatalf("Train mixed filtered: %v", err)
	}
	if lastState.ItemsTotal != 2 {
		t.Errorf("mixed filtered ItemsTotal = %d, want 2 (filtered count)", lastState.ItemsTotal)
	}
	if !trainedApproxEqual(mixedResult.BestLoss, 0.10357611696070501, 1e-12) {
		t.Errorf("mixed filtered BestLoss = %.17g, want pinned 0.10357611696070501", mixedResult.BestLoss)
	}
	if !trainedApproxEqual(mixedResult.FinalLoss, 0.10669689780588019, 1e-12) {
		t.Errorf("mixed filtered FinalLoss = %.17g, want pinned 0.10669689780588019", mixedResult.FinalLoss)
	}
}

func TestFilterBySeqLen(t *testing.T) {
	items := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: make([]FSRSReview, 2)}, Weight: 0.1},
		{Item: FSRSItem{Reviews: make([]FSRSReview, 3)}, Weight: 0.2},
		{Item: FSRSItem{Reviews: make([]FSRSReview, 4)}, Weight: 0.3},
	}
	filtered := FilterBySeqLen(items, 3)
	wantLens := []int{2, 3}
	wantWeights := []float64{0.1, 0.2}
	if len(filtered) != len(wantLens) {
		t.Fatalf("got %d items, want %d", len(filtered), len(wantLens))
	}
	for i := range wantLens {
		if len(filtered[i].Item.Reviews) != wantLens[i] {
			t.Errorf("item %d: reviews = %d, want %d", i, len(filtered[i].Item.Reviews), wantLens[i])
		}
		if filtered[i].Weight != wantWeights[i] {
			t.Errorf("item %d: weight = %v, want %v", i, filtered[i].Weight, wantWeights[i])
		}
	}
}

func TestComputeParametersInsufficientDataReturnsDefaults(t *testing.T) {
	items := []FSRSItem{
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}},
		{Reviews: []FSRSReview{{Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 5}, {Rating: 4, DeltaT: 10}}},
	}

	result, err := ComputeParameters(trainingInput(items, true))
	if err != nil {
		t.Fatalf("ComputeParameters: %v", err)
	}
	for i := range result.Parameters {
		if !approxEqual(result.Parameters[i], defaultParameters[i], 1e-12) {
			t.Errorf("W[%d] = %v, want default %v", i, result.Parameters[i], defaultParameters[i])
		}
	}
	if result.TrainingInfo != nil {
		t.Error("TrainingInfo should be nil on the insufficient-data path")
	}
	if result.Metrics != nil {
		t.Error("Metrics should be nil on the insufficient-data path")
	}

	// Discriminating <8 fixture: outlier filtering keeps 7 init items
	// (the delta=20 group) whose initialized S0 differs from defaults,
	// so deleting the len<8 guard would return initialized S0 instead
	// of pure defaults.
	mkInit := func(deltaT uint32, count int) []FSRSItem {
		out := make([]FSRSItem, 0, count)
		for i := 0; i < count; i++ {
			out = append(out, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: deltaT}}})
		}
		return out
	}
	lt8Items := append(append(mkInit(10, 7), mkInit(20, 7)...), mkInit(30, 6)...)
	lt8Init, lt8Train := PrepareTrainingData(lt8Items)
	if len(lt8Init)+len(lt8Train) >= 8 {
		t.Fatalf("lt8 fixture prepared %d items, want < 8", len(lt8Init)+len(lt8Train))
	}
	if len(lt8Init) == 0 {
		t.Fatal("lt8 fixture has no surviving init items")
	}
	lt8S0, _, err := InitializeStabilityParameters(lt8Init, CalculateAverageRecall(append(append([]FSRSItem(nil), lt8Init...), lt8Train...)))
	if err != nil {
		t.Fatalf("InitializeStabilityParameters lt8: %v", err)
	}
	if lt8S0[0] == defaultParameters[0] && lt8S0[1] == defaultParameters[1] {
		t.Fatalf("lt8 initialized S0 %v equals defaults, fixture does not discriminate", lt8S0)
	}
	lt8Result, err := ComputeParameters(trainingInput(lt8Items, true))
	if err != nil {
		t.Fatalf("ComputeParameters lt8: %v", err)
	}
	for i := range lt8Result.Parameters {
		if !approxEqual(lt8Result.Parameters[i], defaultParameters[i], 1e-12) {
			t.Errorf("lt8 W[%d] = %v, want default %v (len<8 guard)", i, lt8Result.Parameters[i], defaultParameters[i])
		}
	}
	for i := 0; i < 4; i++ {
		if lt8Result.InitialStability[i] != defaultParameters[i] {
			t.Errorf("lt8 InitialStability[%d] = %v, want default %v", i, lt8Result.InitialStability[i], defaultParameters[i])
		}
	}

	// Exactly 8 prepared items (7 init + 1 train in the kept bucket)
	// must NOT take the defaults path: the initialized S0 is returned.
	exact8Items := append(append([]FSRSItem(nil), lt8Items...),
		FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 20}, {Rating: 4, DeltaT: 10}}})
	ex8Init, ex8Train := PrepareTrainingData(exact8Items)
	if len(ex8Init)+len(ex8Train) != 8 {
		t.Fatalf("exact8 fixture prepared %d items, want 8", len(ex8Init)+len(ex8Train))
	}
	exact8Result, err := ComputeParameters(trainingInput(exact8Items, true))
	if err != nil {
		t.Fatalf("ComputeParameters exact8: %v", err)
	}
	for i := 0; i < 4; i++ {
		if !approxEqual(exact8Result.Parameters[i], lt8S0[i], 1e-9) {
			t.Errorf("exact8 S0[%d] = %v, want initialized %v (not defaults)", i, exact8Result.Parameters[i], lt8S0[i])
		}
		if !approxEqual(exact8Result.InitialStability[i], lt8S0[i], 1e-9) {
			t.Errorf("exact8 InitialStability[%d] = %v, want initialized %v", i, exact8Result.InitialStability[i], lt8S0[i])
		}
	}
	if exact8Result.Metrics != nil {
		t.Error("exact8 Metrics should be nil on the insufficient-train return")
	}
	if exact8Result.TrainingInfo != nil {
		t.Error("exact8 TrainingInfo should be nil on the insufficient-train return")
	}
}

func TestComputeParametersInsufficientTrainReturnsInitialized(t *testing.T) {
	items := make([]FSRSItem, 0, 60)
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)
	allItems := append(append([]FSRSItem(nil), initItems...), trainItems...)
	avgRecall := CalculateAverageRecall(allItems)
	initialS0, _, err := InitializeStabilityParameters(initItems, avgRecall)
	if err != nil {
		t.Fatalf("InitializeStabilityParameters: %v", err)
	}

	result, err := ComputeParameters(trainingInput(items, true))
	if err != nil {
		t.Fatalf("ComputeParameters: %v", err)
	}
	if result.TrainingInfo != nil {
		t.Error("TrainingInfo should be nil on the insufficient-train-data path")
	}
	for i := 0; i < 4; i++ {
		if !approxEqual(result.Parameters[i], initialS0[i], 1e-9) {
			t.Errorf("S0[%d] = %v, want initialized %v", i, result.Parameters[i], initialS0[i])
		}
	}

	// Same fixture with short-term disabled: W[17:20] zero on this
	// return path too, while S0 stays initialized.
	disabledResult, err := ComputeParameters(trainingInput(items, false))
	if err != nil {
		t.Fatalf("ComputeParameters disabled insufficient-train: %v", err)
	}
	for _, index := range []int{17, 18, 19} {
		if disabledResult.Parameters[index] != 0 {
			t.Errorf("disabled insufficient-train W[%d] = %v, want 0", index, disabledResult.Parameters[index])
		}
	}
	for i := 0; i < 4; i++ {
		if !approxEqual(disabledResult.Parameters[i], initialS0[i], 1e-9) {
			t.Errorf("disabled insufficient-train S0[%d] = %v, want initialized %v", i, disabledResult.Parameters[i], initialS0[i])
		}
		if !approxEqual(result.InitialStability[i], initialS0[i], 1e-9) {
			t.Errorf("insufficient-train InitialStability[%d] = %v, want initialized %v", i, result.InitialStability[i], initialS0[i])
		}
		if !approxEqual(disabledResult.InitialStability[i], initialS0[i], 1e-9) {
			t.Errorf("disabled insufficient-train InitialStability[%d] = %v, want initialized %v", i, disabledResult.InitialStability[i], initialS0[i])
		}
	}

	// Boundary: exactly 63 prepared training items must not train;
	// exactly 64 must. (Identical train-type items: init=0, train=N.)
	mkTrainItems := func(n int) []FSRSItem {
		out := make([]FSRSItem, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}})
		}
		return out
	}
	for _, tc := range []struct {
		name        string
		n           int
		wantTrained bool
	}{
		{"63 train items", 63, false},
		{"64 train items", 64, true},
	} {
		boundaryResult, err := ComputeParameters(trainingInput(mkTrainItems(tc.n), true))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.wantTrained {
			if boundaryResult.TrainingInfo == nil {
				t.Errorf("%s: TrainingInfo nil, want trained at exactly 64", tc.name)
			}
			if boundaryResult.Metrics == nil {
				t.Errorf("%s: Metrics nil, want trained at exactly 64", tc.name)
			}
		} else {
			if boundaryResult.TrainingInfo != nil {
				t.Errorf("%s: TrainingInfo non-nil, want initialized-only at 63", tc.name)
			}
			if boundaryResult.Metrics != nil {
				t.Errorf("%s: Metrics non-nil, want initialized-only at 63", tc.name)
			}
			for i := 0; i < 4; i++ {
				if boundaryResult.InitialStability[i] != defaultParameters[i] {
					t.Errorf("%s InitialStability[%d] = %v, want default %v (no init items)", tc.name, i, boundaryResult.InitialStability[i], defaultParameters[i])
				}
			}
		}
	}

	// Guard operand: allItems >= 64 but trainItems < 64 must NOT train
	// (100 init + 30 train). A len(allItems)<64 guard would train here.
	guardItems := make([]FSRSItem, 0, 130)
	for i := 0; i < 100; i++ {
		guardItems = append(guardItems, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}}})
	}
	for i := 0; i < 30; i++ {
		guardItems = append(guardItems, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}})
	}
	guardInit, guardTrain := PrepareTrainingData(guardItems)
	if len(guardTrain) >= 64 {
		t.Fatalf("guard fixture train = %d, want < 64 (all = %d)", len(guardTrain), len(guardInit)+len(guardTrain))
	}
	if len(guardInit)+len(guardTrain) < 64 {
		t.Fatalf("guard fixture all = %d, want >= 64", len(guardInit)+len(guardTrain))
	}
	guardS0, _, err := InitializeStabilityParameters(guardInit, CalculateAverageRecall(append(append([]FSRSItem(nil), guardInit...), guardTrain...)))
	if err != nil {
		t.Fatalf("InitializeStabilityParameters guard fixture: %v", err)
	}
	guardResult, err := ComputeParameters(trainingInput(guardItems, true))
	if err != nil {
		t.Fatalf("ComputeParameters guard fixture: %v", err)
	}
	if guardResult.TrainingInfo != nil {
		t.Error("guard fixture: TrainingInfo non-nil, want initialized-only (train<64 despite all>=64)")
	}
	if guardResult.Metrics != nil {
		t.Error("guard fixture: Metrics non-nil, want initialized-only")
	}
	for i := 0; i < 4; i++ {
		if !approxEqual(guardResult.Parameters[i], guardS0[i], 1e-9) {
			t.Errorf("guard fixture S0[%d] = %v, want initialized %v", i, guardResult.Parameters[i], guardS0[i])
		}
		if !approxEqual(guardResult.InitialStability[i], guardS0[i], 1e-9) {
			t.Errorf("guard fixture InitialStability[%d] = %v, want initialized %v", i, guardResult.InitialStability[i], guardS0[i])
		}
	}
}

func TestOptimizeParameters(t *testing.T) {
	params, err := OptimizeParameters(generateSyntheticData(100), false)
	if err != nil {
		t.Fatalf("OptimizeParameters: %v", err)
	}
	if len(params) != NumParams {
		t.Fatalf("got %d parameters, want %d", len(params), NumParams)
	}
	for _, index := range []int{17, 18, 19} {
		if params[index] != 0 {
			t.Errorf("W[%d] = %v, want 0 when short-term is disabled", index, params[index])
		}
	}

	enabledParams, err := OptimizeParameters(generateSyntheticData(100), true)
	if err != nil {
		t.Fatalf("OptimizeParameters enabled: %v", err)
	}
	if enabledParams[19] < 0.01 {
		t.Errorf("W[19] = %v, want >= 0.01 when short-term is enabled (not zeroed)", enabledParams[19])
	}

	// Trained fixture (>= 64 prepared train items): OptimizeParameters
	// must match ComputeParameters with DefaultTrainingConfig carrying
	// the same EnableShortTerm flag, and must propagate its error.
	suffItems := generateSyntheticData(500)
	wantResult, err := ComputeParameters(trainingInput(suffItems, true))
	if err != nil {
		t.Fatalf("ComputeParameters suff: %v", err)
	}
	if wantResult.TrainingInfo == nil {
		t.Fatal("suff fixture did not train")
	}
	gotParams, err := OptimizeParameters(suffItems, true)
	if err != nil {
		t.Fatalf("OptimizeParameters suff: %v", err)
	}
	for i := range wantResult.Parameters {
		if !approxEqual(gotParams[i], wantResult.Parameters[i], 1e-12) {
			t.Errorf("OptimizeParameters W[%d] = %v, want ComputeParameters(DefaultTrainingConfig) %v", i, gotParams[i], wantResult.Parameters[i])
		}
	}
	badItems := []FSRSItem{{Reviews: []FSRSReview{{Rating: 5, DeltaT: 0}, {Rating: 3, DeltaT: 1}}}}
	if _, err := OptimizeParameters(badItems, true); err == nil {
		t.Error("OptimizeParameters with invalid rating: expected an error")
	}
}

func TestComputeParametersNilConfigUsesDefaults(t *testing.T) {
	items := generateSyntheticData(10)
	result, err := ComputeParameters(ComputeParametersInput{TrainSet: items})
	if err != nil {
		t.Fatalf("ComputeParameters: %v", err)
	}
	if len(result.Parameters) != NumParams {
		t.Fatalf("got %d parameters, want %d", len(result.Parameters), NumParams)
	}
	// Exact parameters for this fixture: the nil-config defaults path
	// returns the initialized defaults incl. non-zero W[17:20]; a zero
	// TrainingConfig{} would zero the short-term block instead.
	for i := range result.Parameters {
		if !approxEqual(result.Parameters[i], defaultParameters[i], 1e-12) {
			t.Errorf("nil-config W[%d] = %v, want default %v", i, result.Parameters[i], defaultParameters[i])
		}
	}
	for _, index := range []int{17, 18, 19} {
		if result.Parameters[index] == 0 {
			t.Errorf("nil-config W[%d] = 0, want non-zero default %v", index, defaultParameters[index])
		}
	}

	// Trained nil-config case: on a >=64-train fixture the result must
	// match the explicit DefaultTrainingConfig run exactly (Gamma/Seed
	// defaults only diverge from a zero config while training).
	suffItems := generateSyntheticData(500)
	nilTrained, err := ComputeParameters(ComputeParametersInput{TrainSet: suffItems})
	if err != nil {
		t.Fatalf("ComputeParameters nil-config trained: %v", err)
	}
	if nilTrained.TrainingInfo == nil {
		t.Fatal("nil-config suff TrainingInfo nil, want trained")
	}
	explicitTrained, err := ComputeParameters(trainingInput(suffItems, true))
	if err != nil {
		t.Fatalf("ComputeParameters explicit-default trained: %v", err)
	}
	for i := range nilTrained.Parameters {
		if !approxEqual(nilTrained.Parameters[i], explicitTrained.Parameters[i], 1e-12) {
			t.Errorf("nil-config trained W[%d] = %v, want explicit-default %v", i, nilTrained.Parameters[i], explicitTrained.Parameters[i])
		}
	}
}

func TestTrainZeroConfigUsesDefaults(t *testing.T) {
	items := []WeightedFSRSItem{{
		Item: FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}},
		Weight: 1,
	}}
	result, err := Train(items, TrainingConfig{})
	if err != nil {
		t.Fatalf("Train: %v", err)
	}
	if len(result.Parameters) != NumParams {
		t.Fatalf("got %d parameters, want %d", len(result.Parameters), NumParams)
	}
	if result.Epochs != DefaultTrainingConfig().NumEpochs {
		t.Errorf("Epochs = %d, want default %d", result.Epochs, DefaultTrainingConfig().NumEpochs)
	}
	if math.IsNaN(result.BestLoss) || math.IsInf(result.BestLoss, 0) {
		t.Errorf("BestLoss = %v, want finite", result.BestLoss)
	}
	moved := false
	for i := 0; i < 17; i++ {
		if result.Parameters[i] != defaultParameters[i] {
			moved = true
			break
		}
	}
	if !moved {
		t.Error("no non-short-term parameter moved under the zero config (learning-rate defaulting missing?)")
	}

	// Exact oracle for TrainingConfig{} on a multi-item, long-history
	// fixture: pins every normalizeTrainingConfig default (NumEpochs,
	// BatchSize, LearningRate, MaxSeqLen, NumRelearningSteps) at once —
	// cross-defaulted fields (BatchSize=NumEpochs, LR=Gamma,
	// MaxSeqLen=NumEpochs) all land elsewhere.
	mk := func(reviews ...FSRSReview) WeightedFSRSItem {
		return WeightedFSRSItem{Item: FSRSItem{Reviews: reviews}, Weight: 1}
	}
	zeroItems := []WeightedFSRSItem{
		mk(FSRSReview{Rating: 3, DeltaT: 0}, FSRSReview{Rating: 3, DeltaT: 2}, FSRSReview{Rating: 4, DeltaT: 3}, FSRSReview{Rating: 3, DeltaT: 5}, FSRSReview{Rating: 4, DeltaT: 8}, FSRSReview{Rating: 3, DeltaT: 13}, FSRSReview{Rating: 2, DeltaT: 21}, FSRSReview{Rating: 4, DeltaT: 34}),
		mk(FSRSReview{Rating: 2, DeltaT: 0}, FSRSReview{Rating: 3, DeltaT: 1}, FSRSReview{Rating: 3, DeltaT: 4}, FSRSReview{Rating: 4, DeltaT: 6}, FSRSReview{Rating: 3, DeltaT: 9}, FSRSReview{Rating: 4, DeltaT: 15}, FSRSReview{Rating: 3, DeltaT: 24}, FSRSReview{Rating: 4, DeltaT: 38}),
		mk(FSRSReview{Rating: 4, DeltaT: 0}, FSRSReview{Rating: 4, DeltaT: 3}, FSRSReview{Rating: 3, DeltaT: 7}, FSRSReview{Rating: 3, DeltaT: 12}, FSRSReview{Rating: 2, DeltaT: 19}, FSRSReview{Rating: 3, DeltaT: 28}, FSRSReview{Rating: 4, DeltaT: 41}, FSRSReview{Rating: 3, DeltaT: 60}),
		mk(FSRSReview{Rating: 1, DeltaT: 0}, FSRSReview{Rating: 3, DeltaT: 5}, FSRSReview{Rating: 3, DeltaT: 11}, FSRSReview{Rating: 4, DeltaT: 17}, FSRSReview{Rating: 3, DeltaT: 25}, FSRSReview{Rating: 4, DeltaT: 36}, FSRSReview{Rating: 3, DeltaT: 52}, FSRSReview{Rating: 4, DeltaT: 77}),
		mk(FSRSReview{Rating: 3, DeltaT: 0}, FSRSReview{Rating: 4, DeltaT: 1}, FSRSReview{Rating: 3, DeltaT: 3}, FSRSReview{Rating: 3, DeltaT: 8}, FSRSReview{Rating: 4, DeltaT: 14}, FSRSReview{Rating: 3, DeltaT: 22}, FSRSReview{Rating: 3, DeltaT: 33}, FSRSReview{Rating: 2, DeltaT: 49}),
		mk(FSRSReview{Rating: 2, DeltaT: 0}, FSRSReview{Rating: 2, DeltaT: 2}, FSRSReview{Rating: 3, DeltaT: 5}, FSRSReview{Rating: 4, DeltaT: 9}, FSRSReview{Rating: 4, DeltaT: 16}, FSRSReview{Rating: 3, DeltaT: 26}, FSRSReview{Rating: 4, DeltaT: 40}, FSRSReview{Rating: 3, DeltaT: 61}),
		mk(FSRSReview{Rating: 4, DeltaT: 0}, FSRSReview{Rating: 3, DeltaT: 4}, FSRSReview{Rating: 4, DeltaT: 9}, FSRSReview{Rating: 3, DeltaT: 15}, FSRSReview{Rating: 3, DeltaT: 23}, FSRSReview{Rating: 4, DeltaT: 35}, FSRSReview{Rating: 3, DeltaT: 54}, FSRSReview{Rating: 4, DeltaT: 80}),
		mk(FSRSReview{Rating: 3, DeltaT: 0}, FSRSReview{Rating: 1, DeltaT: 6}, FSRSReview{Rating: 3, DeltaT: 13}, FSRSReview{Rating: 4, DeltaT: 20}, FSRSReview{Rating: 3, DeltaT: 30}, FSRSReview{Rating: 3, DeltaT: 44}, FSRSReview{Rating: 4, DeltaT: 65}, FSRSReview{Rating: 3, DeltaT: 95}),
	}
	zeroResult, err := Train(zeroItems, TrainingConfig{})
	if err != nil {
		t.Fatalf("Train zero-config oracle: %v", err)
	}
	if !trainedApproxEqual(zeroResult.BestLoss, 0.074775768454804825, 1e-12) {
		t.Errorf("zero-config BestLoss = %.17g, want pinned 0.074775768454804825", zeroResult.BestLoss)
	}
	if !trainedApproxEqual(zeroResult.FinalLoss, 0.074775768454804825, 1e-12) {
		t.Errorf("zero-config FinalLoss = %.17g, want pinned 0.074775768454804825", zeroResult.FinalLoss)
	}
	wantZeroParams := []float64{0.3154923044420125, 1.3998564382172076, 2.414558623522344, 8.408998200605389, 6.311642533537045, 0.9487068011560034, 2.9184123423337787, 0.10086683990926588, 1.9878009450850491, 0.049663482637235384, 0.910630279837581, 1.5849971365333648, 0.001, 0.3630192499651858, 1.7507613456510647, 0.7183610723247061, 1.9882153213315472, 0, 0, 0, 0.256449788416573}
	for i, want := range wantZeroParams {
		if !trainedApproxEqual(zeroResult.Parameters[i], want, 1e-12) {
			t.Errorf("zero-config W[%d] = %.17g, want pinned %.17g", i, zeroResult.Parameters[i], want)
		}
	}

	// BatchSize default (512) vs MaxSeqLen default (64): with more than
	// 64 items the batch count differs (1 batch of 512 vs 2 batches of
	// 64), rescaling the epoch-loss mean.
	manyResult, err := Train(RecencyWeightedItems(generateSyntheticData(100)), TrainingConfig{})
	if err != nil {
		t.Fatalf("Train zero-config 100 items: %v", err)
	}
	if !trainedApproxEqual(manyResult.BestLoss, 37.809038306010422, 1e-9) {
		t.Errorf("zero-config 100-item BestLoss = %.17g, want pinned 37.809038306010422 (BatchSize default 512)", manyResult.BestLoss)
	}
	if !trainedApproxEqual(manyResult.FinalLoss, 37.809038306010422, 1e-9) {
		t.Errorf("zero-config 100-item FinalLoss = %.17g, want pinned 37.809038306010422", manyResult.FinalLoss)
	}

	// MaxSeqLen default (64) vs BatchSize default (512): a 100-review
	// item is filtered out under the correct default but retained under
	// the swapped one, changing the training set and the loss.
	longReviews := make([]FSRSReview, 100)
	for i := range longReviews {
		longReviews[i] = FSRSReview{Rating: 3, DeltaT: 1}
	}
	longReviews[0].DeltaT = 0
	longMixed := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 2}}}, Weight: 1},
		{Item: FSRSItem{Reviews: longReviews}, Weight: 1},
	}
	longResult, err := Train(longMixed, TrainingConfig{})
	if err != nil {
		t.Fatalf("Train zero-config long history: %v", err)
	}
	if !trainedApproxEqual(longResult.BestLoss, 0.089712155266328558, 1e-12) {
		t.Errorf("zero-config long-history BestLoss = %.17g, want pinned 0.089712155266328558 (MaxSeqLen default 64)", longResult.BestLoss)
	}
	if !trainedApproxEqual(longResult.FinalLoss, 0.089712155266328558, 1e-12) {
		t.Errorf("zero-config long-history FinalLoss = %.17g, want pinned 0.089712155266328558", longResult.FinalLoss)
	}

	// NumRelearningSteps default (1) vs NumEpochs default (5): with
	// short-term enabled, the steps=5 W17/W18 ceiling clips differently
	// during lapse training, moving the pinned values below.
	lapseZero := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 3}}}, Weight: 1},
	}
	stResult, err := Train(lapseZero, TrainingConfig{EnableShortTerm: true})
	if err != nil {
		t.Fatalf("Train zero-config short-term: %v", err)
	}
	if !trainedApproxEqual(stResult.BestLoss, 0.40379681707423887, 1e-12) {
		t.Errorf("zero-config short-term BestLoss = %.17g, want pinned 0.40379681707423887", stResult.BestLoss)
	}
	for i, want := range map[int]float64{17: 0.42452271577889561, 18: 0.20833044648760776} {
		if !trainedApproxEqual(stResult.Parameters[i], want, 1e-12) {
			t.Errorf("zero-config short-term W[%d] = %.17g, want pinned %.17g (NumRelearningSteps default 1)", i, stResult.Parameters[i], want)
		}
	}
}

func TestFilterOutlierSortsGroupsForRemoval(t *testing.T) {
	items := make([]FSRSItem, 0, 50)
	for i := 0; i < 15; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
		}})
	}
	for i := 0; i < 10; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 2},
		}})
	}
	for i := 0; i < 15; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}})
	}
	for i := 0; i < 10; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 2},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)
	if len(initItems) != 15 {
		t.Errorf("got %d init items, want the 15-item 1-day group", len(initItems))
	}
	if len(trainItems) != 15 {
		t.Errorf("got %d train items, want the 15-item 1-day group", len(trainItems))
	}
}

func TestRunChunkedBoundaries(t *testing.T) {
	ran := 0
	runChunked(0, 4, func(int) { ran++ })
	if ran != 0 {
		t.Errorf("runChunked(0 chunks) ran process %d times, want 0", ran)
	}

	for _, limit := range []int{0, -1, 1} {
		var seen []int
		runChunked(5, limit, func(index int) { seen = append(seen, index) })
		if len(seen) != 5 {
			t.Fatalf("limit %d: ran %d chunks, want 5", limit, len(seen))
		}
		for index, got := range seen {
			if got != index {
				t.Errorf("limit %d: chunk order = %v, want sequential 0..4", limit, seen)
				break
			}
		}
	}

	counts := make([]int32, 7)
	runChunked(7, 16, func(index int) {
		atomic.AddInt32(&counts[index], 1)
	})
	for index, count := range counts {
		if count != 1 {
			t.Errorf("chunk %d ran %d times, want exactly 1", index, count)
		}
	}

	// A panic in a worker must propagate to the caller after all workers
	// join: the recovered value is the worker's own panic value and every
	// index ran exactly once before propagation.
	panicCounts := make([]int32, 4)
	func() {
		defer func() {
			recovered := recover()
			if recovered != "chunk boom" {
				t.Errorf("runChunked recovered %v, want the worker panic value %q", recovered, "chunk boom")
			}
			for index, count := range panicCounts {
				if count != 1 {
					t.Errorf("chunk %d ran %d times before propagation, want exactly 1", index, count)
				}
			}
		}()
		runChunked(4, 4, func(index int) {
			atomic.AddInt32(&panicCounts[index], 1)
			if index == 2 {
				panic("chunk boom")
			}
		})
	}()

	// At most `limit` process calls run concurrently: the caller plus
	// limit-1 goroutines. Spawning limit goroutines would exceed it.
	var inFlight, maxInFlight int32
	runChunked(8, 2, func(index int) {
		cur := atomic.AddInt32(&inFlight, 1)
		for {
			m := atomic.LoadInt32(&maxInFlight)
			if cur <= m || atomic.CompareAndSwapInt32(&maxInFlight, m, cur) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
	})
	if maxInFlight > 2 {
		t.Errorf("runChunked(8, 2) max in-flight = %d, want <= 2", maxInFlight)
	}
	if maxInFlight < 1 {
		t.Error("runChunked(8, 2) never ran a chunk")
	}

	// Every chunk panics: exactly one panic value propagates (exercised
	// under -race for concurrent recording).
	func() {
		defer func() {
			recovered := recover()
			s, ok := recovered.(string)
			if !ok || !strings.HasPrefix(s, "boom-") {
				t.Errorf("all-panic runChunked recovered %v, want a chunk panic value boom-*", recovered)
			}
		}()
		runChunked(4, 4, func(index int) {
			panic(fmt.Sprintf("boom-%d", index))
		})
	}()
}

func TestBatchGradientParallelMatchesSequential(t *testing.T) {
	items := generateSyntheticData(200)
	if len(items) > 100 {
		items = items[:100]
	}
	batch := make([]WeightedFSRSItem, len(items))
	for i, item := range items {
		batch[i] = WeightedFSRSItem{Item: item, Weight: 0.5 + 0.25*float64(i%4)}
	}

	p := newRuntimeParams(defaultParameters, true)
	sequential := newBatchGradientWorkers(len(batch), 1)
	parallel := newBatchGradientWorkers(len(batch), 4)

	gradSequential := make([]float64, NumParams)
	gradParallel := make([]float64, NumParams)
	lossSequential := sequential.lossAndGrad(&p, itemChains(batch...), gradSequential)
	lossParallel := parallel.lossAndGrad(&p, itemChains(batch...), gradParallel)

	if !almostEqual(lossSequential, lossParallel, 1e-12) {
		t.Errorf("loss sequential = %v, parallel = %v", lossSequential, lossParallel)
	}
	for i := range gradSequential {
		if !almostEqual(gradSequential[i], gradParallel[i], 1e-12) {
			t.Errorf("W[%d] sequential = %v, parallel = %v", i, gradSequential[i], gradParallel[i])
		}
	}

	// Independent oracle: per-item accumulation without chunking must match
	// the chunked reduction (catches shared chunk-indexing mutants that the
	// 1-vs-4 comparison cannot).
	wantGrad := make([]float64, NumParams)
	var wantLoss float64
	var caches []stepCache
	for _, item := range batch {
		itemLoss, _ := prefixLossAndGradInto(&p, item.Item, item.Weight, wantGrad, &caches)
		wantLoss += itemLoss
	}
	if !almostEqual(lossSequential, wantLoss, batchOracleTol) {
		t.Errorf("loss sequential = %v, independent oracle = %v", lossSequential, wantLoss)
	}
	for i := range wantGrad {
		if !almostEqual(gradSequential[i], wantGrad[i], batchOracleTol) {
			t.Errorf("W[%d] sequential = %v, independent oracle = %v", i, gradSequential[i], wantGrad[i])
		}
	}

	// Reuse: a second call on the same workers and grad buffer must reproduce
	// the oracle result (chunk buffers are reused across calls).
	lossAgain := sequential.lossAndGrad(&p, itemChains(batch...), gradSequential)
	if !almostEqual(lossAgain, wantLoss, batchOracleTol) {
		t.Errorf("second-call loss = %v, independent oracle = %v", lossAgain, wantLoss)
	}
	for i := range wantGrad {
		if !almostEqual(gradSequential[i], wantGrad[i], batchOracleTol) {
			t.Errorf("W[%d] second call = %v, independent oracle = %v", i, gradSequential[i], wantGrad[i])
		}
	}
	lossParallelAgain := parallel.lossAndGrad(&p, itemChains(batch...), gradParallel)
	if !almostEqual(lossParallelAgain, wantLoss, batchOracleTol) {
		t.Errorf("parallel second-call loss = %v, independent oracle = %v", lossParallelAgain, wantLoss)
	}

	// Reuse on a smaller final partial batch (one chunk instead of four):
	// stale chunk buffers from the 100-item call must not leak into the
	// reduction, at either worker limit.
	smallBatch := batch[:5]
	var smallWantGrad []float64
	smallWantGrad = make([]float64, NumParams)
	var smallWantLoss float64
	for _, item := range smallBatch {
		itemLoss, _ := prefixLossAndGradInto(&p, item.Item, item.Weight, smallWantGrad, &caches)
		smallWantLoss += itemLoss
	}
	for name, w := range map[string]struct {
		workers *batchGradientWorkers
		grad    []float64
	}{
		"sequential": {sequential, gradSequential},
		"parallel":   {parallel, gradParallel},
	} {
		gotLoss := w.workers.lossAndGrad(&p, itemChains(smallBatch...), w.grad)
		if !almostEqual(gotLoss, smallWantLoss, batchOracleTol) {
			t.Errorf("%s small-batch loss = %v, independent oracle = %v", name, gotLoss, smallWantLoss)
		}
		for i := range smallWantGrad {
			if !almostEqual(w.grad[i], smallWantGrad[i], batchOracleTol) {
				t.Errorf("%s small-batch W[%d] = %v, independent oracle = %v", name, i, w.grad[i], smallWantGrad[i])
			}
		}
	}

	// Malformed calls panic with their specific messages.
	expectLossPanic := func(name, wantSub string, fn func()) {
		t.Helper()
		defer func() {
			recovered := recover()
			s, ok := recovered.(string)
			if !ok || !strings.Contains(s, wantSub) {
				t.Errorf("%s: recovered %v, want panic containing %q", name, recovered, wantSub)
			}
		}()
		fn()
	}
	expectLossPanic("grad length", "grad has 20 values, want 21", func() {
		sequential.lossAndGrad(&p, itemChains(batch...), make([]float64, NumParams-1))
	})
	bigBatch := make([]WeightedFSRSItem, 129)
	for i := range bigBatch {
		bigBatch[i] = batch[i%len(batch)]
	}
	expectLossPanic("capacity", "exceeds batchGradientWorkers capacity", func() {
		sequential.lossAndGrad(&p, itemChains(bigBatch...), gradSequential)
	})
}

func TestEvaluateParallelMatchesSequential(t *testing.T) {
	items := generateSyntheticData(300)
	model := NewDefaultModel()

	sequential := evaluateWithWorkers(model, items, 1)
	parallel := evaluateWithWorkers(model, items, 4)

	if !almostEqual(sequential.LogLoss, parallel.LogLoss, 1e-12) {
		t.Errorf("LogLoss sequential = %v, parallel = %v", sequential.LogLoss, parallel.LogLoss)
	}
	if !almostEqual(sequential.RMSE, parallel.RMSE, 1e-12) {
		t.Errorf("RMSE sequential = %v, parallel = %v", sequential.RMSE, parallel.RMSE)
	}
	if !almostEqual(sequential.RMSEBins, parallel.RMSEBins, 1e-12) {
		t.Errorf("RMSEBins sequential = %v, parallel = %v", sequential.RMSEBins, parallel.RMSEBins)
	}

	// Exact metrics oracle for this multi-chunk fixture (300 items):
	// dropping later-chunk partials, assigning instead of accumulating
	// bin sums, or dividing RMSEBins by n all move these values.
	for name, got := range map[string]struct{ got, want float64 }{
		"LogLoss":  {sequential.LogLoss, 0.44491432961574834},
		"RMSE":     {sequential.RMSE, 0.35969769380276273},
		"RMSEBins": {sequential.RMSEBins, 0.26120233255606018},
	} {
		if !almostEqual(got.got, got.want, 1e-12) {
			t.Errorf("%s sequential = %.17g, want pinned %.17g", name, got.got, got.want)
		}
	}

	// Independent oracle: chunked predictions must match per-item sequential
	// prediction (catches shared chunk-offset mutants that the 1-vs-4 metrics
	// comparison cannot).
	predicted := make([]float64, len(items))
	actual := make([]float64, len(items))
	fillPredictions(model, items, predicted, actual, 4)
	for i, item := range items {
		if want := model.PredictRetrievability(item); !almostEqual(predicted[i], want, 1e-12) {
			t.Errorf("item %d: predicted = %v, want %v", i, predicted[i], want)
			break
		}
		wantActual := 0.0
		if current := item.Current(); current != nil && current.Rating > 1 {
			wantActual = 1.0
		}
		if actual[i] != wantActual {
			t.Errorf("item %d: actual = %v, want %v", i, actual[i], wantActual)
			break
		}
	}

	// Bit-exact determinism: repeated calls at both worker limits must
	// produce identical RMSEBins bits (cells are summed in a fixed order).
	for rep := 0; rep < 20; rep++ {
		for _, workers := range []int{1, 4} {
			got := evaluateWithWorkers(model, items, workers)
			if math.Float64bits(got.RMSEBins) != math.Float64bits(sequential.RMSEBins) {
				t.Errorf("rep %d workers=%d RMSEBins bits %x, want %x (nondeterministic bin summation)", rep, workers, math.Float64bits(got.RMSEBins), math.Float64bits(sequential.RMSEBins))
			}
		}
	}

	// Ascending-key oracle: replicate the chunked bin merge and sum
	// squared bin diffs in ascending (deltaT, length, lapse) key order;
	// the result must be bit-identical (catches reversed/swapped
	// comparator orderings that repeated calls alone cannot).
	type binSum struct {
		pred, act float64
		count     int
	}
	type binKey struct {
		deltaTBin, lengthBin, lapseBin uint32
	}
	mergedBins := make(map[binKey]*binSum)
	for start := 0; start < len(items); start += evaluationChunkSize {
		end := min(start+evaluationChunkSize, len(items))
		partial := make(map[binKey]*binSum)
		for i := start; i < end; i++ {
			dtBin, lenBin, lapseBin := items[i].RMatrixIndex()
			key := binKey{deltaTBin: dtBin, lengthBin: lenBin, lapseBin: lapseBin}
			b := partial[key]
			if b == nil {
				b = &binSum{}
				partial[key] = b
			}
			b.pred += predicted[i]
			b.act += actual[i]
			b.count++
		}
		for key, b := range partial {
			m := mergedBins[key]
			if m == nil {
				m = &binSum{}
				mergedBins[key] = m
			}
			m.pred += b.pred
			m.act += b.act
			m.count += b.count
		}
	}
	keys := make([]binKey, 0, len(mergedBins))
	for key := range mergedBins {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].deltaTBin != keys[j].deltaTBin {
			return keys[i].deltaTBin < keys[j].deltaTBin
		}
		if keys[i].lengthBin != keys[j].lengthBin {
			return keys[i].lengthBin < keys[j].lengthBin
		}
		return keys[i].lapseBin < keys[j].lapseBin
	})
	var oracleSumSq float64
	var oracleCount int
	for _, key := range keys {
		b := mergedBins[key]
		if b.count > 0 {
			diff := b.pred/float64(b.count) - b.act/float64(b.count)
			oracleSumSq += diff * diff
			oracleCount++
		}
	}
	wantRMSEBins := math.Sqrt(oracleSumSq / float64(oracleCount))
	if math.Float64bits(wantRMSEBins) != math.Float64bits(sequential.RMSEBins) {
		t.Errorf("RMSEBins bits %x, want ascending-oracle bits %x (bin summation order differs)", math.Float64bits(sequential.RMSEBins), math.Float64bits(wantRMSEBins))
	}

	// Empty-review items take fillPredictions' nil-Current branch
	// (predicted/actual stay 0) without panicking.
	emptyMetrics := evaluateWithWorkers(model, []FSRSItem{{}}, 1)
	if !approxEqual(emptyMetrics.LogLoss, 1.0000000494736474e-07, 1e-12) || emptyMetrics.RMSE != 0 || emptyMetrics.RMSEBins != 0 {
		t.Errorf("empty-item metrics = %+v, want LogLoss clamp epsilon with RMSE/RMSEBins 0", emptyMetrics)
	}
	// They keep a bin of their own, apart from the lowest regular one.
	first := FSRSItem{Reviews: []FSRSReview{{Rating: 3}, {Rating: 3}}}
	separate := computeMetrics([]FSRSItem{{}, first}, []float64{0.5, 0.5}, []float64{0, 1}, 1)
	if separate.RMSEBins != 0.5 {
		t.Errorf("empty and same-day items: RMSEBins = %v, want 0.5 from two bins", separate.RMSEBins)
	}
	mixedEmpty := evaluateWithWorkers(model, []FSRSItem{{}, items[0], {}}, 4)
	if math.IsNaN(mixedEmpty.LogLoss) || math.IsInf(mixedEmpty.LogLoss, 0) {
		t.Errorf("mixed empty-item LogLoss = %v, want finite", mixedEmpty.LogLoss)
	}

	// One valid item through fillPredictions: predicted/actual must be
	// filled (not skipped by an early return).
	onePredicted := make([]float64, 1)
	oneActual := make([]float64, 1)
	fillPredictions(model, []FSRSItem{items[0]}, onePredicted, oneActual, 1)
	if want := model.PredictRetrievability(items[0]); !almostEqual(onePredicted[0], want, 1e-12) {
		t.Errorf("one-item predicted = %v, want PredictRetrievability %v", onePredicted[0], want)
	}
	wantOneActual := 0.0
	if cur := items[0].Current(); cur != nil && cur.Rating > 1 {
		wantOneActual = 1.0
	}
	if oneActual[0] != wantOneActual {
		t.Errorf("one-item actual = %v, want %v", oneActual[0], wantOneActual)
	}

	// fillPredictions length-mismatch panic: message pinned for short
	// and long predicted/actual slices.
	expectMismatchPanic := func(name string, predicted, actual []float64) {
		t.Helper()
		defer func() {
			recovered := recover()
			s, ok := recovered.(string)
			if !ok || !strings.Contains(s, "requires matched") {
				t.Errorf("%s: recovered %v, want panic containing 'requires matched'", name, recovered)
			}
		}()
		fillPredictions(model, items[:2], predicted, actual, 1)
	}
	expectMismatchPanic("short predicted", make([]float64, 1), make([]float64, 2))
	expectMismatchPanic("long predicted", make([]float64, 3), make([]float64, 2))
	expectMismatchPanic("short actual", make([]float64, 2), make([]float64, 1))
	expectMismatchPanic("long actual", make([]float64, 2), make([]float64, 3))
	expectMismatchPanic("both short", make([]float64, 1), make([]float64, 1))
	expectMismatchPanic("both long", make([]float64, 3), make([]float64, 3))
}

func TestFreezeAndClipGradientsInPlace(t *testing.T) {
	grad := make([]float64, NumParams)
	for i := range grad {
		grad[i] = float64(i + 1)
	}

	freezeInitialStabilityInPlace(grad)
	freezeShortTermStabilityInPlace(grad)
	for i := 0; i < 4; i++ {
		if grad[i] != 0 {
			t.Errorf("W[%d] = %v, want 0 after freezeInitialStabilityInPlace", i, grad[i])
		}
	}
	for i := 17; i < 20; i++ {
		if grad[i] != 0 {
			t.Errorf("W[%d] = %v, want 0 after freezeShortTermStabilityInPlace", i, grad[i])
		}
	}

	// Each helper alone zeroes only its targets: every non-target
	// gradient survives untouched (index 4 is not an initial-stability
	// weight; 17..19 are not initial-stability weights either).
	onlyInitial := make([]float64, NumParams)
	for i := range onlyInitial {
		onlyInitial[i] = float64(i + 1)
	}
	freezeInitialStabilityInPlace(onlyInitial)
	for i := range onlyInitial {
		want := float64(i + 1)
		if i < 4 {
			want = 0
		}
		if onlyInitial[i] != want {
			t.Errorf("freezeInitialStabilityInPlace alone grad[%d] = %v, want %v", i, onlyInitial[i], want)
		}
	}
	onlyShort := make([]float64, NumParams)
	for i := range onlyShort {
		onlyShort[i] = float64(i + 1)
	}
	freezeShortTermStabilityInPlace(onlyShort)
	for i := range onlyShort {
		want := float64(i + 1)
		if i >= 17 && i < 20 {
			want = 0
		}
		if onlyShort[i] != want {
			t.Errorf("freezeShortTermStabilityInPlace alone grad[%d] = %v, want %v", i, onlyShort[i], want)
		}
	}

	clipGradientsInPlace(grad, 1.0)
	var norm float64
	for _, value := range grad {
		norm += value * value
	}
	if !approxEqual(math.Sqrt(norm), 1.0, 1e-12) {
		t.Errorf("clipped norm = %v, want 1", math.Sqrt(norm))
	}

	original := append([]float64(nil), defaultParameters[:]...)
	copied := FreezeGradients(original, []int{0})
	if copied[0] != 0 {
		t.Error("FreezeGradients did not zero the requested index")
	}
	if original[0] != defaultParameters[0] {
		t.Error("FreezeGradients mutated its input")
	}
}

func BenchmarkTrain(b *testing.B) {
	items := generateSyntheticData(100)
	weightedItems := RecencyWeightedItems(items)

	config := DefaultTrainingConfig()
	config.NumEpochs = 1
	config.BatchSize = 128

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = Train(weightedItems, config)
	}
}

func BenchmarkNumericalGradient(b *testing.B) {
	items := generateSyntheticData(50)
	weightedItems := RecencyWeightedItems(items)
	initW := defaultParameters[:]

	lossFunc := CreateLossFunction(weightedItems, initW, 1.0, len(weightedItems), true)
	params := defaultParameters[:]

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = numericalGradient(lossFunc, params, 1e-7)
	}
}

func BenchmarkForward(b *testing.B) {
	model := NewDefaultModel()
	item := FSRSItem{
		Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
			{Rating: 3, DeltaT: 7},
			{Rating: 2, DeltaT: 14},
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = model.Forward(item)
	}
}

func TestSmoothAndFillMonotonicRegression(t *testing.T) {
	// Regression case: fixing pairs narrow-to-wide in a single pass breaks
	// pairs checked earlier; the result must still be non-decreasing.
	result, err := SmoothAndFill(
		map[uint32]float64{1: 4, 2: 3, 3: 2, 4: 1},
		map[uint32]uint32{1: 100, 2: 1, 3: 1, 4: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	want := [4]float64{4, 4, 4, 4}
	if result != want {
		t.Errorf("result = %v, want %v", result, want)
	}

	// Equal counts take the else branch (smaller rating lowered to the
	// larger rating's value), not the greater-count branch.
	equalResult, err := SmoothAndFill(
		map[uint32]float64{1: 4, 2: 3},
		map[uint32]uint32{1: 3, 2: 3},
	)
	if err != nil {
		t.Fatal(err)
	}
	for i, value := range equalResult {
		if !approxEqual(value, 3, 1e-9) {
			t.Errorf("equal counts: result[%d] = %v, want 3 (smaller rating lowered)", i, value)
		}
	}
}

func TestSmoothAndFillValidatesRatings(t *testing.T) {
	if _, err := SmoothAndFill(map[uint32]float64{0: 1}, map[uint32]uint32{0: 1}); err != ErrNotEnoughData {
		t.Errorf("rating 0 only: err = %v, want ErrNotEnoughData", err)
	}

	result, err := SmoothAndFill(
		map[uint32]float64{1: 2, 2: 3, 3: 4, 5: 99},
		map[uint32]uint32{1: 1, 2: 1, 3: 1, 5: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result[0] != 2 || result[1] != 3 || result[2] != 4 {
		t.Errorf("invalid rating filtered: result = %v, want first three [2 3 4]", result)
	}
	wantR4 := math.Pow(3, 1.0-1.0/0.54) * math.Pow(4, 1.0/0.54)
	if !approxEqual(result[3], wantR4, 1e-9) {
		t.Errorf("result[3] = %v, want %v (interpolated from ratings 2 and 3)", result[3], wantR4)
	}

	result, err = SmoothAndFill(
		map[uint32]float64{1: 1, 2: 2, 3: 3, 4: 4, 5: 99},
		map[uint32]uint32{1: 1, 2: 1, 3: 1, 4: 1, 5: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	if want := [4]float64{1, 2, 3, 4}; result != want {
		t.Errorf("five entries with one invalid: result = %v, want %v", result, want)
	}

	if _, err := SmoothAndFill(map[uint32]float64{2: 5}, map[uint32]uint32{}); err != ErrNotEnoughData {
		t.Errorf("rating without count: err = %v, want ErrNotEnoughData", err)
	}

	if _, err := SmoothAndFill(map[uint32]float64{2: 5}, map[uint32]uint32{2: 0}); err != ErrNotEnoughData {
		t.Errorf("zero count: err = %v, want ErrNotEnoughData", err)
	}

	result, err = SmoothAndFill(
		map[uint32]float64{2: 5, 3: 7},
		map[uint32]uint32{2: 0, 3: 5},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !approxEqual(result[2], 7, 1e-9) {
		t.Errorf("zero-count rating dropped: result[2] = %v, want 7 (single rating 3 scaled)", result[2])
	}

	if _, err := SmoothAndFill(
		map[uint32]float64{3: 0, 4: 0},
		map[uint32]uint32{3: 1, 4: 1},
	); err != ErrNotEnoughData {
		t.Errorf("zero stabilities: err = %v, want ErrNotEnoughData", err)
	}
	if _, err := SmoothAndFill(
		map[uint32]float64{1: math.Inf(1)},
		map[uint32]uint32{1: 1},
	); err != ErrNotEnoughData {
		t.Errorf("infinite stability: err = %v, want ErrNotEnoughData", err)
	}

	// A NaN entry is dropped; the remaining valid rating still scales.
	result, err = SmoothAndFill(
		map[uint32]float64{2: math.NaN(), 3: 4},
		map[uint32]uint32{2: 1, 3: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !approxEqual(result[2], 4, 1e-9) {
		t.Errorf("NaN dropped: result[2] = %v, want 4 (single rating 3 scaled)", result[2])
	}
	for i, value := range result {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Errorf("result[%d] = %v, want finite", i, value)
		}
	}
}

func TestSmoothAndFillDoesNotMutateInput(t *testing.T) {
	input := map[uint32]float64{1: 4, 2: 3, 3: 2, 5: 9}
	counts := map[uint32]uint32{1: 100, 2: 1, 3: 1}
	original := map[uint32]float64{1: 4, 2: 3, 3: 2, 5: 9}

	if _, err := SmoothAndFill(input, counts); err != nil {
		t.Fatal(err)
	}
	if len(input) != len(original) {
		t.Fatalf("input mutated: %v, want %v", input, original)
	}
	for rating, value := range original {
		if input[rating] != value {
			t.Errorf("input[%d] = %v, want %v (caller map mutated)", rating, input[rating], value)
		}
	}
}

func TestSmoothAndFill(t *testing.T) {
	t.Run("single rating scales defaults", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{2: 2 * defaultParameters[1]},
			map[uint32]uint32{2: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		want := [4]float64{0.424, 2.5862, 4.613, 16.5912}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("single rating clamps to InitSMax", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{1: 1000},
			map[uint32]uint32{1: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		for i, value := range result {
			if value != InitSMax {
				t.Errorf("result[%d] = %v, want %v (InitSMax)", i, value, InitSMax)
			}
		}
	})

	t.Run("two ratings interpolate", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{1: 1, 3: 9},
			map[uint32]uint32{1: 10, 3: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		wantR2 := math.Pow(1, 0.41) * math.Pow(9, 1-0.41)
		wantR4 := math.Pow(wantR2, 1.0-1.0/0.54) * math.Pow(9, 1.0/0.54)
		want := [4]float64{1, wantR2, 9, wantR4}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("three ratings interpolate", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{1: 1, 2: 3, 4: 9},
			map[uint32]uint32{1: 10, 2: 10, 4: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		wantR3 := math.Pow(3, 1-0.54) * math.Pow(9, 0.54)
		want := [4]float64{1, 3, wantR3, 9}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("ordering fix uses counts", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{1: 4, 2: 3},
			map[uint32]uint32{1: 1, 2: 100},
		)
		if err != nil {
			t.Fatal(err)
		}
		for i, value := range result {
			if !approxEqual(value, 3, 1e-9) {
				t.Errorf("result[%d] = %v, want 3 (rating 1 lowered to rating 2)", i, value)
			}
		}
	})

	t.Run("two ratings 3 and 4", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{3: 3, 4: 9},
			map[uint32]uint32{3: 10, 4: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		wantR2 := math.Pow(3, 1.0/(1.0-0.54)) * math.Pow(9, 1.0-1.0/(1.0-0.54))
		wantR1 := math.Pow(wantR2, 1.0/0.41) * math.Pow(3, 1.0-1.0/0.41)
		want := [4]float64{wantR1, wantR2, 3, 9}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("two ratings 1 and 4", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{1: 1, 4: 16},
			map[uint32]uint32{1: 10, 4: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		denom := 0.41 + 0.54 - 0.41*0.54
		wantR2 := math.Pow(1, 0.41/denom) * math.Pow(16, 1.0-0.41/denom)
		wantR3 := math.Pow(1, 1.0-0.54/denom) * math.Pow(16, 0.54/denom)
		want := [4]float64{1, wantR2, wantR3, 16}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("two ratings 2 and 4", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{2: 2, 4: 8},
			map[uint32]uint32{2: 10, 4: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		wantR3 := math.Pow(2, 1.0-0.54) * math.Pow(8, 0.54)
		wantR1 := math.Pow(2, 1.0/0.41) * math.Pow(wantR3, 1.0-1.0/0.41)
		want := [4]float64{wantR1, 2, wantR3, 8}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("two ratings 2 and 3", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{2: 2, 3: 6},
			map[uint32]uint32{2: 10, 3: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		wantR4 := math.Pow(2, 1.0-1.0/0.54) * math.Pow(6, 1.0/0.54)
		wantR1 := math.Pow(2, 1.0/0.41) * math.Pow(6, 1.0-1.0/0.41)
		want := [4]float64{wantR1, 2, 6, wantR4}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("two ratings 1 and 2 distinct", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{1: 2, 2: 3},
			map[uint32]uint32{1: 10, 2: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		wantR3 := math.Pow(2, 1.0-1.0/(1.0-0.41)) * math.Pow(3, 1.0/(1.0-0.41))
		wantR4 := math.Pow(3, 1.0-1.0/0.54) * math.Pow(wantR3, 1.0/0.54)
		want := [4]float64{2, 3, wantR3, wantR4}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("three ratings missing 1", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{2: 2, 3: 5, 4: 9},
			map[uint32]uint32{2: 10, 3: 10, 4: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		wantR1 := math.Pow(2, 1.0/0.41) * math.Pow(5, 1.0-1.0/0.41)
		want := [4]float64{wantR1, 2, 5, 9}
		for i := range want {
			if !approxEqual(result[i], want[i], 1e-9) {
				t.Errorf("result[%d] = %v, want %v", i, result[i], want[i])
			}
		}
	})

	t.Run("four ratings pass through", func(t *testing.T) {
		result, err := SmoothAndFill(
			map[uint32]float64{1: 1, 2: 2, 3: 3, 4: 4},
			map[uint32]uint32{1: 10, 2: 10, 3: 10, 4: 10},
		)
		if err != nil {
			t.Fatal(err)
		}
		if want := [4]float64{1, 2, 3, 4}; result != want {
			t.Errorf("result = %v, want %v", result, want)
		}
	})
}

func TestInitializeStabilityParameters(t *testing.T) {
	if _, _, err := InitializeStabilityParameters(nil, 0.5); err != ErrNotEnoughData {
		t.Errorf("empty input: err = %v, want ErrNotEnoughData", err)
	}
	invalid := []FSRSItem{{Reviews: []FSRSReview{{Rating: 5, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}}
	if _, _, err := InitializeStabilityParameters(invalid, 0.5); err != ErrNotEnoughData {
		t.Errorf("invalid rating only: err = %v, want ErrNotEnoughData", err)
	}

	// Single rating 3: Laplace smoothing (avgRecall 0 over 3-count buckets
	// gives recall 0.75 at both deltas) and the L1 term shape the optimum;
	// the searched value is pinned exactly. Single-rating scaling then
	// places the searched value at index 2 unchanged.
	var items []FSRSItem
	for i := 0; i < 3; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 1}}})
		items = append(items, FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 100}}})
	}
	result, counts, err := InitializeStabilityParameters(items, 0)
	if err != nil {
		t.Fatal(err)
	}
	if counts[3] != 6 {
		t.Errorf("counts[3] = %d, want 6", counts[3])
	}
	for _, badAvgRecall := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -0.1, 1.1} {
		if _, _, err := InitializeStabilityParameters(items, badAvgRecall); err == nil || err == ErrNotEnoughData {
			t.Errorf("avgRecall %v: err = %v, want validation rejection", badAvgRecall, err)
		}
	}
	if _, _, err := InitializeStabilityParameters(items, 1); err != nil {
		t.Errorf("avgRecall=1 (valid endpoint): err = %v, want nil", err)
	}
	if !approxEqual(result[2], 0.7845069138280012, 1e-6) {
		t.Errorf("searched S0 for rating 3 = %v, want 0.7845069138280012", result[2])
	}

	// Two ratings whose raw searched values are out of order must come back
	// non-decreasing after smoothing.
	var mono []FSRSItem
	for i := 0; i < 3; i++ {
		mono = append(mono, FSRSItem{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 100}}})
		mono = append(mono, FSRSItem{Reviews: []FSRSReview{{Rating: 4, DeltaT: 0}, {Rating: 1, DeltaT: 1}}})
	}
	monoResult, _, err := InitializeStabilityParameters(mono, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(monoResult); i++ {
		if monoResult[i] < monoResult[i-1] && !approxEqual(monoResult[i], monoResult[i-1], 1e-9) {
			t.Errorf("result = %v, want non-decreasing S0 by rating", monoResult)
			break
		}
	}

	// With avgRecall 0.5 the Laplace smoothing materially shifts the
	// single-rating optimum (smoothed recall 0.875 at both deltas), landing
	// on the default stability almost exactly.
	avgResult, _, err := InitializeStabilityParameters(items, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if !approxEqual(avgResult[2], defaultParameters[2], 1e-6) {
		t.Errorf("avgRecall=0.5 searched S0 = %v, want default %v", avgResult[2], defaultParameters[2])
	}

	// Distinct ordered ratings 1 and 4 exercise the {1,4} interpolation
	// with unequal endpoints; pin the exact smoothed result.
	var ordered []FSRSItem
	for i := 0; i < 3; i++ {
		ordered = append(ordered, FSRSItem{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 1, DeltaT: 1}}})
		ordered = append(ordered, FSRSItem{Reviews: []FSRSReview{{Rating: 4, DeltaT: 0}, {Rating: 4, DeltaT: 100}}})
	}
	orderedResult, _, err := InitializeStabilityParameters(ordered, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	wantOrdered := [4]float64{0.0010000000353727469, 0.051715639565979715, 0.8024978685154189, 8.295600000014034}
	for i := range wantOrdered {
		if !approxEqual(orderedResult[i], wantOrdered[i], 1e-9) {
			t.Errorf("ordered result[%d] = %v, want %v", i, orderedResult[i], wantOrdered[i])
		}
	}
}

func TestGradientClipping(t *testing.T) {
	// The no-clip path returns a copy, not the caller's slice.
	grad := []float64{1, 2}
	clipped := GradientClipping(grad, 10)
	clipped[0] = 999
	if grad[0] != 1 {
		t.Errorf("input mutated through returned slice: %v", grad)
	}
	if clipped[1] != 2 {
		t.Errorf("clipped[1] = %v, want 2 (below-norm copy unchanged)", clipped[1])
	}

	// Non-positive maxNorm returns an unscaled copy.
	grad2 := []float64{3, 4}
	clipped2 := GradientClipping(grad2, 0)
	clipped2[0] = 999
	if grad2[0] != 3 || clipped2[1] != 4 {
		t.Errorf("maxNorm<=0: grad = %v, clipped = %v, want unscaled copy", grad2, clipped2)
	}

	// Huge finite gradients scale by the max-scaled norm instead of
	// overflowing the sum of squares to +Inf and zeroing everything.
	huge := []float64{1e200, 1e200}
	scaled := GradientClipping(huge, 10)
	want := 10 / math.Sqrt(2)
	for i, value := range scaled {
		if !approxEqual(value, want, 1e-6) {
			t.Errorf("scaled[%d] = %v, want %v", i, value, want)
		}
	}
	if huge[0] != 1e200 {
		t.Errorf("huge input mutated: %v", huge)
	}

	// NaN gradients are returned unchanged (finite guard).
	nanClipped := GradientClipping([]float64{math.NaN(), 1}, 10)
	if !math.IsNaN(nanClipped[0]) || nanClipped[1] != 1 {
		t.Errorf("NaN grad: got %v, want unchanged copy", nanClipped)
	}

	// Norm overflow to +Inf takes the divided scale form instead of
	// zeroing (or NaN via 0*Inf on the zero entry).
	hugePair := GradientClipping([]float64{1.5e308, 1.5e308, 0}, 10)
	wantHuge := 10 / math.Sqrt(2)
	for i, value := range hugePair {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			t.Errorf("huge pair: scaled[%d] = %v, want finite", i, value)
		}
	}
	if !approxEqual(hugePair[0], wantHuge, 1e-6) || !approxEqual(hugePair[1], wantHuge, 1e-6) {
		t.Errorf("huge pair scaled = %v, want [%v %v 0]", hugePair, wantHuge, wantHuge)
	}
	if hugePair[2] != 0 {
		t.Errorf("huge pair zero entry = %v, want 0 (not NaN)", hugePair[2])
	}

	// Negative maxNorm returns an unscaled copy.
	negGrad := []float64{3, 4}
	negClipped := GradientClipping(negGrad, -5)
	negClipped[0] = 999
	if negGrad[0] != 3 || negClipped[1] != 4 {
		t.Errorf("negative maxNorm: grad = %v, clipped = %v, want unscaled copy", negGrad, negClipped)
	}

	// Infinite maxNorm never clips and never corrupts finite gradients.
	infClipped := GradientClipping([]float64{3, 4}, math.Inf(1))
	if infClipped[0] != 3 || infClipped[1] != 4 {
		t.Errorf("infinite maxNorm: got %v, want unchanged [3 4]", infClipped)
	}
	// NaN maxNorm never clips either.
	nanMaxClipped := GradientClipping([]float64{3, 4}, math.NaN())
	if nanMaxClipped[0] != 3 || nanMaxClipped[1] != 4 {
		t.Errorf("NaN maxNorm: got %v, want unchanged [3 4]", nanMaxClipped)
	}

	// A tiny maxNorm against huge gradients must scale proportionally,
	// not underflow the precomputed scale factor to zero.
	tinyPair := GradientClipping([]float64{1.5e308, 1.5e308, 0}, 1e-20)
	wantTiny := 1e-20 / math.Sqrt(2)
	for i := 0; i < 2; i++ {
		if tinyPair[i] == 0 || math.Abs(tinyPair[i]-wantTiny)/wantTiny > 1e-9 {
			t.Errorf("tiny maxNorm pair[%d] = %v, want %v", i, tinyPair[i], wantTiny)
		}
	}
	if tinyPair[2] != 0 {
		t.Errorf("tiny maxNorm pair zero entry = %v, want 0", tinyPair[2])
	}
	if tinySingle := GradientClipping([]float64{1e308}, 1e-20); tinySingle[0] != 1e-20 {
		t.Errorf("tiny maxNorm single = %v, want 1e-20", tinySingle[0])
	}
}

func TestGradientDescentGuards(t *testing.T) {
	params := []float64{1, 2, 3}

	short := GradientDescent(params, []float64{0.1}, 0.5)
	wantShort := []float64{0.95, 2, 3}
	for i := range wantShort {
		if !approxEqual(short[i], wantShort[i], 1e-12) {
			t.Errorf("short grad: result[%d] = %v, want %v", i, short[i], wantShort[i])
		}
	}

	long := GradientDescent(params, []float64{0.1, 0.2, 0.3, 0.4}, 0.5)
	wantLong := []float64{0.95, 1.9, 2.85}
	for i := range wantLong {
		if !approxEqual(long[i], wantLong[i], 1e-12) {
			t.Errorf("long grad: result[%d] = %v, want %v", i, long[i], wantLong[i])
		}
	}
}

func TestRMSE(t *testing.T) {
	if got := RMSE([]float64{1, 2}, []float64{0, 0}); !approxEqual(got, math.Sqrt(2.5), 1e-12) {
		t.Errorf("RMSE([1 2],[0 0]) = %v, want %v", got, math.Sqrt(2.5))
	}
	if got := RMSE(nil, nil); got != 0 {
		t.Errorf("RMSE empty = %v, want 0", got)
	}
	if got := RMSE([]float64{1}, []float64{1, 2}); got != 0 {
		t.Errorf("RMSE mismatch = %v, want 0", got)
	}
	if got := RMSE([]float64{2}, []float64{0, 0}); got != 0 {
		t.Errorf("RMSE mismatch nonzero first diff = %v, want 0", got)
	}
	if got := RMSE([]float64{1, 2}, []float64{1, 2}); got != 0 {
		t.Errorf("RMSE perfect = %v, want 0", got)
	}
}

func TestLogLoss(t *testing.T) {
	if got := LogLoss([]float64{0.5, 0.5}, []float64{1, 0}); !approxEqual(got, math.Log(2), 1e-12) {
		t.Errorf("LogLoss halves = %v, want mean ln(2) = %v", got, math.Log(2))
	}
	if got := LogLoss([]float64{0.9}, []float64{1}); !approxEqual(got, -math.Log(0.9), 1e-12) {
		t.Errorf("LogLoss single = %v, want %v", got, -math.Log(0.9))
	}
	// Asymmetric label-0 case pins label handling: -log(1-0.9).
	if got := LogLoss([]float64{0.9}, []float64{0}); !approxEqual(got, -math.Log(0.1), 1e-12) {
		t.Errorf("LogLoss label-0 = %v, want %v", got, -math.Log(0.1))
	}
	if got := LogLoss(nil, nil); got != 0 {
		t.Errorf("LogLoss empty = %v, want 0", got)
	}
	if got := LogLoss([]float64{0.5}, []float64{1, 0}); got != 0 {
		t.Errorf("LogLoss mismatch = %v, want 0", got)
	}
}

func TestCreateLossFunction(t *testing.T) {
	items := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 3}}}, Weight: 0.7},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 5}}}, Weight: 2},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 2, DeltaT: 5}}}, Weight: 1.3},
	}
	initW := make([]float64, NumParams)
	copy(initW, defaultParameters[:])
	initW[4] += 1
	params := make([]float64, NumParams)
	copy(params, defaultParameters[:])

	for _, shortTerm := range []bool{true, false} {
		wantModel := NewModelFromSlice(params)
		wantModel.EnableShortTerm = shortTerm
		want := ComputeTotalLoss(wantModel, items, initW, 0.5, len(items))
		got := CreateLossFunction(items, initW, 0.5, len(items), shortTerm)(params)
		if !approxEqual(got, want, 1e-12) {
			t.Errorf("shortTerm=%v: got %v, want %v", shortTerm, got, want)
		}
	}

	withGamma := CreateLossFunction(items, initW, 0.5, len(items), true)(params)
	noGamma := CreateLossFunction(items, initW, 0, len(items), true)(params)
	if !(withGamma > noGamma) {
		t.Errorf("gamma forwarding: withGamma=%v noGamma=%v, want withGamma > noGamma", withGamma, noGamma)
	}

	// Absolute pin: the single-review item is excluded from scoring and
	// from the L2 batch count; the Hard current review scores as pass.
	pinned := CreateLossFunction(items, initW, 0.5, len(items), true)(params)
	if !approxEqual(pinned, 1.5958626555570898, 1e-9) {
		t.Errorf("pinned loss = %v, want 1.5958626555570898", pinned)
	}

	// The exported ComputeBatchLoss wrapper itself (not only the internal
	// helper reached via ComputeTotalLoss) returns the ReductionSum over
	// scored items, excluding the single-review item.
	batchModel := NewModelFromSlice(params)
	wantBatch, scored := computeBatchLoss(batchModel, items)
	if scored != 3 {
		t.Fatalf("computeBatchLoss scored = %d, want 3 (single-review item excluded)", scored)
	}
	if got := ComputeBatchLoss(batchModel, items); got != wantBatch {
		t.Errorf("ComputeBatchLoss = %v, want ReductionSum %v", got, wantBatch)
	}
}

func TestFreezeGradients(t *testing.T) {
	grad := []float64{1, 2, 3, 4, 5}
	frozen := FreezeGradients(grad, []int{1, 3})
	want := []float64{1, 0, 3, 0, 5}
	for i := range want {
		if frozen[i] != want[i] {
			t.Errorf("frozen[%d] = %v, want %v", i, frozen[i], want[i])
		}
	}
	if fmt.Sprint(grad) != fmt.Sprint([]float64{1, 2, 3, 4, 5}) {
		t.Errorf("input mutated: %v, want unchanged [1 2 3 4 5]", grad)
	}

	short := []float64{7, 8}
	freezeGradientsInPlace(short, []int{0, 5, -1})
	if short[0] != 0 || short[1] != 8 {
		t.Errorf("short in-place freeze = %v, want [0 8] (out-of-range skipped)", short)
	}

	// Boundary: the last index freezes; idx == len(grad) is skipped, no panic.
	boundary := []float64{1, 2, 3}
	frozenBoundary := FreezeGradients(boundary, []int{2, 3})
	if fmt.Sprint(frozenBoundary) != fmt.Sprint([]float64{1, 2, 0}) {
		t.Errorf("boundary freeze = %v, want [1 2 0]", frozenBoundary)
	}
	boundaryInPlace := []float64{1, 2, 3}
	freezeGradientsInPlace(boundaryInPlace, []int{2, 3, -1})
	if fmt.Sprint(boundaryInPlace) != fmt.Sprint([]float64{1, 2, 0}) {
		t.Errorf("boundary in-place freeze = %v, want [1 2 0]", boundaryInPlace)
	}

	full := make([]float64, NumParams)
	for i := range full {
		full[i] = float64(i + 1)
	}
	initFrozen := FreezeInitialStability(full)
	for i := 0; i < 4; i++ {
		if initFrozen[i] != 0 {
			t.Errorf("FreezeInitialStability[%d] = %v, want 0", i, initFrozen[i])
		}
	}
	if initFrozen[4] != full[4] {
		t.Errorf("FreezeInitialStability[4] = %v, want untouched %v", initFrozen[4], full[4])
	}

	shortFrozen := FreezeShortTermStability(full)
	for _, index := range []int{17, 18, 19} {
		if shortFrozen[index] != 0 {
			t.Errorf("FreezeShortTermStability[%d] = %v, want 0", index, shortFrozen[index])
		}
	}

	initInPlace := make([]float64, NumParams)
	shortInPlace := make([]float64, NumParams)
	for i := range initInPlace {
		initInPlace[i] = float64(i + 1)
		shortInPlace[i] = float64(i + 1)
	}
	freezeInitialStabilityInPlace(initInPlace)
	freezeShortTermStabilityInPlace(shortInPlace)
	for i := 0; i < 4; i++ {
		if initInPlace[i] != 0 {
			t.Errorf("freezeInitialStabilityInPlace[%d] = %v, want 0", i, initInPlace[i])
		}
	}
	if initInPlace[4] != 5 {
		t.Errorf("freezeInitialStabilityInPlace[4] = %v, want untouched 5", initInPlace[4])
	}
	for _, index := range []int{17, 18, 19} {
		if shortInPlace[index] != 0 {
			t.Errorf("freezeShortTermStabilityInPlace[%d] = %v, want 0", index, shortInPlace[index])
		}
	}
	if shortInPlace[16] != 17 || shortInPlace[20] != 21 {
		t.Errorf("freezeShortTermStabilityInPlace neighbours mutated: %v", shortInPlace)
	}
	if shortFrozen[16] != full[16] || shortFrozen[20] != full[20] {
		t.Errorf("FreezeShortTermStability neighbours mutated: %v", shortFrozen)
	}
	if fmt.Sprint(full) != fmt.Sprint(func() []float64 {
		orig := make([]float64, NumParams)
		for i := range orig {
			orig[i] = float64(i + 1)
		}
		return orig
	}()) {
		t.Error("Freeze* wrappers mutated their input")
	}
}

func TestModelAccessorsAndBatches(t *testing.T) {
	model := NewDefaultModel()

	params := model.Parameters()
	if len(params) != NumParams {
		t.Fatalf("Parameters length = %d, want %d", len(params), NumParams)
	}
	for i := range params {
		if params[i] != model.W[i] {
			t.Errorf("Parameters[%d] = %v, want model W value %v", i, params[i], model.W[i])
		}
	}
	params[0] = 999
	if model.W[0] == 999 {
		t.Error("Parameters returned an alias of W")
	}

	replacement := make([]float64, NumParams)
	copy(replacement, defaultParameters[:])
	replacement[4] = 5
	model.SetParameters(replacement)
	if model.W[4] != 5 {
		t.Errorf("SetParameters: W[4] = %v, want 5", model.W[4])
	}
	replacement[4] = 999
	if model.W[4] == 999 {
		t.Error("SetParameters aliased the input slice")
	}

	items := []WeightedFSRSItem{
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}, Weight: 1},
		{Item: FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 3}}}, Weight: 0.7},
	}

	states := model.ForwardBatch(items)
	if len(states) != len(items) {
		t.Fatalf("ForwardBatch length = %d, want %d", len(states), len(items))
	}
	for i, item := range items {
		if want := model.Forward(item.Item); states[i] != want {
			t.Errorf("ForwardBatch[%d] = %+v, want %+v", i, states[i], want)
		}
	}

	predictions := model.PredictRetrievabilityBatch(items)
	if len(predictions) != len(items) {
		t.Fatalf("PredictRetrievabilityBatch length = %d, want %d", len(predictions), len(items))
	}
	for i, item := range items {
		if want := model.PredictRetrievability(item.Item); predictions[i] != want {
			t.Errorf("PredictRetrievabilityBatch[%d] = %v, want %v", i, predictions[i], want)
		}
	}

	// Empty and single-review items score 0 instead of panicking.
	if got := model.PredictRetrievability(FSRSItem{}); got != 0 {
		t.Errorf("PredictRetrievability(empty) = %v, want 0", got)
	}
	single := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 5}}}
	if got := model.PredictRetrievability(single); got != 0 {
		t.Errorf("PredictRetrievability(single review) = %v, want 0", got)
	}

	// Parameter slices must have exactly NumParams entries: shorter slices
	// are not zero-padded and longer ones are not silently truncated.
	mustPanicModel := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic", name)
			}
		}()
		fn()
	}
	mustPanicModel("NewModelFromSlice short", func() { _ = NewModelFromSlice(make([]float64, NumParams-1)) })
	mustPanicModel("NewModelFromSlice long", func() { _ = NewModelFromSlice(make([]float64, NumParams+1)) })
	mustPanicModel("SetParameters short", func() { model.SetParameters(make([]float64, NumParams-1)) })
	mustPanicModel("SetParameters long", func() { model.SetParameters(make([]float64, NumParams+1)) })
}

func TestDefaultTrainingConfig(t *testing.T) {
	want := TrainingConfig{
		NumEpochs:              5,
		BatchSize:              512,
		LearningRate:           0.04,
		Gamma:                  0.5,
		MaxSeqLen:              64,
		Seed:                   2023,
		FreezeInitialStability: false,
		EnableShortTerm:        true,
		NumRelearningSteps:     1,
	}
	if got := DefaultTrainingConfig(); got != want {
		t.Errorf("DefaultTrainingConfig() = %+v, want %+v", got, want)
	}
}

func TestProgressState(t *testing.T) {
	cases := []struct {
		state   ProgressState
		current int
		total   int
	}{
		{ProgressState{Epoch: 1, EpochTotal: 5, ItemsProcessed: 30, ItemsTotal: 100}, 30, 500},
		{ProgressState{Epoch: 2, EpochTotal: 5, ItemsProcessed: 10, ItemsTotal: 100}, 110, 500},
		{ProgressState{Epoch: 0, EpochTotal: 5, ItemsProcessed: 10, ItemsTotal: 100}, 0, 500},
		{ProgressState{}, 0, 0},
	}
	for _, tc := range cases {
		state := tc.state
		if got := state.Current(); got != tc.current {
			t.Errorf("%+v: Current() = %d, want %d", tc.state, got, tc.current)
		}
		if got := state.Total(); got != tc.total {
			t.Errorf("%+v: Total() = %d, want %d", tc.state, got, tc.total)
		}
	}
}

func TestRMatrixIndex(t *testing.T) {
	cases := []struct {
		name                             string
		item                             FSRSItem
		wantDelta, wantLength, wantLapse uint32
	}{
		{"empty", FSRSItem{}, 0, 0, 0},
		{"same-day current uses delta 1", FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0},
		}}, 248, 2, 0},
		{"lapses counted in history only", FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 5}, {Rating: 3, DeltaT: 10}, {Rating: 1, DeltaT: 3},
		}}, 248, 7, 2},
		{"second delta bucket", FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 4},
		}}, 898, 4, 0},
		{"more again than good in history", FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 5}, {Rating: 1, DeltaT: 6}, {Rating: 3, DeltaT: 10}, {Rating: 1, DeltaT: 3},
		}}, 248, 7, 3},
		{"same-day again in history is not a lapse", FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 5}, {Rating: 3, DeltaT: 3},
		}}, 248, 4, 0},
	}
	for _, tc := range cases {
		deltaBin, lengthBin, lapseBin := tc.item.RMatrixIndex()
		if deltaBin != tc.wantDelta || lengthBin != tc.wantLength || lapseBin != tc.wantLapse {
			t.Errorf("%s: RMatrixIndex() = (%d, %d, %d), want (%d, %d, %d)",
				tc.name, deltaBin, lengthBin, lapseBin, tc.wantDelta, tc.wantLength, tc.wantLapse)
		}
	}
}

// TestRMatrixIndexMatchesFormula checks the binned lookups against the
// logarithmic formula they stand for, on both sides of the table's end.
func TestRMatrixIndexMatchesFormula(t *testing.T) {
	formula := func(scale, base, factor float64, n int64) uint32 {
		return uint32(math.Round(scale * math.Exp(math.Floor(math.Log(float64(n))/math.Log(base))*math.Log(base)) * factor))
	}
	deltas := []uint32{1000, 36500, 1 << 31, math.MaxUint32}
	for n := uint32(1); n <= 700; n++ {
		deltas = append(deltas, n)
	}
	for _, n := range deltas {
		item := FSRSItem{Reviews: []FSRSReview{{Rating: 3}, {Rating: 3, DeltaT: n}}}
		if got, _, _ := item.RMatrixIndex(); got != formula(2.48, 3.62, 100, int64(n)) {
			t.Errorf("deltaT %d: bin %d, want %d", n, got, formula(2.48, 3.62, 100, int64(n)))
		}
	}
	// n lapses in the history plus the scored review: length n+2.
	item := FSRSItem{Reviews: []FSRSReview{{Rating: 3}, {Rating: 3, DeltaT: 1}}}
	for n := 1; n <= 700; n++ {
		item.Reviews = append([]FSRSReview{{Rating: 1, DeltaT: 1}}, item.Reviews...)
		_, length, lapse := item.RMatrixIndex()
		if want := formula(1.99, 1.89, 1, int64(n+2)); length != want {
			t.Errorf("length %d: bin %d, want %d", n+2, length, want)
		}
		if want := formula(1.65, 1.73, 1, int64(n)); lapse != want {
			t.Errorf("lapses %d: bin %d, want %d", n, lapse, want)
		}
	}
}

func TestGroupByFirstRating(t *testing.T) {
	items := []FSRSItem{
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 5}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 5}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 2, DeltaT: 10}}},
		{Reviews: []FSRSReview{{Rating: 4, DeltaT: 0}, {Rating: 3, DeltaT: 7}}},
		{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 5}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 5}, {Rating: 1, DeltaT: 0}}},
		{Reviews: []FSRSReview{{Rating: 5, DeltaT: 0}, {Rating: 3, DeltaT: 5}}},
		{Reviews: []FSRSReview{{Rating: 0, DeltaT: 0}, {Rating: 3, DeltaT: 5}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 5}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0}}},
	}

	grouped := GroupByFirstRating(items)
	want := map[uint32][]AverageRecall{
		1: {{DeltaT: 5, Recall: 1, Count: 1}},
		3: {{DeltaT: 5, Recall: 2.0 / 3.0, Count: 3}, {DeltaT: 10, Recall: 1, Count: 1}},
		4: {{DeltaT: 7, Recall: 1, Count: 1}},
	}
	if len(grouped) != len(want) {
		t.Fatalf("got %d ratings, want %d: %v", len(grouped), len(want), grouped)
	}
	for rating, wantGroup := range want {
		gotGroup := grouped[rating]
		if len(gotGroup) != len(wantGroup) {
			t.Fatalf("rating %d: got %d groups, want %d", rating, len(gotGroup), len(wantGroup))
		}
		for i := range wantGroup {
			if gotGroup[i] != wantGroup[i] {
				t.Errorf("rating %d group %d = %+v, want %+v", rating, i, gotGroup[i], wantGroup[i])
			}
		}
	}
}

func TestTotalRatingCount(t *testing.T) {
	grouped := map[uint32][]AverageRecall{
		3: {{DeltaT: 5, Recall: 0.5, Count: 2}, {DeltaT: 10, Recall: 1, Count: 3}},
		4: {{DeltaT: 7, Recall: 1, Count: 4}},
	}
	want := map[uint32]uint32{3: 5, 4: 4}
	got := TotalRatingCount(grouped)
	if len(got) != len(want) {
		t.Fatalf("got %d ratings, want %d: %v", len(got), len(want), got)
	}
	for rating, wantCount := range want {
		if got[rating] != wantCount {
			t.Errorf("rating %d: count = %d, want %d", rating, got[rating], wantCount)
		}
	}
	if got := TotalRatingCount(map[uint32][]AverageRecall{}); len(got) != 0 {
		t.Errorf("empty input: got %v, want empty map", got)
	}
}

func TestShuffleItems(t *testing.T) {
	mk := func() []WeightedFSRSItem {
		items := make([]WeightedFSRSItem, 8)
		for i := range items {
			items[i].Weight = float64(i)
		}
		return items
	}
	order := func(items []WeightedFSRSItem) []int {
		out := make([]int, len(items))
		for i, item := range items {
			out[i] = int(item.Weight)
		}
		return out
	}

	items := mk()
	ShuffleItems(items, 42)
	want := []int{0, 3, 6, 7, 4, 5, 2, 1}
	got := order(items)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("seed 42: permutation = %v, want %v", got, want)
		}
	}

	again := mk()
	ShuffleItems(again, 42)
	if againOrder := order(again); fmt.Sprint(againOrder) != fmt.Sprint(got) {
		t.Errorf("same seed: permutation = %v, want %v", againOrder, got)
	}

	other := mk()
	ShuffleItems(other, 43)
	otherOrder := order(other)
	if fmt.Sprint(otherOrder) == fmt.Sprint(got) {
		t.Errorf("seed 43 produced the same permutation as seed 42: %v", otherOrder)
	}
	seen := make([]bool, 8)
	for _, idx := range otherOrder {
		if idx < 0 || idx >= len(seen) || seen[idx] {
			t.Fatalf("seed 43: permutation %v is not a rearrangement of 0..7", otherOrder)
		}
		seen[idx] = true
	}

	seeded := mk()
	ShuffleItems(seeded, 7)
	wantSeed7 := []int{6, 0, 1, 5, 3, 7, 4, 2}
	if got := order(seeded); fmt.Sprint(got) != fmt.Sprint(wantSeed7) {
		t.Errorf("seed 7: permutation = %v, want %v", got, wantSeed7)
	}
}

func TestBatchItems(t *testing.T) {
	items := make([]WeightedFSRSItem, 5)
	for i := range items {
		items[i].Weight = float64(i)
	}
	check := func(name string, batches [][]WeightedFSRSItem, want [][]int) {
		t.Helper()
		if len(batches) != len(want) {
			t.Fatalf("%s: got %d batches, want %d", name, len(batches), len(want))
		}
		for i := range want {
			if len(batches[i]) != len(want[i]) {
				t.Fatalf("%s: batch %d has %d items, want %d", name, i, len(batches[i]), len(want[i]))
			}
			for j, wantWeight := range want[i] {
				if got := batches[i][j].Weight; got != float64(wantWeight) {
					t.Errorf("%s: batch %d item %d weight = %v, want %d", name, i, j, got, wantWeight)
				}
			}
		}
	}
	check("pairs with partial last batch", BatchItems(items, 2), [][]int{{0, 1}, {2, 3}, {4}})
	check("zero size uses default", BatchItems(items, 0), [][]int{{0, 1, 2, 3, 4}})
	check("size above length", BatchItems(items, 10), [][]int{{0, 1, 2, 3, 4}})
	check("negative size uses default", BatchItems(items, -3), [][]int{{0, 1, 2, 3, 4}})
	check("max size does not overflow", BatchItems(items[:2], int(^uint(0)>>1)), [][]int{{0, 1}})

	many := make([]WeightedFSRSItem, 513)
	for i := range many {
		many[i].Weight = float64(i)
	}
	defaultBatches := BatchItems(many, 0)
	if len(defaultBatches) != 2 || len(defaultBatches[0]) != 512 || len(defaultBatches[1]) != 1 {
		t.Fatalf("default size with 513 items: got %d batches (first %d items), want 2 batches (512+1)",
			len(defaultBatches), len(defaultBatches[0]))
	}
	if batches := BatchItems(nil, 3); len(batches) != 0 {
		t.Errorf("empty input: got %d batches, want 0", len(batches))
	}
}

func TestFilterOutlierBoundaryGroups(t *testing.T) {
	addInit := func(dst []FSRSItem, rating, delta uint32, n int) []FSRSItem {
		for i := 0; i < n; i++ {
			dst = append(dst, FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
		}
		return dst
	}
	assertKept := func(name string, items []FSRSItem, want map[[2]uint32]int) {
		t.Helper()
		initItems, _ := PrepareTrainingData(items)
		got := make(map[[2]uint32]int)
		for _, item := range initItems {
			key := [2]uint32{item.Reviews[0].Rating, item.FirstLongTermReview().DeltaT}
			got[key]++
		}
		if len(got) != len(want) {
			t.Fatalf("%s: kept %v, want %v", name, got, want)
		}
		for key, wantCount := range want {
			if got[key] != wantCount {
				t.Errorf("%s: bucket %v kept %d, want %d", name, key, got[key], wantCount)
			}
		}
	}

	// Boundary group below the minimum size is removed even at the quota:
	// four 4-item groups remove 16 toward the target of 20, and the next
	// 4-item group crosses it but is too small to keep.
	var smallBoundary []FSRSItem
	for delta := uint32(10); delta <= 14; delta++ {
		smallBoundary = addInit(smallBoundary, 3, delta, 4)
	}
	smallBoundary = addInit(smallBoundary, 3, 15, 30)
	assertKept("size-4 boundary removed", smallBoundary, map[[2]uint32]int{{3, 15}: 30})

	// Boundary groups at the size and delta limits are kept; one day over
	// the limit is removed.
	var limits []FSRSItem
	limits = addInit(limits, 3, 1, 30)
	limits = addInit(limits, 3, 100, 6)
	for delta := uint32(200); delta <= 203; delta++ {
		limits = addInit(limits, 3, delta, 4)
	}
	limits = addInit(limits, 4, 1, 30)
	limits = addInit(limits, 4, 365, 6)
	limits = addInit(limits, 4, 366, 6)
	for delta := uint32(200); delta <= 203; delta++ {
		limits = addInit(limits, 4, delta, 4)
	}
	assertKept("delta limits", limits, map[[2]uint32]int{
		{3, 1}: 30, {3, 100}: 6, {4, 1}: 30, {4, 365}: 6,
	})

	// Cumulative removal exactly at the target still reaches the boundary
	// decision, which keeps a qualifying group.
	var exact []FSRSItem
	exact = addInit(exact, 2, 1, 30)
	exact = addInit(exact, 2, 50, 8)
	for delta := uint32(60); delta <= 62; delta++ {
		exact = addInit(exact, 2, delta, 4)
	}
	assertKept("exact target", exact, map[[2]uint32]int{{2, 1}: 30, {2, 50}: 8})

	// A 5-item boundary group is below the minimum size and is removed.
	var fiveBoundary []FSRSItem
	fiveBoundary = addInit(fiveBoundary, 2, 1, 30)
	fiveBoundary = addInit(fiveBoundary, 2, 50, 5)
	for delta := uint32(60); delta <= 63; delta++ {
		fiveBoundary = addInit(fiveBoundary, 2, delta, 4)
	}
	assertKept("size-5 boundary removed", fiveBoundary, map[[2]uint32]int{{2, 1}: 30})
}

func TestFilterOutlierEqualSizeTieBreak(t *testing.T) {
	var items []FSRSItem
	for _, delta := range []uint32{1, 3, 200} {
		for i := 0; i < 15; i++ {
			items = append(items, FSRSItem{Reviews: []FSRSReview{
				{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
			items = append(items, FSRSItem{Reviews: []FSRSReview{
				{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: delta}, {Rating: 3, DeltaT: 1},
			}})
		}
	}

	initItems, trainItems := PrepareTrainingData(items)
	// Equal-size buckets are visited smallest delta_t first (the reference
	// traversal): delta 1 is removed toward the quota, delta 3 is kept at
	// the boundary, and delta 200 is removed over the limit.
	for _, tc := range []struct {
		name  string
		items []FSRSItem
	}{{"init", initItems}, {"train", trainItems}} {
		if len(tc.items) != 15 {
			t.Fatalf("%s: got %d items, want the 15-item delta-3 group", tc.name, len(tc.items))
		}
		for _, item := range tc.items {
			if delta := item.FirstLongTermReview().DeltaT; delta != 3 {
				t.Fatalf("%s: kept item has delta_t %d, want only delta 3 kept", tc.name, delta)
			}
		}
	}
}

func TestFilterOutlierPerRatingTarget(t *testing.T) {
	addInit := func(dst []FSRSItem, rating, delta uint32, n int) []FSRSItem {
		for i := 0; i < n; i++ {
			dst = append(dst, FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
		}
		return dst
	}

	var items []FSRSItem
	// Rating 3: total 300, per-rating target max(20, 15) = 20. A global
	// target of 30 would also remove the second 10-item group.
	items = addInit(items, 3, 1, 280)
	items = addInit(items, 3, 2, 10)
	items = addInit(items, 3, 3, 10)
	// Rating 4: total 500, per-rating target max(20, 25) = 25. A constant
	// target of 20 would keep the 15-item delta-2 group at the boundary.
	items = addInit(items, 4, 1, 477)
	items = addInit(items, 4, 2, 15)
	items = addInit(items, 4, 3, 4)
	items = addInit(items, 4, 4, 4)

	initItems, _ := PrepareTrainingData(items)
	got := make(map[[2]uint32]int)
	for _, item := range initItems {
		key := [2]uint32{item.Reviews[0].Rating, item.FirstLongTermReview().DeltaT}
		got[key]++
	}
	want := map[[2]uint32]int{{3, 1}: 280, {3, 3}: 10, {4, 1}: 477}
	if len(got) != len(want) {
		t.Fatalf("kept %v, want %v", got, want)
	}
	for key, wantCount := range want {
		if got[key] != wantCount {
			t.Errorf("bucket %v kept %d, want %d", key, got[key], wantCount)
		}
	}

	// Rating 2: cumulative removal of 19 stays below the target of 20, so
	// the 7-item group is removed rather than kept at the boundary. A
	// target floor of 19 would keep it.
	var cumulative []FSRSItem
	cumulative = addInit(cumulative, 2, 1, 30)
	cumulative = addInit(cumulative, 2, 50, 7)
	for delta := uint32(60); delta <= 62; delta++ {
		cumulative = addInit(cumulative, 2, delta, 4)
	}
	cumInit, _ := PrepareTrainingData(cumulative)
	cumGot := make(map[[2]uint32]int)
	for _, item := range cumInit {
		key := [2]uint32{item.Reviews[0].Rating, item.FirstLongTermReview().DeltaT}
		cumGot[key]++
	}
	if len(cumGot) != 1 || cumGot[[2]uint32{2, 1}] != 30 {
		t.Errorf("cumulative-19: kept %v, want only {2,1}:30", cumGot)
	}

	// Rating 1: total 400 crosses the total/20 (20) vs total/19 (21)
	// targets; with 20 the second 10-item group is kept at the boundary.
	var crossing []FSRSItem
	crossing = addInit(crossing, 1, 1, 370)
	crossing = addInit(crossing, 1, 2, 10)
	crossing = addInit(crossing, 1, 3, 10)
	crossing = addInit(crossing, 1, 4, 10)
	crossInit, _ := PrepareTrainingData(crossing)
	crossGot := make(map[[2]uint32]int)
	for _, item := range crossInit {
		key := [2]uint32{item.Reviews[0].Rating, item.FirstLongTermReview().DeltaT}
		crossGot[key]++
	}
	wantCross := map[[2]uint32]int{{1, 1}: 370, {1, 3}: 10, {1, 4}: 10}
	if len(crossGot) != len(wantCross) {
		t.Fatalf("target crossing: kept %v, want %v", crossGot, wantCross)
	}
	for key, wantCount := range wantCross {
		if crossGot[key] != wantCount {
			t.Errorf("target crossing: bucket %v kept %d, want %d", key, crossGot[key], wantCount)
		}
	}
}

func TestClamp(t *testing.T) {
	cases := []struct {
		value, min, max, want float64
	}{
		{-1, 0, 1, 0},
		{0, 0, 1, 0},
		{0.5, 0, 1, 0.5},
		{1, 0, 1, 1},
		{2, 0, 1, 1},
		{5, 10, 20, 10},
		{25, 10, 20, 20},
	}
	for _, tc := range cases {
		if got := Clamp(tc.value, tc.min, tc.max); got != tc.want {
			t.Errorf("Clamp(%v, %v, %v) = %v, want %v", tc.value, tc.min, tc.max, got, tc.want)
		}
	}
}

func TestFilterOutlierFirstLongTermDelta(t *testing.T) {
	assertOnlyDelta := func(name string, items []FSRSItem, wantDelta uint32, wantCount int) {
		t.Helper()
		initItems, trainItems := PrepareTrainingData(items)
		for _, tc := range []struct {
			name  string
			items []FSRSItem
		}{{"init", initItems}, {"train", trainItems}} {
			if len(tc.items) != wantCount {
				t.Fatalf("%s %s: got %d items, want %d", name, tc.name, len(tc.items), wantCount)
			}
			for _, item := range tc.items {
				if delta := item.FirstLongTermReview().DeltaT; delta != wantDelta {
					t.Fatalf("%s %s: kept item first long-term delta_t = %d, want %d", name, tc.name, delta, wantDelta)
				}
			}
		}
	}

	// Second review is same-day; the first long-term review (delta 101)
	// is third. Bucketing by the second review (delta 0) would keep it.
	var secondSameDay []FSRSItem
	for delta := uint32(10); delta <= 13; delta++ {
		for i := 0; i < 4; i++ {
			secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
				{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
		}
	}
	for i := 0; i < 30; i++ {
		secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1},
		}})
		secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 101},
		}})
		secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 1},
		}})
		secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 101}, {Rating: 3, DeltaT: 1},
		}})
	}
	assertOnlyDelta("second review same-day", secondSameDay, 1, 30)

	// Current review is same-day after the first long-term review (delta
	// 101); bucketing by the current review (delta 0) would keep it.
	var currentSameDay []FSRSItem
	for delta := uint32(10); delta <= 13; delta++ {
		for i := 0; i < 4; i++ {
			currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
				{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
		}
	}
	for i := 0; i < 30; i++ {
		currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1},
		}})
		currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 101}, {Rating: 3, DeltaT: 0},
		}})
		currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 1},
		}})
		currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 101}, {Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1},
		}})
	}
	assertOnlyDelta("current review same-day", currentSameDay, 1, 30)
}

func TestSmoothAndFillExtremeValues(t *testing.T) {
	// Extrapolation over huge finite pairs must clamp instead of NaN:
	// Pow(1e308, 1/(1-w2)) overflows to +Inf and Pow(1e308, 1-1/(1-w2))
	// underflows to 0, and Inf*0 in the direct product form would be NaN.
	cases := []map[uint32]float64{
		{3: 1e308, 4: 1e308},
		{1: 1e308, 2: 1},
		{1: 1, 4: 1e308},
		{1: 1e308, 2: 1e308, 3: 1e308},
	}
	for _, stability := range cases {
		counts := make(map[uint32]uint32, len(stability))
		for rating := range stability {
			counts[rating] = 1
		}
		result, err := SmoothAndFill(stability, counts)
		if err != nil {
			t.Fatalf("%v: err = %v", stability, err)
		}
		for i, value := range result {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				t.Errorf("%v: result[%d] = %v, want finite clamped value", stability, i, value)
			}
		}
	}

	// Equal huge pair: every extrapolated value is the pair value itself,
	// clamped to InitSMax.
	result, err := SmoothAndFill(
		map[uint32]float64{3: 1e308, 4: 1e308},
		map[uint32]uint32{3: 1, 4: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	for i, value := range result {
		if value != InitSMax {
			t.Errorf("equal huge pair: result[%d] = %v, want %v (InitSMax)", i, value, InitSMax)
		}
	}
}
