package optimizer

import (
	"math"
	"testing"
)

func TestClampFloat(t *testing.T) {
	cases := []struct {
		name   string
		value  float64
		lo, hi float64
		want   float64
	}{
		{"inside", 0.5, 0, 1, 0.5},
		{"below lo", -1, 0, 1, 0},
		{"at lo", 0, 0, 1, 0},
		{"at hi", 1, 0, 1, 1},
		{"above hi", 2, 0, 1, 1},
		{"probability hi", 1.0, minProbability, maxProbability, maxProbability},
	}
	for _, tc := range cases {
		if got := clampFloat(tc.value, tc.lo, tc.hi); got != tc.want {
			t.Errorf("%s: clampFloat(%v, %v, %v) = %v, want %v", tc.name, tc.value, tc.lo, tc.hi, got, tc.want)
		}
	}
	if got := clampFloat(math.NaN(), 0, 1); !math.IsNaN(got) {
		t.Errorf("clampFloat(NaN, 0, 1) = %v, want NaN (matching Clamp)", got)
	}

	p := newRuntimeParams(defaultParameters, true)
	negative := curveForward(&p, -5, 10)
	zero := curveForward(&p, 0, 10)
	if negative.retrievability != zero.retrievability {
		t.Errorf("curveForward with negative t: retrievability = %v, want %v (t clamped to 0)", negative.retrievability, zero.retrievability)
	}

	// Invalid W[20] values fall back to the default decay, including
	// extremes whose derived factor overflows to +Inf (tiny positive) or
	// underflows to 0 (huge), matching the root decayAndFactor fallback.
	wantP := newRuntimeParams(defaultParameters, true)
	for _, w20 := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1), 1e-5, 1e16} {
		w := defaultParameters
		w[20] = w20
		pBad := newRuntimeParams(w, true)
		for _, tc := range []struct{ t, s float64 }{{10, 10}, {100, 5}, {0, 3}} {
			got := curveForward(&pBad, tc.t, tc.s).retrievability
			want := curveForward(&wantP, tc.t, tc.s).retrievability
			if got != want {
				t.Errorf("W[20]=%v: curveForward(%v, %v) = %v, want default-decay %v", w20, tc.t, tc.s, got, want)
			}
		}

		// The fallback makes the forward loss locally constant in the
		// original W[20]: its gradient must be suppressed, not taken at
		// the effective (default) decay.
		gwBad := make([]float64, NumParams)
		item := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 100}, {Rating: 3, DeltaT: 5}}}
		lossBad, _ := prefixLossAndGrad(&pBad, item, 1.0, gwBad)
		gwWant := make([]float64, NumParams)
		lossWant, _ := prefixLossAndGrad(&wantP, item, 1.0, gwWant)
		if lossBad != lossWant {
			t.Errorf("W[20]=%v: loss = %v, want default-decay loss %v", w20, lossBad, lossWant)
		}
		if gwBad[20] != 0 {
			t.Errorf("W[20]=%v: gw[20] = %v, want 0 (fallback suppresses the gradient)", w20, gwBad[20])
		}
	}

	// curveForward clamps s above SMax as well as below SMin.
	if got, want := curveForward(&wantP, 10, 2*SMax).retrievability, curveForward(&wantP, 10, SMax).retrievability; got != want {
		t.Errorf("curveForward s>SMax: got %v, want clamped-at-SMax %v", got, want)
	}
}

