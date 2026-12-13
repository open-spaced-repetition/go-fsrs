package optimizer

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

const batchGradientChunkSize = 32

type batchGradientChunk struct {
	grad   []float64
	caches []stepCache
	loss   float64
	// laneWS holds the SIMD lane workspace (*laneWorkspace) when the
	// simd experiment is enabled; nil otherwise. It is `any` so this
	// untagged file never references experiment-only types.
	laneWS any
}

// batchGradientWorkers computes one batch's BCE gradient in fixed-size chunks.
// Chunks are reduced in index order, so the result does not depend on worker
// scheduling.
type batchGradientWorkers struct {
	workerLimit int
	chunks      []batchGradientChunk
}

func newBatchGradientWorkers(batchSize, workerLimit int) *batchGradientWorkers {
	if batchSize < 1 {
		batchSize = 1
	}
	if workerLimit < 1 {
		workerLimit = 1
	}
	chunks := (batchSize + batchGradientChunkSize - 1) / batchGradientChunkSize
	if chunks < 1 {
		chunks = 1
	}
	workers := &batchGradientWorkers{
		workerLimit: workerLimit,
		chunks:      make([]batchGradientChunk, chunks),
	}
	for i := range workers.chunks {
		workers.chunks[i].grad = make([]float64, NumParams)
		// Caches grow lazily to actual history lengths (retained per chunk
		// across items) instead of preallocating BatchSize*MaxSeqLen slots.
		workers.chunks[i].caches = make([]stepCache, 0)
	}
	return workers
}

// runChunked runs process(index) for each index in [0, numChunks). At most
// the normalized limit (max(workerLimit, 1), capped by numChunks) workers run
// and the caller participates; a limit below 1 means one worker, which runs
// the chunks sequentially in the caller. A panic in any worker is recovered,
// re-panicked in the caller after all workers have joined.
func runChunked(numChunks, workerLimit int, process func(index int)) {
	if workerLimit < 1 {
		workerLimit = 1
	}
	workers := workerLimit
	if workers > numChunks {
		workers = numChunks
	}

	if workers <= 1 {
		for index := 0; index < numChunks; index++ {
			process(index)
		}
		return
	}

	var next int64 = -1
	work := func() {
		for {
			index := int(atomic.AddInt64(&next, 1))
			if index >= numChunks {
				return
			}
			process(index)
		}
	}

	var wg sync.WaitGroup
	var panicOnce sync.Once
	var panicValue any
	recordPanic := func() {
		if r := recover(); r != nil {
			panicOnce.Do(func() { panicValue = r })
		}
	}
	for i := 0; i < workers-1; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer recordPanic()
			work()
		}()
	}
	func() {
		defer recordPanic()
		work()
	}()
	wg.Wait()
	if panicValue != nil {
		panic(panicValue)
	}
}

func (w *batchGradientWorkers) lossAndGrad(p *runtimeParams, batch []WeightedFSRSItem, grad []float64) float64 {
	if len(grad) != NumParams {
		panic(fmt.Sprintf("optimizer: lossAndGrad grad has %d values, want %d", len(grad), NumParams))
	}
	for i := range grad {
		grad[i] = 0
	}
	if len(batch) == 0 {
		return 0
	}

	numChunks := (len(batch) + batchGradientChunkSize - 1) / batchGradientChunkSize
	if numChunks > len(w.chunks) {
		panic(fmt.Sprintf("optimizer: batch of %d items exceeds batchGradientWorkers capacity of %d items", len(batch), len(w.chunks)*batchGradientChunkSize))
	}
	runChunked(numChunks, w.workerLimit, func(index int) {
		w.processChunk(p, batch, index)
	})

	totalLoss := 0.0
	for index := 0; index < numChunks; index++ {
		totalLoss += w.chunks[index].loss
		for i := range grad {
			grad[i] += w.chunks[index].grad[i]
		}
	}
	return totalLoss
}

func (w *batchGradientWorkers) processChunk(p *runtimeParams, batch []WeightedFSRSItem, index int) {
	start := index * batchGradientChunkSize
	end := start + batchGradientChunkSize
	if end > len(batch) {
		end = len(batch)
	}

	chunk := &w.chunks[index]
	chunk.loss = 0
	for i := range chunk.grad {
		chunk.grad[i] = 0
	}
	processChunkItems(p, batch[start:end], chunk)
}

// TrainResult holds the result of training.
type TrainResult struct {
	// Parameters is the best-loss parameter snapshot found at an epoch end.
	Parameters []float64
	// FinalLoss is the last epoch's mean batch loss.
	FinalLoss float64
	// BestLoss is the lowest epoch mean batch loss.
	BestLoss float64
	// Epochs is the configured epoch count.
	Epochs int
}

