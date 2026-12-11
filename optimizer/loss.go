package optimizer

import (
	"fmt"
	"math"
)

// ReductionType specifies how to reduce the loss
type ReductionType int

const (
	// ReductionMean computes the mean of the losses
	ReductionMean ReductionType = iota
	// ReductionSum computes the sum of the losses
	ReductionSum
	// ReductionAuto computes weighted average (sum / sum of weights)
	ReductionAuto
)

// bceLoss computes one weighted BCE term with the shared probability clamp.
func bceLoss(predicted, actual, weight float64) float64 {
	p := clampFloat(predicted, minProbability, maxProbability)
	return -(actual*math.Log(p) + (1-actual)*math.Log(1-p)) * weight
}

// BCELoss computes Binary Cross Entropy loss
// loss = -(y * log(p) + (1-y) * log(1-p)) * weight
func BCELoss(predicted, actual, weights []float64, reduction ReductionType) float64 {
	if len(predicted) != len(actual) {
		panic(fmt.Sprintf("optimizer: BCELoss predicted/actual length mismatch: %d != %d", len(predicted), len(actual)))
	}
	if len(weights) != 0 && len(weights) != len(predicted) {
		panic(fmt.Sprintf("optimizer: BCELoss weights length %d does not match predicted length %d", len(weights), len(predicted)))
	}

	switch reduction {
	case ReductionMean, ReductionSum, ReductionAuto:
	default:
		panic(fmt.Sprintf("optimizer: BCELoss unknown reduction type %d", reduction))
	}

	if len(predicted) == 0 {
		return 0
	}

	// Default to unit weights only when weights is empty.
	if len(weights) == 0 {
		weights = make([]float64, len(predicted))
		for i := range weights {
			weights[i] = 1.0
		}
	}

	var totalLoss float64
	var totalWeight float64

	for i := range predicted {
		loss := bceLoss(predicted[i], actual[i], 1.0)

		totalLoss += loss * weights[i]
		totalWeight += weights[i]
	}

	switch reduction {
	case ReductionMean:
		return totalLoss / float64(len(predicted))
	case ReductionSum:
		return totalLoss
	case ReductionAuto:
		if totalWeight > 0 {
			return totalLoss / totalWeight
		}
		return 0
	default:
		panic(fmt.Sprintf("optimizer: BCELoss unknown reduction type %d", reduction))
	}
}

// l2PenaltyValueAndGrad returns the L2 penalty and its gradient for one batch.
// L2 = sum((w - w_init)^2 / stddev^2) * gamma * batchSize / totalSize
func l2PenaltyValueAndGrad(w, initW []float64, batchSize, totalSize int, gamma float64) (value float64, grad []float64) {
	grad = make([]float64, len(w))
	return l2PenaltyValueAndGradInto(w, initW, batchSize, totalSize, gamma, grad), grad
}

// l2PenaltyValueAndGradInto is l2PenaltyValueAndGrad with a caller-owned
// gradient buffer.
func l2PenaltyValueAndGradInto(w, initW []float64, batchSize, totalSize int, gamma float64, grad []float64) float64 {
	return l2PenaltyValueAndGradWithStdDev(w, initW, paramsStdDev[:], batchSize, totalSize, gamma, grad)
}

func l2PenaltyValueAndGradWithStdDev(w, initW, stddev []float64, batchSize, totalSize int, gamma float64, grad []float64) float64 {
	// Only the first limit entries are covered; grad entries beyond the
	// shortest input are left untouched (callers pass len(grad) >= len(w)).
	limit := len(w)
	if len(initW) < limit {
		limit = len(initW)
	}
	if len(stddev) < limit {
		limit = len(stddev)
	}
	if len(grad) < limit {
		limit = len(grad)
	}
	for i := 0; i < limit; i++ {
		grad[i] = 0
	}
	if batchSize <= 0 || totalSize <= 0 {
		return 0
	}

	scale := gamma * float64(batchSize) / float64(totalSize)

	var penalty float64
	for i := 0; i < limit; i++ {
		sigma := stddev[i]
		if sigma <= 0 {
			continue
		}
		diff := w[i] - initW[i]
		penalty += diff * diff / (sigma * sigma)
		grad[i] = 2 * diff / (sigma * sigma) * scale
	}

	return penalty * scale
}

