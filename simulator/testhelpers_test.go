package simulator

import (
	"testing"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// schedulerWith returns a scheduler with an FSRS-6 model. edit, which may be
// nil, changes the default configs.
func schedulerWith(t testing.TB, edit func(*fsrs.FSRS6Config, *fsrs.SchedulerConfig)) *fsrs.Scheduler {
	t.Helper()
	modelConfig, config := fsrs.DefaultFSRS6Config(), fsrs.DefaultSchedulerConfig()
	if edit != nil {
		edit(&modelConfig, &config)
	}
	model, err := fsrs.NewFSRS6(modelConfig)
	if err != nil {
		t.Fatal(err)
	}
	scheduler, err := fsrs.NewScheduler(model, config)
	if err != nil {
		t.Fatal(err)
	}
	return scheduler
}

func defaultScheduler(t testing.TB) *fsrs.Scheduler {
	t.Helper()
	return schedulerWith(t, nil)
}

func schedulerAt(t testing.TB, retention float64) *fsrs.Scheduler {
	t.Helper()
	return schedulerWith(t, func(_ *fsrs.FSRS6Config, config *fsrs.SchedulerConfig) {
		config.RequestRetention = retention
	})
}
