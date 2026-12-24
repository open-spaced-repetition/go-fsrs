//go:build goexperiment.simd

package optimizer

import (
	"math"
	"simd"
)

// Portable-SIMD lane kernel helpers (f32). This file only compiles with
// GOEXPERIMENT=simd (Go 1.27+); default builds use the scalar path in
// fastmath.go. The portable simd vectors are 128-bit today (4 f32 lanes
// on amd64 and arm64), but all grouping code derives the width from
// Len() at runtime.

// laneWidth is the number of f32 lanes in a portable simd vector on
// this target (4 on 128-bit vectors today; may widen with the toolchain).
func laneWidth() int { return simd.BroadcastFloat32s(0).Len() }

// lnMinProb32 and lnMaxProb32 bound ln(R) in the lane loss.
var (
	lnMinProb32 = float32(math.Log(minProbability))
	lnMaxProb32 = float32(math.Log(maxProbability))
)

// bf broadcasts v. Use simd.Float32s{} for zero: bf(0) compiles to a
// legacy SSE XORPS (Go 1.27), measured much slower with 256-bit lanes.
func bf(v float32) simd.Float32s { return simd.BroadcastFloat32s(v) }
func bi(v int32) simd.Int32s     { return simd.BroadcastInt32s(v) }
func bu(v uint32) simd.Uint32s   { return simd.BroadcastUint32s(v) }

// expReduce32 splits x into k*ln2 + r with |r| <= ln2/2, using FMA steps
// with a hi/lo split of ln2 (hi keeps the top 16 mantissa bits).
func expReduce32(x simd.Float32s) (simd.Int32s, simd.Float32s) {
	half := bf(-0.5).IfElse(x.Less(simd.Float32s{}), bf(0.5))
	ki := x.Mul(bf(1.4426950408889634)).Add(half).ConvertToInt32()
	kf := ki.ConvertToFloat32()
	nkf := kf.Neg()
	r := nkf.MulAdd(bf(0.693145751953125), x)
	r = nkf.MulAdd(bf(1.428607e-06), r)
	return ki, r
}

// expScale32 returns 2^k as float32 exponent bits; callers clamp
// arguments so k is in [-126, 127] and the exponent field stays normal.
func expScale32(ki simd.Int32s) simd.Float32s {
	return ki.Add(bi(127)).ConvertToUint32().ShiftAllLeft(23).BitsToFloat32()
}

// polyExpPrefix32 evaluates the shared Horner prefix through the r^1
// coefficient; polyExp32 applies the final step; expMinus1_32s uses the
// prefix directly as (poly(r)-1)/r.
func polyExpPrefix32(r simd.Float32s) simd.Float32s {
	p := bf(1.0 / 720)
	p = p.MulAdd(r, bf(1.0/120))
	p = p.MulAdd(r, bf(1.0/24))
	p = p.MulAdd(r, bf(1.0/6))
	p = p.MulAdd(r, bf(0.5))
	p = p.MulAdd(r, bf(1))
	return p
}

// polyExp32 evaluates the degree-6 Taylor polynomial of exp(r) for
// |r| <= ln2/2 in Horner form.
func polyExp32(r simd.Float32s) simd.Float32s {
	return polyExpPrefix32(r).MulAdd(r, bf(1))
}

// exp32s returns e^x per lane with relative error <= 1e-6 on [-87, 88]
// (measured worst case 2.2e-07). Arguments are clamped to [-87, 88]
// branchlessly; training callers provably stay well inside that range.
func exp32s(x simd.Float32s) simd.Float32s {
	x = x.Max(bf(-87)).Min(bf(88))
	ki, r := expReduce32(x)
	return polyExp32(r).Mul(expScale32(ki))
}

// expMinus1_32s returns e^x - 1 per lane without cancellation: the
// reduced polynomial is factored as r*(1 + r/2 + ...) and combined with
// the (2^k - 1) term. Relative error <= 2.5e-6 including near zero
// (measured 6.1e-07). Same clamp domain as exp32s.
func expMinus1_32s(x simd.Float32s) simd.Float32s {
	x = x.Max(bf(-87)).Min(bf(88))
	ki, r := expReduce32(x)
	q := polyExpPrefix32(r)
	scale := expScale32(ki)
	return scale.MulAdd(q.Mul(r), scale.Sub(bf(1)))
}

