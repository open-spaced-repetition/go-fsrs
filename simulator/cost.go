package simulator

import (
	"context"
	"math"
	"sync"
	"sync/atomic"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// minSampleSize is the number of simulations averaged for horizons of a year or
// more.
const minSampleSize = 16

// sampleSize returns how many simulations to average for a horizon, as in
// fsrs-rs. Shorter runs are noisier and cheaper, so they get more seeds.
func sampleSize(learnSpan int) int {
	switch {
	case learnSpan <= 30:
		return 180
	case learnSpan < 365:
		days := float64(learnSpan)
		return int(math.Round(minSampleSize / (8.20e-7*days*days + 2.41e-3*days + 1.30e-2)))
	default:
		return minSampleSize
	}
}

// averageCostPerMemorized simulates the deck at the given desired retention,
// which replaces the one of the scheduler, and returns the study cost in seconds
// per card memorized on the last day, averaged over sampleSize seeds.
//
// Every call uses the same seeds, so two retentions differ by their effect and
// not by the draws. The average does not depend on workers, the maximum number
// of goroutines; values below 1 mean 1.
//
// A run that ends with no memorized cards is an error. It means that the config
// never lets a card be studied, so no retention is better than another. When
// ctx is cancelled, the runs stop and its error is returned.
func averageCostPerMemorized(ctx context.Context, config Config, scheduler *fsrs.Scheduler, retention float64, existing []Card, workers int) (float64, error) {
	if err := validateScheduler(scheduler); err != nil {
		return 0, err
	}
	policy := scheduler.Config()
	policy.RequestRetention = retention
	scheduler, err := fsrs.NewScheduler(scheduler.Model(), policy)
	if err != nil {
		return 0, err
	}
	costs := make([]float64, sampleSize(config.LearnSpan))

	var (
		wg       sync.WaitGroup
		next     atomic.Int64
		failOnce sync.Once
		failure  error
	)
	for range max(min(workers, len(costs)), 1) {
		wg.Go(func() {
			for {
				seed := int(next.Add(1)) - 1
				if seed >= len(costs) {
					return
				}
				cost, err := costPerMemorized(ctx, config, scheduler, uint64(seed), existing)
				if err != nil {
					// Every failure is common to all seeds, so the
					// other workers stop on their own.
					failOnce.Do(func() { failure = err })
					return
				}
				costs[seed] = cost
			}
		})
	}
	wg.Wait()
	if failure != nil {
		return 0, failure
	}

	// Summing in seed order gives the same rounding for any number of workers.
	total := 0.0
	for _, cost := range costs {
		total += cost
	}
	return total / float64(len(costs)), nil
}

// costPerMemorized returns the cost per memorized card of a single run.
func costPerMemorized(ctx context.Context, config Config, scheduler *fsrs.Scheduler, seed uint64, existing []Card) (float64, error) {
	summary, err := summarize(ctx, config, scheduler, seed, existing)
	if err != nil {
		return 0, err
	}
	if summary.Memorized <= 0 {
		return 0, &fsrs.Error{Code: fsrs.ErrCodeInvalidInput, Message: "simulator: no cards are memorized at the end of the simulation, so it has no cost per memorized card"}
	}
	return summary.Cost / summary.Memorized, nil
}
