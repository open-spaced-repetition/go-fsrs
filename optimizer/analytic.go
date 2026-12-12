package optimizer

import "math"

const (
	minProbability = 1e-7
	maxProbability = 1.0 - 1e-7
)

// runtimeParams caches the values shared by the analytic forward and backward
// passes for one parameter set.
type runtimeParams struct {
	w               [NumParams]float64
	enableShortTerm bool

	decay              float64
	factor             float64
	dfactorDdecay      float64
	decayFallback      bool
	expW8              float64
	failureCeilDivisor float64
	easyD              float64
	exp3W5             float64
}

func newRuntimeParams(w [NumParams]float64, enableShortTerm bool) runtimeParams {
	decayFallback := false
	if !(w[20] > 0) || math.IsInf(w[20], 0) || math.IsNaN(w[20]) {
		w[20] = defaultParameters[20]
		decayFallback = true
	}

	decay := -w[20]
	c := math.Log(0.9)
	expTerm := math.Exp(c / decay)
	factor := expTerm - 1.0
	// Extreme positive W[20] can overflow the factor to +Inf (tiny W[20])
	// or underflow it to 0 (huge W[20]); fall back to the default decay,
	// matching the root decayAndFactor.
	if math.IsInf(factor, 0) || math.IsNaN(factor) || factor == 0 {
		w[20] = defaultParameters[20]
		decay = -w[20]
		expTerm = math.Exp(c / decay)
		factor = expTerm - 1.0
		decayFallback = true
	}
	dfactorDdecay := expTerm * (-c / (decay * decay))

	return runtimeParams{
		w:                  w,
		enableShortTerm:    enableShortTerm,
		decay:              decay,
		factor:             factor,
		dfactorDdecay:      dfactorDdecay,
		decayFallback:      decayFallback,
		expW8:              math.Exp(w[8]),
		failureCeilDivisor: math.Exp(w[17] * w[18]),
		easyD:              initialDifficultyRaw(&w, 4),
		exp3W5:             expApprox(3 * w[5]),
	}
}

type curveCache struct {
	t              float64
	s              float64
	decay          float64
	factor         float64
	base           float64
	lnBase         float64
	retrievability float64
}

type stepCache struct {
	stateS float64
	stateD float64
	lastS  float64
	lastD  float64

	deltaT float64
	rating float64

	retrievability float64
	curve          curveCache

	failureRaw      float64
	failureCeil     float64
	failureUsedCeil bool
	failureBasePow  float64
	failureDPow     float64
	failureExpR     float64

	successPowS float64
	successExpR float64

	lnS      float64
	lnD      float64
	lnSPlus1 float64

	shortRaw       float64
	shortValue     float64
	shortRawActive bool

	useShort     bool
	useFailure   bool
	initSelected bool

	preClampS     float64
	meanPreClampD float64
	initRating    int
}

func clampGrad(x, min, max float64) float64 {
	if x >= min && x <= max {
		return 1.0
	}
	return 0.0
}

// clampFloat restricts v to [lo, hi] with plain comparisons. Precondition:
// lo <= hi and neither bound is NaN (all hot-path callers pass internal
// constants). A NaN v propagates, matching `Clamp` for a NaN `v` under the
// precondition above.
func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func addGrad(gw []float64, index int, value float64) {
	if index >= 0 && index < len(gw) {
		gw[index] += value
	}
}

// curveForward evaluates the power forgetting curve and caches the values
// needed by curveBackward.
func curveForward(p *runtimeParams, t, s float64) curveCache {
	if t < 0 {
		t = 0
	}
	s = clampFloat(s, SMin, SMax)
	if t == 0 {
		// Log(1) == 0 and Exp(0) == 1 exactly; skip both transcendentals
		// on same-day steps.
		return curveCache{
			t:              t,
			s:              s,
			decay:          p.decay,
			factor:         p.factor,
			base:           1,
			lnBase:         0,
			retrievability: 1,
		}
	}
	base := t/s*p.factor + 1.0
	lnBase := logApprox(base)
	return curveCache{
		t:              t,
		s:              s,
		decay:          p.decay,
		factor:         p.factor,
		base:           base,
		lnBase:         lnBase,
		retrievability: expApprox(p.decay * lnBase),
	}
}

