package simulator

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// The grid of memory states, as in fsrs-rs. Stabilities grow by a constant
// ratio until that step reaches longStabilityStep days, and linearly after.
const (
	gridMinStability  = 0.0001
	gridMaxStability  = 365.0
	logStabilityStep  = math.Ln2 / 25
	longStabilityStep = 5.0
	gridDifficulties  = 31
)

// ExpectedWorkload estimates the study time, in seconds, that one new card
// takes over Config.LearnSpan days when it is introduced on the first day. It
// ports expected_workload from fsrs-rs.
//
// The estimate is computed directly, without random sampling, so it is smooth
// enough to compare values of Parameters.RequestRetention, for example in a
// retention slider. Use Simulate for daily series, or when daily limits matter:
// the estimate ignores MaxCostPerDay and ReviewLimit, and assumes that every
// review happens on the day it is due.
//
// It is an approximation, because memory states are rounded to a grid. It was
// within about 6% of the average of Simulate without daily limits for the
// default config and retentions from 0.70 to 0.99. Unlike fsrs-rs, it includes
// the learning and relearning steps of Config, honors the maximum interval, and
// leaves out reviews due on the day after the last one. Cards suspended during
// the run by Config.SuspendAfterLapses are not modeled.
//
// Each call uses about 70 kB of memory per day of LearnSpan, or 25 MB for a
// year, and nothing can be reused for another retention.
func ExpectedWorkload(config Config, params fsrs.Parameters) (float64, error) {
	scheduler, err := validateInput(&config, params, nil)
	if err != nil || config.LearnSpan == 0 {
		return 0, err
	}
	return newWorkloadEstimator(&config, scheduler).newCard(0), nil
}

// ExpectedWorkloadWithExistingCards estimates the study time, in seconds, of a
// whole deck over Config.LearnSpan days. It ports
// expected_workload_with_existing_cards from fsrs-rs.
//
// The deck is the one Simulate studies: the existing cards, which may be nil
// and are not modified, filled with new cards up to Config.DeckSize. New cards
// are introduced at Config.LearnLimit per day. Overdue cards are reviewed on
// the first day, and cards already suspended by Config.SuspendAfterLapses take
// no time.
//
// The approximations and the memory use are the ones of ExpectedWorkload.
func ExpectedWorkloadWithExistingCards(config Config, params fsrs.Parameters, existing []Card) (float64, error) {
	scheduler, err := validateInput(&config, params, existing)
	if err != nil || config.LearnSpan == 0 {
		return 0, err
	}
	return newWorkloadEstimator(&config, scheduler).deck(existing), nil
}

// workloadEstimator holds the expected cost of every memory state on every day.
type workloadEstimator struct {
	config    *Config
	params    *fsrs.Parameters
	intervals intervalRule

	stabilities []float64
	// logStabilities is how many stabilities are on the logarithmic part.
	logStabilities int

	// costs holds, by day and then by state, the expected cost from that day
	// on of a card due that day. The row after the last day is zero.
	costs []float32
}

// nextReview is the grid state a card moves to and the days until it is due.
type nextReview struct {
	state, interval int32
}

type weightedReview struct {
	nextReview
	probability float32
}

func newWorkloadEstimator(config *Config, params *fsrs.Parameters) *workloadEstimator {
	e := &workloadEstimator{config: config, params: params, intervals: newIntervalRule(config, params)}

	logLimit := math.Log(min(longStabilityStep/(1-math.Exp(-logStabilityStep)), gridMaxStability))
	for i := 0; ; i++ {
		logStability := math.Log(gridMinStability) + float64(logStabilityStep*float64(i))
		if logStability >= logLimit {
			break
		}
		e.stabilities = append(e.stabilities, math.Exp(logStability))
	}
	e.logStabilities = len(e.stabilities)
	for s := e.lastLogStability() + longStabilityStep; s < gridMaxStability; s += longStabilityStep {
		e.stabilities = append(e.stabilities, s)
	}
	e.computeCosts()
	return e
}

func (e *workloadEstimator) lastLogStability() float64 {
	return e.stabilities[e.logStabilities-1]
}

func (e *workloadEstimator) states() int {
	return len(e.stabilities) * gridDifficulties
}

