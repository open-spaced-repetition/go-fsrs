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

func TestPrepareTrainingData(t *testing.T) {
	items := []FSRSItem{
		// Item with 1 long-term review -> candidate for init, but the
		// small outlier group is removed by filterOutlier.
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}}},
		// Item with 2 long-term reviews -> goes to train
		{Reviews: []FSRSReview{{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 4, DeltaT: 3}}},
		// Item with 3 long-term reviews -> goes to train
		{Reviews: []FSRSReview{{Rating: 2, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 5}, {Rating: 4, DeltaT: 10}}},
	}

	initItems, trainItems := PrepareTrainingData(items)

	if len(initItems) != 0 {
		t.Errorf("Expected 0 init items after outlier filtering, got %d", len(initItems))
	}
	if len(trainItems) != 1 {
		t.Errorf("Expected 1 train item after outlier filtering, got %d", len(trainItems))
	}
}

func TestFilterOutlierUsesPerRatingTotals(t *testing.T) {
	items := make([]FSRSItem, 0, 40)
	for rating := uint32(1); rating <= 2; rating++ {
		for i := 0; i < 10; i++ {
			items = append(items, FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0},
				{Rating: 3, DeltaT: 1},
			}})
		}
		for i := 0; i < 10; i++ {
			items = append(items, FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0},
				{Rating: 3, DeltaT: 1},
				{Rating: 4, DeltaT: 3},
			}})
		}
	}

	initItems, trainItems := PrepareTrainingData(items)

	if len(initItems) != 0 {
		t.Errorf("Expected both small rating groups to be removed, got %d init items", len(initItems))
	}
	if len(trainItems) != 0 {
		t.Errorf("Expected train items in removed buckets to be filtered, got %d train items", len(trainItems))
	}
}

func TestFilterOutlierKeepsEasyLongIntervalGroup(t *testing.T) {
	items := make([]FSRSItem, 0, 60)
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 4, DeltaT: 0},
			{Rating: 3, DeltaT: 200},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 4, DeltaT: 0},
			{Rating: 3, DeltaT: 200},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)
	if len(initItems) != 30 {
		t.Errorf("Expected the Easy 200-day group to survive, got %d init items", len(initItems))
	}
	if len(trainItems) != 30 {
		t.Errorf("Expected the Easy train group to survive, got %d train items", len(trainItems))
	}

	// The same 200-day group for a non-Easy rating exceeds the 100-day limit.
	items = items[:0]
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 0},
			{Rating: 3, DeltaT: 200},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 1, DeltaT: 0},
			{Rating: 3, DeltaT: 200},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems = PrepareTrainingData(items)
	if len(initItems) != 0 {
		t.Errorf("Expected the non-Easy 200-day group to be removed, got %d init items", len(initItems))
	}
	if len(trainItems) != 0 {
		t.Errorf("Expected the removed non-Easy pair to filter train items, got %d", len(trainItems))
	}
}

func TestFilterOutlierKeepsAndRemovesMultipleGroups(t *testing.T) {
	items := make([]FSRSItem, 0, 80)
	for i := 0; i < 10; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 2},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
		}})
	}
	for i := 0; i < 10; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 2},
			{Rating: 4, DeltaT: 3},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)
	if len(initItems) != 30 {
		t.Errorf("Expected the larger 1-day group to survive, got %d init items", len(initItems))
	}
	if len(trainItems) != 30 {
		t.Errorf("Expected only the larger group's train items to survive, got %d", len(trainItems))
	}
}

func TestPrepareTrainingDataKeepsLargeInitGroup(t *testing.T) {
	items := make([]FSRSItem, 0, 60)
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
		}})
	}
	for i := 0; i < 30; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)

	if len(initItems) != 30 {
		t.Errorf("Expected the large init group to survive, got %d items", len(initItems))
	}
	if len(trainItems) != 30 {
		t.Errorf("Expected the train group to survive, got %d items", len(trainItems))
	}
}

