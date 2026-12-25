package optimizer

import (
	"math"
	"slices"
	"testing"
)

// prefixLossAndGrad replays the history of one item, scores its current review,
// and accumulates the BCE parameter gradients into gw.
func prefixLossAndGrad(p *runtimeParams, item FSRSItem, weight float64, gw []float64) (loss float64, predicted float64) {
	caches := make([]stepCache, 0, len(item.Reviews))
	return prefixLossAndGradInto(p, item, weight, gw, &caches)
}

// prefixLossAndGradInto is prefixLossAndGrad with a caller-owned cache buffer.
// It is the per-item oracle for the chain gradients used in training.
func prefixLossAndGradInto(p *runtimeParams, item FSRSItem, weight float64, gw []float64, cacheBuffer *[]stepCache) (loss float64, predicted float64) {
	if len(item.Reviews) < 2 {
		return 0, 0
	}

	history := item.Reviews[:len(item.Reviews)-1]
	state := MemoryState{}
	caches := (*cacheBuffer)[:0]

	for i, review := range history {
		next, cache := stepForward(p, state, float64(review.DeltaT), int(review.Rating), i)
		state = next
		caches = append(caches, cache)
	}
	*cacheBuffer = caches

	current := item.Reviews[len(item.Reviews)-1]
	curve := curveForward(p, float64(current.DeltaT), state.Stability)
	label := 0.0
	if current.Rating > 1 {
		label = 1
	}

	loss, gR := bceLossAndGradR(curve.retrievability, label, weight)
	gS := curveBackward(p, curve, gR, gw)
	gD := 0.0

	for i := len(caches) - 1; i >= 0; i-- {
		gS, gD = stepBackward(p, &caches[i], gS, gD, 0, gw)
	}

	return loss, curve.retrievability
}

// itemChains wraps every item in its own chain.
func itemChains(items ...WeightedFSRSItem) []reviewChain {
	chains := make([]reviewChain, len(items))
	for i, item := range items {
		chains[i] = buildChains([]WeightedFSRSItem{item})[0]
	}
	return chains
}

// expandPrefixes turns every history into one item per review after the
// first, as GroupRevlogByCard does, with varying weights.
func expandPrefixes(histories []FSRSItem) []WeightedFSRSItem {
	var items []WeightedFSRSItem
	for i, history := range histories {
		for n := 2; n <= len(history.Reviews); n++ {
			reviews := append([]FSRSReview(nil), history.Reviews[:n]...)
			items = append(items, WeightedFSRSItem{
				Item:   FSRSItem{Reviews: reviews},
				Weight: 0.25 * float64((i+n)%5), // includes zero weights
			})
		}
	}
	return items
}

func chainTestHistories() []FSRSItem {
	histories := []FSRSItem{
		// Same-day reviews and lapses scored in the middle of a chain.
		{Reviews: []FSRSReview{{Rating: 3}, {Rating: 1}, {Rating: 3}, {Rating: 3, DeltaT: 1}, {Rating: 1, DeltaT: 9}, {Rating: 1, DeltaT: 1}, {Rating: 4, DeltaT: 3}}},
		{Reviews: []FSRSReview{{Rating: 1}, {Rating: 3, DeltaT: 1}, {Rating: 2, DeltaT: 2}, {Rating: 2}, {Rating: 1, DeltaT: 40}}},
		// A lapse at R close to 1 sends its SIMD group to the scalar kernel.
		{Reviews: []FSRSReview{{Rating: 4}, {Rating: 4, DeltaT: 300}, {Rating: 4, DeltaT: 3000}, {Rating: 1, DeltaT: 1}, {Rating: 3, DeltaT: 2}}},
	}
	return append(histories, generateSyntheticData(60)...)
}

