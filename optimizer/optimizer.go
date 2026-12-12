package optimizer

import (
	"fmt"
	"math"
	"slices"
)

// ComputeParametersResult holds the result of parameter optimization
type ComputeParametersResult struct {
	// Parameters are the optimized FSRS parameters (21 values)
	Parameters []float64

	// InitialStability are the S0 values found during initialization
	InitialStability [4]float64

	// Metrics contains evaluation metrics
	Metrics *ModelEvaluation

	// TrainingInfo contains training statistics
	TrainingInfo *TrainResult
}

// ComputeParameters computes optimized FSRS-6 parameters from review history.
//
// Each item in TrainSet is a card prefix with the scored review last; ratings
// must be in 1-4. Items with no long-term review are dropped, and the remaining
// items are split into S0 initialization and training sets.
//
// If fewer than 8 prepared items remain, the function returns defaultParameters
// with nil Metrics and TrainingInfo. If fewer than 64 training items remain, it
// returns the initialized S0 values with the default remaining weights. A full
// run returns clipped, ordered parameters and evaluation metrics.
//
// When Config.EnableShortTerm is false, W[17:20] are zero on every return path.
func ComputeParameters(input ComputeParametersInput) (*ComputeParametersResult, error) {
	if len(input.TrainSet) == 0 {
		return nil, fmt.Errorf("train set is empty")
	}
	if err := validateItems(input.TrainSet); err != nil {
		return nil, err
	}

	config := DefaultTrainingConfig()
	if input.Config != nil {
		config = *input.Config
	}
	if err := validateTrainingConfig(config); err != nil {
		return nil, err
	}
	if config.NumRelearningSteps == 0 {
		config.NumRelearningSteps = 1
	}
	if config.MaxSeqLen == 0 {
		config.MaxSeqLen = DefaultTrainingConfig().MaxSeqLen
	}

	// 1. Prepare training data
	initItems, trainItems := PrepareTrainingData(input.TrainSet)

	// 2. Calculate average recall for Laplace smoothing
	allItems := append(initItems, trainItems...)
	avgRecall := CalculateAverageRecall(allItems)

	// 3. Check minimum data requirement
	if len(allItems) < 8 {
		// Not enough data - return defaults with the short-term contract applied.
		return &ComputeParametersResult{
			Parameters:       normalizeShortTermParams(defaultParameters[:], config.EnableShortTerm),
			InitialStability: [4]float64{defaultParameters[0], defaultParameters[1], defaultParameters[2], defaultParameters[3]},
		}, nil
	}

	// 4. Initialize S0 via ternary search
	initialS0, _, err := InitializeStabilityParameters(initItems, avgRecall)
	if err != nil {
		// If initialization fails, use defaults
		initialS0 = [4]float64{defaultParameters[0], defaultParameters[1], defaultParameters[2], defaultParameters[3]}
	}

	// 5. Build initialized parameters
	initializedParams := make([]float64, NumParams)
	copy(initializedParams[:4], initialS0[:])
	copy(initializedParams[4:], defaultParameters[4:])

	// 6. If not enough data for full training, return initialized params
	if len(trainItems) < 64 {
		return &ComputeParametersResult{
			Parameters:       normalizeShortTermParams(initializedParams, config.EnableShortTerm),
			InitialStability: initialS0,
		}, nil
	}

	// 7. Apply recency weighting and filter by sequence length.
	weightedItems := RecencyWeightedItems(trainItems)
	weightedItems = FilterBySeqLen(weightedItems, config.MaxSeqLen)

	if len(weightedItems) == 0 {
		return &ComputeParametersResult{
			Parameters:       normalizeShortTermParams(initializedParams, config.EnableShortTerm),
			InitialStability: initialS0,
		}, nil
	}

	// 10. Train the model from the initialized parameters. The progress path
	// must use the same S0 values as the non-progress path.
	var progress func(ProgressState)
	if input.ProgressFunc != nil {
		progress = func(state ProgressState) {
			input.ProgressFunc(state.Current(), state.Total())
		}
	}
	trainResult, err := train(weightedItems, initializedParams, config, progress)
	if err != nil {
		return nil, fmt.Errorf("training failed: %w", err)
	}

	// 11. Get optimized parameters
	optimizedParams := trainResult.Parameters

	// 12. Check for invalid values
	for i, p := range optimizedParams {
		if math.IsInf(p, 0) || math.IsNaN(p) {
			return nil, fmt.Errorf("invalid parameter at index %d: %v", i, p)
		}
	}

	// 13. Smooth and validate initial stability
	optimizedParams = smoothOptimizedStability(optimizedParams, initialS0)

	// 14. Final parameter clipping
	optimizedParams = ClipParameters(optimizedParams, config.NumRelearningSteps, config.EnableShortTerm)

	// 15. Compute evaluation metrics
	model := NewModelFromSlice(optimizedParams)
	model.EnableShortTerm = config.EnableShortTerm
	metrics := Evaluate(model, trainItems)

	return &ComputeParametersResult{
		Parameters:       optimizedParams,
		InitialStability: initialS0,
		Metrics:          &metrics,
		TrainingInfo:     trainResult,
	}, nil
}

