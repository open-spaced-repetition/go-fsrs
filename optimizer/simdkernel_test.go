//go:build goexperiment.simd

package optimizer

import (
	"math"
	"simd"
	"testing"
)

// trainedApproxEqual compares trained values with a per-build tolerance:
// under the simd experiment the f32 lane path drifts by ~1e-6..1e-5, so
// the bound is floored at a 1e-5 scaled tolerance (scalar builds keep the
// exact absolute bound; see simdkernel_scalar_test.go).
func trainedApproxEqual(a, b, tol float64) bool {
	bound := tol
	if s := 1e-5 * math.Max(1, math.Max(math.Abs(a), math.Abs(b))); s > bound {
		bound = s
	}
	return math.Abs(a-b) <= bound
}

// batchOracleTol is the scaled tolerance for batch-gradient oracle
// comparisons under the simd experiment.
const batchOracleTol = 1e-5

func TestExp32sAccuracy(t *testing.T) {
	w := laneWidth()
	buf := make([]float32, w)
	check := func(xs []float32, fn func(simd.Float32s) simd.Float32s, oracle func(float64) float64, bound float64, name string) float64 {
		maxRel := 0.0
		for off := 0; off < len(xs); off += w {
			v, _ := simd.LoadFloat32sPart(xs[off:])
			fn(v).StorePart(buf)
			for i := 0; i < w && off+i < len(xs); i++ {
				want := oracle(float64(xs[off+i]))
				got := float64(buf[i])
				if want == 0 {
					if got != 0 {
						t.Errorf("%s(%v) = %v, want exactly 0", name, xs[off+i], got)
						return maxRel
					}
					continue
				}
				if rel := math.Abs(got-want) / math.Abs(want); !(rel <= bound) {
					t.Errorf("%s(%v) = %v, want %v (rel err %v > bound %v)", name, xs[off+i], got, want, rel, bound)
					return maxRel
				} else if rel > maxRel {
					maxRel = rel
				}
			}
		}
		return maxRel
	}

	xs := make([]float32, 180001)
	for i := range xs {
		xs[i] = float32(-87 + 175*float64(i)/180000)
	}
	maxRel := check(xs, exp32s, math.Exp, 1e-6, "exp32s")
	t.Logf("exp32s: max relative error on [-87, 88] = %v", maxRel)
	maxRelM1 := check(xs, expMinus1_32s, math.Expm1, 2.5e-6, "expMinus1_32s")
	t.Logf("expMinus1_32s: max relative error on [-87, 88] = %v", maxRelM1)

	small := make([]float32, 20001)
	for i := range small {
		small[i] = float32(-0.05 + 0.1*float64(i)/20000)
	}
	maxRelSmall := check(small, expMinus1_32s, math.Expm1, 2.5e-6, "expMinus1_32s")
	t.Logf("expMinus1_32s: max relative error on [-0.05, 0.05] = %v", maxRelSmall)

	// Clamp behavior: out-of-range lanes saturate to the domain ends.
	hi := make([]float32, w)
	lo := make([]float32, w)
	for i := range hi {
		hi[i] = 1000
		lo[i] = -1000
	}
	hiV, _ := simd.LoadFloat32sPart(hi)
	exp32s(hiV).Store(buf)
	gotHi := buf[0]
	hi88, _ := simd.LoadFloat32sPart([]float32{88})
	exp32s(hi88).StorePart(buf)
	if gotHi != buf[0] {
		t.Errorf("exp32s clamp: exp32s(1000) = %v, want exp32s(88) = %v", gotHi, buf[0])
	}
	loV, _ := simd.LoadFloat32sPart(lo)
	expMinus1_32s(loV).Store(buf)
	gotLo := buf[0]
	lo87, _ := simd.LoadFloat32sPart([]float32{-87})
	expMinus1_32s(lo87).StorePart(buf)
	if gotLo != buf[0] {
		t.Errorf("expMinus1_32s clamp: expMinus1_32s(-1000) = %v, want expMinus1_32s(-87) = %v", gotLo, buf[0])
	}
	loV2, _ := simd.LoadFloat32sPart([]float32{-1000})
	exp32s(loV2).StorePart(buf)
	gotLoExp := buf[0]
	lo87b, _ := simd.LoadFloat32sPart([]float32{-87})
	exp32s(lo87b).StorePart(buf)
	if gotLoExp != buf[0] {
		t.Errorf("exp32s clamp: exp32s(-1000) = %v, want exp32s(-87) = %v", gotLoExp, buf[0])
	}
	hiV2, _ := simd.LoadFloat32sPart([]float32{1000})
	expMinus1_32s(hiV2).StorePart(buf)
	gotHiM1 := buf[0]
	hi88b, _ := simd.LoadFloat32sPart([]float32{88})
	expMinus1_32s(hi88b).StorePart(buf)
	if gotHiM1 != buf[0] {
		t.Errorf("expMinus1_32s clamp: expMinus1_32s(1000) = %v, want expMinus1_32s(88) = %v", gotHiM1, buf[0])
	}
}

