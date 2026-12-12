package optimizer

import (
	"math"
	"testing"
)

func TestExpApproxAccuracy(t *testing.T) {
	impls := []struct {
		name string
		fn   func(float64) float64
	}{
		{"horner", expApprox},
	}
	for _, impl := range impls {
		maxRel := 0.0
		for i := 0; i <= 200000; i++ {
			x := -64 + 128*float64(i)/200000
			want := math.Exp(x)
			got := impl.fn(x)
			// IsNaN is checked explicitly: NaN must stick in maxRel
			// instead of being overwritten by the next finite rel.
			if rel := math.Abs(got-want) / want; math.IsNaN(rel) || rel > maxRel {
				maxRel = rel
			}
		}
		t.Logf("%s: max relative error on [-64, 64] = %v", impl.name, maxRel)
		if !(maxRel <= 1e-11) {
			t.Errorf("%s: max relative error %v > 1e-11 on [-64, 64]", impl.name, maxRel)
		}
		if got := impl.fn(0); got != 1 {
			t.Errorf("%s: expApprox(0) = %v, want exactly 1", impl.name, got)
		}
		// Outside the fast-path domain the result must be exactly math.Exp.
		for _, x := range []float64{-1000, -745.2, -100, -65, 65, 100, 709, 710, 1000, math.Inf(1), math.Inf(-1)} {
			if got, want := impl.fn(x), math.Exp(x); got != want {
				t.Errorf("%s: fallback expApprox(%v) = %v, want exactly %v", impl.name, x, got, want)
			}
		}
		if got := impl.fn(math.NaN()); !math.IsNaN(got) {
			t.Errorf("%s: expApprox(NaN) = %v, want NaN", impl.name, got)
		}
	}
}

func TestLogApproxAccuracy(t *testing.T) {
	maxAbs := 0.0
	check := func(x float64) {
		want := math.Log(x)
		got := logApprox(x)
		bound := 1e-12 * math.Max(1, math.Abs(want))
		if err := math.Abs(got - want); !(err <= bound) {
			t.Errorf("logApprox(%v) = %v, want %v (err %v > bound %v)", x, got, want, err, bound)
		} else if err > maxAbs {
			maxAbs = err
		}
	}
	// Log-spaced over the whole fast-path domain [2^-64, 2^65).
	// Multiplicative steps keep the mantissa varied (powers of two alone
	// would only exercise s == 0).
	x := math.Ldexp(1, -64)
	step := math.Exp(129 * math.Ln2 / 200000)
	for i := 0; i <= 200000; i++ {
		check(x)
		x *= step
	}
	// Dense near 1, where log(x) crosses zero.
	for k := -1000; k <= 1000; k++ {
		check(1 + float64(k)*1e-9)
	}
	t.Logf("logApprox: max absolute error on fast-path domain = %v", maxAbs)
	if got := logApprox(1); got != 0 {
		t.Errorf("logApprox(1) = %v, want exactly 0", got)
	}
	// Outside the fast-path domain the result must be exactly math.Log.
	// The Ldexp points pin the bands immediately outside the domain
	// (exponent fields -65 and 65).
	for _, x := range []float64{0, 5e-324, 1e-300, 1e-20, math.Ldexp(1.5, -65), math.Ldexp(1.5, 65), 1e20, 1e300, math.Inf(1)} {
		if got, want := logApprox(x), math.Log(x); got != want {
			t.Errorf("fallback logApprox(%v) = %v, want exactly %v", x, got, want)
		}
	}
	for _, x := range []float64{-1, -100, math.Inf(-1), math.NaN()} {
		if got := logApprox(x); !math.IsNaN(got) {
			t.Errorf("logApprox(%v) = %v, want NaN", x, got)
		}
	}
}

