// Package simulator simulates spaced-repetition review flows over synthetic
// card decks, reporting workload and retention outcomes for a given scheduler
// configuration. It ports the simulator from fsrs-rs (src/simulation.rs) to Go
// and supports FSRS-6 only.
//
// Simulate runs a deck day by day, starting from existing cards, new cards or
// both. Each day it studies the reviews that are due and then introduces new
// cards, within the daily limits of Config. Cards that do not fit in a day wait
// for the next one. SimulateSummary returns only the totals of the same run.
package simulator

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// Rows of Config.StateRatingCosts.
const (
	learningCosts = iota
	reviewCosts
	relearningCosts
)

// Simulate studies a deck of Config.DeckSize cards for Config.LearnSpan days
// and returns the daily series and the final cards.
//
// The deck starts with the existing cards, which may be nil, and is filled with
// new cards. More existing cards than DeckSize, or one with invalid values, is
// an error. The slice is not modified, and Result.Cards keeps its order.
// Existing cards that are overdue are due on the first day. The ones in the New
// state are introduced before the generated cards, whatever their Due, and the
// ones in Learning or Relearning are treated as reviews.
//
// A review postponed by a daily limit is evaluated with the longer elapsed
// time. A card suspended by Config.SuspendAfterLapses is not reviewed again,
// but still counts toward the memorized cards.
//
// All cards share params, whose weights are clipped and then validated as in
// fsrs.NewFSRSWithError. Intervals target Parameters.RequestRetention and are
// never fuzzed, so EnableFuzz is ignored.
// The same-day steps follow the step counts and tables of Config, not
// Parameters.LearningSteps or Parameters.RelearningSteps.
//
// The same arguments always give the same result on a given platform, and a
// longer LearnSpan does not change the earlier days. With a LearnSpan of 0 the
// daily series are empty and no card is studied.
func Simulate(config Config, params fsrs.Parameters, seed uint64, existing []Card) (Result, error) {
	s, err := prepare(&config, params, seed, existing)
	if err != nil {
		return Result{}, err
	}
	s.result.MemorizedCountPerDay = make([]float64, config.LearnSpan)
	if err := s.run(context.Background()); err != nil {
		return Result{}, err
	}
	return s.result, nil
}

// SimulateSummary runs the same simulation as Simulate and returns only its
// totals, which are equal to the ones of the full result. It is faster because
// it estimates the memorized cards only on the last day.
func SimulateSummary(config Config, params fsrs.Parameters, seed uint64, existing []Card) (SummaryResult, error) {
	return summarize(context.Background(), config, params, seed, existing)
}

// summarize is SimulateSummary with cancellation.
func summarize(ctx context.Context, config Config, params fsrs.Parameters, seed uint64, existing []Card) (SummaryResult, error) {
	s, err := prepare(&config, params, seed, existing)
	if err != nil {
		return SummaryResult{}, err
	}
	if err := s.run(ctx); err != nil {
		return SummaryResult{}, err
	}

	summary := SummaryResult{Cards: s.result.Cards}
	for day := range config.LearnSpan {
		summary.ReviewCount += s.result.ReviewCountPerDay[day]
		summary.LearnCount += s.result.LearnCountPerDay[day]
		summary.Cost += s.result.CostPerDay[day]
	}
	if config.LearnSpan > 0 {
		summary.Memorized = s.memorized(config.LearnSpan - 1)
	}
	return summary, nil
}

// prepare validates the input of a run and sets it up.
func prepare(config *Config, params fsrs.Parameters, seed uint64, existing []Card) (*simulation, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	scheduler, err := fsrs.NewFSRSWithError(params)
	if err != nil {
		return nil, err
	}
	if len(existing) > config.DeckSize {
		return nil, &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: fmt.Sprintf("simulator: %d existing cards do not fit in Config.DeckSize %d", len(existing), config.DeckSize)}
	}
	for i := range existing {
		if err := existing[i].validate(i); err != nil {
			return nil, err
		}
	}
	draw := rand.New(rand.NewPCG(seed, 0)).Float64
	return newSimulation(config, &scheduler.Parameters, draw, existing), nil
}