func TestLog32sAccuracy(t *testing.T) {
	w := laneWidth()
	buf := make([]float32, w)
	maxScaled := 0.0
	maxAbs := 0.0
	check := func(xs []float32) {
		for off := 0; off < len(xs); off += w {
			v, _ := simd.LoadFloat32sPart(xs[off:])
			log32s(v).StorePart(buf)
			for i := 0; i < w && off+i < len(xs); i++ {
				x := xs[off+i]
				want := math.Log(float64(x))
				err := math.Abs(float64(buf[i]) - want)
				scaled := err / math.Max(1, math.Abs(want))
				if !(scaled <= 5e-7) {
					t.Errorf("log32s(%v) = %v, want %v (abs err %v, scaled %v > 5e-7)", x, buf[i], want, err, scaled)
					return
				}
				if scaled > maxScaled {
					maxScaled = scaled
				}
				if err > maxAbs {
					maxAbs = err
				}
			}
		}
	}

	// Multiplicative grid over the whole fast domain [2^-64, 2^65).
	xs := make([]float32, 200001)
	x := math.Ldexp(1, -64)
	step := math.Exp(129 * math.Ln2 / 200000)
	for i := range xs {
		xs[i] = float32(x)
		x *= step
	}
	check(xs)
	t.Logf("log32s: max scaled error on [2^-64, 2^65) = %v (max abs %v)", maxScaled, maxAbs)

	// Dense hot domain.
	hot := make([]float32, 50001)
	hx := 0.001
	hstep := math.Exp(math.Log(36501.0/0.001) / 50000)
	for i := range hot {
		hot[i] = float32(hx)
		hx *= hstep
	}
	check(hot)
	t.Logf("log32s: max scaled error incl. hot domain = %v (max abs %v)", maxScaled, maxAbs)
}

func laneItem(weight float64, pairs ...[2]uint32) WeightedFSRSItem {
	it := WeightedFSRSItem{Weight: weight}
	for _, pr := range pairs {
		it.Item.Reviews = append(it.Item.Reviews, FSRSReview{DeltaT: pr[0], Rating: pr[1]})
	}
	return it
}

func laneOracle(p *runtimeParams, items []WeightedFSRSItem) ([NumParams]float64, float64) {
	var grad [NumParams]float64
	loss := 0.0
	caches := []stepCache{}
	for _, it := range items {
		l, _ := prefixLossAndGradInto(p, it.Item, it.Weight, grad[:], &caches)
		loss += l
	}
	return grad, loss
}

func assertScaledClose(t *testing.T, name string, got, want [NumParams]float64, tol float64) float64 {
	t.Helper()
	maxScaled := 0.0
	for i := range want {
		scaled := math.Abs(got[i]-want[i]) / math.Max(1, math.Abs(want[i]))
		if !(scaled <= tol) {
			t.Errorf("%s grad[%d]: lane %v vs scalar %v (scaled err %v > %v)", name, i, got[i], want[i], scaled, tol)
		} else if scaled > maxScaled {
			maxScaled = scaled
		}
	}
	return maxScaled
}

