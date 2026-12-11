package optimizer

import "math"

// GradientClipping returns a copy of grad scaled so its L2 norm does not
// exceed maxNorm. The input slice is never mutated; a non-positive maxNorm
// or a non-finite norm leaves the copy unchanged.
func GradientClipping(grad []float64, maxNorm float64) []float64 {
	clipped := append([]float64(nil), grad...)
	clipGradientsInPlace(clipped, maxNorm)
	return clipped
}

func clipGradientsInPlace(grad []float64, maxNorm float64) {
	// A non-positive, NaN, or infinite maxNorm never clips: scaling by a
	// non-finite limit would corrupt finite gradients.
	if !(maxNorm > 0) || math.IsInf(maxNorm, 0) {
		return
	}

	// Max-scaled norm: squaring raw gradients overflows for large finite
	// values (e.g. 1e200), so scale by the largest magnitude first.
	maxAbs := 0.0
	for _, g := range grad {
		if a := math.Abs(g); a > maxAbs {
			maxAbs = a
		}
	}
	if maxAbs == 0 || math.IsInf(maxAbs, 0) {
		return
	}

	var sum float64
	for _, g := range grad {
		r := g / maxAbs
		sum += r * r
	}
	if math.IsNaN(sum) {
		return
	}

	norm := maxAbs * math.Sqrt(sum)
	if !math.IsInf(norm, 0) && norm <= maxNorm {
		return
	}
	// Scale per element: a single precomputed scale factor can underflow
	// to zero (tiny maxNorm against huge gradients) or overflow, while
	// (g/maxAbs)/sqrt(sum) stays in a safe range.
	sqrtSum := math.Sqrt(sum)
	for i := range grad {
		grad[i] = (grad[i] / maxAbs) / sqrtSum * maxNorm
	}
}

// FreezeGradients sets specified gradient indices to zero
func FreezeGradients(grad []float64, indices []int) []float64 {
	result := append([]float64(nil), grad...)
	freezeGradientsInPlace(result, indices)
	return result
}

func freezeGradientsInPlace(grad []float64, indices []int) {
	for _, idx := range indices {
		if idx >= 0 && idx < len(grad) {
			grad[idx] = 0
		}
	}
}

func freezeInitialStabilityInPlace(grad []float64) {
	freezeGradientsInPlace(grad, []int{0, 1, 2, 3})
}

func freezeShortTermStabilityInPlace(grad []float64) {
	freezeGradientsInPlace(grad, []int{17, 18, 19})
}

// FreezeInitialStability zeros out gradients for W[0:4]
func FreezeInitialStability(grad []float64) []float64 {
	return FreezeGradients(grad, []int{0, 1, 2, 3})
}

// FreezeShortTermStability zeros out gradients for W[17:20]
func FreezeShortTermStability(grad []float64) []float64 {
	return FreezeGradients(grad, []int{17, 18, 19})
}

// GradientDescent performs a single gradient descent step. Parameters
// beyond len(grad) are copied unchanged.
func GradientDescent(params, grad []float64, lr float64) []float64 {
	result := make([]float64, len(params))
	copy(result, params)
	for i := 0; i < len(params) && i < len(grad); i++ {
		result[i] = params[i] - lr*grad[i]
	}
	return result
}
