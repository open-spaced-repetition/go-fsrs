package simulator

// SimulationResult is the per-day outcome of a simulation run. All per-day
// slices are indexed by day from the start of the run.
type SimulationResult struct {
	// MemorizedCntPerDay estimates the number of memorized cards on each
	// day. This is a cumulative stock (cards memorized up to that day),
	// not that day's additions; do not sum it.
	MemorizedCntPerDay []float64 `json:"MemorizedCntPerDay"`
	// ReviewCntPerDay counts review-card reviews per day.
	ReviewCntPerDay []uint64 `json:"ReviewCntPerDay"`
	// LearnCntPerDay counts new-card reviews per day.
	LearnCntPerDay []uint64 `json:"LearnCntPerDay"`
	// CostPerDay is the total review cost charged to each day, in seconds.
	CostPerDay []float64 `json:"CostPerDay"`
	// CorrectCntPerDay counts correct review-card answers per day
	// (excluding learning cards).
	CorrectCntPerDay []uint64 `json:"CorrectCntPerDay"`
	// IntroducedCntPerDay is the cumulative number of cards introduced up
	// to and including each day; do not sum it.
	IntroducedCntPerDay []uint64 `json:"IntroducedCntPerDay"`
	// Cards is the final simulated card state.
	Cards []Card `json:"Cards"`
}

// SimulationSummaryResult totals a SimulationResult over the whole run.
// Memorized is the final day's memorized estimate, not a sum.
type SimulationSummaryResult struct {
	// Memorized is the memorized-card estimate on the final simulated day.
	Memorized float64 `json:"Memorized"`
	// ReviewCount is the total number of review-card reviews in the run.
	ReviewCount uint64 `json:"ReviewCount"`
	// LearnCount is the total number of new-card reviews in the run.
	LearnCount uint64 `json:"LearnCount"`
	// Cost is the total review cost over the run, in seconds.
	Cost float64 `json:"Cost"`
	// Cards is the final simulated card state.
	Cards []Card `json:"Cards"`
}

// IntervalBucketConfig configures how scheduled intervals are bucketed by
// log-stability step and desired-retention step. Both steps must be finite
// and positive.
type IntervalBucketConfig struct {
	// LogStabilityStep is the bucket width on the log-stability axis.
	LogStabilityStep float64 `json:"LogStabilityStep"`
	// DesiredRetentionStep is the bucket width on the desired-retention axis.
	DesiredRetentionStep float64 `json:"DesiredRetentionStep"`
}

// IntervalBucketSummary reports hit/miss rates for one IntervalBucketConfig.
// Estimated values come from bucketed (approximate) interval lookup; the
// Exact* counterparts on IntervalBucketStats come from exact keys.
type IntervalBucketSummary struct {
	// Config is the bucketing this summary was computed with.
	Config IntervalBucketConfig `json:"Config"`
	// UniqueKeys is the number of distinct bucket keys observed.
	UniqueKeys uint64 `json:"UniqueKeys"`
	// EstimatedHits is the estimated number of bucketed interval hits.
	EstimatedHits uint64 `json:"EstimatedHits"`
	// EstimatedHitRate is EstimatedHits over the scheduled intervals;
	// 0 when no intervals were scheduled.
	EstimatedHitRate float64 `json:"EstimatedHitRate"`
	// ConflictingKeys is the number of bucket keys with conflicting intervals.
	ConflictingKeys uint64 `json:"ConflictingKeys"`
	// EstimatedIntervalMisses is the estimated number of bucketed misses.
	EstimatedIntervalMisses uint64 `json:"EstimatedIntervalMisses"`
	// EstimatedIntervalMissRate is EstimatedIntervalMisses over the
	// scheduled intervals; 0 when no intervals were scheduled.
	EstimatedIntervalMissRate float64 `json:"EstimatedIntervalMissRate"`
}

// IntervalBucketStats aggregates interval-bucket summaries over a run.
type IntervalBucketStats struct {
	// TotalScheduledIntervals is the total number of scheduled intervals observed.
	TotalScheduledIntervals uint64 `json:"TotalScheduledIntervals"`
	// ExactUniqueKeys is the number of distinct exact interval keys.
	ExactUniqueKeys uint64 `json:"ExactUniqueKeys"`
	// ExactEstimatedHits is the estimated hits under exact key matching.
	ExactEstimatedHits uint64 `json:"ExactEstimatedHits"`
	// ExactEstimatedHitRate is ExactEstimatedHits over the scheduled
	// intervals; 0 when no intervals were scheduled.
	ExactEstimatedHitRate float64 `json:"ExactEstimatedHitRate"`
	// BucketSummaries holds one summary per IntervalBucketConfig.
	BucketSummaries []IntervalBucketSummary `json:"BucketSummaries"`
}
