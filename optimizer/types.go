package optimizer

import "math"

// FSRSReview represents a single review event.
type FSRSReview struct {
	// Rating is the user's rating (1=Again, 2=Hard, 3=Good, 4=Easy).
	Rating uint32 `json:"rating"`
	// DeltaT is the number of days since the previous review. A zero value
	// marks either the first review or a same-day review.
	DeltaT uint32 `json:"delta_t"`
}

// FSRSItem is a card prefix: Reviews contains the prior history followed by the
// review being scored as its last element.
type FSRSItem struct {
	Reviews []FSRSReview `json:"reviews"`
}

// WeightedFSRSItem adds the recency weight used by training.
type WeightedFSRSItem struct {
	Item   FSRSItem
	Weight float64
}

// MemoryState represents the stability and difficulty of a card.
type MemoryState struct {
	Stability  float64
	Difficulty float64
}

// History returns all reviews except the last one (the current review).
func (item *FSRSItem) History() []FSRSReview {
	if len(item.Reviews) <= 1 {
		return nil
	}
	return item.Reviews[:len(item.Reviews)-1]
}

// Current returns the last review (the one being evaluated).
func (item *FSRSItem) Current() *FSRSReview {
	if len(item.Reviews) == 0 {
		return nil
	}
	return &item.Reviews[len(item.Reviews)-1]
}

// LongTermReviewCount returns the number of reviews with DeltaT > 0.
func (item *FSRSItem) LongTermReviewCount() int {
	count := 0
	for _, review := range item.Reviews {
		if review.DeltaT > 0 {
			count++
		}
	}
	return count
}

// FirstLongTermReview returns the first review with DeltaT > 0.
func (item *FSRSItem) FirstLongTermReview() *FSRSReview {
	for i := range item.Reviews {
		if item.Reviews[i].DeltaT > 0 {
			return &item.Reviews[i]
		}
	}
	return nil
}

// R-matrix binning bases' logarithms.
var (
	rmatrixLog362 = math.Log(3.62)
	rmatrixLog189 = math.Log(1.89)
	rmatrixLog173 = math.Log(1.73)
)

// logBins maps a positive count to floor(log(n) / logBase), its bin on a
// logarithmic scale. Small counts, which are nearly all of them, are looked
// up instead of computed.
type logBins struct {
	logBase float64
	small   [256]uint8
}

func newLogBins(logBase float64) *logBins {
	b := &logBins{logBase: logBase}
	for n := 1; n < len(b.small); n++ {
		b.small[n] = b.compute(uint(n))
	}
	return b
}

func (b *logBins) compute(n uint) uint8 {
	return uint8(math.Floor(math.Log(float64(n)) / b.logBase))
}

func (b *logBins) bin(n uint) uint8 {
	if n < uint(len(b.small)) {
		return b.small[n]
	}
	return b.compute(n)
}

var (
	deltaTBins = newLogBins(rmatrixLog362)
	lengthBins = newLogBins(rmatrixLog189)
	lapseBins  = newLogBins(rmatrixLog173)
)

// rMatrixBin is an item's R-matrix cell as positions on each axis. Positions
// sort like the values RMatrixIndex returns for them.
type rMatrixBin struct {
	deltaT uint8 // 0 without reviews, otherwise the bin plus 1
	length uint8
	lapse  uint8 // 0 without lapses, otherwise the bin plus 1
}

func (item *FSRSItem) rMatrixBin() rMatrixBin {
	last := len(item.Reviews) - 1
	if last < 0 {
		return rMatrixBin{}
	}
	longTerm, lapses := uint(0), uint(0)
	for _, review := range item.Reviews[:last] {
		if review.DeltaT > 0 {
			longTerm++
			if review.Rating == 1 {
				lapses++
			}
		}
	}
	deltaT := uint(item.Reviews[last].DeltaT)
	if deltaT > 0 {
		longTerm++
	}
	bin := rMatrixBin{deltaT: deltaTBins.bin(max(deltaT, 1)) + 1, length: lengthBins.bin(longTerm + 1)}
	if lapses > 0 {
		bin.lapse = lapseBins.bin(lapses) + 1
	}
	return bin
}

// RMatrixIndex returns binned indices for R-matrix evaluation.
func (item *FSRSItem) RMatrixIndex() (deltaTBin, lengthBin, lapseBin uint32) {
	bin := item.rMatrixBin()
	if bin.deltaT == 0 {
		return 0, 0, 0
	}
	deltaTBin = uint32(math.Round(2.48 * math.Exp(float64(bin.deltaT-1)*rmatrixLog362) * 100.0))
	lengthBin = uint32(math.Round(1.99 * math.Exp(float64(bin.length)*rmatrixLog189)))
	if bin.lapse > 0 {
		lapseBin = uint32(math.Round(1.65 * math.Exp(float64(bin.lapse-1)*rmatrixLog173)))
	}
	return deltaTBin, lengthBin, lapseBin
}

