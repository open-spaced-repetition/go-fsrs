package optimizer

import "math"

// This file defines polynomial approximations of Exp and Log for the
// training hot path.
// Both evaluate with explicit math.FMA, so results are identical on every
// architecture (a single IEEE rounding per step, no FMA-contraction
// variance). Outside a generous fast-path domain they fall back to the
// exact math functions; training arguments provably stay inside the
// domains (parameter clip bounds plus clamped state), so the fallback
// only serves unclipped public-API inputs.

const (
	// ln2Hi is ln(2) truncated to 32 significant bits (low 21 mantissa
	// bits zeroed); ln2Lo is the remainder (ln2Hi + ln2Lo == ln(2) to
	// the last bit).
	ln2Hi = 0.6931471803691238
	ln2Lo = 1.9082149292705877e-10
	log2e = 1.4426950408889634
)

// expReduce splits x into k*ln2 + r with r in [-ln2/2, ln2/2], using
// FMA steps so no precision is lost to the subtraction.
func expReduce(x float64) (int, float64) {
	kf := math.Round(x * log2e)
	r := math.FMA(-kf, ln2Hi, x)
	r = math.FMA(-kf, ln2Lo, r)
	return int(kf), r
}

// expScale returns y * 2^k by constructing the exponent bits of 2^k.
// The expApprox domain guard keeps k in [-93, 93], always normal.
func expScale(k int, y float64) float64 {
	return y * math.Float64frombits(uint64(int64(k+1023))<<52)
}

// Taylor coefficients 1/n! for exp(r), applied in Horner order
// starting from expC10.
const (
	expC0  = 1.0
	expC1  = 1.0
	expC2  = 0.5
	expC3  = 0.16666666666666666
	expC4  = 0.041666666666666664
	expC5  = 0.008333333333333334
	expC6  = 0.001388888888888889
	expC7  = 0.0001984126984126984
	expC8  = 2.48015873015873e-05
	expC9  = 2.7557319223985893e-06
	expC10 = 2.755731922398589e-07
)

// expApprox returns e^x with relative error <= 1e-11 for x in [-64, 64]
// (measured worst case is far below that bound). Outside the domain it
// returns math.Exp(x) exactly.
func expApprox(x float64) float64 {
	if !(x >= -64 && x <= 64) {
		return math.Exp(x)
	}
	k, r := expReduce(x)
	y := expC10
	y = math.FMA(y, r, expC9)
	y = math.FMA(y, r, expC8)
	y = math.FMA(y, r, expC7)
	y = math.FMA(y, r, expC6)
	y = math.FMA(y, r, expC5)
	y = math.FMA(y, r, expC4)
	y = math.FMA(y, r, expC3)
	y = math.FMA(y, r, expC2)
	y = math.FMA(y, r, expC1)
	y = math.FMA(y, r, expC0)
	return expScale(k, y)
}

// Odd reciprocal coefficients 1/(2j+1) for the atanh series in
// logApprox, innermost first.
const (
	inv13 = 0.07692307692307693
	inv11 = 0.09090909090909091
	inv9  = 0.1111111111111111
	inv7  = 0.14285714285714285
	inv5  = 0.2
	inv3  = 0.3333333333333333
)

// logApprox returns log(x) with absolute error <=
// 1e-12*max(1, |log x|) for x in [2^-64, 2^65) — the guard is on the
// binary exponent field, so the upper band [2^64, 2^65) is inside the
// fast path. Outside the domain (including x <= 0 and NaN) it returns
// math.Log(x) exactly.
func logApprox(x float64) float64 {
	if !(x > 0) {
		return math.Log(x)
	}
	bits := math.Float64bits(x)
	e := int(bits>>52&0x7ff) - 1023
	if e < -64 || e > 64 {
		return math.Log(x)
	}
	m := math.Float64frombits(bits&^(0x7ff<<52) | 1023<<52)
	if m > math.Sqrt2 {
		m *= 0.5
		e++
	}
	s := (m - 1) / (m + 1)
	s2 := s * s
	p := inv13
	p = math.FMA(p, s2, inv11)
	p = math.FMA(p, s2, inv9)
	p = math.FMA(p, s2, inv7)
	p = math.FMA(p, s2, inv5)
	p = math.FMA(p, s2, inv3)
	p = math.FMA(p, s2, 1.0)
	return math.FMA(float64(e), math.Ln2, 2*s*p)
}