// simulation holds the state of a run in progress.
type simulation struct {
	config *Config
	// params comes from fsrs.NewFSRSWithError or fsrs.DefaultParam, so its
	// Decay and Factor match its weights.
	params *fsrs.Parameters
	draw   func() float64

	// intervalPerStability converts a stability to the interval that reaches
	// the requested retention. FSRS intervals are proportional to stability.
	intervalPerStability float64
	// maxInterval is the interval cap, in whole days.
	maxInterval float64

	// dueByDay holds the indexes into result.Cards of the reviews due on each
	// day. Suspended cards and cards due after the last day are left out.
	dueByDay [][]int
	// nextNew is the index from which to look for the next new card. New
	// cards are introduced in deck order.
	nextNew    int
	introduced uint64
	// result.MemorizedCountPerDay is nil when the series is not needed.
	result Result
}

func newSimulation(config *Config, params *fsrs.Parameters, draw func() float64, existing []Card) *simulation {
	days := config.LearnSpan
	// NextState is the only public source of the interval formula. Any rating
	// gives the same ratio.
	reference := params.NextState(nil, params.RequestRetention, 0, fsrs.Good)
	s := &simulation{
		config:               config,
		params:               params,
		draw:                 draw,
		intervalPerStability: reference.Interval / reference.Memory.Stability,
		maxInterval:          max(math.Floor(min(config.MaximumInterval, params.MaximumInterval)), 1),
		dueByDay:             make([][]int, days),
		result: Result{
			ReviewCountPerDay:     make([]uint64, days),
			LearnCountPerDay:      make([]uint64, days),
			CostPerDay:            make([]float64, days),
			CorrectCountPerDay:    make([]uint64, days),
			IntroducedCountPerDay: make([]uint64, days),
			Cards:                 make([]Card, config.DeckSize),
		},
	}
	copy(s.result.Cards, existing)
	for i := range existing {
		if existing[i].State != fsrs.New {
			s.introduced++
			s.enqueue(i)
		}
	}
	return s
}

// run simulates every day and then dates the cards that are still new. It stops
// between days when ctx is cancelled and returns the context's error.
func (s *simulation) run(ctx context.Context) error {
	for day := range s.config.LearnSpan {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.runDay(day)
	}
	// As in fsrs-rs, new cards are planned at LearnLimit per day, and the ones
	// already late wait for the day after the run.
	position := 0
	for _, learned := range s.result.LearnCountPerDay {
		position += int(learned)
	}
	for ; s.findNew(); s.nextNew++ {
		due := s.config.LearnSpan
		if s.config.LearnLimit > 0 {
			due = max(due, position/s.config.LearnLimit)
		}
		s.result.Cards[s.nextNew].Due = float64(due)
		position++
	}
	return nil
}

// findNew moves nextNew to the next new card and reports whether there is one.
func (s *simulation) findNew() bool {
	cards := s.result.Cards
	for s.nextNew < len(cards) && cards[s.nextNew].State != fsrs.New {
		s.nextNew++
	}
	return s.nextNew < len(cards)
}

// enqueue adds a reviewed card to the day it is due, or to the first day when
// it is overdue, if the run reaches that day and the card is not suspended.
func (s *simulation) enqueue(index int) {
	card := &s.result.Cards[index]
	if limit := s.config.SuspendAfterLapses; limit > 0 && card.Lapses >= uint64(limit) {
		return
	}
	if due := max(card.Due, 0); due < float64(len(s.dueByDay)) {
		day := int(due)
		s.dueByDay[day] = append(s.dueByDay[day], index)
	}
}

// runDay studies the cards of a day within the daily limits, reviews before new
// cards, and records its totals. An interval is at least one day, so no card is
// added to the day being processed.
func (s *simulation) runDay(day int) {
	cards := s.result.Cards
	due := s.dueByDay[day]
	slices.SortFunc(due, func(a, b int) int {
		return cmp.Or(compareStudyOrder(&cards[a], &cards[b]), cmp.Compare(a, b))
	})
	for _, index := range due {
		card := &cards[index]
		if s.canReview(day) {
			s.review(card, day)
		} else {
			card.Due = float64(day + 1)
		}
		s.enqueue(index)
	}
	s.dueByDay[day] = nil

	for s.canLearn(day) && s.findNew() {
		s.learn(&cards[s.nextNew], day)
		s.enqueue(s.nextNew)
	}

	s.result.IntroducedCountPerDay[day] = s.introduced
	if s.result.MemorizedCountPerDay != nil {
		s.result.MemorizedCountPerDay[day] = s.memorized(day)
	}
}