// Parameter bounds used by clipping, validation, and parity checks.
const (
	// SMin and SMax bound stability.
	SMin = 0.001
	SMax = 36500.0
	// DMin and DMax bound difficulty.
	DMin = 1.0
	DMax = 10.0
	// InitSMax is the upper bound of the S0 search.
	InitSMax = 100.0
	// NumParams is the FSRS-6 weight count.
	NumParams = 21
)

// FSRS5DefaultDecay is the default decay for FSRS v5.
const FSRS5DefaultDecay = 0.5

// FSRS6DefaultDecay is the default decay for FSRS v6.
const FSRS6DefaultDecay = 0.1542

// defaultParameters are the FSRS v6 default weights. Internal code treats the
// array as read-only; GetDefaultParameters returns a copy for callers.
var defaultParameters = [NumParams]float64{
	0.212, 1.2931, 2.3065, 8.2956, // W[0-3]: Initial stability for ratings 1-4
	6.4133, 0.8334, 3.0194, 0.001, // W[4-7]: Difficulty parameters
	1.8722, 0.1666, 0.796, 1.4835, // W[8-11]: Success stability and failure base
	0.0614, 0.2629, 1.6483, 0.6014, // W[12-15]: Failure stability and hard penalty
	1.8729, 0.5425, 0.0912, 0.0658, // W[16-19]: Easy bonus and short-term stability
	FSRS6DefaultDecay, // W[20]: Decay
}

// paramsStdDev are the standard deviations used by L2 regularization.
var paramsStdDev = [NumParams]float64{
	6.43, 9.66, 17.58, 27.85, 0.57, 0.28, 0.6, 0.12, 0.39, 0.18,
	0.33, 0.3, 0.09, 0.16, 0.57, 0.25, 1.03, 0.31, 0.32, 0.14, 0.27,
}

// TrainingConfig holds the hyperparameters for one optimization run. Start
// from DefaultTrainingConfig and override only the fields you need.
type TrainingConfig struct {
	// NumEpochs is the number of passes over the training set. 0 uses 5.
	NumEpochs int
	// BatchSize is the maximum number of items per Adam step. Consecutive
	// items whose histories each extend the previous one stay in the same
	// step, even when they alone are more than this. 0 uses 512.
	BatchSize int
	// LearningRate is the Adam learning rate. 0 uses 0.04.
	LearningRate float64
	// Gamma is the L2 regularization strength; 0 disables L2. The recommended
	// value is 0.5.
	Gamma float64
	// MaxSeqLen is the maximum review-history length. 0 uses 64; values above
	// 1024 are rejected.
	MaxSeqLen int
	// Seed initializes the per-epoch shuffle.
	Seed int64
	// FreezeInitialStability keeps W[0:4] fixed during training.
	FreezeInitialStability bool
	// EnableShortTerm selects the short-term scheduling path. When false,
	// W[17:20] are zeroed on every returned parameter set and same-day reviews
	// follow the long-term path. DefaultTrainingConfig sets this to true; a
	// zero-value TrainingConfig disables it.
	EnableShortTerm bool
	// NumRelearningSteps is the relearning-step count used by clipping. 0 uses 1.
	NumRelearningSteps int
}

// DefaultTrainingConfig returns the recommended training configuration.
func DefaultTrainingConfig() TrainingConfig {
	return TrainingConfig{
		NumEpochs:              5,
		BatchSize:              512,
		LearningRate:           0.04,
		Gamma:                  0.5,
		MaxSeqLen:              64,
		Seed:                   2023,
		FreezeInitialStability: false,
		EnableShortTerm:        true,
		NumRelearningSteps:     1,
	}
}

// ComputeParametersInput holds input for ComputeParameters.
type ComputeParametersInput struct {
	// TrainSet is a set of card prefixes. Each item needs at least two reviews
	// and ratings in 1-4.
	TrainSet []FSRSItem
	// Config is optional; nil uses DefaultTrainingConfig. A non-nil config is
	// used as-is, so start from DefaultTrainingConfig when overriding a field.
	Config *TrainingConfig
	// ProgressFunc receives the global current and total work units after each
	// batch. It is optional.
	ProgressFunc func(current, total int)
}

// ProgressState represents training progress. ItemsProcessed resets at each
// epoch; Current and Total expose the global counters.
type ProgressState struct {
	Epoch          int
	EpochTotal     int
	ItemsProcessed int
	ItemsTotal     int
}

// Current returns the current global progress as a single number.
func (p *ProgressState) Current() int {
	if p.Epoch == 0 {
		return 0
	}
	return (p.Epoch-1)*p.ItemsTotal + p.ItemsProcessed
}

// Total returns the total global work units.
func (p *ProgressState) Total() int {
	return p.EpochTotal * p.ItemsTotal
}
