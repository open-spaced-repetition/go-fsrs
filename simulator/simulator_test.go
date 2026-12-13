package simulator

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

func TestDefaultSimulatorConfig(t *testing.T) {
	cfg := DefaultSimulatorConfig()

	if cfg.DeckSize != 10000 {
		t.Errorf("DeckSize = %d, want 10000", cfg.DeckSize)
	}
	if cfg.LearnSpan != 365 {
		t.Errorf("LearnSpan = %d, want 365", cfg.LearnSpan)
	}
	if cfg.MaxCostPerDay != 1800 {
		t.Errorf("MaxCostPerDay = %v, want 1800", cfg.MaxCostPerDay)
	}
	if cfg.MaximumInterval != 36500 {
		t.Errorf("MaximumInterval = %v, want 36500", cfg.MaximumInterval)
	}
	if cfg.FirstRatingProb != [4]float64{0.24, 0.094, 0.495, 0.171} {
		t.Errorf("FirstRatingProb = %v, want [0.24 0.094 0.495 0.171]", cfg.FirstRatingProb)
	}
	if cfg.ReviewRatingProb != [3]float64{0.224, 0.631, 0.145} {
		t.Errorf("ReviewRatingProb = %v, want [0.224 0.631 0.145]", cfg.ReviewRatingProb)
	}
	if cfg.LearnLimit != 0 || cfg.ReviewLimit != 0 {
		t.Errorf("LearnLimit/ReviewLimit = %d/%d, want 0/0 (unlimited)", cfg.LearnLimit, cfg.ReviewLimit)
	}
	if !cfg.NewCardsIgnoreReviewLimit {
		t.Error("NewCardsIgnoreReviewLimit = false, want true")
	}
	if cfg.SuspendAfterLapses != 0 {
		t.Errorf("SuspendAfterLapses = %d, want 0 (disabled)", cfg.SuspendAfterLapses)
	}
	wantLearning := [3][4]float64{
		{0.3686, 0.0628, 0.5108, 0.0577},
		{0.0442, 0.4553, 0.4457, 0.0549},
		{0.0519, 0.047, 0.8462, 0.055},
	}
	if cfg.LearningStepTransitions != wantLearning {
		t.Errorf("LearningStepTransitions = %v, want %v", cfg.LearningStepTransitions, wantLearning)
	}
	wantRelearning := [3][4]float64{
		{0.2157, 0.0643, 0.6595, 0.0604},
		{0.05, 0.4638, 0.4475, 0.0387},
		{0.1057, 0.1434, 0.7266, 0.0244},
	}
	if cfg.RelearningStepTransitions != wantRelearning {
		t.Errorf("RelearningStepTransitions = %v, want %v", cfg.RelearningStepTransitions, wantRelearning)
	}
	wantCosts := [3][4]float64{
		{19.58, 18.79, 13.78, 10.71},
		{19.38, 17.59, 12.38, 8.94},
		{16.44, 15.25, 12.32, 8.03},
	}
	if cfg.StateRatingCosts != wantCosts {
		t.Errorf("StateRatingCosts = %v, want %v", cfg.StateRatingCosts, wantCosts)
	}
	if cfg.LearningStepCount != 2 {
		t.Errorf("LearningStepCount = %d, want 2", cfg.LearningStepCount)
	}
	if cfg.RelearningStepCount != 1 {
		t.Errorf("RelearningStepCount = %d, want 1", cfg.RelearningStepCount)
	}
}