// curveBackward backpropagates through the cached forgetting curve. It
// accumulates d(loss)/d(W[20]) into gw and returns d(loss)/d(s).
func curveBackward(p *runtimeParams, c curveCache, gR float64, gw []float64) float64 {
	if gR == 0 {
		return 0
	}

	r := c.retrievability
	base := c.base
	decay := c.decay
	t := c.t
	s := c.s
	factor := c.factor

	dbDs := -t * factor / (s * s)
	gS := gR * r * decay / base * dbDs

	// When the decay fell back to the default, the forward loss is locally
	// constant in the original W[20], so its gradient is zero.
	if !p.decayFallback {
		dbDdecay := t / s * p.dfactorDdecay
		drDdecay := r * (c.lnBase + decay/base*dbDdecay)
		addGrad(gw, 20, -gR*drDdecay)
	}

	return gS
}

// bceLossAndGradR computes weighted binary cross entropy and its derivative
// with respect to retrievability. The prediction is clamped for numerical
// stability; the gradient is zero when the raw prediction lies outside the
// clamp interval.
func bceLossAndGradR(rRaw, label, weight float64) (loss, gR float64) {
	if weight == 0 {
		return 0, 0
	}

	r := clampFloat(rRaw, minProbability, maxProbability)
	loss = bceLoss(rRaw, label, weight)
	grad := -weight * (label/r - (1-label)/(1-r))
	if rRaw > minProbability && rRaw < maxProbability {
		gR = grad
	}

	return loss, gR
}

// stepForward applies one FSRS state transition and records the branch
// decisions and pre-clamp values needed by stepBackward.
func stepForward(p *runtimeParams, state MemoryState, deltaT float64, rating int, nth int) (MemoryState, stepCache) {
	if rating < 1 {
		rating = 1
	} else if rating > 4 {
		rating = 4
	}
	if deltaT < 0 {
		deltaT = 0
	}
	w := &p.w
	lastS := clampFloat(state.Stability, SMin, SMax)
	lastD := clampFloat(state.Difficulty, DMin, DMax)
	ratingF := float64(rating)

	cache := stepCache{
		stateS: state.Stability,
		stateD: state.Difficulty,
		lastS:  lastS,
		lastD:  lastD,
		deltaT: deltaT,
		rating: ratingF,
	}

	if nth == 0 && state.Stability == 0 {
		rawS := w[rating-1]
		flooredS := math.Max(rawS, 0.1)
		rawD := initialDifficultyRaw(w, rating)

		cache.initSelected = true
		cache.initRating = rating
		cache.preClampS = flooredS
		cache.meanPreClampD = rawD

		return MemoryState{
			Stability:  clampFloat(flooredS, SMin, SMax),
			Difficulty: clampFloat(rawD, DMin, DMax),
		}, cache
	}

	curve := curveForward(p, deltaT, lastS)
	r := curve.retrievability
	cache.retrievability = r
	cache.curve = curve

	cache.useShort = deltaT == 0 && p.enableShortTerm
	cache.useFailure = !cache.useShort && rating == 1

	var newS float64
	if cache.useShort {
		cache.lnS = logApprox(lastS)
		cache.shortRaw = expApprox(w[17]*(ratingF-3+w[18])) * expApprox(-w[19]*cache.lnS)
		cache.shortRawActive = !(rating >= 2 && cache.shortRaw < 1)
		cache.shortValue = cache.shortRaw
		if rating >= 2 && cache.shortValue < 1 {
			cache.shortValue = 1
		}
		newS = lastS * cache.shortValue
	} else if cache.useFailure {
		cache.lnD = logApprox(lastD)
		cache.failureDPow = expApprox(-w[12] * cache.lnD)
		cache.lnSPlus1 = logApprox(lastS + 1)
		// failureBasePow uses expApprox(w13*lnSPlus1); the (pow - 1)
		// factor amplifies its error near SMin.
		// TestFailureBasePowApproxCorner bounds pow relative error to
		// <= 1e-9 at typical points, (pow - 1) relative error to
		// <= 1e-6 at SMin with w13 = 0.5, and to <= 1e-5 at the
		// SMin/w13 = 0.001 corner.
		cache.failureBasePow = expApprox(w[13] * cache.lnSPlus1)
		cache.failureExpR = expApprox((1 - r) * w[14])
		cache.failureRaw = w[11] * cache.failureDPow * (cache.failureBasePow - 1) * cache.failureExpR
		cache.failureCeil = lastS
		if p.enableShortTerm {
			cache.failureCeil = lastS / p.failureCeilDivisor
		}
		cache.failureUsedCeil = cache.failureCeil < cache.failureRaw
		newS = cache.failureRaw
		if cache.failureUsedCeil {
			newS = cache.failureCeil
		}
	} else {
		hardPenalty := 1.0
		if rating == 2 {
			hardPenalty = w[15]
		}
		easyBonus := 1.0
		if rating == 4 {
			easyBonus = w[16]
		}
		cache.lnS = logApprox(lastS)
		cache.successPowS = expApprox(-w[9] * cache.lnS)
		cache.successExpR = expApprox((1 - r) * w[10])
		successInc := p.expW8 *
			(11 - lastD) *
			cache.successPowS *
			(cache.successExpR - 1) *
			hardPenalty *
			easyBonus
		newS = lastS * (successInc + 1)
	}

	deltaD := -w[6] * (ratingF - 3)
	nextD := lastD + (10-lastD)*deltaD/9
	meanD := w[7]*(p.easyD-nextD) + nextD

	cache.preClampS = newS
	cache.meanPreClampD = meanD

	return MemoryState{
		Stability:  clampFloat(newS, SMin, SMax),
		Difficulty: clampFloat(meanD, DMin, DMax),
	}, cache
}