// memory returns the memory state of a grid state.
func (e *workloadEstimator) memory(state int) fsrs.MemoryState {
	return fsrs.MemoryState{
		Stability:  e.stabilities[state/gridDifficulties],
		Difficulty: fsrs.DMin + (fsrs.DMax-fsrs.DMin)*float64(state%gridDifficulties)/(gridDifficulties-1),
	}
}

// next returns the grid state for a memory state, rounded as in fsrs-rs, and
// its interval.
func (e *workloadEstimator) next(memory fsrs.MemoryState) nextReview {
	var s float64
	if last := e.lastLogStability(); memory.Stability <= last {
		s = math.Ceil(math.Log(memory.Stability/gridMinStability) / logStabilityStep)
	} else {
		s = float64(e.logStabilities-1) + math.Ceil((memory.Stability-last)/longStabilityStep)
	}
	s = min(s, float64(len(e.stabilities)-1))
	d := min((memory.Difficulty-fsrs.DMin)/(fsrs.DMax-fsrs.DMin)*gridDifficulties, gridDifficulties-1)
	return nextReview{
		state:    int32(int(s)*gridDifficulties + int(d)),
		interval: int32(e.intervals.days(memory.Stability)),
	}
}

// computeCosts fills costs from the last day to the first. A review on a day
// leads only to later days, so their costs are already known.
func (e *workloadEstimator) computeCosts() {
	states := e.states()
	// Each state has the three passing ratings and one kind of lapse. Lapses
	// that end in the same state share the outcome of their relearning steps.
	passes := make([][3]weightedReview, states)
	lapses := make([]struct {
		kind        int32
		probability float32
	}, states)
	reviewCost := make([]float32, states)
	kinds := make(map[nextReview]int32)
	var lapsed []fsrs.MemoryState

	costs := &e.config.StateRatingCosts[reviewCosts]
	for state := range states {
		memory := e.memory(state)
		elapsed := e.intervals.days(memory.Stability)
		next := e.params.NextStates(&memory, e.params.RequestRetention, uint64(elapsed))
		probability := e.ratingProbabilities(elapsed, memory.Stability)

		cost := 0.0
		for i, p := range probability {
			cost += float64(p * costs[i])
		}
		reviewCost[state] = float32(cost)
		for i, pass := range [3]fsrs.MemoryState{next.Hard.Memory, next.Good.Memory, next.Easy.Memory} {
			passes[state][i] = weightedReview{e.next(pass), float32(probability[i+1])}
		}

		lapse := e.next(next.Again.Memory)
		kind, known := kinds[lapse]
		if !known {
			kind = int32(len(lapsed))
			kinds[lapse] = kind
			lapsed = append(lapsed, next.Again.Memory)
		}
		lapses[state].kind = kind
		lapses[state].probability = float32(probability[0])
	}

	relearned, relearningCost := e.relearnAll(lapsed)

	days := e.config.LearnSpan
	e.costs = make([]float32, (days+1)*states)
	lapseCost := make([]float32, len(relearned))
	for day := days - 1; day >= 0; day-- {
		for kind, outcomes := range relearned {
			cost := relearningCost[kind]
			for _, o := range outcomes {
				cost += float32(o.probability * e.costFrom(day, o.nextReview))
			}
			lapseCost[kind] = cost
		}
		row := e.costs[day*states:][:states]
		for state := range row {
			lapse := lapses[state]
			cost := reviewCost[state] + float32(lapse.probability*lapseCost[lapse.kind])
			for _, pass := range passes[state] {
				cost += float32(pass.probability * e.costFrom(day, pass.nextReview))
			}
			row[state] = cost
		}
	}
}

// costFrom returns the expected cost of the reviews after the one on day.
func (e *workloadEstimator) costFrom(day int, next nextReview) float32 {
	due := day + int(next.interval)
	if due >= e.config.LearnSpan {
		return 0
	}
	return e.costs[due*e.states()+int(next.state)]
}

// ratingProbabilities returns the probability of each rating of a review.
func (e *workloadEstimator) ratingProbabilities(elapsed, stability float64) [4]float64 {
	recall := e.params.ForgettingCurve(elapsed, stability)
	passes := &e.config.ReviewRatingProb
	return [4]float64{1 - recall, recall * passes[0], recall * passes[1], recall * passes[2]}
}

