package optimizer

import (
	"fmt"
	"math"
)

func validateWeightedItems(items []WeightedFSRSItem) error {
	for i, item := range items {
		if err := validateItem(i, item.Item); err != nil {
			return err
		}
		if math.IsNaN(item.Weight) || math.IsInf(item.Weight, 0) || item.Weight < 0 {
			return fmt.Errorf("optimizer: item %d weight %v must be finite and >= 0", i, item.Weight)
		}
		// Oversized weights overflow summed gradients/losses downstream,
		// so weights carry the same upper bound as the config float fields.
		if item.Weight > 1_000_000 {
			return fmt.Errorf("optimizer: item %d weight %v must be <= 1000000", i, item.Weight)
		}
	}
	return nil
}

func validateItem(index int, item FSRSItem) error {
	if len(item.Reviews) < 2 {
		return fmt.Errorf("optimizer: item %d has %d reviews, want at least 2", index, len(item.Reviews))
	}
	for j, review := range item.Reviews {
		if review.Rating < 1 || review.Rating > 4 {
			return fmt.Errorf("optimizer: item %d review %d: rating %d out of range [1,4]", index, j, review.Rating)
		}
	}
	return nil
}

func validateTrainingConfig(config TrainingConfig) error {
	if math.IsNaN(config.LearningRate) || math.IsInf(config.LearningRate, 0) || config.LearningRate < 0 {
		return fmt.Errorf("optimizer: invalid LearningRate %v", config.LearningRate)
	}
	if math.IsNaN(config.Gamma) || math.IsInf(config.Gamma, 0) || config.Gamma < 0 {
		return fmt.Errorf("optimizer: invalid Gamma %v", config.Gamma)
	}
	// Finite extremes overflow downstream (Adam steps, the L2 scale), so
	// both float fields carry the same upper bound as BatchSize.
	if config.LearningRate > 1_000_000 {
		return fmt.Errorf("optimizer: LearningRate must be <= 1000000, got %v", config.LearningRate)
	}
	if config.Gamma > 1_000_000 {
		return fmt.Errorf("optimizer: Gamma must be <= 1000000, got %v", config.Gamma)
	}
	if config.NumEpochs < 0 {
		return fmt.Errorf("optimizer: NumEpochs must be >= 0, got %d", config.NumEpochs)
	}
	if config.BatchSize < 0 {
		return fmt.Errorf("optimizer: BatchSize must be >= 0, got %d", config.BatchSize)
	}
	if config.MaxSeqLen < 0 || config.MaxSeqLen > 1024 {
		return fmt.Errorf("optimizer: MaxSeqLen must be in [0, 1024], got %d", config.MaxSeqLen)
	}
	if config.NumEpochs > 1000 {
		return fmt.Errorf("optimizer: NumEpochs must be <= 1000, got %d", config.NumEpochs)
	}
	if config.BatchSize > 1_000_000 {
		return fmt.Errorf("optimizer: BatchSize must be <= 1000000, got %d", config.BatchSize)
	}
	if config.NumRelearningSteps < 0 {
		return fmt.Errorf("optimizer: NumRelearningSteps must be >= 0, got %d", config.NumRelearningSteps)
	}
	if config.NumRelearningSteps > 1024 {
		return fmt.Errorf("optimizer: NumRelearningSteps must be <= 1024, got %d", config.NumRelearningSteps)
	}
	return nil
}
