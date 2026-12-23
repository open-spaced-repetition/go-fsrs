package simulator

// weightedIndex returns the index selected by draw in [0, 1), with each index
// chosen in proportion to its weight. Weights are relative, as in fsrs-rs, so
// a row summing to slightly under or over 1 is not biased toward its last
// index. Only positive weights can be selected; it returns -1 when there are
// none.
//
// Weights must be finite. Draws outside [0, 1) are out of contract: a negative
// draw selects the first index with a positive weight, and a draw of 1 or
// more, or NaN, the last.
func weightedIndex(weights []float64, draw float64) int {
	total := 0.0
	last := -1
	for i, w := range weights {
		if w > 0 {
			total += w
			last = i
		}
	}
	target := draw * total
	acc := 0.0
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		acc += w
		if target < acc {
			return i
		}
	}
	return last
}
