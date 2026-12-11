package optimizer

import "testing"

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