// expAndCompl32s returns e^x and 1-e^x per lane from one shared range
// reduction. The results are bit-identical to exp32s(x) and
// expMinus1_32s(x).Neg().
func expAndCompl32s(x simd.Float32s) (exp, compl simd.Float32s) {
	x = x.Max(bf(-87)).Min(bf(88))
	ki, r := expReduce32(x)
	q := polyExpPrefix32(r)
	scale := expScale32(ki)
	one := bf(1)
	exp = q.MulAdd(r, one).Mul(scale)
	compl = scale.MulAdd(q.Mul(r), scale.Sub(one)).Neg()
	return exp, compl
}

// log32s returns log(x) per lane with absolute error
// <= 5e-7 * max(1, |log x|) on [2^-64, 2^65) (measured 1.4e-07 scaled).
// Precondition: every lane is a positive normal float32 (callers pass
// clamped states, clamped states plus one, curve bases >= 1, and floored
// complements). The mantissa is centered around sqrt(2) and evaluated
// with the atanh series through the s^7 term.
func log32s(x simd.Float32s) simd.Float32s {
	bits := x.ToBits()
	e := bits.ShiftAllRight(23).And(bu(0xff)).ConvertToInt32().Sub(bi(127))
	m := bits.And(bu(0x7fffff)).Or(bu(127 << 23)).BitsToFloat32()
	gt := m.Greater(bf(1.4142135623730951))
	m = m.Mul(bf(0.5)).IfElse(gt, m)
	e = e.Add(gt.ToInt32s().And(bi(1)))
	one := bf(1)
	s := m.Sub(one).Div(m.Add(one))
	s2 := s.Mul(s)
	p := bf(1.0 / 7)
	p = p.MulAdd(s2, bf(1.0/5))
	p = p.MulAdd(s2, bf(1.0/3))
	p = p.MulAdd(s2, bf(1))
	sp := s.Mul(p)
	return e.ConvertToFloat32().MulAdd(bf(0.6931471805599453), sp.Add(sp))
}

// laneReview is one lockstep time step across all lanes of a group.
// weight carries the signed BCE weight (-w recalled, +w forgotten,
// 0 unscored/padded); the scored target row has rating zeroed.
type laneReview struct {
	t      simd.Float32s
	rating simd.Float32s
	weight simd.Float32s
}

// laneStep caches one transition row: curve fields always, branch fields
// meaningful only under their masks.
type laneStep struct {
	s, invS, d, t, rating   simd.Float32s
	base, lnBase, r         simd.Float32s
	scoreLogR               simd.Float32s
	lnS, shortRaw           simd.Float32s
	shortValue              simd.Float32s
	lnD, lnS1               simd.Float32s
	failurePower            simd.Float32s
	failurePrefactor        simd.Float32s
	failureRaw              simd.Float32s
	failureFloor            simd.Float32s
	failureExpFactor        simd.Float32s
	failurePowMinus1        simd.Float32s
	complR                  simd.Float32s
	successBase             simd.Float32s
	successExp              simd.Float32s
	successExpMinus1        simd.Float32s
	successInc              simd.Float32s
	nextD                   simd.Float32s
	shortM, failureM        simd.Mask32s
	successM, shortLive     simd.Mask32s
	floorLive, sLive, dLive simd.Mask32s
	hasShort                bool
	hasFailure              bool
	hasSuccess              bool
}

type laneWorkspace struct {
	steps     []laneStep
	rows      []laneReview
	gw        [NumParams]simd.Float32s
	chunkGW   [NumParams]simd.Float32s
	order     []int
	counts    []int
	laneRevs  [][]FSRSReview
	params    laneParams
	paramsSrc *runtimeParams
	tArr      []float32
	rArr      []float32
	wArr      []float32
	fScratch  []float32
	iScratch  []int32
}

func newLaneWorkspace(w int) *laneWorkspace {
	return &laneWorkspace{
		tArr:     make([]float32, w),
		rArr:     make([]float32, w),
		wArr:     make([]float32, w),
		fScratch: make([]float32, w),
		iScratch: make([]int32, w),
	}
}

