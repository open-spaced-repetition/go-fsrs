package optimizer

import (
	"math"
	"testing"
)

// TestPrefixPredictorMatchesFullReplay checks that reusing the previous
// item's state is bit-identical to replaying every item from the start.
func TestPrefixPredictorMatchesFullReplay(t *testing.T) {
	r := func(pairs ...[2]uint32) FSRSItem {
		var item FSRSItem
		for _, pr := range pairs {
			item.Reviews = append(item.Reviews, FSRSReview{DeltaT: pr[0], Rating: pr[1]})
		}
		return item
	}
	a, b, c, d := [2]uint32{0, 3}, [2]uint32{0, 1}, [2]uint32{4, 3}, [2]uint32{9, 1}
	items := []FSRSItem{
		r(a, b), r(a, b, c), r(a, b, c, d), // growing prefixes of one card
		r(a, b, c, d),           // duplicate
		r(a, b, c, d, c, a, d),  // skips several reviews
		r(a, b),                 // shorter than the previous item
		r(a, c, d),              // same length later, different review
		r(a, d, d),              // diverges at the second review
		r(a), {}, r(a, d, d, c), // unscored items in between
		r(b, d, d, c, a), // diverges at the first review
	}
	items = append(items, generateSyntheticData(200)...)

	for _, enableShort := range []bool{true, false} {
		p := newRuntimeParams(defaultParameters, enableShort)
		predictor := prefixPredictor{p: &p}
		for i, item := range items {
			got := predictor.predict(item)
			want := 0.0
			if n := len(item.Reviews); n >= 2 {
				state := forwardWithParams(&p, FSRSItem{Reviews: item.Reviews[:n-1]})
				want = curveForward(&p, float64(item.Reviews[n-1].DeltaT), state.Stability).retrievability
			}
			if math.Float64bits(got) != math.Float64bits(want) {
				t.Errorf("short=%v: item %d = %v, want %v", enableShort, i, got, want)
			}
		}
	}
}