func TestAnalyticGradientMatchesFiniteDifference(t *testing.T) {
	w := defaultParameters
	items := []FSRSItem{
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 2, DeltaT: 2}, {Rating: 1, DeltaT: 7}, {Rating: 3, DeltaT: 1}}},
		{Reviews: []FSRSReview{{Rating: 4, DeltaT: 0}, {Rating: 4, DeltaT: 10}, {Rating: 3, DeltaT: 20}}},
		{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 5}, {Rating: 4, DeltaT: 10}}},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 365}}},
		// Same-day short-term branch, with the rating-4 multiplier above 1.
		{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 4, DeltaT: 0}, {Rating: 3, DeltaT: 1}}},
		// Same-day rating-2 clamp: the raw multiplier is below 1.
		{Reviews: []FSRSReview{{Rating: 4, DeltaT: 0}, {Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 2}}},
		// Long-term Hard branch, exercising the W15 hard penalty.
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 2, DeltaT: 5}, {Rating: 4, DeltaT: 10}}},
		// Label-0 BCE branch: the current review is a lapse.
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 1, DeltaT: 5}}},
		// Same-day Again step: the short-term raw multiplier is below 1, but
		// rating 1 keeps the raw branch active (no floored multiplier).
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 5}}},
	}
	weights := []float64{0.5, 0.7, 1.0, 0.8, 1.1, 0.9, 1.2, 0.6, 0.4, 1.0}

	// Ceiling-binding lapse: raw failure stability exceeds the ceiling.
	items = append(items, FSRSItem{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 1, DeltaT: 1000}, {Rating: 3, DeltaT: 5}}})
	weights = append(weights, 1.0)

	// Repeated Easy long intervals drive pre-clamp stability past SMax.
	longEasy := []FSRSReview{{Rating: 4, DeltaT: 0}}
	for i := 0; i < 12; i++ {
		longEasy = append(longEasy, FSRSReview{Rating: 4, DeltaT: 36500})
	}
	longEasy = append(longEasy, FSRSReview{Rating: 3, DeltaT: 5})
	items = append(items, FSRSItem{Reviews: longEasy})
	weights = append(weights, 1.0)
	initW := defaultParameters
	initW[4] += 0.1
	const gamma = 0.5
	batchSize := len(items)
	totalSize := len(items)

	weightedItems := make([]WeightedFSRSItem, len(items))
	for i := range items {
		weightedItems[i] = WeightedFSRSItem{Item: items[i], Weight: weights[i]}
	}

	p := newRuntimeParams(w, true)
	grad := make([]float64, NumParams)
	var loss float64
	for i, item := range items {
		itemLoss, _ := prefixLossAndGrad(&p, item, weights[i], grad)
		loss += itemLoss
	}
	l2, l2Grad := l2PenaltyValueAndGrad(w[:], initW[:], batchSize, totalSize, gamma)
	loss += l2
	for i := range grad {
		grad[i] += l2Grad[i]
	}

	lossFn := func(params []float64) float64 {
		return ComputeTotalLoss(NewModelFromSlice(params), weightedItems, initW[:], gamma, totalSize)
	}

	if !almostEqual(loss, lossFn(w[:]), 1e-9) {
		t.Errorf("analytic forward loss = %.12g, ComputeTotalLoss = %.12g", loss, lossFn(w[:]))
	}

	const epsilon = 1e-5
	for i := range w {
		plus := w
		minus := w
		plus[i] += epsilon
		minus[i] -= epsilon
		numeric := (lossFn(plus[:]) - lossFn(minus[:])) / (2 * epsilon)

		tolerance := 1e-5*math.Max(math.Abs(numeric), math.Abs(grad[i])) + 1e-8
		if math.Abs(numeric-grad[i]) > tolerance {
			t.Errorf("W[%d]: analytic = %.12g, numeric = %.12g, diff = %.12g, tolerance = %.12g",
				i, grad[i], numeric, math.Abs(numeric-grad[i]), tolerance)
		}
	}

	if math.IsNaN(loss) || math.IsInf(loss, 0) {
		t.Fatalf("loss is not finite: %v", loss)
	}

	// The fixture must exercise the short-term and L2 gradients; otherwise the
	// finite-difference comparison above would pass trivially for zero terms.
	for _, index := range []int{4, 17, 18, 19} {
		if grad[index] == 0 {
			t.Errorf("analytic gradient W[%d] is zero; the fixture does not exercise it", index)
		}
	}
}