// TestFailureBasePowApproxCorner bounds the error of the
// expApprox(w13*lnSPlus1) replacement for math.Pow(s+1, w13) in the
// failure branch, exercised through stepForward. The (pow-1) factor
// amplifies the absolute error near SMin, so the corner gets its own
// looser bound.
func TestFailureBasePowApproxCorner(t *testing.T) {
	failureBasePow := func(s, w13 float64) float64 {
		w := defaultParameters
		w[13] = w13
		p := newRuntimeParams(w, true)
		_, cache := stepForward(&p, MemoryState{Stability: s, Difficulty: 5}, 1, 1, 1)
		if !cache.useFailure {
			t.Fatalf("state s=%v did not take the failure branch", s)
		}
		return cache.failureBasePow
	}
	for _, s := range []float64{1, 100, 10000} {
		for _, w13 := range []float64{0.1, 0.5, 0.9} {
			want := math.Pow(s+1, w13)
			got := failureBasePow(s, w13)
			if rel := math.Abs(got-want) / want; !(rel <= 1e-9) {
				t.Errorf("pow(s=%v, w13=%v): relative error %v > 1e-9", s, w13, rel)
			}
			// Bit-exact wiring pin: reverting the call site to math.Pow
			// changes these bits (Pow and the exp/log composition differ
			// by ulps), so the fast-math wiring cannot silently revert.
			if wantBits := math.Float64bits(expApprox(w13 * logApprox(s+1))); math.Float64bits(got) != wantBits {
				t.Errorf("pow(s=%v, w13=%v): bits %#016x, want composition bits %#016x", s, w13, math.Float64bits(got), wantBits)
			}
		}
	}
	// SMin with a typical w13: (pow-1) relative error <= 1e-6.
	if want, got := math.Pow(SMin+1, 0.5)-1, failureBasePow(SMin, 0.5)-1; !(math.Abs(got-want)/want <= 1e-6) {
		t.Errorf("pow-1 at SMin, w13=0.5: relative error %v > 1e-6", math.Abs(got-want)/want)
	}
	// Extreme corner: SMin with w13 at its 0.001 clip floor.
	if want, got := math.Pow(SMin+1, 0.001)-1, failureBasePow(SMin, 0.001)-1; !(math.Abs(got-want)/want <= 1e-5) {
		t.Errorf("pow-1 at SMin, w13=0.001: relative error %v > 1e-5", math.Abs(got-want)/want)
	}
}

// TestFastMathGoldenBits pins exact output bits on representative inputs.
// expApprox/logApprox evaluate with explicit math.FMA so results are
// bit-identical across architectures; these goldens make that determinism
// contract fail loudly if the evaluation ever stops being FMA-exact. The
// exp samples include x=-63.9/-63.68, where unfused mul-add Horner
// evaluation differs from FMA by 1 ulp, plus both domain endpoints +/-64
// (guard-boundary mutants fall back to exact math.Exp bits).
func TestFastMathGoldenBits(t *testing.T) {
	expCases := []struct {
		x    float64
		bits uint64
	}{
		{-64, 0x3a2969d47321e4e1},
		{-63.9, 0x3a2c160dd1d95915},
		{-63.68, 0x3a317fadf268cce7},
		{-24, 0x3dc4c1078fe92260},
		{-8.4, 0x3f2d794b9b487529},
		{-1, 0x3fd78b56362cf12b},
		{0.5, 0x3ffa61298e1e069f},
		{3.5, 0x40408ec721396bdb},
		{11.9, 0x4101fa15007e1e70},
		{12, 0x4103de1654d37c95},
		{64, 0x45b425982cf597c2},
	}
	for _, c := range expCases {
		if got := math.Float64bits(expApprox(c.x)); got != c.bits {
			t.Errorf("expApprox(%v) bits = %#016x, want %#016x", c.x, got, c.bits)
		}
	}
	logCases := []struct {
		x    float64
		bits uint64
	}{
		{0.001, 0xc01ba18a998fffa0},
		{0.5, 0xbfe62e42fefa39ef},
		{1.5, 0x3fd9f323ecbf9a4f},
		{10, 0x40026bb1bbb55514},
		{36501, 0x4025029bcdb2e755},
		{3e19, 0x40466c8262bcbd22},
		{math.Ldexp(1.5, -64), 0xc045fa5cb720baba},
		{math.Ldexp(1, -64), 0xc0462e42fefa39ef},
		{math.Ldexp(1.5, 64), 0x4046622946d3b924},
	}
	for _, c := range logCases {
		if got := math.Float64bits(logApprox(c.x)); got != c.bits {
			t.Errorf("logApprox(%v) bits = %#016x, want %#016x", c.x, got, c.bits)
		}
	}
}

var sinkFloat64 float64

func benchExpArgs() []float64 {
	xs := make([]float64, 1024)
	for i := range xs {
		xs[i] = -8 + 11.5*float64(i)/1023
	}
	return xs
}

func BenchmarkExpApprox(b *testing.B) {
	xs := benchExpArgs()
	acc := 0.0
	for i := 0; i < b.N; i++ {
		acc += expApprox(xs[i&1023])
	}
	sinkFloat64 = acc
}

func BenchmarkLogApprox(b *testing.B) {
	xs := make([]float64, 1024)
	for i := range xs {
		xs[i] = math.Ldexp(1.5, -10+25*i/1023)
	}
	acc := 0.0
	for i := 0; i < b.N; i++ {
		acc += logApprox(xs[i&1023])
	}
	sinkFloat64 = acc
}
