package fsrs

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestValidateRequestRetention(t *testing.T) {
	tests := []struct {
		name  string
		value float64
		ok    bool
	}{
		{"valid 0.9", 0.9, true},
		{"valid 0.5", 0.5, true},
		{"valid 1.0", 1.0, true},
		{"valid 0.01", 0.01, true},
		{"zero", 0, false},
		{"negative", -0.5, false},
		{"above 1", 1.5, false},
		{"NaN", math.NaN(), false},
		{"Inf", math.Inf(1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := DefaultSchedulerConfig()
			p.RequestRetention = tt.value
			err := p.Validate()
			if (err == nil) != tt.ok {
				t.Errorf("RequestRetention=%v: expected ok=%v, got err=%v", tt.value, tt.ok, err)
			}
		})
	}
}

func TestValidateMaximumInterval(t *testing.T) {
	tests := []struct {
		name  string
		value float64
		ok    bool
	}{
		{"valid 36500", 36500, true},
		{"valid 1", 1, true},
		{"zero", 0, false},
		{"negative", -10, false},
		{"above max", 36501, false},
		{"NaN", math.NaN(), false},
		{"Inf", math.Inf(1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := DefaultSchedulerConfig()
			p.MaximumInterval = tt.value
			err := p.Validate()
			if (err == nil) != tt.ok {
				t.Errorf("MaximumInterval=%v: expected ok=%v, got err=%v", tt.value, tt.ok, err)
			}
		})
	}
}

func TestValidateLearningSteps(t *testing.T) {
	tests := []struct {
		name  string
		value []float64
		ok    bool
	}{
		{"valid default", []float64{1, 10}, true},
		{"valid empty", []float64{}, true},
		{"valid zero step", []float64{0}, true},
		{"negative step", []float64{-1}, false},
		{"NaN step", []float64{math.NaN()}, false},
		{"Inf step", []float64{math.Inf(1)}, false},
		{"mixed valid and invalid", []float64{1, -5}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := DefaultSchedulerConfig()
			p.LearningSteps = tt.value
			err := p.Validate()
			if (err == nil) != tt.ok {
				t.Errorf("LearningSteps=%v: expected ok=%v, got err=%v", tt.value, tt.ok, err)
			}
		})
	}
}

func TestValidateRelearningSteps(t *testing.T) {
	tests := []struct {
		name  string
		value []float64
		ok    bool
	}{
		{"valid default", []float64{10}, true},
		{"valid empty", []float64{}, true},
		{"valid zero step", []float64{0}, true},
		{"negative step", []float64{-5}, false},
		{"NaN step", []float64{math.NaN()}, false},
		{"Inf step", []float64{math.Inf(1)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := DefaultSchedulerConfig()
			p.RelearningSteps = tt.value
			err := p.Validate()
			if (err == nil) != tt.ok {
				t.Errorf("RelearningSteps=%v: expected ok=%v, got err=%v", tt.value, tt.ok, err)
			}
		})
	}
}

func TestNewSchedulerErrors(t *testing.T) {
	model := newFSRS6(t, defaultParams())
	twoSteps := DefaultFSRS6Config()
	twoSteps.NumRelearningSteps = 2
	twoStepModel, err := NewFSRS6(twoSteps)
	if err != nil {
		t.Fatal(err)
	}
	with := func(edit func(*SchedulerConfig)) SchedulerConfig {
		config := DefaultSchedulerConfig()
		edit(&config)
		return config
	}
	for _, tc := range []struct {
		name   string
		model  Model
		config SchedulerConfig
		code   ErrorCode
	}{
		{"no model", nil, DefaultSchedulerConfig(), ErrCodeInvalidInput},
		{"nil FSRS-6", (*FSRS6)(nil), DefaultSchedulerConfig(), ErrCodeInvalidInput},
		{"zero FSRS-6", &FSRS6{}, DefaultSchedulerConfig(), ErrCodeInvalidInput},
		{"zero config", model, SchedulerConfig{}, ErrCodeInvalidRetention},
		{"interval", model, with(func(c *SchedulerConfig) { c.MaximumInterval = -1 }), ErrCodeInvalidMaxInterval},
		{"learning steps", model, with(func(c *SchedulerConfig) { c.LearningSteps = []float64{-1} }), ErrCodeInvalidSteps},
		{"more steps than the model", model, with(func(c *SchedulerConfig) { c.RelearningSteps = []float64{10, 20} }), ErrCodeInvalidSteps},
		{"fewer steps than the model", twoStepModel, DefaultSchedulerConfig(), ErrCodeInvalidSteps},
		{"no steps for a model with two", twoStepModel, with(func(c *SchedulerConfig) { c.RelearningSteps = nil }), ErrCodeInvalidSteps},
	} {
		if s, err := NewScheduler(tc.model, tc.config); s != nil || errorCode(err) != tc.code {
			t.Errorf("%s: NewScheduler() = %v, %v, want code %v", tc.name, s, err, tc.code)
		}
	}

	// No step and one step have the same weight limits, so they can be mixed.
	if _, err := NewScheduler(model, with(func(c *SchedulerConfig) { c.RelearningSteps = nil })); err != nil {
		t.Errorf("no steps for a model with one: error = %v", err)
	}
	if _, err := NewScheduler(twoStepModel, with(func(c *SchedulerConfig) { c.RelearningSteps = []float64{10, 20} })); err != nil {
		t.Errorf("two steps for a model with two: error = %v", err)
	}
}

