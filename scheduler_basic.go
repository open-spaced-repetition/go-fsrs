package fsrs

import "math"

// basicScheduler takes cards through the learning and relearning steps.
type basicScheduler struct {
	*review
}

var _ implScheduler = basicScheduler{}

func (bs basicScheduler) applyStep(next *Card, delayMinutes float64, toState State) {
	next.Due = bs.now.Add(minutesToDuration(delayMinutes))
	if delayMinutes >= 1440 {
		next.ScheduledDays = uint64(math.Floor(delayMinutes / 1440))
		next.State = Review
	} else {
		next.ScheduledDays = 0
		next.State = toState
	}
}

func (bs basicScheduler) graduateToReview(next *Card) {
	interval := bs.interval(next)
	next.ScheduledDays = uint64(interval)
	next.Due = bs.now.Add(daysToDuration(interval, bs.config.MaximumInterval))
	next.State = Review
	next.RemainingSteps = 0
}

func (bs basicScheduler) newState(grade Rating) SchedulingInfo {
	next := bs.current
	bs.updateMemory(&next, grade)
	steps := bs.config.LearningSteps

	switch grade {
	case Again:
		if len(steps) == 0 {
			bs.graduateToReview(&next)
		} else {
			next.RemainingSteps = len(steps)
			bs.applyStep(&next, againDelayMinutes(steps), Learning)
		}
	case Hard:
		if len(steps) == 0 {
			bs.graduateToReview(&next)
		} else {
			next.RemainingSteps = len(steps)
			bs.applyStep(&next, hardDelayMinutes(steps), Learning)
		}
	case Good:
		if delay, ok := goodDelayMinutes(steps, len(steps)); ok {
			next.RemainingSteps = len(steps) - 1
			bs.applyStep(&next, delay, Learning)
		} else {
			bs.graduateToReview(&next)
		}
	case Easy:
		bs.graduateToReview(&next)
	}

	item := SchedulingInfo{
		Card:      next,
		ReviewLog: bs.buildLog(grade),
	}
	bs.next[grade] = item
	return item
}

func (bs basicScheduler) learningState(grade Rating) SchedulingInfo {
	next := bs.current
	bs.updateMemory(&next, grade)

	var steps []float64
	var toState State
	if bs.last.State == Relearning {
		steps = bs.config.RelearningSteps
		toState = Relearning
	} else {
		steps = bs.config.LearningSteps
		toState = Learning
	}
	remaining := bs.current.RemainingSteps

	switch grade {
	case Again:
		if len(steps) == 0 || remaining <= 0 {
			bs.graduateToReview(&next)
		} else {
			next.RemainingSteps = len(steps)
			bs.applyStep(&next, againDelayMinutes(steps), toState)
		}
	case Hard:
		if len(steps) == 0 || remaining <= 0 {
			bs.graduateToReview(&next)
		} else {
			bs.applyStep(&next, hardDelayMinutes(steps), toState)
		}
	case Good:
		if delay, ok := goodDelayMinutes(steps, remaining); ok {
			next.RemainingSteps = remaining - 1
			bs.applyStep(&next, delay, toState)
		} else {
			bs.graduateToReview(&next)
		}
	case Easy:
		bs.graduateToReview(&next)
	}

	item := SchedulingInfo{
		Card:      next,
		ReviewLog: bs.buildLog(grade),
	}
	bs.next[grade] = item
	return item
}

func (bs basicScheduler) reviewState(grade Rating) SchedulingInfo {
	nextAgain := bs.current
	nextHard := bs.current
	nextGood := bs.current
	nextEasy := bs.current

	bs.updateMemory(&nextAgain, Again)
	bs.updateMemory(&nextHard, Hard)
	bs.updateMemory(&nextGood, Good)
	bs.updateMemory(&nextEasy, Easy)

	relearnSteps := bs.config.RelearningSteps
	if len(relearnSteps) > 0 {
		nextAgain.RemainingSteps = len(relearnSteps)
		bs.applyStep(&nextAgain, againDelayMinutes(relearnSteps), Relearning)
	} else {
		bs.graduateToReview(&nextAgain)
	}

	hardInterval := bs.interval(&nextHard)
	goodInterval := bs.interval(&nextGood)
	hardInterval = min(hardInterval, goodInterval)
	goodInterval = max(goodInterval, hardInterval+1)
	easyInterval := max(
		bs.interval(&nextEasy),
		goodInterval+1,
	)

	maximumInterval := bs.config.MaximumInterval
	hardInterval = capInterval(hardInterval, maximumInterval)
	goodInterval = capInterval(goodInterval, maximumInterval)
	easyInterval = capInterval(easyInterval, maximumInterval)

	nextHard.ScheduledDays = uint64(hardInterval)
	nextHard.Due = bs.now.Add(daysToDuration(hardInterval, bs.config.MaximumInterval))
	nextHard.State = Review
	nextHard.RemainingSteps = 0

	nextGood.ScheduledDays = uint64(goodInterval)
	nextGood.Due = bs.now.Add(daysToDuration(goodInterval, bs.config.MaximumInterval))
	nextGood.State = Review
	nextGood.RemainingSteps = 0

	nextEasy.ScheduledDays = uint64(easyInterval)
	nextEasy.Due = bs.now.Add(daysToDuration(easyInterval, bs.config.MaximumInterval))
	nextEasy.State = Review
	nextEasy.RemainingSteps = 0

	nextAgain.Lapses++

	itemAgain := SchedulingInfo{Card: nextAgain, ReviewLog: bs.buildLog(Again)}
	itemHard := SchedulingInfo{Card: nextHard, ReviewLog: bs.buildLog(Hard)}
	itemGood := SchedulingInfo{Card: nextGood, ReviewLog: bs.buildLog(Good)}
	itemEasy := SchedulingInfo{Card: nextEasy, ReviewLog: bs.buildLog(Easy)}

	bs.next[Again] = itemAgain
	bs.next[Hard] = itemHard
	bs.next[Good] = itemGood
	bs.next[Easy] = itemEasy

	return bs.next[grade]
}