func TestLaneGradientMatchesScalar(t *testing.T) {
	// Long-history item (64 reviews).
	longPairs := [][2]uint32{{0, 4}}
	longRatings := []uint32{3, 4, 2, 3}
	for i := 1; i < 63; i++ {
		longPairs = append(longPairs, [2]uint32{uint32(1 + i%3), longRatings[i%4]})
	}
	longPairs = append(longPairs, [2]uint32{3, 3})

	// Near-threshold success history: repeated Easy at DeltaT=1 grows
	// stability until (1-r)*w10 is tiny at the final steps.
	threshPairs := [][2]uint32{{0, 4}}
	for i := 0; i < 12; i++ {
		threshPairs = append(threshPairs, [2]uint32{1, 4})
	}
	threshPairs = append(threshPairs, [2]uint32{1, 3})

	// Group order matters: the first two groups contain no DeltaT=0
	// success transitions, so shortOff runs stay on the lane path
	// (a DeltaT=0 success has expm1 == 0 and would trip the
	// cancellation fallback, masking the else-branch masks).
	items := []WeightedFSRSItem{
		laneItem(1.0, [2]uint32{0, 3}, [2]uint32{5, 3}, [2]uint32{10, 4}),                                  // basic success
		laneItem(2.0, [2]uint32{0, 3}, [2]uint32{7, 1}, [2]uint32{3, 2}, [2]uint32{2, 1}),                  // lapse + forgotten target
		laneItem(1.0, [2]uint32{0, 3}, [2]uint32{4, 3}, [2]uint32{0, 1}),                                   // forgotten DeltaT=0 target
		laneItem(0.7, [2]uint32{0, 4}, [2]uint32{30, 2}),                                                   // len-2 history
		laneItem(1.0, [2]uint32{0, 3}, [2]uint32{4294967295, 3}),                                           // recalled absurd-DeltaT target
		laneItem(1.0, longPairs...),                                                                        // len-64 history
		laneItem(1.0, [2]uint32{0, 1}, [2]uint32{1, 1}, [2]uint32{1, 1}, [2]uint32{1, 1}, [2]uint32{2, 3}), // SMin lapse drive
		laneItem(1.0, [2]uint32{0, 3}, [2]uint32{1000, 1}, [2]uint32{5, 3}),                                // long-gap lapse (ceiling-binding shape)
		laneItem(0.5, [2]uint32{0, 2}, [2]uint32{0, 3}, [2]uint32{0, 3}, [2]uint32{1, 2}),                  // same-day steps
		laneItem(1.0, [2]uint32{0, 3}, [2]uint32{0, 1}, [2]uint32{2, 3}),                                   // same-day lapse (shortLive rating<2 arm)
		laneItem(1.0, threshPairs...),                                                                      // near-threshold success
	}

	// Floored short-term arm: grown stability, then a same-day Hard whose
	// short_raw < 1 must floor the multiplier at 1.
	flooredPairs := [][2]uint32{{0, 4}}
	for i := 0; i < 5; i++ {
		flooredPairs = append(flooredPairs, [2]uint32{1, 4})
	}
	flooredPairs = append(flooredPairs, [2]uint32{0, 2}, [2]uint32{1, 3})
	items = append(items, laneItem(1.0, flooredPairs...))

	// scoredMin: absurd-DeltaT recalled target after lapse-driven SMin
	// approach; under w20=0.8 params its raw R falls below minProbability
	// (scored-gate lower arm). clampSMax: grown stability then a huge-gap
	// Easy whose pre-clamp stability exceeds SMax (upper clamp arm).
	scoredMin := laneItem(1.0, [2]uint32{0, 1}, [2]uint32{1, 1}, [2]uint32{1, 1}, [2]uint32{4294967295, 3})
	clampPairs := [][2]uint32{{0, 4}}
	for i := 0; i < 8; i++ {
		clampPairs = append(clampPairs, [2]uint32{1, 4})
	}
	clampPairs = append(clampPairs, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{1, 3})
	items = append(items, scoredMin, laneItem(1.0, clampPairs...))

	paramSets := []struct {
		name string
		make func() *runtimeParams
	}{
		{"default", func() *runtimeParams { p := newRuntimeParams(defaultParameters, true); return &p }},
		{"w13=0.001", func() *runtimeParams {
			w := defaultParameters
			w[13] = 0.001
			p := newRuntimeParams(w, true)
			return &p
		}},
		{"w13=0.5", func() *runtimeParams {
			w := defaultParameters
			w[13] = 0.5
			p := newRuntimeParams(w, true)
			return &p
		}},
		{"decayFB", func() *runtimeParams {
			w := defaultParameters
			w[20] = 0
			p := newRuntimeParams(w, true)
			return &p
		}},
		{"shortOff", func() *runtimeParams {
			p := newRuntimeParams(defaultParameters, false)
			return &p
		}},
		{"ceiling", func() *runtimeParams {
			w := defaultParameters
			// w17 != w18 (product preserved at 4) so the floor-branch
			// gw17/gw18 cross-multipliers are distinguishable by parity.
			w[11], w[13], w[14], w[17], w[18] = 5, 0.9, 4, 2.5, 1.6
			p := newRuntimeParams(w, true)
			return &p
		}},
		{"ceilingOff", func() *runtimeParams {
			w := defaultParameters
			w[11], w[13], w[14], w[17], w[18] = 5, 0.9, 4, 2, 2
			p := newRuntimeParams(w, false)
			return &p
		}},
		{"initfloor", func() *runtimeParams {
			w := defaultParameters
			w[0], w[1] = 0.05, 0.05
			p := newRuntimeParams(w, true)
			return &p
		}},
		{"hugeInit", func() *runtimeParams {
			w := defaultParameters
			w[0] = 1e9
			p := newRuntimeParams(w, true)
			return &p
		}},
		{"w20max", func() *runtimeParams {
			w := defaultParameters
			w[20] = 0.8
			p := newRuntimeParams(w, true)
			return &p
		}},
		{"w11zero", func() *runtimeParams {
			w := defaultParameters
			w[11] = 0
			p := newRuntimeParams(w, true)
			return &p
		}},
	}

	width := laneWidth()
	ws := newLaneWorkspace(width)
	for _, ps := range paramSets {
		p := ps.make()
		for start := 0; start < len(items); start += width {
			end := start + width
			if end > len(items) {
				end = len(items)
			}
			group := items[start:end]
			wantGrad, wantLoss := laneOracle(p, group)
			idxs := make([]int, len(group))
			for i := range idxs {
				idxs[i] = i
			}
			// Lane path is expected unless the group (whose boundaries
			// depend on the runtime vector width) contains a
			// cancellation-trigger item (len64 idx5, thresh idx10,
			// floored idx11) or, with short-term disabled, a DeltaT=0
			// success item (idx8 same-day, idx11 floored).
			expectedLane := true
			for idx := start; idx < end; idx++ {
				if idx == 5 || idx == 10 || idx == 11 {
					expectedLane = false
				}
				if !p.enableShortTerm && (idx == 8 || idx == 11) {
					expectedLane = false
				}
			}
			rows := buildLaneRows(group, idxs, ws)
			gotLoss, ok := trajectoryGradient(p, rows, ws)
			if !ok {
				if expectedLane {
					t.Fatalf("%s group start=%d: expected lane path (ok=true)", ps.name, start)
				}
				t.Logf("%s group start=%d: cancellation fallback engaged; comparing chunk path instead", ps.name, start)
				chunk := &batchGradientChunk{grad: make([]float64, NumParams)}
				processChunkItems(p, group, chunk)
				var chunkGrad [NumParams]float64
				copy(chunkGrad[:], chunk.grad)
				assertScaledClose(t, ps.name, chunkGrad, wantGrad, 1e-4)
				continue
			}
			gotGrad := reduceLaneVec(&ws.gw, ws)
			if start == 0 && (ps.name == "ceiling" || ps.name == "ceilingOff") {
				bound := false
				for i := range ws.steps {
					if maskAny(ws.steps[i].floorLive, ws) {
						bound = true
					}
				}
				if !bound {
					t.Errorf("%s group start=%d: failure-ceiling fixture did not bind (floorLive never true)", ps.name, start)
				}
			}
			if start <= 13 && 13 < end {
				clamped := false
				stateClamped := false
				for i := 0; i < len(ws.steps)-1; i++ {
					st := &ws.steps[i]
					st.sLive.ToInt32s().Store(ws.iScratch)
					st.rating.Store(ws.fScratch)
					for lane := range ws.iScratch {
						if ws.fScratch[lane] != 0 && ws.iScratch[lane] == 0 {
							clamped = true
							// The next step's entering state for this
							// lane must be exactly SMax (post-clamp).
							ws.steps[i+1].s.Store(ws.fScratch)
							if ws.fScratch[lane] == float32(SMax) {
								stateClamped = true
							}
						}
					}
				}
				if !clamped {
					t.Errorf("%s group start=%d: clampSMax fixture did not bind (no active lane with sLive=false)", ps.name, start)
				}
				if clamped && !stateClamped {
					t.Errorf("%s group start=%d: clampSMax fixture bound but next state is not exactly SMax", ps.name, start)
				}
			}
			maxScaled := assertScaledClose(t, ps.name, gotGrad, wantGrad, 1e-4)
			if scaledLoss := math.Abs(gotLoss-wantLoss) / math.Max(1, math.Abs(wantLoss)); !(scaledLoss <= 1e-5) {
				t.Errorf("%s group start=%d loss: lane %v vs scalar %v (scaled err %v > 1e-5)", ps.name, start, gotLoss, wantLoss, scaledLoss)
			}
			t.Logf("%s group start=%d: max scaled grad err %v, loss lane %v scalar %v", ps.name, start, maxScaled, gotLoss, wantLoss)
		}
	}
}

