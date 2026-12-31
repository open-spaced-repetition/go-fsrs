package simulator_test

import (
	"context"
	"fmt"

	"github.com/open-spaced-repetition/go-fsrs/v4"
	"github.com/open-spaced-repetition/go-fsrs/v4/simulator"
)

func Example() {
	config := simulator.DefaultConfig()
	config.DeckSize = 1000
	config.LearnLimit = 10 // new cards per day

	model, err := fsrs.NewFSRS6(fsrs.DefaultFSRS6Config())
	if err != nil {
		panic(err)
	}
	scheduler, err := fsrs.NewScheduler(model, fsrs.DefaultSchedulerConfig())
	if err != nil {
		panic(err)
	}

	// A year of study with the default FSRS weights.
	result, err := simulator.SimulateSummary(config, scheduler, 42, nil)
	if err != nil {
		panic(err)
	}
	fmt.Printf("study time: %.0f minutes per day\n", result.Cost/60/float64(config.LearnSpan))

	// The retention with the least study time per memorized card.
	retention, err := simulator.OptimalRetention(context.Background(), config, scheduler, nil)
	if err != nil {
		panic(err)
	}
	fmt.Printf("suggested retention: %.1f\n", retention)

	// Output:
	// study time: 9 minutes per day
	// suggested retention: 0.7
}
