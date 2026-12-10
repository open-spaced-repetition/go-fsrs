package optimizer

import (
	"math"
	"slices"
	"sort"
)

// PrepareTrainingData separates items into initialization and training sets.
// Items with exactly one long-term review initialize S0, items with more than
// one go to training, and items with no long-term review are dropped. Both
// sets are then filtered for outliers.
func PrepareTrainingData(items []FSRSItem) (initItems, trainItems []FSRSItem) {
	initItems = make([]FSRSItem, 0, len(items))
	trainItems = make([]FSRSItem, 0, len(items))

	for _, item := range items {
		switch item.LongTermReviewCount() {
		case 1:
			initItems = append(initItems, item)
		case 0:
			// No long-term observation to initialize or score.
		default:
			trainItems = append(trainItems, item)
		}
	}

	// Filter outliers from both sets
	initItems, trainItems = filterOutlier(initItems, trainItems)

	return initItems, trainItems
}

// filterOutlier removes statistical outliers following the FSRS-6 approach:
//   - Groups initialization items by first rating and the delta_t of the first
//     long-term review.
//   - For each first rating, removes the smallest groups while the cumulative
//     removal stays below max(20, total/20); the next (boundary) group is kept
//     when it has at least 6 items within the delta_t limit, even if removals
//     then fall short of the target.
//   - Keeps a group when it has at least 6 items and its delta_t is within the
//     rating-specific limit (100 days, or 365 for Easy).
//   - Removes the matching (first rating, delta_t) buckets from the training set.
//
// It does not skip small datasets; the reference implementation applies the
// same filter to them.
func filterOutlier(initItems, trainItems []FSRSItem) ([]FSRSItem, []FSRSItem) {
	type groupKey struct {
		firstRating uint32
		deltaT      uint32
	}
	type subGroup struct {
		key     groupKey
		indices []int
	}

	groupsByRating := make(map[uint32]map[uint32]*subGroup)
	for i, item := range initItems {
		if len(item.Reviews) == 0 {
			continue
		}
		firstLT := item.FirstLongTermReview()
		if firstLT == nil {
			continue
		}
		rating := item.Reviews[0].Rating
		key := groupKey{firstRating: rating, deltaT: firstLT.DeltaT}

		byDelta := groupsByRating[rating]
		if byDelta == nil {
			byDelta = make(map[uint32]*subGroup)
			groupsByRating[rating] = byDelta
		}
		group := byDelta[key.deltaT]
		if group == nil {
			group = &subGroup{key: key}
			byDelta[key.deltaT] = group
		}
		group.indices = append(group.indices, i)
	}

	removedPairs := make(map[uint32]map[uint32]bool)
	keepIndices := make(map[int]bool)

	for rating, byDelta := range groupsByRating {
		groups := make([]subGroup, 0, len(byDelta))
		for _, group := range byDelta {
			groups = append(groups, *group)
		}

		total := 0
		for _, group := range groups {
			total += len(group.indices)
		}
		targetRemoval := max(20, total/20)

		// Size descending, then delta_t descending; iterate in reverse so the
		// smallest groups are removed first (ties: smallest delta_t first),
		// matching the reference implementation's traversal.
		sort.Slice(groups, func(i, j int) bool {
			if len(groups[i].indices) != len(groups[j].indices) {
				return len(groups[i].indices) > len(groups[j].indices)
			}
			return groups[i].key.deltaT > groups[j].key.deltaT
		})

		maxDeltaT := uint32(100)
		if rating == 4 {
			maxDeltaT = 365
		}

		beenRemoved := 0
		for i := len(groups) - 1; i >= 0; i-- {
			group := groups[i]
			if beenRemoved+len(group.indices) >= targetRemoval {
				if len(group.indices) >= 6 && group.key.deltaT <= maxDeltaT {
					for _, idx := range group.indices {
						keepIndices[idx] = true
					}
				} else {
					if removedPairs[rating] == nil {
						removedPairs[rating] = make(map[uint32]bool)
					}
					removedPairs[rating][group.key.deltaT] = true
				}
			} else {
				beenRemoved += len(group.indices)
				if removedPairs[rating] == nil {
					removedPairs[rating] = make(map[uint32]bool)
				}
				removedPairs[rating][group.key.deltaT] = true
			}
		}
	}

	filteredInit := make([]FSRSItem, 0, len(keepIndices))
	for i, item := range initItems {
		if keepIndices[i] {
			filteredInit = append(filteredInit, item)
		}
	}

	filteredTrain := make([]FSRSItem, 0, len(trainItems))
	for _, item := range trainItems {
		if len(item.Reviews) == 0 {
			continue
		}
		firstRating := item.Reviews[0].Rating
		firstLT := item.FirstLongTermReview()
		if firstLT == nil {
			continue
		}
		if removedPairs[firstRating] != nil && removedPairs[firstRating][firstLT.DeltaT] {
			continue
		}
		filteredTrain = append(filteredTrain, item)
	}

	return filteredInit, filteredTrain
}

// CalculateAverageRecall computes the average recall rate across all items
func CalculateAverageRecall(items []FSRSItem) float64 {
	totalRecall := 0
	totalReviews := 0

	for _, item := range items {
		current := item.Current()
		if current == nil {
			continue
		}

		if current.Rating > 1 {
			totalRecall++
		}
		totalReviews++
	}

	if totalReviews == 0 {
		return 0.0
	}

	return float64(totalRecall) / float64(totalReviews)
}

