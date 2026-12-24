//go:build !goexperiment.simd

package optimizer

// processChunk is the scalar chunk processing used in default builds.
func processChunk(p *runtimeParams, chains []reviewChain, chunk *batchGradientChunk) {
	for i := range chains {
		chunk.loss += chainLossAndGradInto(p, &chains[i], chunk.grad, &chunk.caches)
	}
}
