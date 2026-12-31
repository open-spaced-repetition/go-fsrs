package fsrs_test

import (
	"fmt"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

func Example() {
	model, err := fsrs.NewFSRS6(fsrs.DefaultFSRS6Config())
	if err != nil {
		panic(err)
	}
	scheduler, err := fsrs.NewScheduler(model, fsrs.DefaultSchedulerConfig())
	if err != nil {
		panic(err)
	}

	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	card := fsrs.NewCard(now)
	for range 3 {
		review, err := scheduler.Next(card, now, fsrs.Good)
		if err != nil {
			panic(err)
		}
		card = review.Card
		now = card.Due
		fmt.Println(card.State, card.Due.Format(time.DateTime))
	}

	// Output:
	// Learning 2026-01-01 09:10:00
	// Review 2026-01-03 09:10:00
	// Review 2026-01-14 09:10:00
}