// relearnAll calls relearn for each memory state, on up to GOMAXPROCS
// goroutines.
func (e *workloadEstimator) relearnAll(lapsed []fsrs.MemoryState) ([][]weightedReview, []float32) {
	outcomes := make([][]weightedReview, len(lapsed))
	costs := make([]float32, len(lapsed))
	var wg sync.WaitGroup
	var next atomic.Int64
	for range min(runtime.GOMAXPROCS(0), len(lapsed)) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(lapsed); i = int(next.Add(1)) - 1 {
				var cost float64
				outcomes[i], cost = e.relearn(lapsed[i])
				costs[i] = float32(cost)
			}
		})
	}
	wg.Wait()
	return outcomes, costs
}

// relearn returns where the relearning steps of a lapse lead and their expected
// cost.
func (e *workloadEstimator) relearn(memory fsrs.MemoryState) ([]weightedReview, float64) {
	var outcomes []weightedReview
	index := make(map[nextReview]int)
	total := 0.0
	e.relearningSteps().walk(memory, noFirstRating, func(memory fsrs.MemoryState, probability, cost float64) {
		total += float64(probability * cost)
		next := e.next(memory)
		i, known := index[next]
		if !known {
			i = len(outcomes)
			index[next] = i
			outcomes = append(outcomes, weightedReview{nextReview: next})
		}
		outcomes[i].probability += float32(probability)
	})
	return outcomes, total
}

// deck returns the expected cost of the existing cards and of the new ones that
// complete the deck.
func (e *workloadEstimator) deck(existing []Card) float64 {
	total := 0.0
	newCards := e.config.DeckSize
	for i := range existing {
		if card := &existing[i]; card.State != fsrs.New {
			newCards--
			total += e.existingCard(card)
		}
	}
	for day := 0; day < e.config.LearnSpan && newCards > 0 && e.config.LearnLimit > 0; day++ {
		introduced := min(newCards, e.config.LearnLimit)
		total += float64(introduced) * e.newCard(day)
		newCards -= introduced
	}
	return total
}

// newCard returns the expected cost of a card introduced on a day.
func (e *workloadEstimator) newCard(day int) float64 {
	total := 0.0
	for i, first := range e.config.FirstRatingProb {
		rating := fsrs.Rating(i + 1)
		memory := e.params.NextState(nil, e.params.RequestRetention, 0, rating).Memory
		e.learningSteps().walk(memory, rating, func(memory fsrs.MemoryState, probability, cost float64) {
			total += float64(first * probability * (cost + float64(e.costFrom(day, e.next(memory)))))
		})
	}
	return total
}

// existingCard returns the expected cost of a card that was already reviewed.
// Its next review uses the card's own state and dates instead of the grid.
func (e *workloadEstimator) existingCard(card *Card) float64 {
	due := max(card.Due, 0)
	if due >= float64(e.config.LearnSpan) || e.config.suspends(card) {
		return 0
	}
	day := int(due)
	elapsed := elapsedDays(card, day)
	memory := fsrs.MemoryState{Stability: card.Stability, Difficulty: card.Difficulty}
	next := e.params.NextStates(&memory, e.params.RequestRetention, uint64(elapsed))
	probability := e.ratingProbabilities(elapsed, card.Stability)
	costs := &e.config.StateRatingCosts[reviewCosts]

	total := 0.0
	e.relearningSteps().walk(next.Again.Memory, noFirstRating, func(memory fsrs.MemoryState, path, cost float64) {
		total += float64(probability[0] * path * (costs[0] + cost + float64(e.costFrom(day, e.next(memory)))))
	})
	for i, pass := range [3]fsrs.MemoryState{next.Hard.Memory, next.Good.Memory, next.Easy.Memory} {
		total += float64(probability[i+1] * (costs[i+1] + float64(e.costFrom(day, e.next(pass)))))
	}
	return total
}

func (e *workloadEstimator) learningSteps() steps {
	return steps{e.params, &e.config.StateRatingCosts[learningCosts], &e.config.LearningStepTransitions, e.config.LearningStepCount}
}

func (e *workloadEstimator) relearningSteps() steps {
	return steps{e.params, &e.config.StateRatingCosts[relearningCosts], &e.config.RelearningStepTransitions, e.config.RelearningStepCount}
}
