package fsrs

import "time"

// FSRS implements the Free Spaced Repetition Scheduler algorithm.
// The zero value is unusable. Initialize it with [NewFSRS] or [NewFSRSWithError].
type FSRS struct {
	Parameters
}

// NewFSRS creates a new FSRS instance with the given parameters.
// All weights are clipped to valid ranges before validation. If validation
// fails after clipping, all parameters are reset to defaults.
// Use [NewFSRSWithError] to receive the validation error.
func NewFSRS(param Parameters) *FSRS {
	f, err := NewFSRSWithError(param)
	if err != nil {
		return &FSRS{Parameters: DefaultParam()}
	}
	return f
}

// NewFSRSWithError clips weights as [NewFSRS] does, then validates the parameters.
// If validation fails, it returns nil and the error from [Parameters.Validate].
func NewFSRSWithError(param Parameters) (*FSRS, error) {
	clipParameters(&param)
	if err := param.Validate(); err != nil {
		return nil, err
	}
	param.Decay, param.Factor = param.decayAndFactor()
	return &FSRS{Parameters: param}, nil
}

// scheduler returns the scheduler of the current parameters, which callers can
// change at any time.
func (p *Parameters) scheduler() *Scheduler {
	model := p.model()
	return &Scheduler{model: &model, config: p.schedulerConfig()}
}

func (p *Parameters) schedulerConfig() SchedulerConfig {
	return SchedulerConfig{
		RequestRetention: p.RequestRetention,
		MaximumInterval:  p.MaximumInterval,
		EnableFuzz:       p.EnableFuzz,
		LearningSteps:    p.LearningSteps,
		RelearningSteps:  p.RelearningSteps,
	}
}

// Repeat is [Scheduler.Repeat].
func (f *FSRS) Repeat(card Card, now time.Time) (RecordLog, error) {
	return f.scheduler().Repeat(card, now)
}

// Next is [Scheduler.Next].
func (f *FSRS) Next(card Card, now time.Time, grade Rating) (SchedulingInfo, error) {
	return f.scheduler().Next(card, now, grade)
}

// Retrievability is [Scheduler.Retrievability].
func (f *FSRS) Retrievability(card Card, now time.Time) (float64, error) {
	return f.scheduler().Retrievability(card, now)
}

// Reschedule is [Scheduler.Reschedule].
func (f *FSRS) Reschedule(card Card, reviews []ReviewHistory, opts RescheduleOptions) (RescheduleResult, error) {
	return f.scheduler().Reschedule(card, reviews, opts)
}

// Forget is [Scheduler.Forget].
func (f *FSRS) Forget(card Card, now time.Time, resetCount bool) (SchedulingInfo, error) {
	return f.scheduler().Forget(card, now, resetCount)
}

// Rollback is [Scheduler.Rollback].
func (f *FSRS) Rollback(card Card, log ReviewLog) (Card, error) {
	return f.scheduler().Rollback(card, log)
}

// MemoryState is [Scheduler.MemoryState].
func (f *FSRS) MemoryState(history ReviewEntries, startingState *MemoryState) (*MemoryState, error) {
	return f.scheduler().MemoryState(history, startingState)
}

// HistoricalMemoryStates is [Scheduler.HistoricalMemoryStates].
func (f *FSRS) HistoricalMemoryStates(history ReviewEntries, startingState *MemoryState) ([]MemoryState, error) {
	return f.scheduler().HistoricalMemoryStates(history, startingState)
}

// MemoryStateFromSM2 is [FSRS6.MemoryStateFromSM2].
func (f *FSRS) MemoryStateFromSM2(easeFactor, interval, sm2Retention float64) (*MemoryState, error) {
	model := f.model()
	return model.MemoryStateFromSM2(easeFactor, interval, sm2Retention)
}