func TestSchedulerIsImmutable(t *testing.T) {
	config := DefaultSchedulerConfig()
	s, err := NewScheduler(newFSRS6(t, defaultParams()), config)
	if err != nil {
		t.Fatal(err)
	}
	config.LearningSteps[0], config.RelearningSteps[0] = 500, 500
	copied := s.Config()
	copied.LearningSteps[0], copied.RelearningSteps[0] = 600, 600
	copied.RequestRetention = 0.5
	if got := s.Config(); !reflect.DeepEqual(got, DefaultSchedulerConfig()) {
		t.Errorf("Config() = %+v, want the defaults", got)
	}
}

// Schedulers with different policies can share a model, also concurrently.
func TestSchedulersShareAModel(t *testing.T) {
	model := newFSRS6(t, defaultParams())
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	card := Card{State: Review, Stability: 30, Difficulty: 5, Reps: 4, LastReview: now.AddDate(0, 0, -30)}
	var wg sync.WaitGroup
	days := make([]uint64, 3)
	for i, retention := range []float64{0.95, 0.9, 0.8} {
		config := DefaultSchedulerConfig()
		config.RequestRetention = retention
		s, err := NewScheduler(model, config)
		if err != nil {
			t.Fatal(err)
		}
		if s.Model() != Model(model) {
			t.Error("Model() is not the given model")
		}
		wg.Go(func() {
			info, err := s.Next(card, now, Good)
			if err != nil {
				t.Error(err)
			}
			want := model.Step(&MemoryState{Stability: 30, Difficulty: 5}, 30, Good)
			if got := memoryOf(&info.Card); got != want {
				t.Errorf("retention %v: memory = %+v, want %+v", retention, got, want)
			}
			days[i] = info.Card.ScheduledDays
		})
	}
	wg.Wait()
	if days[0] >= days[1] || days[1] >= days[2] {
		t.Errorf("intervals = %v, want them longer for lower retentions", days)
	}
}

// Applications that store the JSON of a v4 Parameters value keep their weights
// and settings.
func TestDecodeV4Parameters(t *testing.T) {
	weights := DefaultFSRS6Weights()
	weights[0], weights[20] = 0.5, 0.3
	encoded, err := json.Marshal(map[string]any{
		"RequestRetention": 0.85, "MaximumInterval": 365, "Weights": weights, "Decay": -0.3, "Factor": 0.42,
		"EnableShortTerm": false, "EnableFuzz": true, "LearningSteps": []float64{5}, "RelearningSteps": []float64{15},
	})
	if err != nil {
		t.Fatal(err)
	}
	var modelConfig FSRS6Config
	var config SchedulerConfig
	if err := errors.Join(json.Unmarshal(encoded, &modelConfig), json.Unmarshal(encoded, &config)); err != nil {
		t.Fatal(err)
	}
	if want := (FSRS6Config{Weights: weights}); modelConfig != want {
		t.Errorf("model config = %+v, want %+v", modelConfig, want)
	}
	if want := (SchedulerConfig{RequestRetention: 0.85, MaximumInterval: 365, EnableFuzz: true, LearningSteps: []float64{5}, RelearningSteps: []float64{15}}); !reflect.DeepEqual(config, want) {
		t.Errorf("scheduler config = %+v, want %+v", config, want)
	}
	model, err := NewFSRS6(modelConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewScheduler(model, config); err != nil {
		t.Error(err)
	}
}

func TestConfigJSONRoundTrip(t *testing.T) {
	modelConfig, config := DefaultFSRS6Config(), DefaultSchedulerConfig()
	encodedModel, modelErr := json.Marshal(modelConfig)
	encoded, err := json.Marshal(config)
	if err := errors.Join(modelErr, err); err != nil {
		t.Fatal(err)
	}
	var gotModel FSRS6Config
	var got SchedulerConfig
	if err := errors.Join(json.Unmarshal(encodedModel, &gotModel), json.Unmarshal(encoded, &got)); err != nil {
		t.Fatal(err)
	}
	if gotModel != modelConfig || !reflect.DeepEqual(got, config) {
		t.Errorf("got %+v and %+v, want %+v and %+v", gotModel, got, modelConfig, config)
	}
}

// A card imported without its last review counts as reviewed today.
func TestNextWithoutLastReview(t *testing.T) {
	s := newScheduler(t, defaultParams())
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	card := Card{State: Review, Stability: 10, Difficulty: 5}
	got, err := s.Next(card, now, Good)
	if err != nil {
		t.Fatal(err)
	}
	card.LastReview = now
	want, err := s.Next(card, now, Good)
	if err != nil {
		t.Fatal(err)
	}
	if memoryOf(&got.Card) != memoryOf(&want.Card) {
		t.Errorf("memory = %+v, want %+v", memoryOf(&got.Card), memoryOf(&want.Card))
	}
}

func TestLongTermNewCardLogHasNoScheduledDays(t *testing.T) {
	p := defaultParams()
	p.EnableShortTerm = false
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	card := NewCard(now)
	card.ScheduledDays = 5
	info, err := newScheduler(t, p).Next(card, now, Good)
	if err != nil {
		t.Fatal(err)
	}
	if info.ReviewLog.ScheduledDays != 0 {
		t.Errorf("ScheduledDays in the log = %d, want 0", info.ReviewLog.ScheduledDays)
	}
}