// memorized sums the recall probabilities at the end of a day. Summing in deck
// order keeps the estimate identical for any LearnSpan.
func (s *simulation) memorized(day int) float64 {
	total := 0.0
	for i := range s.result.Cards {
		if card := &s.result.Cards[i]; card.State != fsrs.New {
			total += s.recall(elapsedDays(card, day), card.Stability)
		}
	}
	return total
}

// recall is Parameters.ForgettingCurve without recomputing the decay factor on
// every call. Card stabilities are already within the bounds it enforces.
func (s *simulation) recall(elapsed, stability float64) float64 {
	return math.Pow(1+s.params.Factor*elapsed/stability, s.params.Decay)
}

// elapsedDays counts the days since the last review as whole calendar days,
// like the scheduler. Only existing cards can have a fractional LastDate.
func elapsedDays(card *Card, day int) float64 {
	return float64(day) - math.Floor(card.LastDate)
}

// withinCost reports whether another card can start on a day. The limit is
// checked before each card, so the one that crosses it is studied in full.
func (s *simulation) withinCost(day int) bool {
	return s.result.CostPerDay[day] <= s.config.MaxCostPerDay
}

// canReview reports whether the daily limits allow another review.
func (s *simulation) canReview(day int) bool {
	return s.result.ReviewCountPerDay[day] < uint64(s.config.ReviewLimit) && s.withinCost(day)
}

// canLearn reports whether the daily limits allow another new card.
func (s *simulation) canLearn(day int) bool {
	learned := s.result.LearnCountPerDay[day]
	if !s.config.NewCardsIgnoreReviewLimit &&
		learned+s.result.ReviewCountPerDay[day] >= uint64(s.config.ReviewLimit) {
		return false
	}
	return learned < uint64(s.config.LearnLimit) && s.withinCost(day)
}

// compareStudyOrder orders reviews due on the same day: the easiest first in
// steps of 0.01 of difficulty, which is the default review priority in fsrs-rs.
// The caller breaks ties by deck position.
func compareStudyOrder(a, b *Card) int {
	return cmp.Compare(int(a.Difficulty*100), int(b.Difficulty*100))
}

// learn gives a new card its first rating and learning steps.
func (s *simulation) learn(card *Card, day int) {
	rating := fsrs.Rating(weightedIndex(s.config.FirstRatingProb[:], s.draw()) + 1)
	memory := s.params.NextState(nil, s.params.RequestRetention, 0, rating).Memory
	memory, cost := simulateSteps(
		s.params, memory, rating,
		&s.config.StateRatingCosts[learningCosts],
		&s.config.LearningStepTransitions,
		s.config.LearningStepCount,
		s.draw,
	)
	s.introduced++
	s.result.LearnCountPerDay[day]++
	s.result.CostPerDay[day] += cost
	s.schedule(card, memory, day)
}

// review rates a card that is due, with its relearning steps when forgotten.
func (s *simulation) review(card *Card, day int) {
	elapsed := elapsedDays(card, day)
	recalled := s.draw() < s.recall(elapsed, card.Stability)
	rating := fsrs.Again
	if recalled {
		rating = fsrs.Rating(weightedIndex(s.config.ReviewRatingProb[:], s.draw())) + fsrs.Hard
	}

	memory := fsrs.MemoryState{Stability: card.Stability, Difficulty: card.Difficulty}
	memory = s.params.NextState(&memory, s.params.RequestRetention, uint64(elapsed), rating).Memory
	cost := s.config.StateRatingCosts[reviewCosts][rating-1]
	if recalled {
		s.result.CorrectCountPerDay[day]++
	} else {
		card.Lapses++
		var stepsCost float64
		memory, stepsCost = simulateSteps(
			s.params, memory, noFirstRating,
			&s.config.StateRatingCosts[relearningCosts],
			&s.config.RelearningStepTransitions,
			s.config.RelearningStepCount,
			s.draw,
		)
		cost += stepsCost
	}
	s.result.ReviewCountPerDay[day]++
	s.result.CostPerDay[day] += cost
	s.schedule(card, memory, day)
}

// schedule stores the memory state a card ends the day with and sets its next
// due day.
func (s *simulation) schedule(card *Card, memory fsrs.MemoryState, day int) {
	interval := math.Round(memory.Stability * s.intervalPerStability)
	card.State = fsrs.Review
	card.Stability = memory.Stability
	card.Difficulty = memory.Difficulty
	card.LastDate = float64(day)
	card.Interval = max(min(interval, s.maxInterval), 1)
	card.Due = card.ScheduledDue()
	card.Reps++
}