func TestWeightedIndex(t *testing.T) {
	probs := []float64{0.24, 0.094, 0.495, 0.171}
	cases := []struct {
		draw float64
		want int
	}{
		{0, 0},
		{0.2399, 0},
		{0.24, 1},
		{0.3339, 1},
		{0.334, 2},
		{0.8289, 2},
		{0.829, 3},
		{0.9999, 3},
		{1.0, 3},
	}
	for _, tc := range cases {
		if got := weightedIndex(probs, tc.draw); got != tc.want {
			t.Errorf("weightedIndex(probs, %v) = %d, want %d", tc.draw, got, tc.want)
		}
	}
	if got := weightedIndex(nil, 0.5); got != -1 {
		t.Errorf("weightedIndex(nil, 0.5) = %d, want -1", got)
	}
	if got := weightedIndex(probs, math.Inf(1)); got != 3 {
		t.Errorf("weightedIndex(probs, +Inf) = %d, want 3 (last fallback)", got)
	}
	if got := weightedIndex([]float64{0.5}, 0.25); got != 0 {
		t.Errorf("weightedIndex([0.5], 0.25) = %d, want 0 (single-element)", got)
	}
	if got := weightedIndex([]float64{0.5}, 0.75); got != 0 {
		t.Errorf("weightedIndex([0.5], 0.75) = %d, want 0 (single-element fallback)", got)
	}
	if got := weightedIndex(probs, -0.5); got != 0 {
		t.Errorf("weightedIndex(probs, -0.5) = %d, want 0 (out-of-contract negative draw)", got)
	}
	if got := weightedIndex(probs, math.NaN()); got != 3 {
		t.Errorf("weightedIndex(probs, NaN) = %d, want 3 (out-of-contract NaN draw)", got)
	}
}