type laneParams struct {
	w           [NumParams]simd.Float32s
	decay       simd.Float32s
	factor      simd.Float32s
	dfactor     simd.Float32s
	expW8       simd.Float32s
	failDiv     simd.Float32s
	easyD       simd.Float32s
	exp3W5term  simd.Float32s
	inv9        simd.Float32s
	enableShort bool
	decayFB     bool
}

func splatLaneParams(p *runtimeParams) laneParams {
	lp := laneParams{
		decay:       bf(float32(p.decay)),
		factor:      bf(float32(p.factor)),
		dfactor:     bf(float32(p.dfactorDdecay)),
		expW8:       bf(float32(p.expW8)),
		failDiv:     bf(float32(p.failureCeilDivisor)),
		easyD:       bf(float32(p.easyD)),
		exp3W5term:  bf(float32(3 * p.exp3W5)),
		inv9:        bf(1.0 / 9),
		enableShort: p.enableShortTerm,
		decayFB:     p.decayFallback,
	}
	for i := range lp.w {
		lp.w[i] = bf(float32(p.w[i]))
	}
	return lp
}

func clamp32(x simd.Float32s, lo, hi float32) simd.Float32s {
	return x.Max(bf(lo)).Min(bf(hi))
}

func maskAny(m simd.Mask32s, ws *laneWorkspace) bool {
	m.ToInt32s().Store(ws.iScratch)
	for _, v := range ws.iScratch {
		if v != 0 {
			return true
		}
	}
	return false
}

// buildLaneRows lays out idxs (one group of items, in lane order) as
// lockstep rows padded to the group's max history length.
func buildLaneRows(items []WeightedFSRSItem, idxs []int, ws *laneWorkspace) []laneReview {
	height := 0
	for _, idx := range idxs {
		if len(items[idx].Item.Reviews) > height {
			height = len(items[idx].Item.Reviews)
		}
	}
	ws.laneRevs = ws.laneRevs[:0]
	for _, idx := range idxs {
		ws.laneRevs = append(ws.laneRevs, items[idx].Item.Reviews)
	}
	rows := ws.rows[:0]
	for j := range ws.tArr {
		ws.tArr[j], ws.rArr[j], ws.wArr[j] = 0, 0, 0
	}
	for k := 0; k < height; k++ {
		for j := range idxs {
			revs := ws.laneRevs[j]
			if k >= len(revs) {
				if k == len(revs) {
					ws.tArr[j], ws.rArr[j], ws.wArr[j] = 0, 0, 0
				}
				continue
			}
			rev := revs[k]
			ws.tArr[j] = float32(rev.DeltaT)
			ws.rArr[j] = float32(rev.Rating)
			if k == len(revs)-1 {
				ws.rArr[j] = 0
				if rev.Rating > 1 {
					ws.wArr[j] = -float32(items[idxs[j]].Weight)
				} else {
					ws.wArr[j] = float32(items[idxs[j]].Weight)
				}
			}
		}
		tV := simd.LoadFloat32s(ws.tArr)
		rV := simd.LoadFloat32s(ws.rArr)
		wV := simd.LoadFloat32s(ws.wArr)
		rows = append(rows, laneReview{t: tV, rating: rV, weight: wV})
	}
	ws.rows = rows
	return rows
}

