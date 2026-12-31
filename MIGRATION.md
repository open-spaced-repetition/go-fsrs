# Migrating go-fsrs

- [From v4 to v5](#from-v4-to-v5)
- [From v3 to v4](#from-v3-to-v4)

## From v4 to v5

v5 is in development, and its module path is still `/v4`. It separates the
memory model from the scheduler, so that other FSRS versions can use the same
scheduler. With FSRS-6, schedules are identical to v4, and stored cards and
review logs need no change.

```go
// v4
p := fsrs.DefaultParam()
p.W = weights
p.RequestRetention = 0.85
f, err := fsrs.NewFSRSWithError(p)

// v5
modelConfig := fsrs.DefaultFSRS6Config()
modelConfig.Weights = weights
model, err := fsrs.NewFSRS6(modelConfig)
if err != nil {
	return err
}
config := fsrs.DefaultSchedulerConfig()
config.RequestRetention = 0.85
s, err := fsrs.NewScheduler(model, config)
if err != nil {
	return err
}
```

| v4 | v5 |
| --- | --- |
| `Parameters`, `DefaultParam()` | `FSRS6Config`, `DefaultFSRS6Config()` for `Weights` and `EnableShortTerm`; `SchedulerConfig`, `DefaultSchedulerConfig()` for the other fields |
| `NewFSRS(p)`, `NewFSRSWithError(p)` | `NewFSRS6(modelConfig)` and `NewScheduler(model, config)` |
| `*FSRS` | `*Scheduler`, with the same methods except the ones below |
| `f.W`, `f.EnableShortTerm` | `model.Config().Weights`, `model.Config().EnableShortTerm` |
| `f.RequestRetention` and the other fields | `s.Config()` |
| `p.Validate()` | `modelConfig.Validate()` and `config.Validate()` |
| `f.MemoryStateFromSM2(...)` | `model.MemoryStateFromSM2(...)` |
| `ForgettingCurve(elapsedDays, stability)` | `model.ForgettingCurve(fsrs.MemoryState{Stability: stability}, elapsedDays)`; FSRS-6 does not use the difficulty here |
| `p.NextState(...)`, `p.NextStates(...)`, `p.ApplyFuzz(...)` | The same methods on `*Scheduler` |
| `p.NewBasicScheduler(card, now)`, `p.NewLongTermScheduler(card, now)` | `NewScheduler`; the long-term rules apply when `EnableShortTerm` is false |
| `Scheduler`, one pass over a card, with `Preview()` and `Review(grade)` | `s.Repeat(card, now)` and `s.Next(card, now, grade)`, which return errors. `Scheduler` is now the type that replaces `*FSRS` |
| `Parameters.Decay`, `Parameters.Factor` | Removed; they always follow `W[20]` |
| `Weights`, `DefaultWeights()`, `MigrateWeights()` | `FSRS6Weights`, `DefaultFSRS6Weights()`, `MigrateFSRS6Weights()` |
| `simulator` functions with `Parameters` | The same functions with a `*fsrs.Scheduler` |

What behaves differently:

- Weights outside the supported ranges are still clipped, but any other invalid
  value is an error, and so are weights that are all zero. When a value was
  still invalid after clipping, `NewFSRS` replaced every parameter, including
  the weights, with the defaults.
- `NextState`, `NextStates` and `ForgettingCurve` always use the clipped weights.
  In v4, a `Parameters` that did not come from `NewFSRS` used them as given.
- A `Scheduler` cannot be changed after it is created. To change the retention,
  edit a copy from `s.Config()` and call `NewScheduler` with `s.Model()`.
- `NumRelearningSteps` in `FSRS6Config` must match the number of
  `RelearningSteps` when either is above one, because it limits two weights. v4
  read it from the steps.
- Decoding JSON into `FSRS6Weights` fails unless it has exactly 21 values.

The JSON of a stored `Parameters` can be decoded into both configs:

```go
modelConfig := fsrs.DefaultFSRS6Config()
config := fsrs.DefaultSchedulerConfig()
if err := json.Unmarshal(data, &modelConfig); err != nil {
	return err
}
if err := json.Unmarshal(data, &config); err != nil {
	return err
}
modelConfig.NumRelearningSteps = len(config.RelearningSteps)
```

## From v3 to v4

This guide covers v3.x (tested with v3.3.1) to v4.x. v4 changes the module
path, uses FSRS-6, returns errors from scheduling calls, and validates
persisted cards. Its examples use the v4 API; to reach v5, apply the section
above afterwards. Back up cards, logs, and parameters before starting: v4
writes fields that v3 ignores, so rolling back to v3 loses data.

### Compatibility at a glance

| Area | v3 | v4 | Action |
| --- | --- | --- | --- |
| Module path | `.../go-fsrs/v3` | `.../go-fsrs/v4` | Change the import |
| Go version | 1.21 | 1.27 | Upgrade the toolchain |
| Algorithm | FSRS-5, 19 weights | FSRS-6, 21 weights | Convert weights |
| `Repeat` / `Next` | No error | Returns `error` | Handle the error |
| Retrievability | `GetRetrievability` | `Retrievability` + error | Rename and handle error |
| Card | No `RemainingSteps`, has `ElapsedDays` | `RemainingSteps`, no `ElapsedDays` | Choose a step policy |
| Review log | No memory fields | Adds `Due`, `Stability`, `Difficulty`, `RemainingSteps` | Enrich or audit-only |
| Parameters | No learning steps | `LearningSteps` / `RelearningSteps` | Set defaults or custom values |
| `NewCard()` | `Due` is zero | `Due` defaults to now | Pass an explicit time if needed |

### 1. Migrate the API

```go
// v3
import "github.com/open-spaced-repetition/go-fsrs/v3"

// v4
import "github.com/open-spaced-repetition/go-fsrs/v4"
```

```bash
go mod edit -go=1.27
go get github.com/open-spaced-repetition/go-fsrs/v4@latest
```

Since v4.2, Go 1.27 is the minimum toolchain: the module no longer builds with
Go 1.26. Upgrade the toolchain before updating the dependency.

`Repeat` and `Next` now return errors:

```go
// v4
preview, err := f.Repeat(card, now)
if err != nil {
	return err
}
info, err := f.Next(card, now, fsrs.Good)
if err != nil {
	return err
}
```

`GetRetrievability` became `Retrievability` and also returns an error:

```go
r, err := f.Retrievability(card, now)
if err != nil {
	return err
}
```

`Rating` adds `Manual` (0); Again..Easy remain 1..4. Add a `Manual` case to
exhaustive switches.

`Weights` changed from `[19]float64` to `[21]float64`:

```go
// oldWeights is a []float64 from storage. For a v3 [19]float64 value, use
// oldWeights[:] (or old.W[:]) to pass a slice.
w, err := fsrs.MigrateWeights(oldWeights)
if err != nil {
	return err
}
p := fsrs.DefaultParam()
p.W = w
```

`MigrateWeights` takes a `[]float64` and auto-detects 17, 19, or 21 values.
`ConvertV5Weights` takes a `[19]float64` array and `ConvertV45Weights` takes a
`[17]float64` array. `ConvertV5Weights` sets `W[19] = 0` and `W[20] = 0.5`,
preserving the default v3 decay.

v4 adds `LearningSteps` and `RelearningSteps`. They are used only when
`EnableShortTerm` is true (the default); with `EnableShortTerm = false`, the
long-term scheduler ignores the step lists and `RemainingSteps`. Start from
`DefaultParam()`:

```go
p := fsrs.DefaultParam()
p.LearningSteps = []float64{1, 10} // minutes
p.RelearningSteps = []float64{10}  // minutes
```

v3 had fixed delays (Again 1m, Hard 5m, Good 10m on a new card); v4 defaults
with the short-term scheduler produce 1m/6m/10m. Set the slices explicitly for
specific timing. v4 derives `Decay`/`Factor` from `W[20]`; do not copy the v3
values.

A zero-value `Parameters` is not a usable starting point. `NewFSRS` resets it
to `DefaultParam()` because `RequestRetention = 0` fails validation. Calling a
scheduler directly on a zero-value `Parameters` is worse: the weights are
zero and the nil step slices make every rating graduate. Always start from
`DefaultParam()` or a fully populated config.

`NewFSRS` clips weights to fixed ranges and, if validation still fails,
silently resets **all** parameters to `DefaultParam()`. To catch that error
after clipping, use `NewFSRSWithError` (available since v4.2).

```go
f, err := fsrs.NewFSRSWithError(p)
if err != nil {
	return err
}
```

Call `p.Validate()` first to check the original parameters. Both constructors
can clip weights that pass this check. Read `f.W` after construction if exact
values matter.

| Field | v4 rule |
| --- | --- |
| `W` | All values finite; `W[20] > 0` |
| `RequestRetention` | `(0, 1]` |
| `MaximumInterval` | `(0, 36500]` |
| `LearningSteps` / `RelearningSteps` | Finite and `>= 0` |

v3 had no `Validate`. A v3 configuration with `MaximumInterval > 36500` or
retention outside `(0, 1]` now causes `NewFSRS` to reset every parameter,
including custom weights.

v4 accepts values in `(0, 1]`. For forward compatibility with FSRS-7, prefer
`(0, 1)`: a retention of 1 will no longer be supported.

A v3 `Parameters` JSON has 19 weights and no step fields. Unmarshalling it
directly into v4 leaves `W[19]`/`W[20]` at zero; `NewFSRS` clips `W[20]` to its
minimum, producing the wrong decay, and the steps stay nil. Use a v3-shaped
struct:

```go
type v3Parameters struct {
	RequestRetention float64   `json:"RequestRetention"`
	MaximumInterval  float64   `json:"MaximumInterval"`
	Weights          []float64 `json:"Weights"`
	EnableShortTerm  bool      `json:"EnableShortTerm"`
	EnableFuzz       bool      `json:"EnableFuzz"`
}

var old v3Parameters
if err := json.Unmarshal(data, &old); err != nil {
	return err
}
w, err := fsrs.MigrateWeights(old.Weights)
if err != nil {
	return err
}
p := fsrs.DefaultParam()
p.RequestRetention = old.RequestRetention
p.MaximumInterval = old.MaximumInterval
p.W = w
p.EnableShortTerm = old.EnableShortTerm
p.EnableFuzz = old.EnableFuzz
// Keep v4 defaults, or set p.LearningSteps / p.RelearningSteps.
if err := p.Validate(); err != nil {
	return err
}
```

If your JSON may omit fields, use pointers or a map so missing values keep the
`DefaultParam` defaults.

### 2. Migrate persisted data

| v3 `Card` | v4 `Card` | Action |
| --- | --- | --- |
| `Due` | `Due` | Keep |
| `Stability` | `Stability` | Clamp to `[SMin, SMax]` (`[0.001, 36500]`) on non-New cards (migration recipe below); bounds are new in v4 — v3 allowed values below `SMin` (including zero), above `SMax`, and `NaN` |
| `Difficulty` | `Difficulty` | Clamp to `[DMin, DMax]` (`[1, 10]`) on non-New cards (migration recipe below); bounds unchanged from v3; the recipe maps `NaN` to `DMin` |
| `ElapsedDays` | Removed | Ignore; v4 derives it from `LastReview` |
| `ScheduledDays` | `ScheduledDays` | Reset if above 36500 |
| `Reps`, `Lapses` | `Reps`, `Lapses` | Keep |
| `State` | `State` | Keep |
| `LastReview` | `LastReview` | Keep; repair future values on every card and zero values on non-New cards |
| — | `RemainingSteps` | Choose a policy for Learning/Relearning |

v3 did not persist a step counter. A migrated Learning/Relearning card arrives
with `RemainingSteps = 0`, which makes every rating graduate on the next
review. The counter is only used when `EnableShortTerm` is true; with the
long-term scheduler it is ignored. Choose a policy:

| `RemainingSteps` | Behavior |
| --- | --- |
| `0` | Every rating graduates on the next review |
| `1` | `Good`/`Easy` graduate; `Hard` stays in learning with the hard delay and keeps 1; `Again` restarts the full sequence |
| `len(steps)` | Replay as a fresh card: `Good` moves to the next step when one exists (with a single step it graduates); `Again` restarts at the first; `Hard` uses the hard delay; `Easy` graduates |

These rows assume sub-day step delays. Any applied step of 1440 minutes or
more graduates the card to `Review` instead (`applyStep` switches the state
at `>= 1440`), and `Validate` accepts such steps.

`1` is the last-step state, not "one more Good step". When `len(steps) > 1`,
use `len(steps)` if the card should take another Good step before graduating;
with a single step, Good graduates:

```go
if card.State == fsrs.Learning && len(p.LearningSteps) > 0 {
	card.RemainingSteps = min(max(card.RemainingSteps, 1), len(p.LearningSteps))
}
if card.State == fsrs.Relearning && len(p.RelearningSteps) > 0 {
	card.RemainingSteps = min(max(card.RemainingSteps, 1), len(p.RelearningSteps))
}
```

For a migrated card with `RemainingSteps = 0`, the code above sets 1 (last
step). Set `len(...)` explicitly before this clamp when you want a fresh-card
replay.

v3 allowed stability below `SMin` (including zero) and could leave `NaN`
values. v4 rejects non-finite or sub-minimum memory state on non-New cards.
It does not validate `ScheduledDays`, so reset values above 36500. Use the
same detection logic as the migration tests:

```go
func isFiniteValue(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func needsMigration(card fsrs.Card) bool {
	if card.State != fsrs.New {
		if !isFiniteValue(card.Stability) || card.Stability < fsrs.SMin || card.Stability > fsrs.SMax ||
			!isFiniteValue(card.Difficulty) || card.Difficulty < fsrs.DMin || card.Difficulty > fsrs.DMax {
			return true
		}
	}
	return card.ScheduledDays > 36500
}
```

The upper-bound checks are deliberately stricter than validation: the recipe
normalizes above-maximum values too. Run the detector over persisted cards and
migrate only the flagged ones. `needsMigration` covers memory state and
`ScheduledDays` only; run the `LastReview` check below on every card.

```go
func clampMemory(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	return math.Max(lo, math.Min(v, hi))
}

func migrateCard(card fsrs.Card, now time.Time) fsrs.Card {
	if card.State != fsrs.New {
		card.Stability = clampMemory(card.Stability, fsrs.SMin, fsrs.SMax)
		card.Difficulty = clampMemory(card.Difficulty, fsrs.DMin, fsrs.DMax)
	}
	if card.ScheduledDays > 36500 {
		card.ScheduledDays = 0
		card.Due = now
	}
	return card
}
```

`SMax`/`DMax` are saturation limits: v4 rejects only non-finite or sub-minimum
values, while the scheduler clamps above-maximum values. The recipe
normalizes them too, which is stricter than validation. The recipe is
idempotent; the next review recalculates `ScheduledDays`, and the first
post-migration `ReviewLog` records the migrated card's pre-review
`ScheduledDays` (0 after the reset), so a corrupt value such as `2^63` from a
NaN interval never reaches that log. Resetting `ScheduledDays` to 0 and `Due`
to now also puts the card back in the review queue.

Also sanity-check `LastReview` on every card. `Repeat`, `Next`, and `Forget`
reject a `LastReview` after `now` with `ErrCodeInvalidInput` for any state.
`Retrievability` does not check it: it returns 0 for a New card or any zero
`LastReview`, and treats a future value on a non-New card as elapsed 0,
returning 1.0. The scheduler likewise treats a zero `LastReview` on a non-New
card as elapsed 0 (same-day). Restore the real timestamp if it is valid and
not after `now`; otherwise set it to `now`:

```go
if card.LastReview.After(now) || (card.State != fsrs.New && card.LastReview.IsZero()) {
	card.LastReview = now
}
```

v4 derives elapsed days from `LastReview`; keep it accurate. `NewCard` now
defaults `Due` to `time.Now()` instead of the zero time.

| v3 `ReviewLog` | v4 `ReviewLog` | Action |
| --- | --- | --- |
| `Rating` | `Rating` | Keep; `Manual` (0) is new |
| `ScheduledDays` | `ScheduledDays` | Keep |
| `ElapsedDays` | Removed | Use `Review` timestamps |
| `Review` | `Review` | Keep |
| `State` | `State` | Keep |
| — | `Due` | Added; v3 logs lack it |
| — | `Stability` | Added; v3 logs lack it |
| — | `Difficulty` | Added; v3 logs lack it |
| — | `RemainingSteps` | Added; v3 logs lack it |

Old logs still unmarshal, but the added fields are zero. They remain useful for
audit and statistics; they are not sufficient for state reconstruction.

For a scheduled review log, `ReviewLog.Due` is the card's pre-review
`LastReview` when that value is non-zero; otherwise it is the pre-review
`Due`. `ReviewLog.Review` is the review timestamp. Manual logs produced by
`Forget` and `Reschedule` set `Due` separately. `Rollback` restores `State`,
`Stability`, `Difficulty`, `ScheduledDays`, and `RemainingSteps` from the log:

- For a New-state log, it sets `Due = log.Due`, clears `LastReview`, and
  resets `Lapses` to 0.
- For a Learning/Relearning/Review log, it sets `Due = log.Review`,
  `LastReview = log.Due`, and uses the passed card's `Lapses`, decrementing by
  one for `Again` on a `Review` log when `Lapses > 0`.
- Pass the card returned by that review; `Rollback` uses its `Reps` to restore
  the pre-review counter.

`Rollback` rejects Manual logs with `ErrManualRating`. Since v4.2, `Rollback`
rejects logs whose `State` is outside `[New, Relearning]`, and `Reschedule`
rejects Manual entries with that state; both return `ErrCodeInvalidInput`.
`Reschedule` accepts a Manual seed and records a Manual log for it; `Forget`
produces a Manual log
with the card's current `State`, `Due`, `Stability`, `Difficulty`, and
`RemainingSteps`. Its `ScheduledDays` is recomputed as the non-negative
calendar-day difference from `now` to `card.Due` (0 for New cards or an
overdue card), not copied from the card. A Manual entry is not a grading
entry. For non-New logs, `Rollback` cannot recover the original scheduled
`Due` when the review happened early or late: the log does not store it
separately. To enrich a v3 log for `Rollback`, use the card state
immediately **before that review**; one final card snapshot cannot enrich
multiple logs:

```go
preReview := cardBeforeThatReview
log := fsrs.ReviewLog{
	Rating:         old.Rating,
	Due:            preReview.Due,
	ScheduledDays:  preReview.ScheduledDays,
	Review:         old.Review,
	State:          old.State,
	Stability:      preReview.Stability,
	Difficulty:     preReview.Difficulty,
	RemainingSteps: preReview.RemainingSteps,
}
if !preReview.LastReview.IsZero() {
	log.Due = preReview.LastReview
}
```

`Reschedule` replays `ReviewHistory` from a fresh New card: it starts with
`Card{Due: FirstDue}` (or the input card's `Due`) and zero memory, then feeds
each non-manual entry to `Next`. A history that starts at card creation
replays faithfully from `Rating` and `Review` alone. If the card state before
the first replayed review is non-New, a partial history does not replay
faithfully: prepend one `Manual` entry that seeds that state. If that state is
New, start replay at the first review without a seed. The first argument to
`Reschedule` is the current card; the seed only affects the replay:

```go
current := card // the card currently stored
history := oldReviews
if snapshot.State != fsrs.New {
	seed := fsrs.ReviewHistory{
		Rating:     fsrs.Manual,
		Review:     snapshot.LastReview,
		State:      fsrs.StatePtr(snapshot.State),
		Due:        snapshot.Due,
		Stability:  snapshot.Stability,
		Difficulty: snapshot.Difficulty,
	}
	history = append([]fsrs.ReviewHistory{seed}, oldReviews...)
}

res, err := f.Reschedule(current, history, fsrs.RescheduleOptions{
	Now:               now,
	UpdateMemoryState: true,
})
if err != nil {
	return err
}
if res.RescheduleItem != nil {
	// Persist res.RescheduleItem.Card and res.RescheduleItem.ReviewLog.
}
```

For manual entries, `State` is required; `Due` is required when `State != New`.
On an entry that seeds a non-New state, omitted `Stability`/`Difficulty`
inherit from the current replay card, so set them on that entry to override
the inherited values. A New seed ignores both fields and the replay card's
memory, producing a zero-memory card. Set `Review` and `Due` to valid
timestamps; a zero `Review` with a non-zero `Due` computes `ScheduledDays`
from year 1.
`FirstDue` only sets the initial `Due`; it does not restore memory state.

A partial replay seeded from a Learning/Relearning state also cannot restore
`RemainingSteps`: `ReviewHistory` has no such field, and the replay card
starts at 0, so every rating graduates. A full history from card creation
reconstructs the step position. If a partial history is unavoidable, restore
the whole learning state (`State`, `Due`, `ScheduledDays`, and
`RemainingSteps`) from external data, or do not use the replayed schedule for
Learning/Relearning cards.

`RescheduleOptions` also affects the result:

- `Now`: set it whenever you consume `RescheduleItem`. A zero value produces a
  zero `Review` timestamp and a `ScheduledDays` computed from year 1.
- `UpdateMemoryState`: choose whether the final item adopts the replayed memory
  or keeps the current card's memory. When the final replayed state is `New`,
  neither applies: the item gets zero memory.
- `SortReviews`: sort entries by `Review`.
- `SkipManual`: drop manual entries; do not use it when a manual entry seeds a
  partial history.

Replay uses v4 weights and FSRS-6 formulas, so it is a rebuild, not a lossless
conversion. The cards in `Collections` have recomputed counters. The optional
`RescheduleItem` is derived from the input card (`Reps+1`, current `Lapses`,
or fresh counters for a New card), not from the replay count. Its
`RemainingSteps` likewise comes from the input card (0 when the final state
is `New`), not from the last `Collections` card. If you persist
`RescheduleItem` as the final card after a full-history replay, copy
`RemainingSteps` from the last `Collections` card first.

### 3. Verify and roll out

v4 is not a drop-in scheduler with identical output. Expect different
intervals: FSRS-6 uses 21 weights and new short-term/forget formulas, learning
steps are configurable, fuzz seeds differ, and v4 validates data that v3
accepted. `NewCard` also changes the default `Due`.

Rollout checklist:

1. Back up cards, logs, and parameters; keep a v3-readable copy.
2. Convert and validate parameters and weights.
3. Repair cards that `needsMigration` flags and check `LastReview` on every card.
4. Migrate a sample across New, Learning, Review, and Relearning.
5. Run `Repeat` with `EnableShortTerm` true and false, and inspect
   `ScheduledDays` and `Due`.
6. If you use `Rollback` or `Reschedule`, test them on enriched logs and
   partial histories before switching writes.
7. Shadow-run v3 and v4 on a larger sample; define acceptable drift before
   switching writes.
8. Deploy, monitor error rates and first reviews, and keep the rollback copy.

### Reference

Removed or renamed APIs:

| v3 | v4 | Notes |
| --- | --- | --- |
| `GetRetrievability` | `Retrievability` | Returns `(float64, error)` |
| `FUZZ_RANGES` / `FuzzRange` | `FuzzRanges()` | Element type is unexported; callers can range and read `Start`, `End`, `Factor` |
| `NewAlea`, `Mash`, `PRNG.Int32`, `PRNG.State`, `PRNG.ImportState` | Removed | Use `Alea`, `PRNG.Double`, or your own RNG |
| `Card.ElapsedDays` | Removed | v4 derives it from `LastReview` |
| `ReviewLog.ElapsedDays` | Removed | Use `Review` timestamps |
| `NewCard()` | `NewCard(now ...time.Time)` | `Due` now defaults to now |

Structured errors expose `Error.Code`. Use `errors.As` to extract the
`*fsrs.Error`, or `errors.Is` to match a code:

```go
var fsrsErr *fsrs.Error
if errors.As(err, &fsrsErr) && fsrsErr.Code == fsrs.ErrCodeInvalidInput {
	// handle invalid input
}
if errors.Is(err, &fsrs.Error{Code: fsrs.ErrCodeInvalidWeightsLength}) {
	// handle bad weight length
}
```

Sentinel values such as `fsrs.ErrInvalidDecay` also work with `errors.Is`.
Codes: `ErrCodeInvalidInput`, `ErrCodeManualRating`, `ErrCodeInvalidRating`,
`ErrCodeManualStateRequired`, `ErrCodeManualDueRequired`,
`ErrCodeInvalidWeightsLength`, `ErrCodeInvalidWeightsValue`,
`ErrCodeInvalidDecay`, `ErrCodeInvalidRetention`, `ErrCodeInvalidMaxInterval`,
`ErrCodeInvalidSteps`.

v4 also adds `Forget`, `Rollback`, `Reschedule`, `HistoricalMemoryStates`,
and `MemoryStateFromSM2` (methods on `*FSRS`), `MemoryState` (data type and
`*FSRS` method), `NextState`/`NextStates` (methods on `*Parameters`), and
`StatePtr` (helper for `ReviewHistory.State`). They are optional for the
migration.

This guide covers v3.x to v4.x and FSRS-6, not v1/v2, FSRS-7, or the
`optimizer` and `simulator` packages.
