package optimizer

import "slices"

// reviewChain is one review history scored at every position that has a
// weight. It stands for a run of items whose histories extend each other
// (the prefixes of one card), so the shared history is replayed once per
// gradient instead of once per item.
type reviewChain struct {
	reviews []FSRSReview
	// weights holds the training weight of the item ending at each review,
	// or 0 where no item ends.
	weights []float64
	// items is the number of training items the chain stands for.
	items int
}

// buildChains merges each run of consecutive items in which every history is
// a strict prefix of the next one. The summed loss and gradient of the chains
// equal those of the items. Items in another order form shorter chains, which
// only costs speed.
func buildChains(items []WeightedFSRSItem) []reviewChain {
	var chains []reviewChain
	for start := 0; start < len(items); {
		end := start + 1
		for end < len(items) && extendsHistory(items[end-1].Item.Reviews, items[end].Item.Reviews) {
			end++
		}
		reviews := items[end-1].Item.Reviews
		weights := make([]float64, len(reviews))
		for _, item := range items[start:end] {
			weights[len(item.Item.Reviews)-1] = item.Weight
		}
		chains = append(chains, reviewChain{reviews: reviews, weights: weights, items: end - start})
		start = end
	}
	return chains
}

func extendsHistory(prev, next []FSRSReview) bool {
	return len(prev) > 0 && len(prev) < len(next) && slices.Equal(prev, next[:len(prev)])
}

// chainBatch is the set of chains behind one Adam step.
type chainBatch struct {
	chains []reviewChain
	items  int
}

// buildChainBatches shuffles chains and packs them into batches of at most
// batchSize items. Chains are never split, so a chain with more items than
// that gets its own batch. Batches mix history lengths on purpose: batching
// similar lengths together measurably hurts the fit on unseen cards. Only the
// order inside a batch is by length, which keeps SIMD lanes evenly filled.
func buildChainBatches(chains []reviewChain, batchSize int, seed int64) []chainBatch {
	shuffle(chains, seed)

	var batches []chainBatch
	for start := 0; start < len(chains); {
		end, items := start+1, chains[start].items
		for end < len(chains) && items+chains[end].items <= batchSize {
			items += chains[end].items
			end++
		}
		batch := chains[start:end]
		slices.SortStableFunc(batch, func(a, b reviewChain) int {
			return len(a.reviews) - len(b.reviews)
		})
		batches = append(batches, chainBatch{chains: batch, items: items})
		start = end
	}
	return batches
}

// shuffle permutes s in place with a seeded Fisher-Yates. It draws from the
// high bits of the generator, whose low bits have short periods.
func shuffle[T any](s []T, seed int64) {
	rng := uint64(seed)
	for i := len(s) - 1; i > 0; i-- {
		rng = rng*6364136223846793005 + 1442695040888963407
		j := int((rng >> 32) % uint64(i+1))
		s[i], s[j] = s[j], s[i]
	}
}

// minReviewsPerWorker is the least work worth a goroutine per batch. Default
// batches replay well under this many reviews: waking idle cores for such
// short bursts costs more than the parallel speedup returns.
const minReviewsPerWorker = 4096

// chainWorkers returns how many goroutines the largest batch can keep busy.
func chainWorkers(batches []chainBatch, limit int) int {
	largest := 0
	for _, batch := range batches {
		reviews := 0
		for i := range batch.chains {
			reviews += len(batch.chains[i].reviews)
		}
		largest = max(largest, reviews)
	}
	return max(1, min(limit, largest/minReviewsPerWorker))
}

// newChainBatchWorkers sizes the gradient workers for a whole training run:
// buffers for the batch with the most chains, and only as many goroutines as
// the batch with the most reviews can keep busy.
func newChainBatchWorkers(batches []chainBatch, limit int) *batchGradientWorkers {
	maxChains := 0
	for _, batch := range batches {
		maxChains = max(maxChains, len(batch.chains))
	}
	return newBatchGradientWorkers(maxChains, chainWorkers(batches, limit))
}