func validateItems(items []FSRSItem) error {
	for i, item := range items {
		if err := validateItem(i, item); err != nil {
			return err
		}
	}
	return nil
}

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

// normalizeShortTermParams applies the output contract for short-term
// scheduling. When short-term is disabled, W17-W19 are zero on every return
// path, including the insufficient-data early returns.
func normalizeShortTermParams(params []float64, enableShortTerm bool) []float64 {
	result := make([]float64, len(params))
	copy(result, params)
	if !enableShortTerm {
		zeroShortTermWeights(result)
	}
	return result
}

// smoothOptimizedStability ensures initial stability values are properly ordered
func smoothOptimizedStability(params []float64, initialS0 [4]float64) []float64 {
	result := make([]float64, len(params))
	copy(result, params)

	// Ensure S0 values are valid and ordered
	for i := 0; i < 4; i++ {
		if result[i] < SMin || math.IsNaN(result[i]) {
			result[i] = initialS0[i]
		}
		result[i] = Clamp(result[i], SMin, InitSMax)
	}

	// Ensure ordering: S0[0] <= S0[1] <= S0[2] <= S0[3]
	for i := 1; i < 4; i++ {
		if result[i] < result[i-1] {
			result[i] = result[i-1]
		}
	}

	return result
}

// OptimizeParameters is a convenience wrapper around ComputeParameters. It
// uses DefaultTrainingConfig, overrides EnableShortTerm, and returns only the
// parameter slice; Metrics and TrainingInfo are discarded.
func OptimizeParameters(items []FSRSItem, enableShortTerm bool) ([]float64, error) {
	config := DefaultTrainingConfig()
	config.EnableShortTerm = enableShortTerm
	result, err := ComputeParameters(ComputeParametersInput{
		TrainSet: items,
		Config:   &config,
	})
	if err != nil {
		return nil, err
	}
	return result.Parameters, nil
}

// EvaluateParameters validates params and items, then evaluates the parameters
// on the dataset. It requires exactly 21 parameters and ratings in 1-4.
func EvaluateParameters(params []float64, items []FSRSItem) (*ModelEvaluation, error) {
	if len(params) != NumParams {
		return nil, fmt.Errorf("invalid parameter count: got %d, expected %d", len(params), NumParams)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("items is empty")
	}
	if err := ValidateParameters(params); err != nil {
		return nil, err
	}
	if err := validateItems(items); err != nil {
		return nil, err
	}

	model := NewModelFromSlice(params)
	if params[17] == 0 && params[18] == 0 && params[19] == 0 {
		model.EnableShortTerm = false
	}
	metrics := Evaluate(model, items)
	return &metrics, nil
}

// GetDefaultParameters returns the default FSRS v6 parameters
func GetDefaultParameters() []float64 {
	result := make([]float64, NumParams)
	copy(result, defaultParameters[:])
	return result
}