// backwardSuccess differentiates the long-term success stability branch.
func backwardSuccess(p *runtimeParams, c *stepCache, g float64, gw []float64) (gS, gD, gR float64) {
	if g == 0 {
		return 0, 0, 0
	}

	w := &p.w
	s := c.lastS
	d := c.lastD
	r := c.retrievability
	rating := c.rating

	a := p.expW8
	b := 11.0 - d
	cS := c.successPowS
	e := c.successExpR - 1
	expE := c.successExpR
	hp := 1.0
	if rating == 2 {
		hp = w[15]
	}
	eb := 1.0
	if rating == 4 {
		eb = w[16]
	}

	inc := a * b * cS * e * hp * eb
	gInc := g * s

	gS = g * (inc + 1.0)
	gS += gInc * inc * (-w[9] / s)
	gD = -(gInc * a * cS * e * hp * eb)
	gR = gInc * a * b * cS * hp * eb * (-w[10] * expE)

	addGrad(gw, 8, gInc*inc)
	addGrad(gw, 9, gInc*inc*(-c.lnS))
	addGrad(gw, 10, gInc*a*b*cS*hp*eb*((1-r)*expE))
	if rating == 2 {
		addGrad(gw, 15, gInc*a*b*cS*e*eb)
	}
	if rating == 4 {
		addGrad(gw, 16, gInc*a*b*cS*e*hp)
	}

	return gS, gD, gR
}

// backwardFailure differentiates the lapse stability branch. The forward pass
// uses the failure ceiling when it is lower than the raw value; the backward
// pass follows the active branch.
func backwardFailure(p *runtimeParams, c *stepCache, g float64, gw []float64) (gS, gD, gR float64) {
	if g == 0 {
		return 0, 0, 0
	}

	w := &p.w
	s := c.lastS
	d := c.lastD
	r := c.retrievability

	if c.failureUsedCeil {
		ceil := c.failureCeil
		expCeil := ceil / s
		if p.enableShortTerm {
			addGrad(gw, 17, g*ceil*(-w[18]))
			addGrad(gw, 18, g*ceil*(-w[17]))
		}
		return g * expCeil, 0, 0
	}

	raw := c.failureRaw
	base := s + 1
	basePow := c.failureBasePow
	lastDPow := c.failureDPow
	er := c.failureExpR

	addGrad(gw, 11, g*lastDPow*(basePow-1)*er)
	addGrad(gw, 12, g*raw*(-c.lnD))
	addGrad(gw, 13, g*w[11]*lastDPow*er*basePow*c.lnSPlus1)
	addGrad(gw, 14, g*raw*(1-r))

	gS = g * w[11] * lastDPow * er * w[13] * basePow / base
	gD = g * raw * (-w[12] / d)
	gR = g * raw * (-w[14])

	return gS, gD, gR
}

// backwardShort differentiates the same-day short-term stability branch.
func backwardShort(p *runtimeParams, c *stepCache, g float64, gw []float64) float64 {
	if g == 0 {
		return 0
	}

	w := &p.w
	s := c.lastS
	gS := g * c.shortValue

	if c.shortRawActive {
		gRaw := g * s
		raw := c.shortRaw
		q := c.rating - 3 + w[18]
		addGrad(gw, 17, gRaw*raw*q)
		addGrad(gw, 18, gRaw*raw*w[17])
		addGrad(gw, 19, gRaw*raw*(-c.lnS))
		gS += gRaw * raw * (-w[19] / s)
	}

	return gS
}