func TestChainGradientMatchesItems(t *testing.T) {
	items := expandPrefixes(chainTestHistories())
	for _, enableShort := range []bool{true, false} {
		p := newRuntimeParams(defaultParameters, enableShort)
		want := make([]float64, NumParams)
		wantLoss := 0.0
		caches := []stepCache{}
		for _, item := range items {
			loss, _ := prefixLossAndGradInto(&p, item.Item, item.Weight, want, &caches)
			wantLoss += loss
		}

		chains := buildChains(items)
		if len(chains) >= len(items) {
			t.Fatalf("%d chains for %d items, want prefixes merged", len(chains), len(items))
		}
		scalar := make([]float64, NumParams)
		scalarLoss := 0.0
		for i := range chains {
			scalarLoss += chainLossAndGradInto(&p, &chains[i], scalar, &caches)
		}
		workers := newBatchGradientWorkers(len(chains), 4)
		batch := make([]float64, NumParams)
		batchLoss := workers.lossAndGrad(&p, chains, batch)

		check := func(name string, got, want, tol float64) {
			if !(math.Abs(got-want) <= tol*math.Max(1, math.Abs(want))) {
				t.Errorf("short=%v: %s = %.17g, want %.17g", enableShort, name, got, want)
			}
		}
		check("scalar loss", scalarLoss, wantLoss, 1e-12)
		check("batch loss", batchLoss, wantLoss, batchOracleTol)
		for i := range want {
			check("scalar gradient", scalar[i], want[i], 1e-11)
			check("batch gradient", batch[i], want[i], 10*batchOracleTol)
		}
	}
}

func TestBuildChains(t *testing.T) {
	item := func(weight float64, ratings ...uint32) WeightedFSRSItem {
		it := WeightedFSRSItem{Weight: weight}
		for i, rating := range ratings {
			it.Item.Reviews = append(it.Item.Reviews, FSRSReview{Rating: rating, DeltaT: uint32(i)})
		}
		return it
	}
	chains := buildChains([]WeightedFSRSItem{
		item(1, 3, 3), item(2, 3, 3, 1), item(3, 3, 3, 1, 4, 2), // one card, one review missing
		item(4, 3, 3, 1, 4, 2),          // duplicate: scored on its own
		item(5, 3, 3), item(6, 3, 4, 1), // diverges
		item(7, 3, 4), // shorter
	})
	want := []struct {
		items   int
		weights []float64
	}{
		{3, []float64{0, 1, 2, 0, 3}},
		{1, []float64{0, 0, 0, 0, 4}},
		{1, []float64{0, 5}},
		{1, []float64{0, 0, 6}},
		{1, []float64{0, 7}},
	}
	if len(chains) != len(want) {
		t.Fatalf("got %d chains, want %d", len(chains), len(want))
	}
	for i, w := range want {
		if chains[i].items != w.items || !slices.Equal(chains[i].weights, w.weights) || len(chains[i].reviews) != len(w.weights) {
			t.Errorf("chain %d = %+v, want items %d weights %v", i, chains[i], w.items, w.weights)
		}
	}
}

func TestBuildChainBatches(t *testing.T) {
	items := expandPrefixes(chainTestHistories())
	for _, batchSize := range []int{1, 3, 16, len(items), math.MaxInt} {
		batches := buildChainBatches(buildChains(items), batchSize, 7)
		again := buildChainBatches(buildChains(items), batchSize, 7)
		total := 0
		for b, batch := range batches {
			count := 0
			for i, chain := range batch.chains {
				count += chain.items
				if i > 0 && len(chain.reviews) < len(batch.chains[i-1].reviews) {
					t.Errorf("size %d: batch %d is not ordered by length", batchSize, b)
				}
				if &chain.reviews[0] != &again[b].chains[i].reviews[0] {
					t.Fatalf("size %d: same seed gave different batches", batchSize)
				}
			}
			if count != batch.items || (count > batchSize && len(batch.chains) > 1) {
				t.Errorf("size %d: batch %d reports %d items and holds %d in %d chains", batchSize, b, batch.items, count, len(batch.chains))
			}
			total += count
		}
		if total != len(items) {
			t.Errorf("size %d: batches hold %d items, want %d", batchSize, total, len(items))
		}
	}
}

func TestChainWorkers(t *testing.T) {
	batch := func(reviews int) chainBatch {
		return chainBatch{chains: []reviewChain{{reviews: make([]FSRSReview, reviews)}}}
	}
	for _, c := range []struct{ reviews, limit, want int }{
		{600, 12, 1}, {minReviewsPerWorker*3 - 2, 12, 2}, {minReviewsPerWorker*3 + 1, 12, 3}, {minReviewsPerWorker * 30, 12, 12}, {minReviewsPerWorker * 30, 0, 1},
	} {
		if got := chainWorkers([]chainBatch{batch(1), batch(c.reviews)}, c.limit); got != c.want {
			t.Errorf("chainWorkers(%d reviews, limit %d) = %d, want %d", c.reviews, c.limit, got, c.want)
		}
	}
}