// numericalGradient is the test-only finite-difference oracle. Production
// training uses prefixLossAndGradInto instead.
func numericalGradient(f LossFunction, params []float64, epsilon float64) []float64 {
	if epsilon <= 0 {
		epsilon = 1e-7
	}

	n := len(params)
	grad := make([]float64, n)
	paramsCopy := make([]float64, n)
	copy(paramsCopy, params)

	for i := 0; i < n; i++ {
		paramsCopy[i] = params[i] + epsilon
		fPlus := f(paramsCopy)

		paramsCopy[i] = params[i] - epsilon
		fMinus := f(paramsCopy)

		paramsCopy[i] = params[i]
		grad[i] = (fPlus - fMinus) / (2 * epsilon)

		if math.IsNaN(grad[i]) || math.IsInf(grad[i], 0) {
			grad[i] = 0
		}
	}

	return grad
}

func TestPrefixLossAndGradIntoShortItems(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	gw := make([]float64, NumParams)
	for i := range gw {
		gw[i] = float64(i + 1)
	}
	var caches []stepCache

	for _, item := range []FSRSItem{
		{},
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 5}}},
	} {
		loss, predicted := prefixLossAndGradInto(&p, item, 1.0, gw, &caches)
		if loss != 0 || predicted != 0 {
			t.Errorf("len(reviews)=%d: got (%v, %v), want (0, 0)", len(item.Reviews), loss, predicted)
		}
		for i := range gw {
			if gw[i] != float64(i+1) {
				t.Errorf("len(reviews)=%d: gw[%d] mutated to %v, want unchanged", len(item.Reviews), i, gw[i])
			}
		}
	}

	// A reused cache buffer must be truncated per item: a short item after
	// a long one must produce the same loss/gradients as the fresh-cache
	// wrapper, with no stale step caches backpropagated.
	longItem := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 1}, {Rating: 3, DeltaT: 3}, {Rating: 2, DeltaT: 7}, {Rating: 3, DeltaT: 5}}}
	shortItem := FSRSItem{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}
	var reuse []stepCache
	discardGrad := make([]float64, NumParams)
	prefixLossAndGradInto(&p, longItem, 1.0, discardGrad, &reuse)
	if len(reuse) != len(longItem.Reviews)-1 {
		t.Fatalf("after long item: len(reuse) = %d, want %d", len(reuse), len(longItem.Reviews)-1)
	}

	wantGrad := make([]float64, NumParams)
	wantLoss, wantPredicted := prefixLossAndGrad(&p, shortItem, 1.0, wantGrad)
	gotGrad := make([]float64, NumParams)
	gotLoss, gotPredicted := prefixLossAndGradInto(&p, shortItem, 1.0, gotGrad, &reuse)
	// The buffer must hold only the short item's history cache. (Gradient
	// comparison alone cannot see stale entries: the init step zeroes the
	// backward flow before reaching them.)
	if len(reuse) != len(shortItem.Reviews)-1 {
		t.Errorf("after short item: len(reuse) = %d, want %d (stale caches retained)", len(reuse), len(shortItem.Reviews)-1)
	}
	if gotLoss != wantLoss || gotPredicted != wantPredicted {
		t.Errorf("reused cache: got (%v, %v), want (%v, %v)", gotLoss, gotPredicted, wantLoss, wantPredicted)
	}
	for i := range wantGrad {
		if gotGrad[i] != wantGrad[i] {
			t.Errorf("reused cache: gw[%d] = %v, want %v (wrapper)", i, gotGrad[i], wantGrad[i])
		}
	}

	// The predicted retrievability is absolute: after the init step the
	// stability is clamp(W[2]) and the scored review is 5 days later. The
	// wrapper delegates to the same code, so compare against curveForward
	// directly instead of only against the wrapper.
	initS := clampFloat(math.Max(defaultParameters[2], 0.1), SMin, SMax)
	if wantPredicted := curveForward(&p, 5, initS).retrievability; gotPredicted != wantPredicted {
		t.Errorf("scored predicted = %v, want retrievability %v at t=5, s=%v", gotPredicted, wantPredicted, initS)
	}
}

