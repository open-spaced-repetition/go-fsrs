package optimizer

import (
	"fmt"
	"testing"
)

func BenchmarkPrefixLossAndGrad(b *testing.B) {
	cases := []struct {
		name string
		item FSRSItem
	}{
		{"success", FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 3, DeltaT: 1},
			{Rating: 4, DeltaT: 3},
			{Rating: 3, DeltaT: 7},
			{Rating: 2, DeltaT: 14},
		}}},
		// Same-day review after init exercises the short-term branch.
		{"same-day", FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 4, DeltaT: 0},
			{Rating: 3, DeltaT: 5},
		}}},
		// Lapse in history exercises the failure branch.
		{"lapse", FSRSItem{Reviews: []FSRSReview{
			{Rating: 3, DeltaT: 0},
			{Rating: 1, DeltaT: 3},
			{Rating: 3, DeltaT: 2},
		}}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			p := newRuntimeParams(defaultParameters, true)
			gw := make([]float64, NumParams)
			caches := make([]stepCache, 0, len(tc.item.Reviews))

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for j := range gw {
					gw[j] = 0
				}
				prefixLossAndGradInto(&p, tc.item, 1.0, gw, &caches)
			}
		})
	}
}

func BenchmarkBatchGradient(b *testing.B) {
	items := generateSyntheticData(2000)
	batch := make([]WeightedFSRSItem, 0, 512)
	for _, item := range items {
		if len(batch) >= 512 {
			break
		}
		batch = append(batch, WeightedFSRSItem{Item: item, Weight: 1})
	}
	p := newRuntimeParams(defaultParameters, true)

	for _, workers := range []int{1, 6, 12} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			chains := itemChains(batch...)
			w := newBatchGradientWorkers(len(chains), workers)
			grad := make([]float64, NumParams)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w.lossAndGrad(&p, chains, grad)
			}
		})
	}
}

func BenchmarkEvaluate(b *testing.B) {
	items := generateSyntheticData(5000)
	model := NewDefaultModel()

	for _, workers := range []int{1, 6, 12} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				evaluateWithWorkers(model, items, workers)
			}
		})
	}
}

func BenchmarkComputeParameters(b *testing.B) {
	items := generateSyntheticData(5000)
	input := trainingInput(items, true)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ComputeParameters(input); err != nil {
			b.Fatal(err)
		}
	}
}