func TestBuildChainsComparesWholeHistory(t *testing.T) {
	item := func(reviews ...FSRSReview) WeightedFSRSItem {
		return WeightedFSRSItem{Item: FSRSItem{Reviews: reviews}, Weight: 1}
	}
	first, good, again := FSRSReview{Rating: 3}, FSRSReview{Rating: 3, DeltaT: 2}, FSRSReview{Rating: 1, DeltaT: 2}
	for _, c := range []struct {
		name  string
		items []WeightedFSRSItem
		want  []int
	}{
		// The third item extends the first one but not the second.
		{"diverges from the previous item", []WeightedFSRSItem{item(first, good), item(first, good, again), item(first, good, good, good)}, []int{2, 1}},
		{"same ratings, other interval", []WeightedFSRSItem{item(first, good), item(first, FSRSReview{Rating: 3, DeltaT: 5}, good)}, []int{1, 1}},
		{"other first rating", []WeightedFSRSItem{item(first, good), item(FSRSReview{Rating: 4}, good, good)}, []int{1, 1}},
	} {
		var got []int
		for _, chain := range buildChains(c.items) {
			got = append(got, chain.items)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: items per chain = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestBuildChainBatchesPacking(t *testing.T) {
	chain := func(reviews, items int) reviewChain {
		return reviewChain{reviews: make([]FSRSReview, reviews), items: items}
	}

	// Lanes are grouped by history length, not by item count.
	byLength := buildChainBatches([]reviewChain{chain(64, 2), chain(11, 10), chain(30, 5)}, 100, 1)
	if len(byLength) != 1 || len(byLength[0].chains) != 3 {
		t.Fatalf("got %+v, want one batch of three chains", byLength)
	}
	for i, want := range []int{11, 30, 64} {
		if got := len(byLength[0].chains[i].reviews); got != want {
			t.Errorf("chain %d has %d reviews, want %d", i, got, want)
		}
	}

	// Exact fits fill the batch, and the seed decides its composition.
	lengths := func(seed int64) []int {
		chains := make([]reviewChain, 12)
		for i := range chains {
			chains[i] = chain(i+2, 2)
		}
		var got []int
		batches := buildChainBatches(chains, 6, seed)
		if len(batches) != 4 {
			t.Fatalf("seed %d: %d batches, want 4", seed, len(batches))
		}
		for _, batch := range batches {
			if batch.items != 6 {
				t.Errorf("seed %d: batch holds %d items, want 6", seed, batch.items)
			}
			for _, c := range batch.chains {
				got = append(got, len(c.reviews))
			}
		}
		return got
	}
	if slices.IsSorted(lengths(7)) {
		t.Error("chains were not shuffled before packing")
	}
	if slices.Equal(lengths(7), lengths(8)) {
		t.Error("different seeds gave the same batches")
	}
}

func TestChainWorkersUsesLargestBatch(t *testing.T) {
	batch := func(chains int) chainBatch {
		b := chainBatch{}
		for range chains {
			b.chains = append(b.chains, reviewChain{reviews: make([]FSRSReview, minReviewsPerWorker/2)})
		}
		return b
	}
	// Two half-worker chains keep one worker busy, so the batch of six
	// needs 3 workers wherever it is.
	for _, sizes := range [][]int{{6}, {6, 2, 3}, {2, 6, 3}, {2, 3, 6}} {
		var batches []chainBatch
		for _, size := range sizes {
			batches = append(batches, batch(size))
		}
		if got := chainWorkers(batches, 12); got != 3 {
			t.Errorf("chainWorkers for batches of %v chains = %d, want 3", sizes, got)
		}
	}
}

func TestTrainCountsItemsOfMergedChains(t *testing.T) {
	var histories []FSRSItem
	for rating := uint32(1); rating <= 4; rating++ {
		histories = append(histories, FSRSItem{Reviews: []FSRSReview{
			{Rating: rating}, {Rating: 3, DeltaT: rating}, {Rating: 1 + rating%4, DeltaT: 5}, {Rating: 3, DeltaT: 4 * rating},
		}})
	}
	items := expandPrefixes(histories) // 4 cards with 3 items each

	// Two cards do not fit in one batch, so there are 4 batches per epoch
	// where 12 items in batches of 4 would give 3.
	config := DefaultTrainingConfig()
	config.NumEpochs = 2
	config.BatchSize = 4
	var processed []int
	result, err := TrainWithProgress(items, config, func(state ProgressState) {
		processed = append(processed, state.ItemsProcessed)
		if state.ItemsTotal != len(items) {
			t.Errorf("ItemsTotal = %d, want %d", state.ItemsTotal, len(items))
		}
	})
	if err != nil {
		t.Fatalf("TrainWithProgress: %v", err)
	}
	if want := []int{3, 6, 9, 12, 3, 6, 9, 12}; !slices.Equal(processed, want) {
		t.Errorf("ItemsProcessed = %v, want %v", processed, want)
	}
	// Pins the annealing length, which follows the real batch count.
	if want := 0.42428251074029699; !trainedApproxEqual(result.FinalLoss, want, 1e-9) {
		t.Errorf("FinalLoss = %.17g, want pinned %.17g", result.FinalLoss, want)
	}
}

func TestTrainSizesWorkersForLargestBatch(t *testing.T) {
	long := FSRSItem{Reviews: []FSRSReview{{Rating: 3}}}
	for len(long.Reviews) < 61 {
		long.Reviews = append(long.Reviews, FSRSReview{Rating: 3, DeltaT: 2})
	}
	items := expandPrefixes([]FSRSItem{long}) // one card with 60 items
	for i := range 200 {
		items = append(items, WeightedFSRSItem{
			Item:   FSRSItem{Reviews: []FSRSReview{{Rating: 3}, {Rating: 3, DeltaT: uint32(1 + i%9)}}},
			Weight: 1,
		})
	}
	config := DefaultTrainingConfig()
	config.NumEpochs = 1
	config.BatchSize = 64

	// Find a seed that packs the long card into the first batch, which then
	// holds few chains while later ones need more than one gradient chunk.
	var batches []chainBatch
	for config.Seed = 0; ; config.Seed++ {
		if config.Seed == 1000 {
			t.Fatal("no seed puts the long card in the first batch")
		}
		batches = buildChainBatches(buildChains(items), config.BatchSize, config.Seed)
		if len(batches[0].chains) <= 5 && len(batches[1].chains) > batchGradientChunkSize {
			break
		}
	}
	// Two chunks hold up to 64 short cards, and such small batches stay on
	// one goroutine however many are available.
	workers := newChainBatchWorkers(batches, 12)
	if len(workers.chunks) != 2 || workers.workerLimit != 1 {
		t.Errorf("got %d chunks and %d workers, want 2 and 1", len(workers.chunks), workers.workerLimit)
	}
	if _, err := Train(items, config); err != nil {
		t.Fatalf("Train: %v", err)
	}
}

func TestNewChainBatchWorkers(t *testing.T) {
	batch := func(chains, reviews, items int) chainBatch {
		b := chainBatch{items: chains * items}
		for range chains {
			b.chains = append(b.chains, reviewChain{reviews: make([]FSRSReview, reviews), items: items})
		}
		return b
	}
	// Chains, items and reviews peak in the middle batch and each would give
	// a different size: 40 chains need 2 chunks, 400 items would need 13,
	// and the reviews keep 3 workers busy.
	batches := []chainBatch{
		batch(1, 20, 10),
		batch(40, 3*minReviewsPerWorker/40+1, 10),
		batch(2, 20, 10),
	}
	for _, c := range []struct{ limit, wantWorkers int }{{12, 3}, {2, 2}, {1, 1}} {
		workers := newChainBatchWorkers(batches, c.limit)
		if len(workers.chunks) != 2 || workers.workerLimit != c.wantWorkers {
			t.Errorf("limit %d: got %d chunks and %d workers, want 2 and %d", c.limit, len(workers.chunks), workers.workerLimit, c.wantWorkers)
		}
	}
}
