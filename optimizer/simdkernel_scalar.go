//go:build !goexperiment.simd

package optimizer

// processChunkItems is the scalar chunk processing used in default
// builds (behaviorally identical to the pre-SIMD loop).
func processChunkItems(p *runtimeParams, items []WeightedFSRSItem, chunk *batchGradientChunk) {
	for _, item := range items {
		itemLoss, _ := prefixLossAndGradInto(p, item.Item, item.Weight, chunk.grad, &chunk.caches)
		chunk.loss += itemLoss
	}
}
