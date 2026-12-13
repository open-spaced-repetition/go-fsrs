package simulator

// weightedIndex returns the index selected by draw in [0, 1) under the
// cumulative weights in probs. A draw at or beyond the total weight (or
// +Inf) selects the last index; empty probs select -1.
//
// Draws outside [0, 1) are out of contract: a negative draw selects the
// first bucket whose cumulative weight exceeds it, and a NaN draw selects
// the last index (every comparison is false, so the fallthrough wins).
// Config probabilities are validated by SimulatorConfig.Validate, so real
// fallthroughs come only from rounding (rows may sum to slightly under 1).
func weightedIndex(probs []float64, draw float64) int {
	if len(probs) == 0 {
		return -1
	}
	acc := 0.0
	for i, p := range probs {
		acc += p
		if draw < acc {
			return i
		}
	}
	return len(probs) - 1
}