// trajectoryGradient differentiates one lane group. It returns ok=false
// when the success-cancellation guard fires; the caller must then
// recompute the group with the scalar kernel.
func trajectoryGradient(p *runtimeParams, rows []laneReview, ws *laneWorkspace) (loss float64, ok bool) {
	for i := range ws.gw {
		ws.gw[i] = simd.Float32s{}
	}
	if len(rows) == 0 {
		return 0, true
	}
	if ws.paramsSrc != p {
		ws.params = splatLaneParams(p)
		ws.paramsSrc = p
	}
	lp := &ws.params
	zero := simd.Float32s{}
	one := bf(1)
	two := bf(2)
	three := bf(3)
	minProb := bf(float32(minProbability))
	lnMinProb := bf(lnMinProb32)
	lnMaxProb := bf(lnMaxProb32)

	rating0 := rows[0].rating
	initSRaw := lp.w[0]
	initSRaw = lp.w[1].IfElse(rating0.Equal(two), initSRaw)
	initSRaw = lp.w[2].IfElse(rating0.Equal(three), initSRaw)
	initSRaw = lp.w[3].IfElse(rating0.Equal(bf(4)), initSRaw)
	initSRaw = initSRaw.Max(bf(0.1))
	offset := rating0.Sub(one).Max(zero)
	initialExp := exp32s(lp.w[5].Mul(offset))
	initDRaw := lp.w[4].Sub(initialExp).Add(one)
	s := clamp32(initSRaw, float32(SMin), float32(SMax))
	d := clamp32(initDRaw, float32(DMin), float32(DMax))

	ws.steps = ws.steps[:0]
	lossVec := simd.Float32s{}
	height := len(rows)
	for k := 1; k < height; k++ {
		row := rows[k]
		// Fill the step in place. Reused slots keep stale branch fields,
		// which the backward pass only reads under this step's has* flags.
		if len(ws.steps) < cap(ws.steps) {
			ws.steps = ws.steps[:len(ws.steps)+1]
		} else {
			ws.steps = append(ws.steps, laneStep{})
		}
		st := &ws.steps[len(ws.steps)-1]
		st.s, st.d = s, d
		st.invS = one.Div(s)
		st.t = row.t.Max(zero)
		st.rating = row.rating
		st.base = st.t.Mul(st.invS).MulAdd(lp.factor, one)
		var complR simd.Float32s
		if maskAny(st.t.Greater(zero), ws) {
			st.lnBase = log32s(st.base)
			st.r, complR = expAndCompl32s(st.lnBase.Mul(lp.decay))
		} else {
			st.lnBase = simd.Float32s{}
			st.r = one
		}
		// Branch masks, reused by the transition blocks.
		active := row.rating.Greater(zero)
		isLapse := active.And(row.rating.Equal(one))
		notLapse := active.And(row.rating.NotEqual(one))
		var shortM, failureM, successM simd.Mask32s
		if lp.enableShort {
			shortM = active.And(st.t.Equal(zero))
			failureM = isLapse.And(st.t.Greater(zero))
			successM = notLapse.And(st.t.Greater(zero))
		} else {
			shortM = row.rating.Less(zero)
			failureM = isLapse
			successM = notLapse
		}
		st.shortM, st.failureM, st.successM = shortM, failureM, successM
		hasShort := maskAny(shortM, ws)
		hasFailure := maskAny(failureM, ws)
		hasSuccess := maskAny(successM, ws)
		st.hasShort, st.hasFailure, st.hasSuccess = hasShort, hasFailure, hasSuccess
		hasForgotten := maskAny(row.weight.Greater(zero), ws)
		// complR is the accurate 1-R: -expm1(ln R). The f32 subtraction
		// 1-r loses relative accuracy when r is within f32 spacing of 1;
		// expAndCompl32s of ln(R) keeps full relative accuracy.
		st.complR = complR
		// Tiny-complement forgotten lanes (R within ~1e-3 of 1 after
		// clamping to SMax) lose relative accuracy through the f32
		// curve base near 1.0; recompute the group with the scalar
		// kernel, mirroring the success-cancellation guard below.
		if hasForgotten && maskAny(row.weight.Greater(zero).And(st.t.Greater(zero)).And(complR.Less(bf(0.001))), ws) {
			return 0, false
		}

		// Upper gate mirrors the scalar r < maxProbability exactly over
		// f32 lanes: float32(maxProbability) is 1-2^-23, so the next
		// f32 value above it (bits+1) is the exclusive bound.
		// Lower gate is inclusive (>=): float32(minProbability) is
		// slightly above the f64 scalar bound, so GreaterEqual keeps
		// exactly the lanes the scalar includes.
		scored := st.r.GreaterEqual(minProb).And(st.r.Less(bf(math.Float32frombits(math.Float32bits(float32(maxProbability)) + 1))))
		if hasForgotten {
			forgottenScore := row.weight.Mul(st.r).Div(complR.Max(minProb))
			st.scoreLogR = row.weight.IfElse(row.weight.Less(zero), forgottenScore).Masked(scored)
		} else {
			st.scoreLogR = row.weight.Masked(scored)
		}

		lnR := st.lnBase.Mul(lp.decay).Max(lnMinProb).Min(lnMaxProb)
		recalledLoss := row.weight.Mul(lnR)
		rowLoss := recalledLoss
		if hasForgotten {
			forgottenLoss := row.weight.Mul(log32s(complR.Max(minProb)).Neg())
			rowLoss = recalledLoss.IfElse(row.weight.Less(zero), forgottenLoss)
		}
		lossVec = lossVec.Add(rowLoss.Masked(row.weight.NotEqual(zero)))

		if k == height-1 {
			break
		}

		nextS := s
		if hasShort || hasSuccess {
			st.lnS = log32s(s)
		}
		if hasShort {
			st.shortRaw = exp32s(lp.w[17].Mul(row.rating.Sub(three).Add(lp.w[18])).Sub(lp.w[19].Mul(st.lnS)))
			st.shortLive = row.rating.Less(two).Or(st.shortRaw.GreaterEqual(one))
			st.shortValue = st.shortRaw.IfElse(st.shortLive, one)
			nextS = s.Mul(st.shortValue).IfElse(shortM, nextS)
		}
		if hasFailure {
			st.lnD = log32s(d)
			st.lnS1 = log32s(s.Add(one))
			powMinus1 := expMinus1_32s(lp.w[13].Mul(st.lnS1))
			st.failurePower = powMinus1.Add(one)
			expArg := complR.Mul(lp.w[14]).Sub(lp.w[12].Mul(st.lnD))
			st.failureExpFactor = exp32s(expArg)
			st.failurePrefactor = lp.w[11].Mul(st.failureExpFactor)
			st.failurePowMinus1 = powMinus1
			st.failureRaw = st.failurePrefactor.Mul(powMinus1)
			if lp.enableShort {
				st.failureFloor = s.Div(lp.failDiv)
			} else {
				st.failureFloor = s
			}
			st.floorLive = st.failureFloor.Less(st.failureRaw)
			failNext := st.failureFloor.IfElse(st.floorLive, st.failureRaw)
			nextS = failNext.IfElse(failureM, nextS)
		}
		if hasSuccess {
			expArg := complR.Mul(lp.w[10])
			st.successExpMinus1 = expMinus1_32s(expArg)
			st.successExp = st.successExpMinus1.Add(one)
			if maskAny(successM.And(st.successExpMinus1.Less(bf(0.001))), ws) {
				return 0, false
			}
			hard := lp.w[15].IfElse(row.rating.Equal(two), one)
			easy := lp.w[16].IfElse(row.rating.Equal(bf(4)), one)
			st.successBase = lp.expW8.Mul(bf(11).Sub(d)).Mul(exp32s(st.lnS.Mul(lp.w[9].Neg())))
			st.successInc = st.successBase.Mul(st.successExpMinus1).Mul(hard).Mul(easy)
			nextS = s.Mul(st.successInc.Add(one)).IfElse(successM, nextS)
		}

		deltaD := lp.w[6].Mul(row.rating.Sub(three)).Neg()
		nextD := bf(10).Sub(d).Mul(deltaD).Mul(lp.inv9).Add(d)
		st.nextD = nextD
		meanD := lp.w[7].Mul(lp.easyD.Sub(nextD)).Add(nextD)
		st.sLive = nextS.GreaterEqual(bf(float32(SMin))).And(nextS.LessEqual(bf(float32(SMax))))
		st.dLive = meanD.GreaterEqual(bf(float32(DMin))).And(meanD.LessEqual(bf(DMax)))
		s = clamp32(nextS, float32(SMin), float32(SMax))
		d = clamp32(meanD, float32(DMin), float32(DMax)).IfElse(active, d)
	}

	gs := simd.Float32s{}
	gd := simd.Float32s{}
	for idx := len(ws.steps) - 1; idx >= 0; idx-- {
		st := &ws.steps[idx]
		gr := simd.Float32s{}
		if idx != len(ws.steps)-1 {
			active := st.rating.Greater(zero)
			r3 := st.rating.Sub(three)
			g := gs.Masked(st.sLive)
			prevS := gs.Sub(gs.Masked(active))
			prevD := gd.Sub(gd.Masked(active))
			if st.hasShort {
				gShort := g.Masked(st.shortM)
				gRaw := gShort.Mul(st.s).Mul(st.shortRaw).Masked(st.shortLive)
				ws.gw[17] = ws.gw[17].Add(gRaw.Mul(r3.Add(lp.w[18])))
				ws.gw[18] = ws.gw[18].Add(gRaw.Mul(lp.w[17]))
				ws.gw[19] = ws.gw[19].Sub(gRaw.Mul(st.lnS))
				prevS = prevS.Add(gShort.Mul(st.shortValue)).Sub(gRaw.Mul(lp.w[19]).Mul(st.invS))
			}
			if st.hasFailure {
				gM := g.Masked(st.failureM)
				if maskAny(st.failureM.And(st.floorLive), ws) {
					gFloor := gM.Masked(st.floorLive).Mul(st.failureFloor)
					if lp.enableShort {
						ws.gw[17] = ws.gw[17].Sub(gFloor.Mul(lp.w[18]))
						ws.gw[18] = ws.gw[18].Sub(gFloor.Mul(lp.w[17]))
					}
					prevS = prevS.Add(gFloor.Mul(st.invS))
				}
				rawLive := st.failureRaw.LessEqual(st.failureFloor)
				if maskAny(st.failureM.And(rawLive), ws) {
					gRaw := gM.Masked(rawLive).Mul(st.failureRaw)
					gPower := gM.Masked(rawLive).Mul(st.failurePrefactor).Mul(st.failurePower)
					ws.gw[11] = ws.gw[11].Add(gM.Masked(rawLive).Mul(st.failureExpFactor).Mul(st.failurePowMinus1))
					ws.gw[12] = ws.gw[12].Sub(gRaw.Mul(st.lnD))
					ws.gw[13] = ws.gw[13].Add(gPower.Mul(st.lnS1))
					ws.gw[14] = ws.gw[14].Add(gRaw.Mul(st.complR))
					prevS = prevS.Add(gPower.Mul(lp.w[13]).Div(st.s.Add(one)))
					prevD = prevD.Sub(gRaw.Mul(lp.w[12]).Div(st.d))
					gr = gr.Sub(gRaw.Mul(lp.w[14]))
				}
			}
			if st.hasSuccess {
				gSucc := g.Masked(st.successM)
				hard := lp.w[15].IfElse(st.rating.Equal(two), one)
				easy := lp.w[16].IfElse(st.rating.Equal(bf(4)), one)
				gInc := gSucc.Mul(st.s)
				gIncrement := gInc.Mul(st.successInc)
				gExp := gInc.Mul(st.successBase).Mul(hard).Mul(easy).Mul(st.successExp)
				ws.gw[8] = ws.gw[8].Add(gIncrement)
				ws.gw[9] = ws.gw[9].Sub(gIncrement.Mul(st.lnS))
				ws.gw[10] = ws.gw[10].Add(gExp.Mul(st.complR))
				gBonus := gInc.Mul(st.successBase).Mul(st.successExpMinus1)
				ws.gw[15] = ws.gw[15].Add(gBonus.Masked(st.rating.Equal(two)))
				ws.gw[16] = ws.gw[16].Add(gBonus.Masked(st.rating.Equal(bf(4))))
				prevS = prevS.Add(gSucc.Mul(st.successInc.Add(one))).Sub(gIncrement.Mul(lp.w[9]).Mul(st.invS))
				prevD = prevD.Sub(gIncrement.Div(bf(11).Sub(st.d)))
				gr = gr.Sub(gExp.Mul(lp.w[10]))
			}
			gMean := gd.Masked(active.And(st.dLive))
			ws.gw[7] = ws.gw[7].Add(gMean.Mul(lp.easyD.Sub(st.nextD)))
			ws.gw[4] = ws.gw[4].Add(gMean.Mul(lp.w[7]))
			ws.gw[5] = ws.gw[5].Sub(gMean.Mul(lp.w[7]).Mul(lp.exp3W5term))
			gNext := gMean.Mul(one.Sub(lp.w[7]))
			ws.gw[6] = ws.gw[6].Sub(gNext.Mul(bf(10).Sub(st.d)).Mul(r3).Mul(lp.inv9))
			prevD = prevD.Add(gNext.Mul(one.Add(lp.w[6].Mul(r3).Mul(lp.inv9))))
			gs, gd = prevS, prevD
		}
		grR := gr.Mul(st.r).Add(st.scoreLogR)
		curveActive := grR.NotEqual(zero)
		gBaseTOverS := grR.Mul(lp.decay).Div(st.base).Mul(st.t).Mul(st.invS).Masked(curveActive)
		gs = gs.Sub(gBaseTOverS.Mul(lp.factor).Mul(st.invS))
		if !lp.decayFB {
			term := grR.Mul(st.lnBase).Add(gBaseTOverS.Mul(lp.dfactor))
			ws.gw[20] = ws.gw[20].Sub(term.Masked(curveActive))
		}
	}

	liveS := initSRaw.GreaterEqual(bf(float32(SMin))).And(initSRaw.LessEqual(bf(float32(SMax))))
	gs = gs.Masked(liveS)
	for i := 0; i < 4; i++ {
		if p.w[i] >= 0.1 {
			ws.gw[i] = ws.gw[i].Add(gs.Masked(rating0.Equal(bf(float32(i + 1)))))
		}
	}
	liveD := initDRaw.GreaterEqual(bf(float32(DMin))).And(initDRaw.LessEqual(bf(float32(DMax))))
	gd = gd.Masked(liveD)
	ws.gw[4] = ws.gw[4].Add(gd)
	ws.gw[5] = ws.gw[5].Sub(gd.Mul(offset).Mul(initialExp))

	lossVec.Store(ws.fScratch)
	for _, v := range ws.fScratch {
		loss += float64(v)
	}
	return loss, true
}