// L2Regularization computes L2 regularization penalty
// L2 = sum((w - w_init)^2 / stddev^2) * gamma * batchSize / totalSize
func L2Regularization(w, initW, stddev []float64, gamma float64, batchSize, totalSize int) float64 {
	if len(w) == 0 || len(w) != len(initW) || len(w) != len(stddev) {
		return 0
	}

	grad := make([]float64, len(w))
	return l2PenaltyValueAndGradWithStdDev(w, initW, stddev, batchSize, totalSize, gamma, grad)
}

// ComputeBatchLoss computes the loss for a batch of items
func ComputeBatchLoss(model *Model, items []WeightedFSRSItem) float64 {
	loss, _ := computeBatchLoss(model, items)
	return loss
}

// computeBatchLoss scores only items with at least 2 reviews (items with
// fewer reviews have no retrievability prediction and are excluded from
// the count, matching prefixLossAndGradInto) and returns the scored count.
func computeBatchLoss(model *Model, items []WeightedFSRSItem) (float64, int) {
	predicted := make([]float64, 0, len(items))
	actual := make([]float64, 0, len(items))
	weights := make([]float64, 0, len(items))
	p := newRuntimeParams(model.W, model.EnableShortTerm)

	for _, item := range items {
		if len(item.Item.Reviews) < 2 {
			continue
		}

		predicted = append(predicted, predictRetrievability(&p, item.Item))

		// Get actual label (1 if recalled, 0 if forgot)
		label := 0.0
		if current := item.Item.Current(); current != nil && current.Rating > 1 {
			label = 1.0
		}
		actual = append(actual, label)
		weights = append(weights, item.Weight)
	}

	if len(predicted) == 0 {
		return 0, 0
	}
	return BCELoss(predicted, actual, weights, ReductionSum), len(predicted)
}

// ComputeTotalLoss computes loss + L2 regularization
func ComputeTotalLoss(model *Model, items []WeightedFSRSItem, initW []float64, gamma float64, totalSize int) float64 {
	batchLoss, scored := computeBatchLoss(model, items)

	l2Penalty := L2Regularization(
		model.W[:],
		initW,
		paramsStdDev[:],
		gamma,
		scored,
		totalSize,
	)

	return batchLoss + l2Penalty
}

// LossFunction is a function type that computes loss for given parameters
type LossFunction func(params []float64) float64

// CreateLossFunction creates a loss function for the given data
func CreateLossFunction(items []WeightedFSRSItem, initW []float64, gamma float64, totalSize int, enableShortTerm bool) LossFunction {
	return func(params []float64) float64 {
		model := NewModelFromSlice(params)
		model.EnableShortTerm = enableShortTerm
		return ComputeTotalLoss(model, items, initW, gamma, totalSize)
	}
}

// RMSE computes Root Mean Square Error
func RMSE(predicted, actual []float64) float64 {
	if len(predicted) == 0 || len(predicted) != len(actual) {
		return 0
	}

	var sumSq float64
	for i := range predicted {
		diff := predicted[i] - actual[i]
		sumSq += diff * diff
	}

	return math.Sqrt(sumSq / float64(len(predicted)))
}

// LogLoss computes average log loss (cross entropy)
func LogLoss(predicted, actual []float64) float64 {
	if len(predicted) == 0 || len(predicted) != len(actual) {
		return 0
	}

	var totalLoss float64
	for i := range predicted {
		totalLoss += bceLoss(predicted[i], actual[i], 1.0)
	}

	return totalLoss / float64(len(predicted))
}

// ModelEvaluation holds evaluation metrics
type ModelEvaluation struct {
	LogLoss  float64
	RMSE     float64
	RMSEBins float64
}
