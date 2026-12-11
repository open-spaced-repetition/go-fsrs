package optimizer

import (
	"math"
	"testing"
)

func TestAdamStepInPlaceMatchesStep(t *testing.T) {
	params := defaultParameters[:]
	grad := make([]float64, NumParams)
	for i := range grad {
		grad[i] = math.Sin(float64(i + 1))
	}

	allocating := NewAdam(0.04, NumParams)
	inPlace := NewAdam(0.04, NumParams)

	// Per-step rates distinct from the stored 0.04: StepInPlace must use
	// the lr argument (the annealed rate from training), not the stored one.
	lrs := []float64{0.033, 0.01, 0.025, 0.02}
	for step, lr := range lrs {
		want := allocating.StepWithLR(grad, params, lr)

		got := append([]float64(nil), params...)
		inPlace.StepInPlace(grad, got, lr)

		if len(got) != len(want) {
			t.Fatalf("step %d: length = %d, want %d", step, len(got), len(want))
		}
		for i := range want {
			if !almostEqual(got[i], want[i], 1e-12) {
				t.Errorf("step %d: W[%d] = %v, want %v", step, i, got[i], want[i])
			}
		}

		params = want
	}

	// A length mismatch panics instead of silently doing nothing (and must
	// not partially update params, T, or the moment state).
	short := append([]float64(nil), params...)
	shortBefore := append([]float64(nil), short...)
	tBefore := inPlace.T
	mBefore := append([]float64(nil), inPlace.M...)
	vBefore := append([]float64(nil), inPlace.V...)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("StepInPlace with mismatched grad length did not panic")
			}
		}()
		inPlace.StepInPlace(grad[:3], short, 0.04)
	}()
	for i := range short {
		if short[i] != shortBefore[i] {
			t.Errorf("params[%d] mutated to %v on mismatched StepInPlace, want unchanged %v", i, short[i], shortBefore[i])
		}
	}
	if inPlace.T != tBefore {
		t.Errorf("T = %d after mismatched StepInPlace, want unchanged %d", inPlace.T, tBefore)
	}
	for i := range mBefore {
		if inPlace.M[i] != mBefore[i] || inPlace.V[i] != vBefore[i] {
			t.Errorf("state[%d] mutated to (%v, %v) on mismatched StepInPlace, want (%v, %v)", i, inPlace.M[i], inPlace.V[i], mBefore[i], vBefore[i])
		}
	}

	// Isolated length subconditions: each mismatch shape panics before any
	// mutation of params, T, or the moment state.
	expectIsolatedPanic := func(name string, a *Adam, g, p []float64) {
		t.Helper()
		pBefore := append([]float64(nil), p...)
		tB := a.T
		mB := append([]float64(nil), a.M...)
		vB := append([]float64(nil), a.V...)
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: StepInPlace did not panic", name)
				}
			}()
			a.StepInPlace(g, p, 0.04)
		}()
		for i := range p {
			if p[i] != pBefore[i] {
				t.Errorf("%s: params[%d] mutated to %v, want unchanged %v", name, i, p[i], pBefore[i])
			}
		}
		if a.T != tB {
			t.Errorf("%s: T = %d after panic, want unchanged %d", name, a.T, tB)
		}
		for i := range mB {
			if a.M[i] != mB[i] {
				t.Errorf("%s: M[%d] mutated to %v, want unchanged %v", name, i, a.M[i], mB[i])
			}
		}
		for i := range vB {
			if a.V[i] != vB[i] {
				t.Errorf("%s: V[%d] mutated to %v, want unchanged %v", name, i, a.V[i], vB[i])
			}
		}
	}
	expectIsolatedPanic("grad==params!=M", NewAdam(0.04, 2), []float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})
	expectIsolatedPanic("grad!=params", NewAdam(0.04, 3), []float64{0.1, 0.2, 0.3}, []float64{1, 2})
	expectIsolatedPanic("grad==params==M!=V", &Adam{LearningRate: 0.04, Beta1: 0.9, Beta2: 0.999, Epsilon: 1e-8, M: make([]float64, 3), V: make([]float64, 2)}, []float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})
	expectIsolatedPanic("grad==params==V!=M", &Adam{LearningRate: 0.04, Beta1: 0.9, Beta2: 0.999, Epsilon: 1e-8, M: make([]float64, 2), V: make([]float64, 3)}, []float64{0.1, 0.2, 0.3}, []float64{1, 2, 3})

	// A negative stored T panics before incrementing or updating params.
	negTInPlace := NewAdam(0.04, 3)
	negTInPlace.T = -1
	negTParams := []float64{1, 2, 3}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("StepInPlace with T=-1 did not panic")
			}
		}()
		negTInPlace.StepInPlace([]float64{0.1, 0.2, 0.3}, negTParams, 0.04)
	}()
	if negTInPlace.T != -1 {
		t.Errorf("StepInPlace T=-1 case T = %d, want unchanged -1", negTInPlace.T)
	}
	for i, want := range []float64{1, 2, 3} {
		if negTParams[i] != want {
			t.Errorf("StepInPlace T=-1 params[%d] = %v, want unchanged %v", i, negTParams[i], want)
		}
	}
	// The moment state must also be untouched: the T guard runs before
	// any moment update, not merely before the param update.
	for i := range negTInPlace.M {
		if negTInPlace.M[i] != 0 || negTInPlace.V[i] != 0 {
			t.Errorf("StepInPlace T=-1 state[%d] = (%v, %v), want unchanged zeros", i, negTInPlace.M[i], negTInPlace.V[i])
		}
	}

	// Mutated stored hyperparameters panic at StepInPlace entry before
	// any state mutation (params, T, moments unchanged).
	badBetaCases := []struct {
		name   string
		mutate func(a *Adam)
	}{
		{"Beta1=1", func(a *Adam) { a.Beta1 = 1 }},
		{"Beta2 NaN", func(a *Adam) { a.Beta2 = math.NaN() }},
		{"Epsilon=0", func(a *Adam) { a.Epsilon = 0 }},
		{"Epsilon=+Inf", func(a *Adam) { a.Epsilon = math.Inf(1) }},
	}
	for _, tc := range badBetaCases {
		badAdam := NewAdam(0.04, 3)
		tc.mutate(badAdam)
		badParams := []float64{1, 2, 3}
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("StepInPlace with stored %s did not panic", tc.name)
				}
			}()
			badAdam.StepInPlace([]float64{0.1, 0.2, 0.3}, badParams, 0.04)
		}()
		if badAdam.T != 0 {
			t.Errorf("StepInPlace %s: T = %d, want unchanged 0", tc.name, badAdam.T)
		}
		for i := range badParams {
			if badParams[i] != float64(i+1) {
				t.Errorf("StepInPlace %s: params[%d] = %v, want unchanged %v", tc.name, i, badParams[i], i+1)
			}
			if badAdam.M[i] != 0 || badAdam.V[i] != 0 {
				t.Errorf("StepInPlace %s: state[%d] = (%v, %v), want unchanged zeros", tc.name, i, badAdam.M[i], badAdam.V[i])
			}
		}
	}

	// An invalid per-step lr panics instead of poisoning params with NaN,
	// before any state mutation (T and the moments stay untouched).
	for _, badLR := range []float64{-0.1, math.NaN(), math.Inf(1)} {
		badParams := append([]float64(nil), params...)
		badBefore := append([]float64(nil), badParams...)
		tB := inPlace.T
		mB := append([]float64(nil), inPlace.M...)
		vB := append([]float64(nil), inPlace.V...)
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("StepInPlace with lr=%v did not panic", badLR)
				}
			}()
			inPlace.StepInPlace(grad, badParams, badLR)
		}()
		for i := range badParams {
			if badParams[i] != badBefore[i] {
				t.Errorf("lr=%v: params[%d] mutated to %v, want unchanged %v", badLR, i, badParams[i], badBefore[i])
			}
		}
		if inPlace.T != tB {
			t.Errorf("lr=%v: T = %d after panic, want unchanged %d", badLR, inPlace.T, tB)
		}
		for i := range mB {
			if inPlace.M[i] != mB[i] || inPlace.V[i] != vB[i] {
				t.Errorf("lr=%v: state[%d] mutated to (%v, %v), want (%v, %v)", badLR, i, inPlace.M[i], inPlace.V[i], mB[i], vB[i])
			}
		}
	}

	// lr=0 is valid: params stay put while T and the moments advance.
	zeroAdam := NewAdam(0.04, 3)
	zeroParams := []float64{1, 2, 3}
	zeroAdam.StepInPlace([]float64{0.1, 0.2, 0.3}, zeroParams, 0)
	for i, want := range []float64{1, 2, 3} {
		if zeroParams[i] != want {
			t.Errorf("lr=0 params[%d] = %v, want unchanged %v", i, zeroParams[i], want)
		}
	}
	if zeroAdam.T != 1 {
		t.Errorf("lr=0 T = %d, want 1 (step still counts)", zeroAdam.T)
	}
	// lr=0 must still advance the moments (no early exit): after one
	// step M=(1-beta1)*g and V=(1-beta2)*g^2 from zero state.
	for i, g := range []float64{0.1, 0.2, 0.3} {
		if !almostEqual(zeroAdam.M[i], 0.1*g, 1e-12) {
			t.Errorf("lr=0 M[%d] = %v, want %v (moments must advance)", i, zeroAdam.M[i], 0.1*g)
		}
		if !almostEqual(zeroAdam.V[i], 0.001*g*g, 1e-12) {
			t.Errorf("lr=0 V[%d] = %v, want %v (moments must advance)", i, zeroAdam.V[i], 0.001*g*g)
		}
	}

	// Custom hyperparameters drive StepInPlace exactly like Step (no
	// hardcoded default betas/epsilon in the in-place path).
	customStep := NewAdamWithConfig(0.1, 0.8, 0.95, 1e-6, 3)
	customInPlace := NewAdamWithConfig(0.1, 0.8, 0.95, 1e-6, 3)
	stepParams := []float64{1, 2, 3}
	inPlaceParams := []float64{1, 2, 3}
	for _, g := range [][]float64{{0.1, 0.2, 0.3}, {0.3, 0.2, 0.1}} {
		stepParams = customStep.Step(g, stepParams)
		customInPlace.StepInPlace(g, inPlaceParams, 0.1)
	}
	for i := range stepParams {
		if !almostEqual(inPlaceParams[i], stepParams[i], 1e-12) {
			t.Errorf("custom StepInPlace param %d = %v, want Step result %v", i, inPlaceParams[i], stepParams[i])
		}
	}
}
