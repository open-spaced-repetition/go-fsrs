package optimizer

import "sort"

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