func TestLaneSuccessCancellationFallback(t *testing.T) {
	w := defaultParameters
	w[10] = 3.5
	w[20] = 0.8
	p := newRuntimeParams(w, true)

	pairs := [][2]uint32{{0, 4}}
	for i := 0; i < 30; i++ {
		pairs = append(pairs, [2]uint32{1, 4})
	}
	pairs = append(pairs, [2]uint32{1, 3})
	trigger := laneItem(1.0, pairs...)
	triggerB := laneItem(1e6, pairs...)
	normal := laneItem(1.5, [2]uint32{0, 3}, [2]uint32{5, 3}, [2]uint32{2, 4})
	items := []WeightedFSRSItem{trigger, triggerB, normal}

	ws := newLaneWorkspace(laneWidth())
	rows := buildLaneRows(items, []int{0, 1, 2}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); ok {
		t.Fatalf("expected cancellation fallback (ok=false) for the trigger group")
	}
	normalRows := buildLaneRows([]WeightedFSRSItem{normal}, []int{0}, ws)
	if _, ok := trajectoryGradient(&p, normalRows, ws); !ok {
		t.Fatalf("expected lane path (ok=true) for the non-trigger group")
	}

	// processChunkItems stable-sorts by history length before grouping
	// (normal len 3 < trigger len 32; trigger before triggerB by
	// stability), so the oracle must accumulate in that order — with
	// three items the association order changes the bits, pinning the
	// sorted-order fallback accumulation.
	wantGrad, wantLoss := laneOracle(&p, []WeightedFSRSItem{normal, trigger, triggerB})
	chunk := &batchGradientChunk{grad: make([]float64, NumParams)}
	processChunkItems(&p, items, chunk)
	for i := range wantGrad {
		if math.Float64bits(chunk.grad[i]) != math.Float64bits(wantGrad[i]) {
			t.Errorf("fallback grad[%d]: bits %#016x, want scalar bits %#016x", i, math.Float64bits(chunk.grad[i]), math.Float64bits(wantGrad[i]))
		}
	}
	if math.Float64bits(chunk.loss) != math.Float64bits(wantLoss) {
		t.Errorf("fallback loss bits %#016x, want %#016x", math.Float64bits(chunk.loss), math.Float64bits(wantLoss))
	}

	// A tripping group must not stop the chunk: 16 same-day success
	// items (DeltaT=0 success as an intermediate review) trip the
	// cancellation fallback under shortOff and come first in input
	// order at equal length (len 3, stable sort), followed by
	// lane-path items. On any portable width the fallback group(s)
	// precede the lane group, so replacing continue with break
	// would drop the lane items.
	pOff := newRuntimeParams(defaultParameters, false)
	trip := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{0, 4}, [2]uint32{1, 3})
	laneNext := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{5, 3}, [2]uint32{1, 4})
	items2 := make([]WeightedFSRSItem, 0, 18)
	for i := 0; i < 16; i++ {
		items2 = append(items2, trip)
	}
	items2 = append(items2, laneNext, laneNext)
	chunk2 := &batchGradientChunk{grad: make([]float64, NumParams)}
	processChunkItems(&pOff, items2, chunk2)
	wantGrad2, wantLoss2 := laneOracle(&pOff, items2)
	var gotGrad2 [NumParams]float64
	copy(gotGrad2[:], chunk2.grad)
	assertScaledClose(t, "continueAfterFallback", gotGrad2, wantGrad2, 1e-4)
	if scaledLoss := math.Abs(chunk2.loss-wantLoss2) / math.Max(1, math.Abs(wantLoss2)); !(scaledLoss <= 1e-5) {
		t.Errorf("continueAfterFallback loss: lane %v vs scalar %v (scaled err %v > 1e-5)", chunk2.loss, wantLoss2, scaledLoss)
	}
}