// ValidateParameters checks that params has exactly 21 finite weights, ordered
// S0 values, and all static clipping bounds. The dynamic W17/W18 ceiling depends
// on the training configuration; this validator uses the one-step ceiling.
// A fully zeroed W17-W19 short-term block is accepted.
func ValidateParameters(params []float64) error {
	if len(params) != NumParams {
		return fmt.Errorf("invalid parameter count: got %d, expected %d", len(params), NumParams)
	}

	// Check for NaN/Inf
	for i, p := range params {
		if math.IsNaN(p) {
			return fmt.Errorf("parameter %d is NaN", i)
		}
		if math.IsInf(p, 0) {
			return fmt.Errorf("parameter %d is infinite", i)
		}
	}

	// Check S0 ordering
	for i := 1; i < 4; i++ {
		if params[i] < params[i-1] {
			return fmt.Errorf("S0 parameters not ordered: S0[%d]=%f < S0[%d]=%f", i, params[i], i-1, params[i-1])
		}
	}

	bounds := parameterBounds(params, 1, true)
	// Accept the short-term-disabled output contract (all three are zero).
	if params[17] == 0 && params[18] == 0 && params[19] == 0 {
		bounds[19][0] = 0
	}
	for i, value := range params {
		if value < bounds[i][0] || value > bounds[i][1] {
			return fmt.Errorf("W[%d]=%f out of bounds [%f, %f]", i, value, bounds[i][0], bounds[i][1])
		}
	}

	return nil
}

// RevlogEntry is one review-log row accepted by GroupRevlogByCard.
// Rating is 1-4; rows with any other rating (including Manual 0) are
// skipped. ReviewTime is a Unix timestamp in milliseconds and orders
// each card's reviews.
//
// DeltaDays is the number of days since the preceding row for the same
// card, including skipped rows — not since the preceding retained
// review. GroupRevlogByCard accumulates skipped rows' DeltaDays into
// the next retained review's DeltaT (saturating at the maximum uint32)
// and always maps the first retained review to DeltaT 0. Supplying
// days-since-last-retained here would double-count skipped intervals.
type RevlogEntry struct {
	CardID     int64
	Rating     uint32
	DeltaDays  uint32
	ReviewTime int64
}

// GroupRevlogByCard groups revlog entries by card ID and creates one FSRSItem
// per review after the first. Cards are emitted in ascending CardID order and
// each card's reviews are sorted by ReviewTime.
func GroupRevlogByCard(entries []RevlogEntry) []FSRSItem {
	cardMap := make(map[int64][]RevlogEntry)
	for _, entry := range entries {
		// Keep skipped rows here: their DeltaDays are measured from the
		// preceding row, so the next retained review must accumulate
		// them (see the review loop below).
		cardMap[entry.CardID] = append(cardMap[entry.CardID], entry)
	}

	cardIDs := make([]int64, 0, len(cardMap))
	for cardID := range cardMap {
		cardIDs = append(cardIDs, cardID)
	}
	slices.Sort(cardIDs)

	items := make([]FSRSItem, 0, len(entries))
	for _, cardID := range cardIDs {
		cardEntries := cardMap[cardID]

		slices.SortStableFunc(cardEntries, func(a, b RevlogEntry) int {
			if a.ReviewTime < b.ReviewTime {
				return -1
			}
			if a.ReviewTime > b.ReviewTime {
				return 1
			}
			return 0
		})

		// DeltaDays is measured from the preceding row (retained or
		// skipped), so a retained review's DeltaT accumulates the
		// DeltaDays of any skipped rows since the last retained one.
		// The first retained review always maps to DeltaT 0.
		reviews := make([]FSRSReview, 0, len(cardEntries))
		var skippedDays uint64
		for _, entry := range cardEntries {
			if entry.Rating < 1 || entry.Rating > 4 {
				skippedDays += uint64(entry.DeltaDays)
				continue
			}
			delta64 := skippedDays + uint64(entry.DeltaDays)
			deltaT := uint32(min(delta64, uint64(^uint32(0))))
			if len(reviews) == 0 {
				deltaT = 0
			}
			skippedDays = 0
			reviews = append(reviews, FSRSReview{Rating: entry.Rating, DeltaT: deltaT})
		}
		if len(reviews) < 2 {
			continue
		}

		for i := 1; i < len(reviews); i++ {
			prefix := make([]FSRSReview, i+1)
			copy(prefix, reviews[:i+1])
			items = append(items, FSRSItem{Reviews: prefix})
		}
	}

	return items
}