// RecencyWeightedItems applies the cubic recency weighting to items. After
// sorting by review count ascending, weight = 0.25 + 0.75*(i/max(n-1,1))^3;
// the least-reviewed items get 0.25 and the most-reviewed approach 1.0. The
// original item order is preserved.
func RecencyWeightedItems(items []FSRSItem) []WeightedFSRSItem {
	if len(items) == 0 {
		return nil
	}

	// Sort by review count (proxy for recency - more reviews = older card)
	type indexedItem struct {
		index int
		count int
	}
	indexed := make([]indexedItem, len(items))
	for i, item := range items {
		indexed[i] = indexedItem{index: i, count: len(item.Reviews)}
	}

	// Sort by count ascending (fewer reviews = newer cards); ties keep the
	// original order. The generic sort avoids reflection.
	slices.SortFunc(indexed, func(a, b indexedItem) int {
		if a.count != b.count {
			return a.count - b.count
		}
		return a.index - b.index
	})

	// Calculate recency weight based on the sorted position. The cubic curve
	// matches fsrs-rs: newer items (fewer reviews) get the lower weights and
	// older items approach 1.0.
	result := make([]WeightedFSRSItem, len(items))
	length := math.Max(float64(len(items)-1), 1)

	for i, idxItem := range indexed {
		position := float64(i) / length
		weight := 0.25 + 0.75*position*position*position

		result[idxItem.index] = WeightedFSRSItem{
			Item:   items[idxItem.index],
			Weight: weight,
		}
	}

	return result
}

// AverageRecall holds recall statistics for a specific delta_t
type AverageRecall struct {
	DeltaT float64
	Recall float64
	Count  float64
}

// GroupByFirstRating groups items by their first review rating
// Returns a map of rating -> []AverageRecall (sorted by delta_t)
func GroupByFirstRating(items []FSRSItem) map[uint32][]AverageRecall {
	// Group by first rating -> delta_t -> recalls
	type groupKey struct {
		firstRating uint32
		deltaT      uint32
	}
	groups := make(map[groupKey][]int) // 0 = fail, 1 = pass

	for _, item := range items {
		if len(item.Reviews) < 2 {
			continue
		}

		firstRating := item.Reviews[0].Rating
		if firstRating < 1 || firstRating > 4 {
			continue
		}
		firstLongTerm := item.FirstLongTermReview()
		if firstLongTerm == nil {
			continue
		}

		key := groupKey{
			firstRating: firstRating,
			deltaT:      firstLongTerm.DeltaT,
		}

		label := 0
		if firstLongTerm.Rating > 1 {
			label = 1
		}

		groups[key] = append(groups[key], label)
	}

	// Convert to AverageRecall per rating
	result := make(map[uint32][]AverageRecall)

	for key, labels := range groups {
		sum := 0
		for _, l := range labels {
			sum += l
		}
		avg := float64(sum) / float64(len(labels))

		ar := AverageRecall{
			DeltaT: float64(key.deltaT),
			Recall: avg,
			Count:  float64(len(labels)),
		}

		result[key.firstRating] = append(result[key.firstRating], ar)
	}

	// Sort each rating's data by delta_t
	for rating := range result {
		sort.Slice(result[rating], func(i, j int) bool {
			return result[rating][i].DeltaT < result[rating][j].DeltaT
		})
	}

	return result
}

// TotalRatingCount counts items per first rating.
func TotalRatingCount(groupedData map[uint32][]AverageRecall) map[uint32]uint32 {
	result := make(map[uint32]uint32)

	for rating, data := range groupedData {
		var count float64
		for _, d := range data {
			count += d.Count
		}
		result[rating] = uint32(count)
	}

	return result
}

// ShuffleItems shuffles items in place using Fisher-Yates algorithm
func ShuffleItems(items []WeightedFSRSItem, seed int64) {
	// Simple LCG random number generator
	rng := uint64(seed)
	next := func() uint64 {
		rng = rng*6364136223846793005 + 1442695040888963407
		return rng
	}

	n := len(items)
	for i := n - 1; i > 0; i-- {
		j := int(next() % uint64(i+1))
		items[i], items[j] = items[j], items[i]
	}
}

// BatchItems splits items into batches of specified size
func BatchItems(items []WeightedFSRSItem, batchSize int) [][]WeightedFSRSItem {
	if batchSize <= 0 {
		batchSize = 512
	}

	numBatches := 0
	if len(items) > 0 {
		numBatches = (len(items)-1)/batchSize + 1
	}
	batches := make([][]WeightedFSRSItem, 0, numBatches)

	for start := 0; start < len(items); {
		end := start + batchSize
		if end < 0 || end > len(items) {
			end = len(items)
		}
		batches = append(batches, items[start:end])
		start = end
	}

	return batches
}

// FilterBySeqLen removes items with sequence length > maxLen
func FilterBySeqLen(items []WeightedFSRSItem, maxLen int) []WeightedFSRSItem {
	result := make([]WeightedFSRSItem, 0, len(items))
	for _, item := range items {
		if len(item.Item.Reviews) <= maxLen {
			result = append(result, item)
		}
	}
	return result
}

// Clamp restricts a value to a range
func Clamp(value, min, max float64) float64 {
	return math.Max(min, math.Min(max, value))
}