func TestBatchGradientSIMDMatchesScalar(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	items := []WeightedFSRSItem{
		laneItem(1.0, [2]uint32{0, 3}, [2]uint32{5, 3}, [2]uint32{10, 4}),
		laneItem(0.5, [2]uint32{0, 2}, [2]uint32{0, 3}, [2]uint32{0, 3}, [2]uint32{1, 2}),
		laneItem(2.0, [2]uint32{0, 3}, [2]uint32{7, 1}, [2]uint32{3, 2}, [2]uint32{2, 1}),
		laneItem(1.0, [2]uint32{0, 3}, [2]uint32{4, 3}, [2]uint32{0, 1}),
		laneItem(1.0, [2]uint32{0, 3}, [2]uint32{4294967295, 3}),
		laneItem(0.7, [2]uint32{0, 4}, [2]uint32{30, 2}),
		laneItem(1.3, [2]uint32{0, 1}, [2]uint32{1, 1}, [2]uint32{1, 1}, [2]uint32{1, 1}, [2]uint32{2, 3}),
		laneItem(1.0, [2]uint32{0, 4}, [2]uint32{1, 4}, [2]uint32{1, 4}, [2]uint32{1, 3}),
	}

	wantGrad, wantLoss := laneOracle(&p, items)

	workers := newBatchGradientWorkers(len(items), 4)
	grad := make([]float64, NumParams)
	loss := workers.lossAndGrad(&p, items, grad)
	// The lane path must actually run: at least one chunk carries a
	// lane workspace (a scalar-bypass regression stays within the
	// parity tolerances above and would pass without this assert).
	laneUsed := false
	for i := range workers.chunks {
		if workers.chunks[i].laneWS != nil {
			laneUsed = true
		}
	}
	if !laneUsed {
		t.Fatalf("batch: no chunk used the SIMD lane workspace (laneWS nil on every chunk)")
	}
	gotGrad := [NumParams]float64{}
	copy(gotGrad[:], grad)
	maxScaled := assertScaledClose(t, "batch", gotGrad, wantGrad, 1e-4)
	t.Logf("batch: max scaled grad err %v; loss lane %v scalar %v", maxScaled, loss, wantLoss)
	if scaledLoss := math.Abs(loss-wantLoss) / math.Max(1, math.Abs(wantLoss)); !(scaledLoss <= 1e-5) {
		t.Errorf("batch loss: %v vs scalar %v (scaled err %v > 1e-5)", loss, wantLoss, scaledLoss)
	}

	// Determinism: a second run must be bit-identical under the experiment build.
	grad2 := make([]float64, NumParams)
	loss2 := workers.lossAndGrad(&p, items, grad2)
	if math.Float64bits(loss2) != math.Float64bits(loss) {
		t.Errorf("determinism: loss bits differ across runs (%#016x vs %#016x)", math.Float64bits(loss), math.Float64bits(loss2))
	}
	for i := range grad {
		if math.Float64bits(grad2[i]) != math.Float64bits(grad[i]) {
			t.Errorf("determinism: grad[%d] bits differ across runs (%#016x vs %#016x)", i, math.Float64bits(grad2[i]), math.Float64bits(grad[i]))
		}
	}
}

func TestTrainedApproxSemanticsSIMD(t *testing.T) {
	cases := []struct {
		a, b, tol float64
		want      bool
	}{
		{1.0, 1.0 + 5e-7, 1e-12, true},     // floored scaled bound 1e-5
		{1.0, 1.0 + 2e-5, 1e-12, false},    // beyond the floored bound
		{100.0, 100.0 + 5e-4, 1e-9, true},  // scaled bound 1e-5*100 = 1e-3
		{100.0, 100.0 + 2e-3, 1e-9, false}, // beyond scaled bound
		{2.0, 2.0, 1e-12, true},
		{0.0, 1e-12, 1e-12, true},       // bound = max(tol, 1e-5*1) = 1e-5, <= semantics
		{0.0, 1e-5, 1e-12, true},        // diff exactly at the floored bound: <= includes it
		{1.0 + 2e-5, 1.0, 1e-12, false}, // mirrored: b-a mutant passes only a<=b cases
		{-100.0, -100.0005, 1e-9, true}, // unabsorbed-magnitude mutant loses the scaled bound
		{0.0, 5e-4, 1e-3, true},         // tol-dominant arm: tol above the scaled floor binds
		{0.0, 2e-3, 1e-3, false},        // tol-dominant arm, outside the tol bound
	}
	for _, c := range cases {
		if got := trainedApproxEqual(c.a, c.b, c.tol); got != c.want {
			t.Errorf("trainedApproxEqual(%v, %v, %v) = %v, want %v", c.a, c.b, c.tol, got, c.want)
		}
	}
	if batchOracleTol != 1e-5 {
		t.Errorf("batchOracleTol = %v, want 1e-5 in simd builds", batchOracleTol)
	}
}

