package optimizer

import (
	"fmt"
	"math"
)

// Adam implements the Adam optimizer
// Reference: https://arxiv.org/abs/1412.6980
type Adam struct {
	// LearningRate is the step size (default: 0.04 for FSRS)
	LearningRate float64

	// Beta1 is the exponential decay rate for the first moment estimates (default: 0.9)
	Beta1 float64

	// Beta2 is the exponential decay rate for the second moment estimates (default: 0.999)
	Beta2 float64

	// Epsilon is a small constant for numerical stability (default: 1e-8)
	Epsilon float64

	// M is the first moment vector (mean of gradients)
	M []float64

	// V is the second moment vector (uncentered variance of gradients)
	V []float64

	// T is the timestep (number of updates performed)
	T int
}

func validateLearningRate(learningRate float64) {
	if math.IsNaN(learningRate) || math.IsInf(learningRate, 0) || learningRate < 0 {
		panic(fmt.Sprintf("optimizer: invalid learning rate %v", learningRate))
	}
}

func validateParamCount(paramCount int) {
	if paramCount < 0 {
		panic(fmt.Sprintf("optimizer: invalid parameter count %d", paramCount))
	}
}

// validateBetaEpsilon re-checks the Adam hyperparameters. The fields are
// exported, so callers can mutate them after construction; the step
// entry points call this before touching any state.
func validateBetaEpsilon(beta1, beta2, epsilon float64) {
	if math.IsNaN(beta1) || beta1 < 0 || beta1 >= 1 {
		panic(fmt.Sprintf("optimizer: invalid beta1 %v, want [0, 1)", beta1))
	}
	if math.IsNaN(beta2) || beta2 < 0 || beta2 >= 1 {
		panic(fmt.Sprintf("optimizer: invalid beta2 %v, want [0, 1)", beta2))
	}
	if math.IsNaN(epsilon) || math.IsInf(epsilon, 0) || epsilon <= 0 {
		panic(fmt.Sprintf("optimizer: invalid epsilon %v, want finite and > 0", epsilon))
	}
}

func validateMomentum(momentum float64) {
	if math.IsNaN(momentum) || math.IsInf(momentum, 0) || momentum < 0 || momentum >= 1 {
		panic(fmt.Sprintf("optimizer: invalid momentum %v, want [0, 1)", momentum))
	}
}

// NewAdam creates a new Adam optimizer with default hyperparameters
func NewAdam(learningRate float64, paramCount int) *Adam {
	validateLearningRate(learningRate)
	validateParamCount(paramCount)
	return &Adam{
		LearningRate: learningRate,
		Beta1:        0.9,
		Beta2:        0.999,
		Epsilon:      1e-8,
		M:            make([]float64, paramCount),
		V:            make([]float64, paramCount),
		T:            0,
	}
}

// NewAdamWithConfig creates a new Adam optimizer with custom hyperparameters
func NewAdamWithConfig(learningRate, beta1, beta2, epsilon float64, paramCount int) *Adam {
	validateLearningRate(learningRate)
	validateBetaEpsilon(beta1, beta2, epsilon)
	validateParamCount(paramCount)
	return &Adam{
		LearningRate: learningRate,
		Beta1:        beta1,
		Beta2:        beta2,
		Epsilon:      epsilon,
		M:            make([]float64, paramCount),
		V:            make([]float64, paramCount),
		T:            0,
	}
}

// Step performs one optimization step
// Returns the updated parameters
func (a *Adam) Step(grad, params []float64) []float64 {
	validateLearningRate(a.LearningRate)
	validateBetaEpsilon(a.Beta1, a.Beta2, a.Epsilon)
	if len(grad) != len(params) || len(grad) != len(a.M) || len(grad) != len(a.V) {
		panic(fmt.Sprintf("optimizer: Adam.Step length mismatch: grad=%d params=%d M=%d V=%d", len(grad), len(params), len(a.M), len(a.V)))
	}
	if a.T < 0 {
		panic(fmt.Sprintf("optimizer: Adam.Step invalid T %d, want >= 0", a.T))
	}

	a.T++
	result := make([]float64, len(params))

	// Bias correction factors
	bc1 := 1.0 - math.Pow(a.Beta1, float64(a.T))
	bc2 := 1.0 - math.Pow(a.Beta2, float64(a.T))

	for i := range params {
		// Update biased first moment estimate
		a.M[i] = a.Beta1*a.M[i] + (1-a.Beta1)*grad[i]

		// Update biased second raw moment estimate
		a.V[i] = a.Beta2*a.V[i] + (1-a.Beta2)*grad[i]*grad[i]

		// Compute bias-corrected first moment estimate
		mHat := a.M[i] / bc1

		// Compute bias-corrected second raw moment estimate
		vHat := a.V[i] / bc2

		// Update parameters
		result[i] = params[i] - a.LearningRate*mHat/(math.Sqrt(vHat)+a.Epsilon)
	}

	return result
}

// StepWithLR performs one optimization step with a custom learning rate
func (a *Adam) StepWithLR(grad, params []float64, lr float64) []float64 {
	validateLearningRate(lr)
	originalLR := a.LearningRate
	a.LearningRate = lr
	defer func() { a.LearningRate = originalLR }()
	return a.Step(grad, params)
}

