package fsrs

import "math"

// fuzzRange defines a bucket for interval fuzz randomization.
type fuzzRange struct {
	Start  float64
	End    float64
	Factor float64
}

// minFuzzInterval is the shortest interval, in days, that gets fuzz.
const minFuzzInterval = 2.5

var fuzzRanges = []fuzzRange{
	{Start: minFuzzInterval, End: 7.0, Factor: 0.15},
	{Start: 7.0, End: 20.0, Factor: 0.1},
	{Start: 20.0, End: math.Inf(1), Factor: 0.05},
}

// FuzzRanges returns a defensive copy of the internal fuzz range table used for
// interval randomization. The returned slice elements have exported fields
// (Start, End, Factor) that callers can read via range. Mutating the returned
// slice or its elements does not affect the library's internal state.
func FuzzRanges() []fuzzRange {
	out := make([]fuzzRange, len(fuzzRanges))
	copy(out, fuzzRanges)
	return out
}

// ApplyFuzz applies interval randomization to avoid all cards being due on
// the same day. Returns the interval unchanged when enableFuzz is false or
// the interval is below the fuzz threshold (2.5 days).
//
// It has no card to seed the generator with, so the same arguments always give
// the same result. [Scheduler.Next] and [Scheduler.Repeat] seed it per review.
func (s *Scheduler) ApplyFuzz(interval float64, elapsedDays float64, enableFuzz bool) float64 {
	if !enableFuzz || interval < minFuzzInterval {
		return interval
	}
	return applyFuzz(interval, elapsedDays, s.config.MaximumInterval, Alea("").Double())
}

func applyFuzz(interval, elapsedDays, maximumInterval, fuzzFactor float64) float64 {
	minInterval, maxInterval := getFuzzRange(interval, elapsedDays, maximumInterval)

	return math.Floor(fuzzFactor*float64(maxInterval-minInterval+1)) + float64(minInterval)
}

func getFuzzRange(interval, elapsedDays, maximumInterval float64) (minInterval, maxInterval int) {
	delta := 1.0
	for _, r := range fuzzRanges {
		delta += r.Factor * max(min(interval, r.End)-r.Start, 0.0)
	}

	interval = min(interval, maximumInterval)
	minIntervalFloat := max(2.0, math.Round(interval-delta))
	maxIntervalFloat := min(math.Round(interval+delta), maximumInterval)

	if interval > elapsedDays {
		minIntervalFloat = max(minIntervalFloat, elapsedDays+1)
	}
	minIntervalFloat = min(minIntervalFloat, maxIntervalFloat)

	minInterval = int(minIntervalFloat)
	maxInterval = int(maxIntervalFloat)

	return minInterval, maxInterval
}