func TestLaneSortStableOrder(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	mk := func(n int) WeightedFSRSItem {
		pairs := make([][2]uint32, n)
		for i := range pairs {
			d := uint32(1)
			if i == 0 {
				d = 0
			}
			pairs[i] = [2]uint32{d, 3}
		}
		return laneItem(1.0, pairs...)
	}
	// 16 items alternating lengths 3,2 (above sort insertion threshold):
	// stable ascending order is the odd indices (len 2) in input order,
	// then the even indices (len 3) in input order.
	items := []WeightedFSRSItem{
		mk(3), mk(2), mk(3), mk(2), mk(3), mk(2), mk(3), mk(2),
		mk(3), mk(2), mk(3), mk(2), mk(3), mk(2), mk(3), mk(2),
	}
	chunk := &batchGradientChunk{grad: make([]float64, NumParams)}
	processChunkItems(&p, items, chunk)
	ws := chunk.laneWS.(*laneWorkspace)
	want := []int{1, 3, 5, 7, 9, 11, 13, 15, 0, 2, 4, 6, 8, 10, 12, 14}
	if len(ws.order) != len(want) {
		t.Fatalf("order length = %d, want %d (%v)", len(ws.order), len(want), ws.order)
	}
	for i := range want {
		if ws.order[i] != want[i] {
			t.Errorf("order[%d] = %d, want %d (full order %v)", i, ws.order[i], want[i], ws.order)
		}
	}
}

// TestLaneShortOffDt0Masks pins the enableShortTerm=false else-branch
// mask semantics at DeltaT=0 (failure branch, no t-gate) and the
// liveS=false terminal arm, on the lane path (no cancellation trip:
// no DeltaT=0 success lanes in these fixtures).
func TestLaneShortOffDt0Masks(t *testing.T) {
	dt0Lapse := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{0, 1}, [2]uint32{2, 3})
	basic := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{5, 3}, [2]uint32{10, 4})
	rating1Starter := laneItem(1.0, [2]uint32{0, 1}, [2]uint32{1, 1}, [2]uint32{2, 3})
	ws := newLaneWorkspace(laneWidth())
	run := func(name string, p *runtimeParams, items []WeightedFSRSItem) {
		wantGrad, wantLoss := laneOracle(p, items)
		idxs := make([]int, len(items))
		for i := range idxs {
			idxs[i] = i
		}
		rows := buildLaneRows(items, idxs, ws)
		gotLoss, ok := trajectoryGradient(p, rows, ws)
		if !ok {
			t.Fatalf("%s: expected lane path (ok=true)", name)
		}
		gotGrad := reduceLaneVec(&ws.gw, ws)
		assertScaledClose(t, name, gotGrad, wantGrad, 1e-4)
		if scaled := math.Abs(gotLoss-wantLoss) / math.Max(1, math.Abs(wantLoss)); !(scaled <= 1e-5) {
			t.Errorf("%s loss: lane %v vs scalar %v (scaled err %v > 1e-5)", name, gotLoss, wantLoss, scaled)
		}
	}

	pOff := newRuntimeParams(defaultParameters, false)
	run("shortOff", &pOff, []WeightedFSRSItem{dt0Lapse, basic})

	w := defaultParameters
	w[0] = 1e9
	pHuge := newRuntimeParams(w, true)
	run("hugeInit", &pHuge, []WeightedFSRSItem{rating1Starter, basic})
	// liveS=false arm: w0=1e9 makes initS exceed SMax, so the terminal
	// gw[0] contribution must be exactly zero (mask removed -> gw[0] ~1e-7).
	ws.gw[0].Store(ws.fScratch)
	for _, v := range ws.fScratch {
		if v != 0 {
			t.Fatalf("hugeInit gw[0] lane value %v, want exact 0 (liveS mask suppresses terminal gradient)", v)
		}
	}

	// Isolated DeltaT=0 success under shortOff: success branch with
	// expm1 == 0 must trip the cancellation fallback (ok=false). A
	// t-gated successM mutant would take the lane path instead.
	dt0Success := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{0, 3}, [2]uint32{2, 3})
	rowsSOS := buildLaneRows([]WeightedFSRSItem{dt0Success}, []int{0}, ws)
	if _, ok := trajectoryGradient(&pOff, rowsSOS, ws); ok {
		t.Fatalf("shortOff dt0 success: expected cancellation fallback (ok=false)")
	}
}

func TestLaneEmptyRowsZeroGW(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	ws := newLaneWorkspace(laneWidth())
	items := []WeightedFSRSItem{laneItem(1.0, [2]uint32{0, 3}, [2]uint32{5, 3}, [2]uint32{10, 4})}
	rows := buildLaneRows(items, []int{0}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); !ok {
		t.Fatalf("expected lane path for the seeding group")
	}
	if _, ok := trajectoryGradient(&p, nil, ws); !ok {
		t.Fatalf("expected ok=true for empty rows")
	}
	for i, gv := range ws.gw {
		gv.Store(ws.fScratch)
		for _, v := range ws.fScratch {
			if v != 0 {
				t.Fatalf("gw[%d] lane value %v after empty-rows call, want cleared", i, v)
			}
		}
	}
}