// backwardDifficulty differentiates the difficulty update branch.
func backwardDifficulty(p *runtimeParams, c *stepCache, gOut float64, gw []float64) float64 {
	if gOut == 0 {
		return 0
	}

	w := &p.w
	gMean := gOut * clampGrad(c.meanPreClampD, DMin, DMax)
	if gMean == 0 {
		return 0
	}

	ratingMinus3 := c.rating - 3
	lastD := c.lastD
	deltaD := -w[6] * ratingMinus3
	nextD := lastD + (10-lastD)*deltaD/9

	addGrad(gw, 7, gMean*(p.easyD-nextD))
	addGrad(gw, 4, gMean*w[7])
	addGrad(gw, 5, gMean*w[7]*-3*p.exp3W5)

	gNext := gMean * (1 - w[7])
	addGrad(gw, 6, gNext*(10-lastD)*(-ratingMinus3)/9)

	return gNext * (1 - deltaD/9)
}

// backwardInit differentiates the first-review initialization branch.
func backwardInit(p *runtimeParams, c *stepCache, gS, gD float64, gw []float64) {
	w := &p.w
	rating := c.initRating

	// max(W[rating-1], 0.1) has a zero gradient below the floor.
	if w[rating-1] >= 0.1 {
		addGrad(gw, rating-1, gS)
	}

	offset := float64(rating - 1)
	// The forward init branch already computed rawD into the cache;
	// reuse it instead of recomputing (identical value, saves an Exp).
	rawD := c.meanPreClampD
	gRawD := gD * clampGrad(rawD, DMin, DMax)
	if gRawD != 0 {
		addGrad(gw, 4, gRawD)
		addGrad(gw, 5, gRawD*(-offset*expApprox(offset*w[5])))
	}
}

// stepBackward backpropagates through one cached FSRS state transition.
func stepBackward(p *runtimeParams, c *stepCache, gOutS, gOutD, gRExtra float64, gw []float64) (gStateS, gStateD float64) {
	gPreS := gOutS * clampGrad(c.preClampS, SMin, SMax)
	gPreD := gOutD

	var gLastS, gLastD float64
	gR := gRExtra

	if c.initSelected {
		backwardInit(p, c, gPreS, gPreD, gw)
	} else {
		if c.useShort {
			gLastS += backwardShort(p, c, gPreS, gw)
		} else if c.useFailure {
			gs, gd, gr := backwardFailure(p, c, gPreS, gw)
			gLastS += gs
			gLastD += gd
			gR += gr
		} else {
			gs, gd, gr := backwardSuccess(p, c, gPreS, gw)
			gLastS += gs
			gLastD += gd
			gR += gr
		}
		gLastD += backwardDifficulty(p, c, gPreD, gw)
	}

	gLastS += curveBackward(p, c.curve, gR, gw)

	gStateS = gLastS * clampGrad(c.stateS, SMin, SMax)
	gStateD = gLastD * clampGrad(c.stateD, DMin, DMax)

	return gStateS, gStateD
}

// prefixLossAndGrad replays the history of one item, scores its current review,
// and accumulates the BCE parameter gradients into gw. The gradient of the L2
// penalty is added separately by the training loop.
func prefixLossAndGrad(p *runtimeParams, item FSRSItem, weight float64, gw []float64) (loss float64, predicted float64) {
	caches := make([]stepCache, 0, len(item.Reviews))
	return prefixLossAndGradInto(p, item, weight, gw, &caches)
}

// prefixLossAndGradInto is prefixLossAndGrad with a caller-owned cache buffer,
// so the training loop does not allocate per item.
func prefixLossAndGradInto(p *runtimeParams, item FSRSItem, weight float64, gw []float64, cacheBuffer *[]stepCache) (loss float64, predicted float64) {
	if len(item.Reviews) < 2 {
		return 0, 0
	}

	history := item.Reviews[:len(item.Reviews)-1]
	state := MemoryState{}
	caches := (*cacheBuffer)[:0]

	for i, review := range history {
		next, cache := stepForward(p, state, float64(review.DeltaT), int(review.Rating), i)
		state = next
		caches = append(caches, cache)
	}
	*cacheBuffer = caches

	current := item.Reviews[len(item.Reviews)-1]
	curve := curveForward(p, float64(current.DeltaT), state.Stability)
	label := 0.0
	if current.Rating > 1 {
		label = 1
	}

	loss, gR := bceLossAndGradR(curve.retrievability, label, weight)
	gS := curveBackward(p, curve, gR, gw)
	gD := 0.0

	for i := len(caches) - 1; i >= 0; i-- {
		gS, gD = stepBackward(p, &caches[i], gS, gD, 0, gw)
	}

	return loss, curve.retrievability
}
