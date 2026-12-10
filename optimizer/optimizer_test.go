package optimizer

import (
	"math"
	"testing"
)

func approxEqual(a, b, tolerance float64) bool {
	return math.Abs(a-b) < tolerance
}

func TestFSRSItem(t *testing.T) {
	item := FSRSItem{
		Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 3, DeltaT: 3},
			{Rating: 2, DeltaT: 7},
		},
	}

	t.Run("History", func(t *testing.T) {
		history := item.History()
		want := []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 3}}
		if len(history) != len(want) {
			t.Fatalf("Expected history length %d, got %d", len(want), len(history))
		}
		for i := range want {
			if history[i] != want[i] {
				t.Errorf("history[%d] = %+v, want %+v", i, history[i], want[i])
			}
		}
	})

	t.Run("Current", func(t *testing.T) {
		current := item.Current()
		if current == nil {
			t.Fatal("Expected current to not be nil")
		}
		if current.Rating != 2 || current.DeltaT != 7 {
			t.Errorf("Expected Rating=2, DeltaT=7, got Rating=%d, DeltaT=%d", current.Rating, current.DeltaT)
		}
	})

	t.Run("LongTermReviewCount", func(t *testing.T) {
		count := item.LongTermReviewCount()
		if count != 3 {
			t.Errorf("Expected 3 long-term reviews, got %d", count)
		}
	})

	t.Run("FirstLongTermReview", func(t *testing.T) {
		first := item.FirstLongTermReview()
		if first == nil {
			t.Fatal("Expected first long-term review to not be nil")
		}
		if first.DeltaT != 1 {
			t.Errorf("Expected DeltaT=1, got %d", first.DeltaT)
		}
	})

	t.Run("EmptyAndSingle", func(t *testing.T) {
		empty := FSRSItem{}
		if empty.Current() != nil {
			t.Errorf("empty Current = %+v, want nil", empty.Current())
		}
		if empty.History() != nil {
			t.Errorf("empty History = %v, want nil", empty.History())
		}

		single := FSRSItem{Reviews: []FSRSReview{{Rating: 4, DeltaT: 3}}}
		if single.History() != nil {
			t.Errorf("single History = %v, want nil", single.History())
		}
		if current := single.Current(); current == nil || current.Rating != 4 || current.DeltaT != 3 {
			t.Errorf("single Current = %+v, want rating 4 delta 3", current)
		}
		if first := single.FirstLongTermReview(); first == nil || first.DeltaT != 3 {
			t.Errorf("single FirstLongTermReview = %+v, want DeltaT 3 at index 0", first)
		}
	})
}

func TestDefaultParameters(t *testing.T) {
	if NumParams != 21 {
		t.Fatalf("NumParams = %d, want 21", NumParams)
	}
	want := [NumParams]float64{
		0.212, 1.2931, 2.3065, 8.2956,
		6.4133, 0.8334, 3.0194, 0.001,
		1.8722, 0.1666, 0.796, 1.4835,
		0.0614, 0.2629, 1.6483, 0.6014,
		1.8729, 0.5425, 0.0912, 0.0658,
		0.1542,
	}
	if defaultParameters != want {
		t.Errorf("defaultParameters = %v, want %v", defaultParameters, want)
	}
	wantStdDev := [NumParams]float64{
		6.43, 9.66, 17.58, 27.85, 0.57, 0.28, 0.6, 0.12, 0.39, 0.18,
		0.33, 0.3, 0.09, 0.16, 0.57, 0.25, 1.03, 0.31, 0.32, 0.14, 0.27,
	}
	if paramsStdDev != wantStdDev {
		t.Errorf("paramsStdDev = %v, want %v", paramsStdDev, wantStdDev)
	}
}

func TestDefaultTrainingConfig(t *testing.T) {
	want := TrainingConfig{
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
	if got := DefaultTrainingConfig(); got != want {
		t.Errorf("DefaultTrainingConfig() = %+v, want %+v", got, want)
	}
}

func TestProgressState(t *testing.T) {
	cases := []struct {
		state   ProgressState
		current int
		total   int
	}{
		{ProgressState{Epoch: 1, EpochTotal: 5, ItemsProcessed: 30, ItemsTotal: 100}, 30, 500},
		{ProgressState{Epoch: 2, EpochTotal: 5, ItemsProcessed: 10, ItemsTotal: 100}, 110, 500},
		{ProgressState{Epoch: 0, EpochTotal: 5, ItemsProcessed: 10, ItemsTotal: 100}, 0, 500},
		{ProgressState{}, 0, 0},
	}
	for _, tc := range cases {
		state := tc.state
		if got := state.Current(); got != tc.current {
			t.Errorf("%+v: Current() = %d, want %d", tc.state, got, tc.current)
		}
		if got := state.Total(); got != tc.total {
			t.Errorf("%+v: Total() = %d, want %d", tc.state, got, tc.total)
		}
	}
}

func TestRMatrixIndex(t *testing.T) {
	cases := []struct {
		name                             string
		item                             FSRSItem
		wantDelta, wantLength, wantLapse uint32
	}{
		{"empty", FSRSItem{}, 0, 0, 0},
		{"same-day current uses delta 1", FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0},
		}}, 248, 2, 0},
		{"lapses counted in history only", FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 5}, {Rating: 3, DeltaT: 10}, {Rating: 1, DeltaT: 3},
		}}, 248, 7, 2},
		{"second delta bucket", FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 4, DeltaT: 4},
		}}, 898, 4, 0},
		{"more again than good in history", FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 5}, {Rating: 1, DeltaT: 6}, {Rating: 3, DeltaT: 10}, {Rating: 1, DeltaT: 3},
		}}, 248, 7, 3},
		{"same-day again in history is not a lapse", FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 0}, {Rating: 3, DeltaT: 5}, {Rating: 3, DeltaT: 3},
		}}, 248, 4, 0},
	}
	for _, tc := range cases {
		deltaBin, lengthBin, lapseBin := tc.item.RMatrixIndex()
		if deltaBin != tc.wantDelta || lengthBin != tc.wantLength || lapseBin != tc.wantLapse {
			t.Errorf("%s: RMatrixIndex() = (%d, %d, %d), want (%d, %d, %d)",
				tc.name, deltaBin, lengthBin, lapseBin, tc.wantDelta, tc.wantLength, tc.wantLapse)
		}
	}
}
