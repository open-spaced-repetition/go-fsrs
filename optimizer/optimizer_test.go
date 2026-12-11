package optimizer

import (
	"fmt"
	"math"
	"testing"
)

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