func TestSimulatorConfigValidate(t *testing.T) {
	def := DefaultSimulatorConfig()
	if err := def.Validate(); err != nil {
		t.Fatalf("default config must validate, got %v", err)
	}
	var nilCfg *SimulatorConfig
	if err := nilCfg.Validate(); err == nil {
		t.Error("nil config must not validate")
	}
	var zeroCfg SimulatorConfig
	if err := zeroCfg.Validate(); err == nil {
		t.Error("zero config must not validate (MaximumInterval unset)")
	}

	bad := []struct {
		name   string
		mutate func(c *SimulatorConfig)
	}{
		{"negative DeckSize", func(c *SimulatorConfig) { c.DeckSize = -1 }},
		{"negative LearnSpan", func(c *SimulatorConfig) { c.LearnSpan = -1 }},
		{"negative LearnLimit", func(c *SimulatorConfig) { c.LearnLimit = -1 }},
		{"negative ReviewLimit", func(c *SimulatorConfig) { c.ReviewLimit = -1 }},
		{"negative SuspendAfterLapses", func(c *SimulatorConfig) { c.SuspendAfterLapses = -1 }},
		{"MaximumInterval zero", func(c *SimulatorConfig) { c.MaximumInterval = 0 }},
		{"MaximumInterval above core bound", func(c *SimulatorConfig) { c.MaximumInterval = 36500.001 }},
		{"MaximumInterval NaN", func(c *SimulatorConfig) { c.MaximumInterval = math.NaN() }},
		{"negative MaxCostPerDay", func(c *SimulatorConfig) { c.MaxCostPerDay = -1 }},
		{"negative first probability", func(c *SimulatorConfig) { c.FirstRatingProb[0] = -0.1 }},
		{"first probabilities do not sum to 1", func(c *SimulatorConfig) { c.FirstRatingProb[0] = 0.1 }},
		{"transition row does not sum to 1", func(c *SimulatorConfig) { c.LearningStepTransitions[1][0] = 0.9 }},
		{"step count above table rows", func(c *SimulatorConfig) { c.LearningStepCount = 4 }},
		{"negative step count", func(c *SimulatorConfig) { c.RelearningStepCount = -1 }},
		{"negative state rating cost", func(c *SimulatorConfig) { c.StateRatingCosts[2][3] = -1 }},
		{"NaN MaxCostPerDay", func(c *SimulatorConfig) { c.MaxCostPerDay = math.NaN() }},
		{"Inf MaxCostPerDay", func(c *SimulatorConfig) { c.MaxCostPerDay = math.Inf(1) }},
		{"NaN state rating cost", func(c *SimulatorConfig) { c.StateRatingCosts[0][0] = math.NaN() }},
		{"Inf state rating cost", func(c *SimulatorConfig) { c.StateRatingCosts[0][0] = math.Inf(1) }},
		{"NaN first probability", func(c *SimulatorConfig) { c.FirstRatingProb[1] = math.NaN() }},
		{"compensated negative first probability", func(c *SimulatorConfig) {
			c.FirstRatingProb[0] = -0.1
			c.FirstRatingProb[1] = 0.434
		}},
		{"negative review probability", func(c *SimulatorConfig) { c.ReviewRatingProb[0] = -0.1 }},
		{"NaN review probability", func(c *SimulatorConfig) { c.ReviewRatingProb[1] = math.NaN() }},
		{"Inf review probability", func(c *SimulatorConfig) { c.ReviewRatingProb[0] = math.Inf(1) }},
		{"relearning row does not sum to 1", func(c *SimulatorConfig) { c.RelearningStepTransitions[0][0] = 0.9 }},
		{"learning row 2 does not sum to 1", func(c *SimulatorConfig) { c.LearningStepTransitions[2][0] = 0.9 }},
		{"relearning row 1 does not sum to 1", func(c *SimulatorConfig) { c.RelearningStepTransitions[1][0] = 0.9 }},
		{"relearning row 2 does not sum to 1", func(c *SimulatorConfig) { c.RelearningStepTransitions[2][0] = 0.9 }},
		{"negative MaximumInterval", func(c *SimulatorConfig) { c.MaximumInterval = -1 }},
		{"first probabilities just outside tolerance", func(c *SimulatorConfig) { c.FirstRatingProb[0] += 0.002 }},
	}
	for _, tc := range bad {
		cfg := DefaultSimulatorConfig()
		tc.mutate(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want error", tc.name)
		}
	}

	validEdges := []struct {
		name   string
		mutate func(c *SimulatorConfig)
	}{
		{"learning step count 0", func(c *SimulatorConfig) { c.LearningStepCount = 0 }},
		{"learning step count 3", func(c *SimulatorConfig) { c.LearningStepCount = 3 }},
		{"relearning step count 3", func(c *SimulatorConfig) { c.RelearningStepCount = 3 }},
		{"zero MaxCostPerDay", func(c *SimulatorConfig) { c.MaxCostPerDay = 0 }},
		{"zero state rating cost", func(c *SimulatorConfig) { c.StateRatingCosts[1][1] = 0 }},
		{"zero first probability keeps sum", func(c *SimulatorConfig) {
			c.FirstRatingProb[0] = 0
			c.FirstRatingProb[2] = 0.735
		}},
		{"first probabilities just inside tolerance", func(c *SimulatorConfig) { c.FirstRatingProb[0] += 0.0005 }},
		{"review probabilities sum != 1 (no sum constraint)", func(c *SimulatorConfig) {
			c.ReviewRatingProb = [3]float64{0.1, 0.1, 0.1}
		}},
	}
	for _, tc := range validEdges {
		cfg := DefaultSimulatorConfig()
		tc.mutate(&cfg)
		if err := cfg.Validate(); err != nil {
			t.Errorf("%s: Validate() = %v, want nil", tc.name, err)
		}
	}

	over := DefaultSimulatorConfig()
	over.MaximumInterval = 36500.001
	var ferr *fsrs.Error
	if err := over.Validate(); !errors.As(err, &ferr) || ferr.Code != fsrs.ErrCodeInvalidMaxInterval {
		t.Errorf("MaximumInterval error code = %v, want ErrCodeInvalidMaxInterval", err)
	}
	if err := nilCfg.Validate(); !errors.As(err, &ferr) || ferr.Code != fsrs.ErrCodeInvalidInput {
		t.Errorf("nil config error code = %v, want ErrCodeInvalidInput", err)
	}
}

