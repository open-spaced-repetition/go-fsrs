package fsrs

import (
	"math"
	"testing"
)

func roundFloat(val float64, precision uint) float64 {
	ratio := math.Pow(10, float64(precision))
	return math.Round(val*ratio) / ratio
}

// testParams holds the configs of a model and its scheduler together, since
// most tests change only one or two fields.
type testParams struct {
	FSRS6Config
	SchedulerConfig
}

func defaultParams() testParams {
	return testParams{DefaultFSRS6Config(), DefaultSchedulerConfig()}
}

func newFSRS6(t testing.TB, p testParams) *FSRS6 {
	t.Helper()
	p.NumRelearningSteps = len(p.RelearningSteps)
	model, err := NewFSRS6(p.FSRS6Config)
	if err != nil {
		t.Fatal(err)
	}
	return model
}

func newScheduler(t testing.TB, p testParams) *Scheduler {
	t.Helper()
	s, err := NewScheduler(newFSRS6(t, p), p.SchedulerConfig)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