func TestLaneForgottenTinyComplementFallback(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	// Stability clamps to SMax on the huge-gap Easy steps; the final
	// forgotten review (rating 1) at DeltaT=1 then has complR ~5e-7
	// (< 1e-3), which must trip the scalar fallback: the f32 curve
	// base near 1.0 loses ~1e-3 relative accuracy there.
	clamped := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{1, 1})
	ws := newLaneWorkspace(laneWidth())
	rows := buildLaneRows([]WeightedFSRSItem{clamped}, []int{0}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); ok {
		t.Fatalf("expected tiny-complement fallback (ok=false) for SMax-clamped forgotten DeltaT=1")
	}
	// Negative control: the same forgotten DeltaT=1 without the
	// clamp (complR ~5e-3 > 1e-3) stays on the lane path.
	fresh := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{1, 1})
	rows = buildLaneRows([]WeightedFSRSItem{fresh}, []int{0}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); !ok {
		t.Fatalf("expected lane path (ok=true) for unclamped forgotten DeltaT=1")
	}
	// Above-threshold control: complR ~4e-3 (DeltaT=1000 at SMax)
	// stays on the lane path — pins the 0.001 threshold from above
	// (raising it to 0.01 would spuriously trip here).
	above := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{1000, 1})
	rows = buildLaneRows([]WeightedFSRSItem{above}, []int{0}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); !ok {
		t.Fatalf("expected lane path (ok=true) for forgotten complR above the 0.001 threshold")
	}
	// The fallback recomputes bit-exactly with the scalar kernel.
	wantGrad, wantLoss := laneOracle(&p, []WeightedFSRSItem{clamped})
	chunk := &batchGradientChunk{grad: make([]float64, NumParams)}
	processChunkItems(&p, []WeightedFSRSItem{clamped}, chunk)
	for i := range wantGrad {
		if math.Float64bits(chunk.grad[i]) != math.Float64bits(wantGrad[i]) {
			t.Errorf("forgotten-tiny grad[%d]: bits %#016x, want scalar bits %#016x", i, math.Float64bits(chunk.grad[i]), math.Float64bits(wantGrad[i]))
		}
	}
	if math.Float64bits(chunk.loss) != math.Float64bits(wantLoss) {
		t.Errorf("forgotten-tiny loss bits %#016x, want %#016x", math.Float64bits(chunk.loss), math.Float64bits(wantLoss))
	}
}

func TestLaneFlooredShortArm(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	// DeltaT=0 Hard (rating 2) after stability reached SMax via a
	// huge-gap Easy step: shortRaw < 1 and rating >= 2, so the
	// floored arm (shortLive=false, shortValue=1) must bind on the
	// lane path. This arm previously only occurred inside
	// cancellation-fallback groups, where the scalar kernel masked it.
	item := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{100000, 4}, [2]uint32{0, 2}, [2]uint32{100000, 3})
	ws := newLaneWorkspace(laneWidth())
	rows := buildLaneRows([]WeightedFSRSItem{item}, []int{0}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); !ok {
		t.Fatalf("expected lane path (ok=true) for floored short-arm fixture")
	}
	bound := false
	for i := range ws.steps {
		st := &ws.steps[i]
		st.shortM.ToInt32s().Store(ws.iScratch)
		if ws.iScratch[0] == 0 {
			continue
		}
		st.shortLive.ToInt32s().Store(ws.iScratch)
		if ws.iScratch[0] == 0 {
			bound = true
		}
	}
	if !bound {
		t.Fatalf("floored short arm did not bind (no step with shortM lane active and shortLive=false)")
	}
	// The floored value itself must match the scalar oracle: dropping
	// the floor (shortValue=shortRaw) shrinks S by shortRaw instead
	// of holding it, which the mask assert alone cannot see.
	wantGrad, wantLoss := laneOracle(&p, []WeightedFSRSItem{item})
	chunk := &batchGradientChunk{grad: make([]float64, NumParams)}
	processChunkItems(&p, []WeightedFSRSItem{item}, chunk)
	var gotGrad [NumParams]float64
	copy(gotGrad[:], chunk.grad)
	assertScaledClose(t, "floored", gotGrad, wantGrad, 1e-4)
	if scaledLoss := math.Abs(chunk.loss-wantLoss) / math.Max(1, math.Abs(wantLoss)); !(scaledLoss <= 1e-5) {
		t.Errorf("floored loss: lane %v vs scalar %v (scaled err %v > 1e-5)", chunk.loss, wantLoss, scaledLoss)
	}
}

func TestLaneForgottenBandFallback(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	// Forgotten DeltaT=200 at SMax: complR ~8e-4, inside the guard's
	// [1e-4, 1e-3) band — pins the 0.001 threshold from below (the
	// DeltaT=1 fixture sits at ~5e-7 and cannot distinguish 1e-3
	// from 1e-4).
	item := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{200, 1})
	ws := newLaneWorkspace(laneWidth())
	rows := buildLaneRows([]WeightedFSRSItem{item}, []int{0}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); ok {
		t.Fatalf("expected tiny-complement fallback (ok=false) for complR in [1e-4, 1e-3) band")
	}
}

func TestLaneForgottenDt0StaysLane(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	// Forgotten DeltaT=0: complR==0 < 0.001, but the t>0 conjunct
	// keeps same-day forgotten lanes on the lane path (no curve-base
	// cancellation exists at t=0; the failure floor handles them).
	item := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{0, 1})
	ws := newLaneWorkspace(laneWidth())
	rows := buildLaneRows([]WeightedFSRSItem{item}, []int{0}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); !ok {
		t.Fatalf("expected lane path (ok=true) for forgotten DeltaT=0")
	}
}

func TestLaneForgottenGuardMixedRow(t *testing.T) {
	w := defaultParameters
	w[10] = 3.5 // lifts the success guard's trip point below the forgotten guard's
	p := newRuntimeParams(w, true)
	// Mixed final row: lane A forgotten with complR >= 1e-3, lane B
	// recalled with complR ~8e-4 (< 1e-3 but above the success
	// guard's ~2.9e-4 trip point at w10=3.5). Only the per-lane
	// weight>0 conjunct keeps the forgotten guard from tripping on B.
	forgotten := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{0, 3}, [2]uint32{0, 3}, [2]uint32{0, 3}, [2]uint32{100, 1})
	recalled := laneItem(1.0, [2]uint32{0, 3}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{100000, 4}, [2]uint32{200, 3})
	ws := newLaneWorkspace(laneWidth())
	rows := buildLaneRows([]WeightedFSRSItem{forgotten, recalled}, []int{0, 1}, ws)
	if _, ok := trajectoryGradient(&p, rows, ws); !ok {
		t.Fatalf("expected lane path (ok=true) for mixed row (recalled tiny lane must not trip forgotten guard)")
	}
}

