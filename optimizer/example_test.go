package optimizer_test

import (
	"testing"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
	"github.com/open-spaced-repetition/go-fsrs/v4/optimizer"
)

func TestPublicAPICompiles(t *testing.T) {
	// Sufficient-data fixture: 500 identical-prefix items give 500
	// prepared training items, so ComputeParameters runs full training
	// instead of the insufficient-data defaults fallback.
	items := make([]optimizer.FSRSItem, 0, 500)
	for i := 0; i < 500; i++ {
		items = append(items, optimizer.FSRSItem{
			Reviews: []optimizer.FSRSReview{
				{Rating: 3, DeltaT: 0},
				{Rating: 3, DeltaT: 1},
				{Rating: 4, DeltaT: 3},
			},
		})
	}
	config := optimizer.DefaultTrainingConfig()
	result, err := optimizer.ComputeParameters(optimizer.ComputeParametersInput{
		TrainSet: items,
		Config:   &config,
	})
	if err != nil {
		t.Fatalf("ComputeParameters: %v", err)
	}
	if len(result.Parameters) != 21 {
		t.Fatalf("got %d parameters, want 21", len(result.Parameters))
	}
	if result.TrainingInfo == nil {
		t.Fatal("TrainingInfo is nil, want the full-training path")
	}
	trained := false
	defaults := fsrs.DefaultParam()
	for i, p := range result.Parameters {
		if p != defaults.W[i] {
			trained = true
		}
	}
	if !trained {
		t.Error("parameters equal defaults, want trained values")
	}
	if result.Parameters[20] == 0 {
		t.Error("W[20] = 0, want a trained non-zero value")
	}

	p := fsrs.DefaultParam()
	copy(p.W[:], result.Parameters)
	p.EnableShortTerm = config.EnableShortTerm
	scheduler := fsrs.NewFSRS(p)
	if scheduler.EnableShortTerm != config.EnableShortTerm {
		t.Errorf("scheduler.EnableShortTerm = %v, want config %v", scheduler.EnableShortTerm, config.EnableShortTerm)
	}
	for i, want := range result.Parameters {
		if scheduler.W[i] != want {
			t.Errorf("scheduler W[%d] = %v, want retained result parameter %v", i, scheduler.W[i], want)
		}
	}
}
