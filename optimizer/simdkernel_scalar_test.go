//go:build !goexperiment.simd

package optimizer

import (
	"math"
	"testing"
)

// trainedApproxEqual preserves the exact scalar-build pin semantics.
func trainedApproxEqual(a, b, tol float64) bool {
	return math.Abs(a-b) < tol
}

// batchOracleTol is the tolerance for batch-gradient oracle comparisons
// in scalar builds (the historical 1e-9 scaled bound).
const batchOracleTol = 1e-9

func TestTrainedApproxSemanticsScalar(t *testing.T) {
	cases := []struct {
		a, b, tol float64
		want      bool
	}{
		{1.0, 1.0 + 5e-13, 1e-12, true},
		{1.0, 1.0 + 5e-7, 1e-12, false}, // no floored bound in scalar builds
		{1.0 + 5e-7, 1.0, 1e-12, false}, // mirrored: b-a mutant stays green on a<=b cases only
		{100.0, 100.0 + 5e-7, 1e-12, false},
		{100.0, 100.0 + 5e-11, 1e-12, false}, // scaled-inflation mutant (tol*max) would pass this
		{0.0, 1e-12, 1e-12, false},           // strict <
		{0.0, 5e-13, 1e-12, true},
		{2.0, 2.0, 1e-12, true},
		{0.0, 5e-10, 1e-9, true}, // tol-varying: passed tol binds, not a constant
		{0.0, 2e-9, 1e-9, false}, // tol-varying: diff above passed tol excluded
	}
	for _, c := range cases {
		if got := trainedApproxEqual(c.a, c.b, c.tol); got != c.want {
			t.Errorf("trainedApproxEqual(%v, %v, %v) = %v, want %v", c.a, c.b, c.tol, got, c.want)
		}
	}
	if batchOracleTol != 1e-9 {
		t.Errorf("batchOracleTol = %v, want 1e-9 in scalar builds", batchOracleTol)
	}
}