func TestLaneSingleLaneGatesParity(t *testing.T) {
	p := newRuntimeParams(defaultParameters, true)
	parity := func(name string, item WeightedFSRSItem) {
		ws := newLaneWorkspace(laneWidth())
		rows := buildLaneRows([]WeightedFSRSItem{item}, []int{0}, ws)
		if _, ok := trajectoryGradient(&p, rows, ws); !ok {
			t.Fatalf("%s: expected lane path (ok=true)", name)
		}
		wantGrad, wantLoss := laneOracle(&p, []WeightedFSRSItem{item})
		chunk := &batchGradientChunk{grad: make([]float64, NumParams)}
		processChunkItems(&p, []WeightedFSRSItem{item}, chunk)
		var gotGrad [NumParams]float64
		copy(gotGrad[:], chunk.grad)
		assertScaledClose(t, name, gotGrad, wantGrad, 1e-4)
		if scaledLoss := math.Abs(chunk.loss-wantLoss) / math.Max(1, math.Abs(wantLoss)); !(scaledLoss <= 1e-5) {
			t.Errorf("%s loss: lane %v vs scalar %v (scaled err %v > 1e-5)", name, chunk.loss, wantLoss, scaledLoss)
		}
	}
	// Lapse-only step: intermediate Again at DeltaT=5 — the complR
	// gate must fire from hasFailure alone (no forgotten or success
	// lane in the row).
	parity("lapseOnly", laneItem(1.0, [2]uint32{0, 3}, [2]uint32{5, 1}, [2]uint32{1, 3}))
	// Short-only step: same-day Again after stability reached SMax —
	// shortLive=true, so shortRaw must consume lnS from the hasShort
	// term of the lnS gate alone (no success lane in the row).
	parity("shortOnly", laneItem(1.0, [2]uint32{0, 3}, [2]uint32{100000, 4}, [2]uint32{0, 1}, [2]uint32{100000, 3}))
}

func TestExpAndCompl32sMatchesSeparate(t *testing.T) {
	w := laneWidth()
	xs := make([]float32, w)
	got, want := make([]float32, w), make([]float32, w)
	for i := 0; i <= 90000; i += w {
		for j := range xs {
			// Cover the clamp edges and, densely, arguments near zero.
			x := float32(-90 + 180*float64(i+j)/90000)
			if (i/w)%2 == 1 {
				x *= 1e-5
			}
			xs[j] = x
		}
		v := simd.LoadFloat32s(xs)
		exp, compl := expAndCompl32s(v)
		for _, c := range []struct {
			name      string
			got, want simd.Float32s
		}{
			{"exp", exp, exp32s(v)},
			{"compl", compl, expMinus1_32s(v).Neg()},
		} {
			c.got.Store(got)
			c.want.Store(want)
			for j := range got {
				if math.Float32bits(got[j]) != math.Float32bits(want[j]) {
					t.Fatalf("%s(%v) = %v, want %v", c.name, xs[j], got[j], want[j])
				}
			}
		}
	}
}

// TestLaneWorkspaceReuse checks that stale fields in reused step slots
// never leak into a later group: each group must give bit-identical
// results on a fresh and on a dirty workspace.
func TestLaneWorkspaceReuse(t *testing.T) {
	groups := map[string]WeightedFSRSItem{
		"success":  laneItem(1, [2]uint32{0, 3}, [2]uint32{2, 3}, [2]uint32{7, 4}, [2]uint32{20, 2}, [2]uint32{30, 1}),
		"failure":  laneItem(0.5, [2]uint32{0, 2}, [2]uint32{5, 1}, [2]uint32{9, 1}, [2]uint32{12, 1}, [2]uint32{4, 3}),
		"same-day": laneItem(0.7, [2]uint32{0, 3}, [2]uint32{0, 1}, [2]uint32{0, 3}, [2]uint32{0, 4}, [2]uint32{0, 3}),
		"short":    laneItem(1, [2]uint32{0, 4}, [2]uint32{3, 3}),
	}
	for _, enableShort := range []bool{true, false} {
		p := newRuntimeParams(defaultParameters, enableShort)
		run := func(item WeightedFSRSItem, ws *laneWorkspace) ([NumParams]float64, float64) {
			loss, ok := trajectoryGradient(&p, buildLaneRows([]WeightedFSRSItem{item}, []int{0}, ws), ws)
			if !ok {
				t.Fatal("unexpected scalar fallback")
			}
			return reduceLaneVec(&ws.gw, ws), loss
		}
		for dirtyName, dirty := range groups {
			for name, item := range groups {
				// Without short-term steps, same-day successes always
				// take the scalar cancellation fallback.
				if !enableShort && (name == "same-day" || dirtyName == "same-day") {
					continue
				}
				ws := newLaneWorkspace(laneWidth())
				run(dirty, ws)
				got, gotLoss := run(item, ws)
				want, wantLoss := run(item, newLaneWorkspace(laneWidth()))
				if got != want || gotLoss != wantLoss {
					t.Errorf("short=%v: %s after %s differs from a fresh workspace", enableShort, name, dirtyName)
				}
			}
		}
	}
}