// train is the single training core. It initializes the model from initial (or
// the defaults), runs Adam with cosine annealing, accumulates the BCE gradient
// with the analytic reverse-mode pass, and adds the closed-form L2 gradient.
func train(items []WeightedFSRSItem, initial []float64, config TrainingConfig, progress func(ProgressState)) (*TrainResult, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("training set is empty")
	}
	if err := validateWeightedItems(items); err != nil {
		return nil, err
	}
	if err := validateTrainingConfig(config); err != nil {
		return nil, err
	}

	normalizeTrainingConfig(&config)
	items = FilterBySeqLen(items, config.MaxSeqLen)
	if len(items) == 0 {
		return nil, fmt.Errorf("no items remaining after filtering by sequence length")
	}

	totalSize := len(items)
	params := trainingParams(initial, config.EnableShortTerm)
	model := NewModelFromSlice(params)
	model.EnableShortTerm = config.EnableShortTerm
	initW := append([]float64(nil), params...)

	batchCount := (totalSize + config.BatchSize - 1) / config.BatchSize
	totalIterations := batchCount * config.NumEpochs

	adam := NewAdam(config.LearningRate, NumParams)
	scheduler := NewCosineAnnealingLR(totalIterations, config.LearningRate)

	bestLoss := math.Inf(1)
	bestParams := append([]float64(nil), params...)
	var finalLoss float64
	grad := make([]float64, NumParams)
	l2Grad := make([]float64, NumParams)
	maxBatchSize := config.BatchSize
	if maxBatchSize > totalSize {
		maxBatchSize = totalSize
	}
	batchWorkers := newBatchGradientWorkers(maxBatchSize, runtime.GOMAXPROCS(0))

	for epoch := 1; epoch <= config.NumEpochs; epoch++ {
		ShuffleItems(items, config.Seed+int64(epoch))
		batches := BatchItems(items, config.BatchSize)
		epochLoss := 0.0
		itemsProcessed := 0

		for _, batch := range batches {
			lr := scheduler.Step()
			p := newRuntimeParams(model.W, config.EnableShortTerm)

			batchLoss := batchWorkers.lossAndGrad(&p, batch, grad)

			l2 := l2PenaltyValueAndGradInto(model.W[:], initW, len(batch), totalSize, config.Gamma, l2Grad)
			batchLoss += l2
			for i := range grad {
				grad[i] += l2Grad[i]
			}

			if config.FreezeInitialStability {
				freezeInitialStabilityInPlace(grad)
			}
			if !config.EnableShortTerm {
				freezeShortTermStabilityInPlace(grad)
			}
			clipGradientsInPlace(grad, 10.0)

			adam.StepInPlace(grad, model.W[:], lr)
			clipParametersInPlace(model.W[:], config.NumRelearningSteps, config.EnableShortTerm)

			epochLoss += batchLoss
			itemsProcessed += len(batch)

			if progress != nil {
				progress(ProgressState{
					Epoch:          epoch,
					EpochTotal:     config.NumEpochs,
					ItemsProcessed: itemsProcessed,
					ItemsTotal:     totalSize,
				})
			}
		}

		epochLoss /= float64(len(batches))
		finalLoss = epochLoss

		if epochLoss < bestLoss {
			bestLoss = epochLoss
			bestParams = model.Parameters()
		}
	}

	return &TrainResult{
		Parameters: bestParams,
		FinalLoss:  finalLoss,
		BestLoss:   bestLoss,
		Epochs:     config.NumEpochs,
	}, nil
}

func normalizeTrainingConfig(config *TrainingConfig) {
	defaults := DefaultTrainingConfig()
	if config.NumEpochs <= 0 {
		config.NumEpochs = defaults.NumEpochs
	}
	if config.BatchSize <= 0 {
		config.BatchSize = defaults.BatchSize
	}
	if config.LearningRate <= 0 {
		config.LearningRate = defaults.LearningRate
	}
	if config.MaxSeqLen <= 0 {
		config.MaxSeqLen = defaults.MaxSeqLen
	}
	if config.NumRelearningSteps == 0 {
		config.NumRelearningSteps = defaults.NumRelearningSteps
	}
}

func trainingParams(initial []float64, enableShortTerm bool) []float64 {
	params := make([]float64, NumParams)
	if len(initial) == NumParams {
		copy(params, initial)
	} else {
		copy(params, defaultParameters[:])
	}
	if !enableShortTerm {
		zeroShortTermWeights(params)
	}
	return params
}

// Train trains the FSRS model on recency-weighted items. It expects items that
// are already prepared for training; it does not run PrepareTrainingData, the
// outlier filter, or S0 initialization. A zero value for NumEpochs, BatchSize,
// LearningRate, MaxSeqLen, or NumRelearningSteps falls back to the
// DefaultTrainingConfig value; Gamma and Seed keep their zero values.
func Train(trainSet []WeightedFSRSItem, config TrainingConfig) (*TrainResult, error) {
	return train(trainSet, nil, config, nil)
}

// TrainWithProgress is Train with per-batch ProgressState reporting.
func TrainWithProgress(trainSet []WeightedFSRSItem, config TrainingConfig, progress func(state ProgressState)) (*TrainResult, error) {
	return train(trainSet, nil, config, progress)
}

// TrainWithInitialStability trains recency-weighted items starting from the
// supplied initial stabilities and the default values for the remaining
// parameters.
func TrainWithInitialStability(trainSet []WeightedFSRSItem, initialS0 [4]float64, config TrainingConfig) (*TrainResult, error) {
	for i, s0 := range initialS0 {
		if math.IsNaN(s0) || math.IsInf(s0, 0) || s0 < SMin || s0 > InitSMax {
			return nil, fmt.Errorf("optimizer: initial stability %d %v outside [%v, %v]", i, s0, SMin, InitSMax)
		}
		if i > 0 && s0 < initialS0[i-1] {
			return nil, fmt.Errorf("optimizer: initial stabilities must be non-decreasing, but index %d (%v) is below index %d (%v)", i, s0, i-1, initialS0[i-1])
		}
	}
	initial := make([]float64, NumParams)
	copy(initial, defaultParameters[:])
	copy(initial[:4], initialS0[:])
	return train(trainSet, initial, config, nil)
}
