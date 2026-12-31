package fsrs

// longTermScheduler has no steps: every review gives at least one scheduled
// day, although Due never goes past MaximumInterval.
type longTermScheduler struct {
	*review
}

var _ implScheduler = longTermScheduler{}

func (lts longTermScheduler) newState(grade Rating) SchedulingInfo {
	lts.current.ScheduledDays = 0

	nextAgain := lts.current
	nextHard := lts.current
	nextGood := lts.current
	nextEasy := lts.current

	lts.updateMemory(&nextAgain, Again)
	lts.updateMemory(&nextHard, Hard)
	lts.updateMemory(&nextGood, Good)
	lts.updateMemory(&nextEasy, Easy)
	lts.setIntervals(&nextAgain, &nextHard, &nextGood, &nextEasy)
	setReviewState(&nextAgain, &nextHard, &nextGood, &nextEasy)
	lts.updateNext(&nextAgain, &nextHard, &nextGood, &nextEasy)

	return lts.next[grade]
}

func (lts longTermScheduler) learningState(grade Rating) SchedulingInfo {
	return lts.reviewState(grade)
}

func (lts longTermScheduler) reviewState(grade Rating) SchedulingInfo {
	nextAgain := lts.current
	nextHard := lts.current
	nextGood := lts.current
	nextEasy := lts.current

	lts.updateMemory(&nextAgain, Again)
	lts.updateMemory(&nextHard, Hard)
	lts.updateMemory(&nextGood, Good)
	lts.updateMemory(&nextEasy, Easy)
	lts.setIntervals(&nextAgain, &nextHard, &nextGood, &nextEasy)
	setReviewState(&nextAgain, &nextHard, &nextGood, &nextEasy)
	nextAgain.Lapses++

	lts.updateNext(&nextAgain, &nextHard, &nextGood, &nextEasy)
	return lts.next[grade]
}

func (lts longTermScheduler) setIntervals(nextAgain, nextHard, nextGood, nextEasy *Card) {
	againInterval := lts.interval(nextAgain)
	hardInterval := lts.interval(nextHard)
	goodInterval := lts.interval(nextGood)
	easyInterval := lts.interval(nextEasy)

	againInterval = min(againInterval, hardInterval)
	hardInterval = max(hardInterval, againInterval+1)
	goodInterval = max(goodInterval, hardInterval+1)
	easyInterval = max(easyInterval, goodInterval+1)

	maximumInterval := lts.config.MaximumInterval
	againInterval = capInterval(againInterval, maximumInterval)
	hardInterval = capInterval(hardInterval, maximumInterval)
	goodInterval = capInterval(goodInterval, maximumInterval)
	easyInterval = capInterval(easyInterval, maximumInterval)

	nextAgain.ScheduledDays = uint64(againInterval)
	nextAgain.Due = lts.now.Add(daysToDuration(againInterval, lts.config.MaximumInterval))

	nextHard.ScheduledDays = uint64(hardInterval)
	nextHard.Due = lts.now.Add(daysToDuration(hardInterval, lts.config.MaximumInterval))

	nextGood.ScheduledDays = uint64(goodInterval)
	nextGood.Due = lts.now.Add(daysToDuration(goodInterval, lts.config.MaximumInterval))

	nextEasy.ScheduledDays = uint64(easyInterval)
	nextEasy.Due = lts.now.Add(daysToDuration(easyInterval, lts.config.MaximumInterval))
}

func setReviewState(nextAgain, nextHard, nextGood, nextEasy *Card) {
	nextAgain.State = Review
	nextAgain.RemainingSteps = 0
	nextHard.State = Review
	nextHard.RemainingSteps = 0
	nextGood.State = Review
	nextGood.RemainingSteps = 0
	nextEasy.State = Review
	nextEasy.RemainingSteps = 0
}

func (lts longTermScheduler) updateNext(nextAgain, nextHard, nextGood, nextEasy *Card) {
	itemAgain := SchedulingInfo{
		Card:      *nextAgain,
		ReviewLog: lts.buildLog(Again),
	}
	itemHard := SchedulingInfo{
		Card:      *nextHard,
		ReviewLog: lts.buildLog(Hard),
	}
	itemGood := SchedulingInfo{
		Card:      *nextGood,
		ReviewLog: lts.buildLog(Good),
	}
	itemEasy := SchedulingInfo{
		Card:      *nextEasy,
		ReviewLog: lts.buildLog(Easy),
	}

	lts.next[Again] = itemAgain
	lts.next[Hard] = itemHard
	lts.next[Good] = itemGood
	lts.next[Easy] = itemEasy
}