func TestFilterOutlierSortsGroupsForRemoval(t *testing.T) {
	items := make([]FSRSItem, 0, 50)
	for i := 0; i < 15; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
		}})
	}
	for i := 0; i < 10; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 2},
		}})
	}
	for i := 0; i < 15; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
		}})
	}
	for i := 0; i < 10; i++ {
		items = append(items, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 2},
			{Rating: 4, DeltaT: 3},
		}})
	}

	initItems, trainItems := PrepareTrainingData(items)
	if len(initItems) != 15 {
		t.Errorf("got %d init items, want the 15-item 1-day group", len(initItems))
	}
	if len(trainItems) != 15 {
		t.Errorf("got %d train items, want the 15-item 1-day group", len(trainItems))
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

func TestFilterOutlierBoundaryGroups(t *testing.T) {
	addInit := func(dst []FSRSItem, rating, delta uint32, n int) []FSRSItem {
		for i := 0; i < n; i++ {
			dst = append(dst, FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
		}
		return dst
	}
	assertKept := func(name string, items []FSRSItem, want map[[2]uint32]int) {
		t.Helper()
		initItems, _ := PrepareTrainingData(items)
		got := make(map[[2]uint32]int)
		for _, item := range initItems {
			key := [2]uint32{item.Reviews[0].Rating, item.FirstLongTermReview().DeltaT}
			got[key]++
		}
		if len(got) != len(want) {
			t.Fatalf("%s: kept %v, want %v", name, got, want)
		}
		for key, wantCount := range want {
			if got[key] != wantCount {
				t.Errorf("%s: bucket %v kept %d, want %d", name, key, got[key], wantCount)
			}
		}
	}

	// Boundary group below the minimum size is removed even at the quota:
	// four 4-item groups remove 16 toward the target of 20, and the next
	// 4-item group crosses it but is too small to keep.
	var smallBoundary []FSRSItem
	for delta := uint32(10); delta <= 14; delta++ {
		smallBoundary = addInit(smallBoundary, 3, delta, 4)
	}
	smallBoundary = addInit(smallBoundary, 3, 15, 30)
	assertKept("size-4 boundary removed", smallBoundary, map[[2]uint32]int{{3, 15}: 30})

	// Boundary groups at the size and delta limits are kept; one day over
	// the limit is removed.
	var limits []FSRSItem
	limits = addInit(limits, 3, 1, 30)
	limits = addInit(limits, 3, 100, 6)
	for delta := uint32(200); delta <= 203; delta++ {
		limits = addInit(limits, 3, delta, 4)
	}
	limits = addInit(limits, 4, 1, 30)
	limits = addInit(limits, 4, 365, 6)
	limits = addInit(limits, 4, 366, 6)
	for delta := uint32(200); delta <= 203; delta++ {
		limits = addInit(limits, 4, delta, 4)
	}
	assertKept("delta limits", limits, map[[2]uint32]int{
		{3, 1}: 30, {3, 100}: 6, {4, 1}: 30, {4, 365}: 6,
	})

	// Cumulative removal exactly at the target still reaches the boundary
	// decision, which keeps a qualifying group.
	var exact []FSRSItem
	exact = addInit(exact, 2, 1, 30)
	exact = addInit(exact, 2, 50, 8)
	for delta := uint32(60); delta <= 62; delta++ {
		exact = addInit(exact, 2, delta, 4)
	}
	assertKept("exact target", exact, map[[2]uint32]int{{2, 1}: 30, {2, 50}: 8})

	// A 5-item boundary group is below the minimum size and is removed.
	var fiveBoundary []FSRSItem
	fiveBoundary = addInit(fiveBoundary, 2, 1, 30)
	fiveBoundary = addInit(fiveBoundary, 2, 50, 5)
	for delta := uint32(60); delta <= 63; delta++ {
		fiveBoundary = addInit(fiveBoundary, 2, delta, 4)
	}
	assertKept("size-5 boundary removed", fiveBoundary, map[[2]uint32]int{{2, 1}: 30})
}

func TestFilterOutlierEqualSizeTieBreak(t *testing.T) {
	var items []FSRSItem
	for _, delta := range []uint32{1, 3, 200} {
		for i := 0; i < 15; i++ {
			items = append(items, FSRSItem{Reviews: []FSRSReview{
				{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
			items = append(items, FSRSItem{Reviews: []FSRSReview{
				{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: delta}, {Rating: 3, DeltaT: 1},
			}})
		}
	}

	initItems, trainItems := PrepareTrainingData(items)
	// Equal-size buckets are visited smallest delta_t first (the reference
	// traversal): delta 1 is removed toward the quota, delta 3 is kept at
	// the boundary, and delta 200 is removed over the limit.
	for _, tc := range []struct {
		name  string
		items []FSRSItem
	}{{"init", initItems}, {"train", trainItems}} {
		if len(tc.items) != 15 {
			t.Fatalf("%s: got %d items, want the 15-item delta-3 group", tc.name, len(tc.items))
		}
		for _, item := range tc.items {
			if delta := item.FirstLongTermReview().DeltaT; delta != 3 {
				t.Fatalf("%s: kept item has delta_t %d, want only delta 3 kept", tc.name, delta)
			}
		}
	}
}

func TestFilterOutlierPerRatingTarget(t *testing.T) {
	addInit := func(dst []FSRSItem, rating, delta uint32, n int) []FSRSItem {
		for i := 0; i < n; i++ {
			dst = append(dst, FSRSItem{Reviews: []FSRSReview{
				{Rating: rating, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
		}
		return dst
	}

	var items []FSRSItem
	// Rating 3: total 300, per-rating target max(20, 15) = 20. A global
	// target of 30 would also remove the second 10-item group.
	items = addInit(items, 3, 1, 280)
	items = addInit(items, 3, 2, 10)
	items = addInit(items, 3, 3, 10)
	// Rating 4: total 500, per-rating target max(20, 25) = 25. A constant
	// target of 20 would keep the 15-item delta-2 group at the boundary.
	items = addInit(items, 4, 1, 477)
	items = addInit(items, 4, 2, 15)
	items = addInit(items, 4, 3, 4)
	items = addInit(items, 4, 4, 4)

	initItems, _ := PrepareTrainingData(items)
	got := make(map[[2]uint32]int)
	for _, item := range initItems {
		key := [2]uint32{item.Reviews[0].Rating, item.FirstLongTermReview().DeltaT}
		got[key]++
	}
	want := map[[2]uint32]int{{3, 1}: 280, {3, 3}: 10, {4, 1}: 477}
	if len(got) != len(want) {
		t.Fatalf("kept %v, want %v", got, want)
	}
	for key, wantCount := range want {
		if got[key] != wantCount {
			t.Errorf("bucket %v kept %d, want %d", key, got[key], wantCount)
		}
	}

	// Rating 2: cumulative removal of 19 stays below the target of 20, so
	// the 7-item group is removed rather than kept at the boundary. A
	// target floor of 19 would keep it.
	var cumulative []FSRSItem
	cumulative = addInit(cumulative, 2, 1, 30)
	cumulative = addInit(cumulative, 2, 50, 7)
	for delta := uint32(60); delta <= 62; delta++ {
		cumulative = addInit(cumulative, 2, delta, 4)
	}
	cumInit, _ := PrepareTrainingData(cumulative)
	cumGot := make(map[[2]uint32]int)
	for _, item := range cumInit {
		key := [2]uint32{item.Reviews[0].Rating, item.FirstLongTermReview().DeltaT}
		cumGot[key]++
	}
	if len(cumGot) != 1 || cumGot[[2]uint32{2, 1}] != 30 {
		t.Errorf("cumulative-19: kept %v, want only {2,1}:30", cumGot)
	}

	// Rating 1: total 400 crosses the total/20 (20) vs total/19 (21)
	// targets; with 20 the second 10-item group is kept at the boundary.
	var crossing []FSRSItem
	crossing = addInit(crossing, 1, 1, 370)
	crossing = addInit(crossing, 1, 2, 10)
	crossing = addInit(crossing, 1, 3, 10)
	crossing = addInit(crossing, 1, 4, 10)
	crossInit, _ := PrepareTrainingData(crossing)
	crossGot := make(map[[2]uint32]int)
	for _, item := range crossInit {
		key := [2]uint32{item.Reviews[0].Rating, item.FirstLongTermReview().DeltaT}
		crossGot[key]++
	}
	wantCross := map[[2]uint32]int{{1, 1}: 370, {1, 3}: 10, {1, 4}: 10}
	if len(crossGot) != len(wantCross) {
		t.Fatalf("target crossing: kept %v, want %v", crossGot, wantCross)
	}
	for key, wantCount := range wantCross {
		if crossGot[key] != wantCount {
			t.Errorf("target crossing: bucket %v kept %d, want %d", key, crossGot[key], wantCount)
		}
	}
}

func TestFilterOutlierFirstLongTermDelta(t *testing.T) {
	assertOnlyDelta := func(name string, items []FSRSItem, wantDelta uint32, wantCount int) {
		t.Helper()
		initItems, trainItems := PrepareTrainingData(items)
		for _, tc := range []struct {
			name  string
			items []FSRSItem
		}{{"init", initItems}, {"train", trainItems}} {
			if len(tc.items) != wantCount {
				t.Fatalf("%s %s: got %d items, want %d", name, tc.name, len(tc.items), wantCount)
			}
			for _, item := range tc.items {
				if delta := item.FirstLongTermReview().DeltaT; delta != wantDelta {
					t.Fatalf("%s %s: kept item first long-term delta_t = %d, want %d", name, tc.name, delta, wantDelta)
				}
			}
		}
	}

	// Second review is same-day; the first long-term review (delta 101)
	// is third. Bucketing by the second review (delta 0) would keep it.
	var secondSameDay []FSRSItem
	for delta := uint32(10); delta <= 13; delta++ {
		for i := 0; i < 4; i++ {
			secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
				{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
		}
	}
	for i := 0; i < 30; i++ {
		secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1},
		}})
		secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 101},
		}})
		secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 1},
		}})
		secondSameDay = append(secondSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 101}, {Rating: 3, DeltaT: 1},
		}})
	}
	assertOnlyDelta("second review same-day", secondSameDay, 1, 30)

	// Current review is same-day after the first long-term review (delta
	// 101); bucketing by the current review (delta 0) would keep it.
	var currentSameDay []FSRSItem
	for delta := uint32(10); delta <= 13; delta++ {
		for i := 0; i < 4; i++ {
			currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
				{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: delta},
			}})
		}
	}
	for i := 0; i < 30; i++ {
		currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1},
		}})
		currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 101}, {Rating: 3, DeltaT: 0},
		}})
		currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1}, {Rating: 3, DeltaT: 1},
		}})
		currentSameDay = append(currentSameDay, FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 101}, {Rating: 3, DeltaT: 0}, {Rating: 3, DeltaT: 1},
		}})
	}
	assertOnlyDelta("current review same-day", currentSameDay, 1, 30)
}