func TestResultTypesZeroValues(t *testing.T) {
	result := SimulationResult{
		MemorizedCntPerDay:  []float64{1.5},
		ReviewCntPerDay:     []uint64{7},
		LearnCntPerDay:      []uint64{3},
		CostPerDay:          []float64{42},
		CorrectCntPerDay:    []uint64{5},
		IntroducedCntPerDay: []uint64{2},
		Cards:               []Card{{ID: -1}},
	}
	if result.MemorizedCntPerDay[0] != 1.5 || result.ReviewCntPerDay[0] != 7 || result.LearnCntPerDay[0] != 3 ||
		result.CostPerDay[0] != 42 || result.CorrectCntPerDay[0] != 5 || result.IntroducedCntPerDay[0] != 2 ||
		result.Cards[0].ID != -1 {
		t.Errorf("SimulationResult field round-trip mismatch: %+v", result)
	}
	summary := SimulationSummaryResult{Memorized: 9, ReviewCount: 7, LearnCount: 3, Cost: 42, Cards: result.Cards}
	if summary.Memorized != 9 || summary.ReviewCount != 7 || summary.LearnCount != 3 || summary.Cost != 42 || len(summary.Cards) != 1 {
		t.Errorf("SimulationSummaryResult field round-trip mismatch: %+v", summary)
	}
	bucketCfg := IntervalBucketConfig{LogStabilityStep: 0.5, DesiredRetentionStep: 0.05}
	bucketSummary := IntervalBucketSummary{
		Config: bucketCfg, UniqueKeys: 4, EstimatedHits: 3, EstimatedHitRate: 0.75,
		ConflictingKeys: 1, EstimatedIntervalMisses: 2, EstimatedIntervalMissRate: 0.25,
	}
	stats := IntervalBucketStats{
		TotalScheduledIntervals: 10, ExactUniqueKeys: 8, ExactEstimatedHits: 6,
		ExactEstimatedHitRate: 0.6, BucketSummaries: []IntervalBucketSummary{bucketSummary},
	}
	if stats.BucketSummaries[0].UniqueKeys != 4 || stats.TotalScheduledIntervals != 10 || stats.ExactUniqueKeys != 8 {
		t.Errorf("interval bucket field round-trip mismatch: %+v", stats)
	}
	if bucketSummary.EstimatedHits != 3 || bucketSummary.EstimatedHitRate != 0.75 ||
		bucketSummary.ConflictingKeys != 1 || bucketSummary.EstimatedIntervalMisses != 2 ||
		bucketSummary.EstimatedIntervalMissRate != 0.25 || bucketSummary.Config != bucketCfg ||
		stats.ExactEstimatedHits != 6 || stats.ExactEstimatedHitRate != 0.6 {
		t.Errorf("interval bucket assigned fields mismatch: %+v / %+v", bucketSummary, stats)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	for _, key := range []string{`"MemorizedCntPerDay"`, `"ReviewCntPerDay"`, `"LearnCntPerDay"`, `"CostPerDay"`, `"CorrectCntPerDay"`, `"IntroducedCntPerDay"`, `"Cards"`} {
		if !strings.Contains(string(encoded), key) {
			t.Errorf("marshaled SimulationResult missing key %s: %s", key, encoded)
		}
	}
	encodedSummary, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	for _, key := range []string{`"Memorized"`, `"ReviewCount"`, `"LearnCount"`, `"Cost"`, `"Cards"`} {
		if !strings.Contains(string(encodedSummary), key) {
			t.Errorf("marshaled SimulationSummaryResult missing key %s: %s", key, encodedSummary)
		}
	}
	encodedStats, err := json.Marshal(stats)
	if err != nil {
		t.Fatalf("marshal stats: %v", err)
	}
	for _, key := range []string{`"TotalScheduledIntervals"`, `"ExactUniqueKeys"`, `"ExactEstimatedHits"`, `"ExactEstimatedHitRate"`, `"EstimatedIntervalMissRate"`, `"BucketSummaries"`, `"LogStabilityStep"`, `"DesiredRetentionStep"`, `"EstimatedHitRate"`, `"ConflictingKeys"`} {
		if !strings.Contains(string(encodedStats), key) {
			t.Errorf("marshaled IntervalBucketStats missing key %s: %s", key, encodedStats)
		}
	}
	var zero SimulationResult
	if len(zero.Cards) != 0 || len(zero.CostPerDay) != 0 {
		t.Errorf("zero SimulationResult must have empty series: %+v", zero)
	}
}

func TestCardScheduledDue(t *testing.T) {
	card := Card{State: fsrs.New, LastDate: 10.5, Interval: 3.25}
	if got := card.ScheduledDue(); got != 13.75 {
		t.Errorf("ScheduledDue() = %v, want 13.75", got)
	}
	var fresh Card
	if fresh.State != fsrs.New {
		t.Errorf("zero Card State = %v, want fsrs.New", fresh.State)
	}
	if fresh.ScheduledDue() != 0 {
		t.Errorf("zero Card ScheduledDue() = %v, want 0", fresh.ScheduledDue())
	}
}