// StepInPlace performs one optimization step with a custom learning rate,
// updating params in place and avoiding a per-step allocation.
func (a *Adam) StepInPlace(grad, params []float64, lr float64) {
	validateLearningRate(lr)
	validateBetaEpsilon(a.Beta1, a.Beta2, a.Epsilon)
	if len(grad) != len(params) || len(grad) != len(a.M) || len(grad) != len(a.V) {
		panic(fmt.Sprintf("optimizer: Adam.StepInPlace length mismatch: grad=%d params=%d M=%d V=%d", len(grad), len(params), len(a.M), len(a.V)))
	}
	if a.T < 0 {
		panic(fmt.Sprintf("optimizer: Adam.StepInPlace invalid T %d, want >= 0", a.T))
	}

	a.T++
	bc1 := 1.0 - math.Pow(a.Beta1, float64(a.T))
	bc2 := 1.0 - math.Pow(a.Beta2, float64(a.T))

	for i := range params {
		a.M[i] = a.Beta1*a.M[i] + (1-a.Beta1)*grad[i]
		a.V[i] = a.Beta2*a.V[i] + (1-a.Beta2)*grad[i]*grad[i]

		mHat := a.M[i] / bc1
		vHat := a.V[i] / bc2

		params[i] -= lr * mHat / (math.Sqrt(vHat) + a.Epsilon)
	}
}

// Reset resets the optimizer state
func (a *Adam) Reset() {
	if len(a.V) != len(a.M) {
		panic(fmt.Sprintf("optimizer: Adam.Reset length mismatch: M=%d V=%d", len(a.M), len(a.V)))
	}
	a.T = 0
	for i := range a.M {
		a.M[i] = 0
		a.V[i] = 0
	}
}

// CosineAnnealingLR implements cosine annealing learning rate scheduler
type CosineAnnealingLR struct {
	// InitialLR is the initial learning rate
	InitialLR float64

	// TotalSteps is the total number of steps
	TotalSteps int

	// MinLR is the minimum learning rate (default: 0)
	MinLR float64

	// CurrentStep is the current step
	CurrentStep int
}

// NewCosineAnnealingLR creates a new cosine annealing scheduler
func NewCosineAnnealingLR(totalSteps int, initialLR float64) *CosineAnnealingLR {
	if totalSteps <= 0 {
		panic(fmt.Sprintf("optimizer: invalid total steps %d, want > 0", totalSteps))
	}
	validateLearningRate(initialLR)
	return &CosineAnnealingLR{
		InitialLR:   initialLR,
		TotalSteps:  totalSteps,
		MinLR:       0,
		CurrentStep: 0,
	}
}

// Step returns the current learning rate, then advances the scheduler.
// The first Step returns InitialLR; past TotalSteps it returns MinLR.
func (s *CosineAnnealingLR) Step() float64 {
	lr := s.CurrentLR()
	s.CurrentStep++
	return lr
}

// CurrentLR returns the current learning rate without advancing
func (s *CosineAnnealingLR) CurrentLR() float64 {
	if s.TotalSteps <= 0 {
		panic(fmt.Sprintf("optimizer: CosineAnnealingLR.CurrentLR invalid TotalSteps %d, want > 0", s.TotalSteps))
	}
	if s.CurrentStep < 0 {
		panic(fmt.Sprintf("optimizer: CosineAnnealingLR.CurrentLR invalid CurrentStep %d, want >= 0", s.CurrentStep))
	}
	validateLearningRate(s.MinLR)
	validateLearningRate(s.InitialLR)
	if s.MinLR > s.InitialLR {
		panic(fmt.Sprintf("optimizer: CosineAnnealingLR.CurrentLR MinLR %v > InitialLR %v", s.MinLR, s.InitialLR))
	}
	if s.CurrentStep >= s.TotalSteps {
		return s.MinLR
	}

	cosValue := math.Cos(math.Pi * float64(s.CurrentStep) / float64(s.TotalSteps))
	return s.MinLR + (s.InitialLR-s.MinLR)*(0.5*(1+cosValue))
}

// Reset resets the scheduler
func (s *CosineAnnealingLR) Reset() {
	s.CurrentStep = 0
}

// SGD implements Stochastic Gradient Descent optimizer
type SGD struct {
	LearningRate float64
	Momentum     float64
	Velocity     []float64
}

// NewSGD creates a new SGD optimizer
func NewSGD(learningRate float64, momentum float64, paramCount int) *SGD {
	validateLearningRate(learningRate)
	validateMomentum(momentum)
	validateParamCount(paramCount)
	return &SGD{
		LearningRate: learningRate,
		Momentum:     momentum,
		Velocity:     make([]float64, paramCount),
	}
}

// Step performs one SGD step with momentum
func (s *SGD) Step(grad, params []float64) []float64 {
	validateLearningRate(s.LearningRate)
	validateMomentum(s.Momentum)
	if len(grad) != len(params) || len(grad) != len(s.Velocity) {
		panic(fmt.Sprintf("optimizer: SGD.Step length mismatch: grad=%d params=%d Velocity=%d", len(grad), len(params), len(s.Velocity)))
	}

	result := make([]float64, len(params))

	for i := range params {
		// Update velocity with momentum
		s.Velocity[i] = s.Momentum*s.Velocity[i] + grad[i]

		// Update parameters
		result[i] = params[i] - s.LearningRate*s.Velocity[i]
	}

	return result
}

// Reset resets the optimizer state
func (s *SGD) Reset() {
	for i := range s.Velocity {
		s.Velocity[i] = 0
	}
}
