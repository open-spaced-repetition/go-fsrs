# go-fsrs

[![Go Reference](https://pkg.go.dev/badge/github.com/open-spaced-repetition/go-fsrs/v4.svg)](https://pkg.go.dev/github.com/open-spaced-repetition/go-fsrs/v4) [![Go Report Card](https://goreportcard.com/badge/github.com/open-spaced-repetition/go-fsrs/v4)](https://goreportcard.com/report/github.com/open-spaced-repetition/go-fsrs/v4)
![Go version](https://img.shields.io/github/go-mod/go-version/open-spaced-repetition/go-fsrs) ![Tests](https://img.shields.io/github/actions/workflow/status/open-spaced-repetition/go-fsrs/test.yml?style=flat-square&label=tests) ![License](https://img.shields.io/github/license/open-spaced-repetition/go-fsrs?style=flat-square)

A Go library for building spaced-repetition systems with [FSRS](https://github.com/open-spaced-repetition/free-spaced-repetition-scheduler).

| Package | Description | FSRS Version | Package Version |
|---|---|---|---|
| `go-fsrs` | FSRS scheduler for review flows | ![FSRS](https://img.shields.io/badge/FSRS-v6-blue?style=flat-square) | ![version](https://img.shields.io/github/v/tag/open-spaced-repetition/go-fsrs?style=flat-square) |
| `go-fsrs/optimizer` | Train FSRS parameters from review logs | ![FSRS](https://img.shields.io/badge/FSRS-v6-blue?style=flat-square) | ![status](https://img.shields.io/badge/status-in_development-orange?style=flat-square) |
| `go-fsrs/simulator` | Simulate deck workload and optimal retention | ![FSRS](https://img.shields.io/badge/FSRS-v6-blue?style=flat-square) | ![version](https://img.shields.io/github/v/tag/open-spaced-repetition/go-fsrs?style=flat-square) |

> [!NOTE]
> This page describes v5, which is not released yet. The command below installs
> v4, documented on the [`v4` branch](https://github.com/open-spaced-repetition/go-fsrs/tree/v4).
> To try v5, replace `@latest` with `@main`.

## Install

```bash
go get github.com/open-spaced-repetition/go-fsrs/v4@latest
```

## Quick start

```go
package main

import (
	"fmt"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

func main() {
	model, err := fsrs.NewFSRS6(fsrs.DefaultFSRS6Config())
	if err != nil {
		panic(err)
	}
	s, err := fsrs.NewScheduler(model, fsrs.DefaultSchedulerConfig())
	if err != nil {
		panic(err)
	}

	now := time.Now()
	card := fsrs.NewCard(now)

	// Preview all four ratings, then apply one.
	preview, err := s.Repeat(card, now)
	if err != nil {
		panic(err)
	}
	fmt.Println(preview[fsrs.Good])

	review, err := s.Next(card, now, fsrs.Good)
	if err != nil {
		panic(err)
	}
	card = review.Card
}
```

The model predicts how well a card is remembered, and the scheduler decides when
it is due. Each has its own config:

| Config | Fields |
|---|---|
| `FSRS6Config` | `Weights`, `EnableShortTerm`, `NumRelearningSteps` |
| `SchedulerConfig` | `RequestRetention`, `MaximumInterval`, `EnableFuzz`, `LearningSteps`, `RelearningSteps` |

`NewFSRS6` clips the weights to the supported ranges. Any other invalid value is
an error. Both the model and the scheduler are immutable and safe for concurrent
use, and several schedulers can share a model.

See the [GoDoc](https://pkg.go.dev/github.com/open-spaced-repetition/go-fsrs/v4) for the full API reference.

## API

### Scheduler

`*Scheduler` walks a `Card` through its lifecycle (New → Learning → Review →
Relearning), applies learning steps, optionally fuzzes intervals, and validates
all input with structured errors. This is the entry point for most applications:

| Method | Returns | Purpose |
|---|---|---|
| `Repeat(card, now)` | `(RecordLog, error)` | Returns the result of each potential rating. |
| `Next(card, now, grade)` | `(SchedulingInfo, error)` | Reviews the card with a given rating; returns the updated card + `ReviewLog`. |
| `Retrievability(card, now)` | `(float64, error)` | Current probability of recall. |
| `Reschedule(card, reviews, opts)` | `(RescheduleResult, error)` | Replay a review history; rebuild state and due date. |
| `Forget(card, now, resetCount)` | `(SchedulingInfo, error)` | Reset a card to `New`, preserving its `ReviewLog`. |
| `Rollback(card, log)` | `(Card, error)` | Revert a review using its `ReviewLog`. |
| `MemoryState(history, start)` | `(*MemoryState, error)` | Derive stability/difficulty from `ReviewEntries`. |
| `HistoricalMemoryStates(history, start)` | `([]MemoryState, error)` | All intermediate memory states. |
| `NextState(state, retention, days, grade)` | `ItemState` | Memory and ideal interval after a rating, with no steps, rounding or fuzz. |
| `NextStates(state, retention, days)` | `NextStates` | The same for all four ratings. |
| `ApplyFuzz(interval, elapsedDays, enable)` | `float64` | Fuzz an interval computed outside the scheduler. |
| `Model()` / `Config()` | `Model` / `SchedulerConfig` | The model and a copy of the config. |

Set `EnableFuzz` in the config to spread reviews across nearby days. The
randomness is seeded per review for reproducibility.

### Model

`Model` is the raw FSRS algorithm. It has no card states, learning steps or fuzz.
`FSRS6` is the only model so far:

| Method | Returns | Purpose |
|---|---|---|
| `Step(state, elapsedDays, grade)` | `MemoryState` | Memory after a review. A `nil` state is a new card. |
| `NextInterval(state, retention)` | `float64` | Days until recall falls to the retention. |
| `ForgettingCurve(state, elapsedDays)` | `float64` | Probability of recall. |
| `MemoryStateFromSM2(ease, interval, retention)` | `(*MemoryState, error)` | Approximate memory of a card scheduled with SM-2. |

```go
state := model.Step(&fsrs.MemoryState{Stability: 5, Difficulty: 5}, 3, fsrs.Good)
fmt.Println(model.NextInterval(state, 0.9))
```

### Weights

FSRS v6 uses a 21-element weight vector (`FSRS6Weights` = `[21]float64`). [`DefaultFSRS6Weights()`](https://github.com/open-spaced-repetition/awesome-fsrs/wiki/The-Algorithm#default-parameters) returns the built-in baseline; the helpers below convert from older formats:

| Helper | Input | Converts from |
|---|---|---|
| `ConvertV5Weights` | `[19]float64` | FSRS v5 |
| `ConvertV45Weights` | `[17]float64` | FSRS v4.5 |
| `MigrateFSRS6Weights` | `[]float64` | Auto-detect (17/19/21) |

### Simulator

The `simulator` package, added in v4.2, predicts the workload and the retention
of a deck over the coming days:

```go
config := simulator.DefaultConfig()
config.DeckSize = 1000
config.LearnLimit = 10 // new cards per day

// A year of study with the scheduler created above.
result, err := simulator.SimulateSummary(config, s, 42, nil)
if err != nil {
	panic(err)
}
fmt.Printf("study time: %.0f minutes per day\n", result.Cost/60/float64(config.LearnSpan))

// The retention with the least study time per memorized card.
retention, err := simulator.OptimalRetention(context.Background(), config, s, nil)
if err != nil {
	panic(err)
}
fmt.Printf("suggested retention: %.1f\n", retention)
```

| Function | Purpose |
|---|---|
| `Simulate` | Daily reviews, new cards, study time and memorized cards. |
| `SimulateSummary` | The totals of the same run, faster. |
| `OptimalRetention` | Suggests the retention with the least study time per memorized card. |
| `ExpectedWorkload` | Estimates the study time of a new card without random sampling. |
| `ExpectedWorkloadWithExistingCards` | The same estimate for a whole deck. |
| `ConfigFromHistory` | Builds a `Config` from a person's review history. |

All of them except `ExpectedWorkload` and `ConfigFromHistory` can start from cards
already in progress. The suggested retention weighs only study time and is never
applied on its own. See the
[GoDoc](https://pkg.go.dev/github.com/open-spaced-repetition/go-fsrs/v4/simulator)
for the limits of each one.

### Errors

Invalid input returns a typed `*fsrs.Error` with a machine-readable `Code`,
compatible with `errors.Is` / `errors.As`:

```go
var fsrsErr *fsrs.Error
if errors.As(err, &fsrsErr) {
	fmt.Println(fsrsErr.Code) // e.g. fsrs.ErrCodeInvalidInput
}
```

## Migrating

See [MIGRATION.md](./MIGRATION.md) for the changes from v4 to v5, and for the
v3 -> v4 migration guide, including API changes, parameter and weight conversion,
persisted-card repair, and review-log caveats.

## Contributing

Pull requests are welcome. Suggestions, bug reports, and feature ideas belong in [Issues](https://github.com/open-spaced-repetition/go-fsrs/issues).

For algorithm design discussions, please use the [discussions page](https://github.com/orgs/open-spaced-repetition/discussions).