// reduceLaneVec sums lanes in f32 lane order and widens totals to f64.
func reduceLaneVec(vec *[NumParams]simd.Float32s, ws *laneWorkspace) [NumParams]float64 {
	var out [NumParams]float64
	for i := range vec {
		vec[i].Store(ws.fScratch)
		var sum float32
		for _, v := range ws.fScratch {
			sum += v
		}
		out[i] = float64(sum)
	}
	return out
}

// processChunkItems is the SIMD implementation of chunk processing:
// stable length sort, lane groups, scalar recompute on cancellation.
func processChunkItems(p *runtimeParams, items []WeightedFSRSItem, chunk *batchGradientChunk) {
	ws, _ := chunk.laneWS.(*laneWorkspace)
	if ws == nil {
		ws = newLaneWorkspace(laneWidth())
		chunk.laneWS = ws
	}
	// Stable counting sort by history length ascending.
	maxLen := 0
	for _, it := range items {
		if len(it.Item.Reviews) > maxLen {
			maxLen = len(it.Item.Reviews)
		}
	}
	if cap(ws.counts) < maxLen+1 {
		ws.counts = make([]int, maxLen+1)
	} else {
		ws.counts = ws.counts[:maxLen+1]
		for i := range ws.counts {
			ws.counts[i] = 0
		}
	}
	for _, it := range items {
		ws.counts[len(it.Item.Reviews)]++
	}
	total := 0
	for i := range ws.counts {
		c := ws.counts[i]
		ws.counts[i] = total
		total += c
	}
	if cap(ws.order) < len(items) {
		ws.order = make([]int, len(items))
	} else {
		ws.order = ws.order[:len(items)]
	}
	for i, it := range items {
		l := len(it.Item.Reviews)
		ws.order[ws.counts[l]] = i
		ws.counts[l]++
	}
	order := ws.order
	width := len(ws.fScratch)
	for i := range ws.chunkGW {
		ws.chunkGW[i] = simd.Float32s{}
	}
	for start := 0; start < len(order); start += width {
		end := start + width
		if end > len(order) {
			end = len(order)
		}
		rows := buildLaneRows(items, order[start:end], ws)
		loss, ok := trajectoryGradient(p, rows, ws)
		if !ok {
			for _, idx := range order[start:end] {
				it := items[idx]
				itemLoss, _ := prefixLossAndGradInto(p, it.Item, it.Weight, chunk.grad, &chunk.caches)
				chunk.loss += itemLoss
			}
			continue
		}
		chunk.loss += loss
		for i := range ws.chunkGW {
			ws.chunkGW[i] = ws.chunkGW[i].Add(ws.gw[i])
		}
	}
	reduced := reduceLaneVec(&ws.chunkGW, ws)
	for i := range chunk.grad {
		chunk.grad[i] += reduced[i]
	}
}