func TestBackwardFailureZeroW11(t *testing.T) {
	// raw is proportional to W[11]; differentiating it must not divide by
	// W[11], so W[11]=0 yields the finite product derivative, not 0/0 NaN.
	w := defaultParameters
	w[11] = 0
	p := newRuntimeParams(w, true)
	c := stepCache{
		lastS:          10,
		lastD:          5,
		retrievability: 0.8,
		lnD:            math.Log(5),
		lnSPlus1:       math.Log(11),
	}
	c.failureDPow = math.Exp(-w[12] * c.lnD)
	c.failureBasePow = math.Pow(11, w[13])
	c.failureExpR = math.Exp((1 - c.retrievability) * w[14])
	c.failureRaw = w[11] * c.failureDPow * (c.failureBasePow - 1) * c.failureExpR

	gw := make([]float64, NumParams)
	gS, gD, gR := backwardFailure(&p, &c, 2.0, gw)
	want := 2.0 * c.failureDPow * (c.failureBasePow - 1) * c.failureExpR
	if math.IsNaN(gw[11]) || math.IsInf(gw[11], 0) {
		t.Fatalf("gw[11] = %v, want finite %v", gw[11], want)
	}
	if gw[11] != want {
		t.Errorf("gw[11] = %v, want %v", gw[11], want)
	}
	for name, got := range map[string]float64{"gS": gS, "gD": gD, "gR": gR} {
		if math.IsNaN(got) || math.IsInf(got, 0) {
			t.Errorf("%s = %v, want finite", name, got)
		}
	}
	// With W[11]=0 the raw value is 0, so the W[12]/W[13]/W[14] gradients
	// and the propagated gS/gD/gR are exactly 0 — never 0/0 NaN.
	if gw[12] != 0 || gw[13] != 0 || gw[14] != 0 {
		t.Errorf("gw[12:15] = %v, want all zero at W[11]=0", gw[12:15])
	}
	if gS != 0 || gD != 0 || gR != 0 {
		t.Errorf("(gS, gD, gR) = (%v, %v, %v), want all zero at W[11]=0", gS, gD, gR)
	}
}

func TestBackwardFailureCeilingShortTermOff(t *testing.T) {
	// Ceiling-binding lapse: with short-term off the forward ceiling is
	// lastS (independent of W17/W18), so their gradients must be exactly 0.
	item := FSRSItem{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 1, DeltaT: 1000}, {Rating: 3, DeltaT: 5}}}
	for _, shortTerm := range []bool{false, true} {
		p := newRuntimeParams(defaultParameters, shortTerm)
		gw := make([]float64, NumParams)
		var caches []stepCache
		prefixLossAndGradInto(&p, item, 1.0, gw, &caches)
		if shortTerm {
			if gw[17] == 0 || gw[18] == 0 {
				t.Errorf("short-term on: gw[17]=%v gw[18]=%v, want nonzero ceiling gradients", gw[17], gw[18])
			}
		} else if gw[17] != 0 || gw[18] != 0 {
			t.Errorf("short-term off: gw[17]=%v gw[18]=%v, want 0 (ceiling independent of W17/W18)", gw[17], gw[18])
		}
		if !shortTerm && !approxEqual(gw[0], -0.69720439063173678, 1e-12) {
			// Short-term off the ceiling is lastS, so expCeil = 1 and the
			// lapse gradient propagates to the init step unscaled.
			t.Errorf("short-term off: gw[0] = %v, want -0.69720439063173678 (expCeil=1 propagation)", gw[0])
		}
	}

	// Below the 0.1 init-stability floor the W0 gradient is zero.
	floorW := defaultParameters
	floorW[0] = 0.05
	p := newRuntimeParams(floorW, true)
	gw := make([]float64, NumParams)
	var caches []stepCache
	prefixLossAndGradInto(&p, FSRSItem{Reviews: []FSRSReview{{Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 5}}}, 1.0, gw, &caches)
	if gw[0] != 0 {
		t.Errorf("below init floor: gw[0] = %v, want 0", gw[0])
	}
}
