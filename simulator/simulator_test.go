package simulator

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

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
	if cfg.LearnLimit != math.MaxInt32 || cfg.ReviewLimit != math.MaxInt32 {
		t.Errorf("LearnLimit/ReviewLimit = %d/%d, want math.MaxInt32 (unlimited)", cfg.LearnLimit, cfg.ReviewLimit)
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

// assertJSONKeys checks the exact key set of a marshaled struct and that each
// field is written under its own name, so swapped tags fail too.
func assertJSONKeys(t *testing.T, value any, want ...string) {
	t.Helper()
	for _, field := range reflect.VisibleFields(reflect.TypeOf(value)) {
		if tag := field.Tag.Get("json"); tag != field.Name {
			t.Errorf("%T.%s has json tag %q, want %q", value, field.Name, tag, field.Name)
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal %T: %v", value, err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("unmarshal %T: %v", value, err)
	}
	for _, key := range want {
		if _, ok := got[key]; !ok {
			t.Errorf("marshaled %T missing key %q: %s", value, key, encoded)
		}
	}
	if len(got) != len(want) {
		t.Errorf("marshaled %T has %d keys, want %d: %s", value, len(got), len(want), encoded)
	}
}

func TestConfigJSONKeys(t *testing.T) {
	assertJSONKeys(t, Config{},
		"DeckSize", "LearnSpan", "MaxCostPerDay", "MaximumInterval",
		"FirstRatingProb", "ReviewRatingProb", "LearnLimit", "ReviewLimit",
		"NewCardsIgnoreReviewLimit", "SuspendAfterLapses",
		"LearningStepTransitions", "RelearningStepTransitions",
		"StateRatingCosts", "LearningStepCount", "RelearningStepCount",
	)
}

func TestUncappedCostConfigJSONRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxCostPerDay = math.MaxFloat64
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	var got Config
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if got != cfg {
		t.Errorf("config round trip = %+v, want %+v", got, cfg)
	}
}

// JavaScript stores numbers as float64, so a config that went through a web UI
// must come back unchanged.
func TestDefaultConfigSurvivesJavaScript(t *testing.T) {
	cfg := DefaultConfig()
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	var js map[string]any
	if err := json.Unmarshal(encoded, &js); err != nil {
		t.Fatalf("decode as JavaScript would: %v", err)
	}
	if encoded, err = json.Marshal(js); err != nil {
		t.Fatalf("encode as JavaScript would: %v", err)
	}
	var got Config
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if got != cfg {
		t.Errorf("config round trip = %+v, want %+v", got, cfg)
	}
}

func TestCardJSONKeys(t *testing.T) {
	assertJSONKeys(t, Card{},
		"ID", "State", "Stability", "Difficulty", "LastDate", "Due",
		"Interval", "Reps", "Lapses",
	)
}

// Zero values are marshaled so that an omitempty tag also fails.
func TestResultJSONKeys(t *testing.T) {
	assertJSONKeys(t, Result{},
		"MemorizedCountPerDay", "ReviewCountPerDay", "LearnCountPerDay",
		"CostPerDay", "CorrectCountPerDay", "IntroducedCountPerDay", "Cards",
	)
	assertJSONKeys(t, SummaryResult{},
		"Memorized", "ReviewCount", "LearnCount", "Cost", "Cards",
	)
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
	// Weights are relative: a row summing to slightly under 1 must not hand
	// the remainder to the last index, least of all one with zero weight.
	if got := weightedIndex([]float64{0.5, 0.4995, 0}, 0.9999); got != 1 {
		t.Errorf("weightedIndex(zero-weight tail, 0.9999) = %d, want 1", got)
	}
	if got := weightedIndex([]float64{0.5, 0.4995, 0}, 1); got != 1 {
		t.Errorf("weightedIndex(zero-weight tail, 1) = %d, want 1", got)
	}
	var counts [3]int
	for i := range 300 {
		counts[weightedIndex([]float64{0.1, 0.1, 0.1}, (float64(i)+0.5)/300)]++
	}
	if counts != [3]int{100, 100, 100} {
		t.Errorf("equal weights drew %v, want 100 each", counts)
	}
	if got := weightedIndex([]float64{0, 0}, 0.5); got != -1 {
		t.Errorf("weightedIndex(all zero, 0.5) = %d, want -1", got)
	}
	// Validate rejects negative weights; they must still never be selected.
	for _, tc := range []struct {
		weights []float64
		draw    float64
		want    int
	}{
		{[]float64{-2, -2}, 0.999, -1},
		{[]float64{-2, -2, 1}, 0, 2},
		{[]float64{-2, -2, 1}, 1, 2},
		{[]float64{1, -2, 1}, 0.25, 0},
		{[]float64{1, -2, 1}, 0.75, 2},
		{[]float64{1, -2, 1, 1}, 0.5, 2},
		{[]float64{0, 1}, 0, 1},
		{[]float64{0, 1}, -0.5, 1},
	} {
		if got := weightedIndex(tc.weights, tc.draw); got != tc.want {
			t.Errorf("weightedIndex(%v, %v) = %d, want %d", tc.weights, tc.draw, got, tc.want)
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

func TestConfigValidate(t *testing.T) {
	def := DefaultConfig()
	if err := def.Validate(); err != nil {
		t.Fatalf("default config must validate, got %v", err)
	}
	var nilCfg *Config
	if err := nilCfg.Validate(); err == nil {
		t.Error("nil config must not validate")
	}
	var zeroCfg Config
	if err := zeroCfg.Validate(); err == nil {
		t.Error("zero config must not validate (MaximumInterval unset)")
	}

	bad := []struct {
		name   string
		field  string
		mutate func(c *Config)
	}{
		{"zero DeckSize", "DeckSize", func(c *Config) { c.DeckSize = 0 }},
		{"negative DeckSize", "DeckSize", func(c *Config) { c.DeckSize = -1 }},
		{"negative LearnSpan", "LearnSpan", func(c *Config) { c.LearnSpan = -1 }},
		{"negative LearnLimit", "LearnLimit", func(c *Config) { c.LearnLimit = -1 }},
		{"negative ReviewLimit", "ReviewLimit", func(c *Config) { c.ReviewLimit = -1 }},
		{"negative SuspendAfterLapses", "SuspendAfterLapses", func(c *Config) { c.SuspendAfterLapses = -1 }},
		{"MaximumInterval zero", "MaximumInterval", func(c *Config) { c.MaximumInterval = 0 }},
		{"MaximumInterval below one day", "MaximumInterval", func(c *Config) { c.MaximumInterval = 0.999 }},
		{"MaximumInterval above core bound", "MaximumInterval", func(c *Config) { c.MaximumInterval = 36500.001 }},
		{"MaximumInterval NaN", "MaximumInterval", func(c *Config) { c.MaximumInterval = math.NaN() }},
		{"Inf MaximumInterval", "MaximumInterval", func(c *Config) { c.MaximumInterval = math.Inf(1) }},
		{"negative MaxCostPerDay", "MaxCostPerDay", func(c *Config) { c.MaxCostPerDay = -1 }},
		{"negative first probability", "FirstRatingProb[0]", func(c *Config) { c.FirstRatingProb[0] = -0.1 }},
		{"first probabilities do not sum to 1", "FirstRatingProb", func(c *Config) { c.FirstRatingProb[0] = 0.1 }},
		{"learning row 0 does not sum to 1", "LearningStepTransitions[0]", func(c *Config) { c.LearningStepTransitions[0][0] = 0.9 }},
		{"learning row 1 does not sum to 1", "LearningStepTransitions[1]", func(c *Config) { c.LearningStepTransitions[1][0] = 0.9 }},
		{"negative learning step count", "LearningStepCount", func(c *Config) { c.LearningStepCount = -1 }},
		{"negative relearning step count", "RelearningStepCount", func(c *Config) { c.RelearningStepCount = -1 }},
		{"negative state rating cost", "StateRatingCosts[2][3]", func(c *Config) { c.StateRatingCosts[2][3] = -1 }},
		{"negative review-state rating cost", "StateRatingCosts[1][0]", func(c *Config) { c.StateRatingCosts[1][0] = -1 }},
		{"NaN MaxCostPerDay", "MaxCostPerDay", func(c *Config) { c.MaxCostPerDay = math.NaN() }},
		{"-Inf MaxCostPerDay", "MaxCostPerDay", func(c *Config) { c.MaxCostPerDay = math.Inf(-1) }},
		{"NaN state rating cost", "StateRatingCosts[0][0]", func(c *Config) { c.StateRatingCosts[0][0] = math.NaN() }},
		{"Inf state rating cost", "StateRatingCosts[0][0]", func(c *Config) { c.StateRatingCosts[0][0] = math.Inf(1) }},
		{"NaN first probability", "FirstRatingProb[1]", func(c *Config) { c.FirstRatingProb[1] = math.NaN() }},
		{"compensated negative first probability", "FirstRatingProb[0]", func(c *Config) {
			c.FirstRatingProb[0] = -0.1
			c.FirstRatingProb[1] = 0.434
		}},
		{"negative review probability", "ReviewRatingProb[0]", func(c *Config) { c.ReviewRatingProb[0] = -0.1 }},
		{"NaN review probability", "ReviewRatingProb[1]", func(c *Config) { c.ReviewRatingProb[1] = math.NaN() }},
		{"Inf review probability", "ReviewRatingProb[0]", func(c *Config) { c.ReviewRatingProb[0] = math.Inf(1) }},
		{"all-zero review probabilities", "ReviewRatingProb", func(c *Config) { c.ReviewRatingProb = [3]float64{} }},
		{"review probabilities do not sum to 1", "ReviewRatingProb", func(c *Config) {
			c.ReviewRatingProb = [3]float64{0.1, 0.1, 0.1}
		}},
		{"relearning row does not sum to 1", "RelearningStepTransitions[0]", func(c *Config) { c.RelearningStepTransitions[0][0] = 0.9 }},
		{"learning row 2 does not sum to 1", "LearningStepTransitions[2]", func(c *Config) { c.LearningStepTransitions[2][0] = 0.9 }},
		{"relearning row 1 does not sum to 1", "RelearningStepTransitions[1]", func(c *Config) { c.RelearningStepTransitions[1][0] = 0.9 }},
		{"relearning row 2 does not sum to 1", "RelearningStepTransitions[2]", func(c *Config) { c.RelearningStepTransitions[2][0] = 0.9 }},
		{"negative MaximumInterval", "MaximumInterval", func(c *Config) { c.MaximumInterval = -1 }},
		{"first probabilities just above tolerance", "FirstRatingProb", func(c *Config) { c.FirstRatingProb[0] += 0.00101 }},
		{"first probabilities just below tolerance", "FirstRatingProb", func(c *Config) { c.FirstRatingProb[0] -= 0.00101 }},
	}
	for _, tc := range bad {
		cfg := DefaultConfig()
		tc.mutate(&cfg)
		wantCode := fsrs.ErrCodeInvalidInput
		if tc.field == "MaximumInterval" {
			wantCode = fsrs.ErrCodeInvalidMaxInterval
		}
		var ferr *fsrs.Error
		if err := cfg.Validate(); !errors.As(err, &ferr) || ferr.Code != wantCode {
			t.Errorf("%s: Validate() = %v, want fsrs.Error code %v", tc.name, err, wantCode)
		} else if !strings.Contains(ferr.Message, "Config."+tc.field+": ") {
			t.Errorf("%s: message %q does not name field %s", tc.name, ferr.Message, tc.field)
		}
	}

	validEdges := []struct {
		name   string
		mutate func(c *Config)
	}{
		{"single-card deck", func(c *Config) { c.DeckSize = 1 }},
		{"learning step count 0", func(c *Config) { c.LearningStepCount = 0 }},
		{"relearning step count 0", func(c *Config) { c.RelearningStepCount = 0 }},
		{"learning step count above table rows", func(c *Config) { c.LearningStepCount = 4 }},
		{"relearning step count above table rows", func(c *Config) { c.RelearningStepCount = 4 }},
		{"zero LearnSpan", func(c *Config) { c.LearnSpan = 0 }},
		{"zero LearnLimit (no new cards)", func(c *Config) { c.LearnLimit = 0 }},
		{"zero ReviewLimit (no reviews)", func(c *Config) { c.ReviewLimit = 0 }},
		{"MaximumInterval of one day", func(c *Config) { c.MaximumInterval = 1 }},
		{"infinite MaxCostPerDay (no cap)", func(c *Config) { c.MaxCostPerDay = math.Inf(1) }},
		{"zero MaxCostPerDay", func(c *Config) { c.MaxCostPerDay = 0 }},
		{"zero state rating cost", func(c *Config) { c.StateRatingCosts[1][1] = 0 }},
		{"zero first probability keeps sum", func(c *Config) {
			c.FirstRatingProb[0] = 0
			c.FirstRatingProb[2] = 0.735
		}},
		{"first probabilities high but within tolerance", func(c *Config) { c.FirstRatingProb[0] += 0.00099 }},
		{"first probabilities low but within tolerance", func(c *Config) { c.FirstRatingProb[0] -= 0.00099 }},
		{"zero review probability keeps sum", func(c *Config) {
			c.ReviewRatingProb = [3]float64{0, 1, 0}
		}},
	}
	for _, tc := range validEdges {
		cfg := DefaultConfig()
		tc.mutate(&cfg)
		if err := cfg.Validate(); err != nil {
			t.Errorf("%s: Validate() = %v, want nil", tc.name, err)
		}
	}

	var ferr *fsrs.Error
	if err := nilCfg.Validate(); !errors.As(err, &ferr) || ferr.Code != fsrs.ErrCodeInvalidInput {
		t.Errorf("nil config error code = %v, want ErrCodeInvalidInput", err)
	}
}

// Every field holds a distinct value, so a value under the wrong key fails.
func TestResultJSONValues(t *testing.T) {
	cards := []Card{{ID: "card-1", State: fsrs.Review, Stability: 2.5, Difficulty: 3.5, LastDate: 4.5, Due: 5.5, Interval: 6.5, Reps: 7, Lapses: 8}}
	const cardsJSON = `[{"ID":"card-1","State":2,"Stability":2.5,"Difficulty":3.5,"LastDate":4.5,"Due":5.5,"Interval":6.5,"Reps":7,"Lapses":8}]`
	for _, tc := range []struct {
		value any
		want  string
	}{
		{
			Result{
				MemorizedCountPerDay:  []float64{1.5},
				ReviewCountPerDay:     []uint64{2},
				LearnCountPerDay:      []uint64{3},
				CostPerDay:            []float64{4.5},
				CorrectCountPerDay:    []uint64{5},
				IntroducedCountPerDay: []uint64{6},
				Cards:                 cards,
			},
			`{"MemorizedCountPerDay":[1.5],"ReviewCountPerDay":[2],"LearnCountPerDay":[3],"CostPerDay":[4.5],"CorrectCountPerDay":[5],"IntroducedCountPerDay":[6],"Cards":` + cardsJSON + `}`,
		},
		{
			SummaryResult{Memorized: 1.5, ReviewCount: 2, LearnCount: 3, Cost: 4.5, Cards: cards},
			`{"Memorized":1.5,"ReviewCount":2,"LearnCount":3,"Cost":4.5,"Cards":` + cardsJSON + `}`,
		},
	} {
		encoded, err := json.Marshal(tc.value)
		if err != nil {
			t.Fatalf("marshal %T: %v", tc.value, err)
		}
		if string(encoded) != tc.want {
			t.Errorf("marshaled %T = %s, want %s", tc.value, encoded, tc.want)
		}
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
