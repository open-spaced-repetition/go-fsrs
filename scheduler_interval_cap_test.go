package fsrs

import (
	"fmt"
	"testing"
	"time"
)

func saturatedReviewCard(now time.Time) Card {
	return Card{
		State:      Review,
		Stability:  SMax,
		Difficulty: DMax,
		Reps:       3,
		Lapses:     1,
		LastReview: now.AddDate(0, 0, -1),
		Due:        now,
	}
}

func normalReviewCard(now time.Time) Card {
	return Card{
		State:      Review,
		Stability:  10,
		Difficulty: 5,
		Reps:       3,
		Lapses:     1,
		LastReview: now.AddDate(0, 0, -1),
		Due:        now,
	}
}

func TestScheduledDaysRespectMaximumInterval(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	ratings := []Rating{Again, Hard, Good, Easy}

	for _, shortTerm := range []bool{true, false} {
		for _, fuzz := range []bool{false, true} {
			for _, maximumInterval := range []float64{1, 5, 30, 36500} {
				name := fmt.Sprintf("shortTerm=%v/fuzz=%v/max=%v", shortTerm, fuzz, maximumInterval)
				t.Run(name, func(t *testing.T) {
					p := defaultParams()
					p.EnableShortTerm = shortTerm
					p.EnableFuzz = fuzz
					p.MaximumInterval = maximumInterval
					f := newScheduler(t, p)

					log, err := f.Repeat(saturatedReviewCard(now), now)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					for _, rating := range ratings {
						card := log[rating].Card
						if card.ScheduledDays > uint64(maximumInterval) {
							t.Errorf("rating %v: ScheduledDays=%d exceeds MaximumInterval=%v", rating, card.ScheduledDays, maximumInterval)
						}
						if card.State != Review {
							if card.ScheduledDays != 0 {
								t.Errorf("rating %v: non-Review outcome has ScheduledDays=%d, want 0", rating, card.ScheduledDays)
							}
							continue
						}
						if card.ScheduledDays < 1 {
							t.Errorf("rating %v: Review outcome has ScheduledDays=%d, want >= 1", rating, card.ScheduledDays)
						}
						wantDue := now.Add(daysToDuration(float64(card.ScheduledDays), maximumInterval))
						if !card.Due.Equal(wantDue) {
							t.Errorf("rating %v: Due=%v, want %v for ScheduledDays=%d", rating, card.Due, wantDue, card.ScheduledDays)
						}
					}

					if fuzz {
						hard := log[Hard].Card
						good := log[Good].Card
						easy := log[Easy].Card
						if hard.ScheduledDays > good.ScheduledDays || good.ScheduledDays > easy.ScheduledDays {
							t.Errorf("fuzzed ScheduledDays ordering violated: hard=%d good=%d easy=%d", hard.ScheduledDays, good.ScheduledDays, easy.ScheduledDays)
						}
						if hard.Due.After(good.Due) || good.Due.After(easy.Due) {
							t.Errorf("fuzzed Due ordering violated: hard=%v good=%v easy=%v", hard.Due, good.Due, easy.Due)
						}
						if !shortTerm {
							again := log[Again].Card
							if again.ScheduledDays > hard.ScheduledDays || again.Due.After(hard.Due) {
								t.Errorf("fuzzed Again/Hard ordering violated: again=%d/%v hard=%d/%v", again.ScheduledDays, again.Due, hard.ScheduledDays, hard.Due)
							}
						}
						return
					}
					hard := log[Hard].Card.ScheduledDays
					good := log[Good].Card.ScheduledDays
					easy := log[Easy].Card.ScheduledDays
					cap := uint64(maximumInterval)
					if hard != cap || good != cap || easy != cap {
						t.Errorf("saturated card should tie at the cap: hard=%d good=%d easy=%d cap=%d", hard, good, easy, cap)
					}
				})
			}
		}
	}
}

func TestScheduledDaysBelowCapUnchanged(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		shortTerm bool
		want      map[Rating]uint64
	}{
		{
			shortTerm: true,
			want:      map[Rating]uint64{Again: 0, Hard: 12, Good: 13, Easy: 16},
		},
		{
			shortTerm: false,
			want:      map[Rating]uint64{Again: 1, Hard: 12, Good: 13, Easy: 16},
		},
	}

	for _, tt := range tests {
		name := fmt.Sprintf("shortTerm=%v", tt.shortTerm)
		t.Run(name, func(t *testing.T) {
			p := defaultParams()
			p.EnableShortTerm = tt.shortTerm
			f := newScheduler(t, p)

			card := normalReviewCard(now)
			log, err := f.Repeat(card, now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			for rating, want := range tt.want {
				got := log[rating].Card.ScheduledDays
				if got != want {
					t.Errorf("rating %v: ScheduledDays=%d, want %d", rating, got, want)
				}
				if log[rating].ReviewLog.ScheduledDays != card.ScheduledDays {
					t.Errorf("rating %v: ReviewLog.ScheduledDays=%d, want input value %d", rating, log[rating].ReviewLog.ScheduledDays, card.ScheduledDays)
				}
			}
		})
	}
}

func TestScheduledDaysPartialSaturation(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

	for _, shortTerm := range []bool{true, false} {
		name := fmt.Sprintf("shortTerm=%v", shortTerm)
		t.Run(name, func(t *testing.T) {
			card := normalReviewCard(now)

			baseParam := defaultParams()
			baseParam.EnableShortTerm = shortTerm
			baseParam.MaximumInterval = 36500
			base, err := newScheduler(t, baseParam).Repeat(card, now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			goodBase := base[Good].Card.ScheduledDays
			easyBase := base[Easy].Card.ScheduledDays
			if easyBase <= goodBase+1 {
				t.Fatalf("test setup: base intervals too close (good=%d easy=%d)", goodBase, easyBase)
			}

			maximumInterval := float64(goodBase)
			p := defaultParams()
			p.EnableShortTerm = shortTerm
			p.MaximumInterval = maximumInterval
			log, err := newScheduler(t, p).Repeat(card, now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			hard := log[Hard].Card.ScheduledDays
			good := log[Good].Card.ScheduledDays
			easy := log[Easy].Card.ScheduledDays

			if good != goodBase {
				t.Errorf("Good should keep its base interval: got=%d want=%d", good, goodBase)
			}
			if hard >= good {
				t.Errorf("expected Hard < Good, got hard=%d good=%d", hard, good)
			}
			if easy != uint64(maximumInterval) {
				t.Errorf("Easy should tie at the cap: got=%d cap=%v", easy, maximumInterval)
			}
			if got := log[Easy].Card.ScheduledDays; got > uint64(maximumInterval) {
				t.Errorf("Easy exceeds cap: %d > %v", got, maximumInterval)
			}
		})
	}
}

func TestSubDayMaximumIntervalKeepsReviewFloor(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

	for _, shortTerm := range []bool{true, false} {
		for _, maximumInterval := range []float64{0.5, 0.999} {
			name := fmt.Sprintf("shortTerm=%v/max=%v", shortTerm, maximumInterval)
			t.Run(name, func(t *testing.T) {
				p := defaultParams()
				p.EnableShortTerm = shortTerm
				p.MaximumInterval = maximumInterval
				f := newScheduler(t, p)

				log, err := f.Repeat(saturatedReviewCard(now), now)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				for _, rating := range []Rating{Again, Hard, Good, Easy} {
					card := log[rating].Card
					if card.State != Review {
						continue
					}
					if card.ScheduledDays != 1 {
						t.Errorf("rating %v: Review outcome has ScheduledDays=%d with MaximumInterval=%v, want 1", rating, card.ScheduledDays, maximumInterval)
					}
					wantDue := now.Add(time.Duration(maximumInterval * 24 * float64(time.Hour)))
					if !card.Due.Equal(wantDue) {
						t.Errorf("rating %v: Due=%v, want %v for sub-day MaximumInterval=%v", rating, card.Due, wantDue, maximumInterval)
					}
				}
			})
		}
	}
}

func TestNewCardScheduledDaysRespectMaximumInterval(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

	// Basic-scheduler New cards graduate through graduateToReview, and
	// review.interval already enforces the cap there. The long-term scheduler
	// puts New cards through the same monotonic ordering chain as a review,
	// which is where the post-adjustment cap matters.
	for _, maximumInterval := range []float64{1, 2.5, 5, 30, 36500} {
		name := fmt.Sprintf("max=%v", maximumInterval)
		t.Run(name, func(t *testing.T) {
			p := defaultParams()
			p.EnableShortTerm = false
			p.LearningSteps = nil
			p.RelearningSteps = nil
			p.MaximumInterval = maximumInterval
			f := newScheduler(t, p)

			log, err := f.Repeat(NewCard(now), now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, rating := range []Rating{Again, Hard, Good, Easy} {
				card := log[rating].Card
				if card.ScheduledDays > uint64(maximumInterval) {
					t.Errorf("rating %v: ScheduledDays=%d exceeds MaximumInterval=%v", rating, card.ScheduledDays, maximumInterval)
				}
				if card.State == Review && card.ScheduledDays < 1 {
					t.Errorf("rating %v: Review outcome has ScheduledDays=%d, want >= 1", rating, card.ScheduledDays)
				}
				if wantLatest := now.Add(daysToDuration(maximumInterval, maximumInterval)); card.Due.After(wantLatest) {
					t.Errorf("rating %v: Due=%v exceeds now+MaximumInterval=%v", rating, card.Due, wantLatest)
				}
			}
		})
	}

	// Short-term New cards graduate through graduateToReview; pin its exact
	// Due at fractional and sub-day caps (ScheduledDays alone cannot
	// distinguish Due derived from the truncated days).
	for _, tc := range []struct {
		maximumInterval float64
		wantSD          uint64
		wantDue         time.Duration
	}{
		{2.5, 2, 60 * time.Hour},
		{0.5, 1, 12 * time.Hour},
	} {
		name := fmt.Sprintf("shortTerm/max=%v", tc.maximumInterval)
		t.Run(name, func(t *testing.T) {
			p := defaultParams()
			p.EnableShortTerm = true
			p.MaximumInterval = tc.maximumInterval
			f := newScheduler(t, p)

			log, err := f.Repeat(NewCard(now), now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			easy := log[Easy].Card
			if easy.State != Review {
				t.Fatalf("Easy on a new short-term card should graduate to Review, got=%v", easy.State)
			}
			if easy.ScheduledDays != tc.wantSD {
				t.Errorf("Easy ScheduledDays=%d, want %d for MaximumInterval=%v", easy.ScheduledDays, tc.wantSD, tc.maximumInterval)
			}
			if wantDue := now.Add(tc.wantDue); !easy.Due.Equal(wantDue) {
				t.Errorf("Easy Due=%v, want %v for MaximumInterval=%v", easy.Due, wantDue, tc.maximumInterval)
			}
		})
	}
}

func TestFractionalMaximumIntervalSaturated(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

	for _, shortTerm := range []bool{true, false} {
		for _, fuzz := range []bool{false, true} {
			for _, maximumInterval := range []float64{1.5, 2.5} {
				name := fmt.Sprintf("shortTerm=%v/fuzz=%v/max=%v", shortTerm, fuzz, maximumInterval)
				t.Run(name, func(t *testing.T) {
					p := defaultParams()
					p.EnableShortTerm = shortTerm
					p.EnableFuzz = fuzz
					p.MaximumInterval = maximumInterval
					f := newScheduler(t, p)

					log, err := f.Repeat(saturatedReviewCard(now), now)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					wantSD := uint64(maximumInterval)
					wantDue := map[Rating]time.Time{
						Again: now.Add(daysToDuration(maximumInterval, maximumInterval)),
						Hard:  now.Add(daysToDuration(maximumInterval, maximumInterval)),
						Good:  now.Add(daysToDuration(maximumInterval, maximumInterval)),
						Easy:  now.Add(daysToDuration(maximumInterval, maximumInterval)),
					}
					if fuzz && maximumInterval == 2.5 {
						// The fuzz range collapses to [2,2]; monotonic bumps
						// then the fractional cap leave Hard (basic) or
						// Again (long-term) one day earlier in Due while
						// ScheduledDays ties at 2 for every rating.
						if shortTerm {
							wantDue[Hard] = now.Add(48 * time.Hour)
						} else {
							wantDue[Again] = now.Add(48 * time.Hour)
						}
					}

					for _, rating := range []Rating{Again, Hard, Good, Easy} {
						card := log[rating].Card
						if shortTerm && rating == Again {
							// Basic Again follows the relearning step, not the interval chain.
							if card.State == Review {
								t.Errorf("basic Again should not be a Review outcome on a saturated card, got State=%v", card.State)
							}
							continue
						}
						if card.ScheduledDays != wantSD {
							t.Errorf("rating %v: ScheduledDays=%d, want %d for MaximumInterval=%v", rating, card.ScheduledDays, wantSD, maximumInterval)
						}
						if !card.Due.Equal(wantDue[rating]) {
							t.Errorf("rating %v: Due=%v, want %v for MaximumInterval=%v", rating, card.Due, wantDue[rating], maximumInterval)
						}
					}
				})
			}
		}
	}
}

func TestFractionalMaximumIntervalPartialSaturation(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

	for _, shortTerm := range []bool{true, false} {
		name := fmt.Sprintf("shortTerm=%v", shortTerm)
		t.Run(name, func(t *testing.T) {
			card := normalReviewCard(now)

			baseParam := defaultParams()
			baseParam.EnableShortTerm = shortTerm
			baseParam.MaximumInterval = 36500
			base, err := newScheduler(t, baseParam).Repeat(card, now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			goodBase := base[Good].Card.ScheduledDays
			if base[Easy].Card.ScheduledDays <= goodBase+1 {
				t.Fatalf("test setup: base intervals too close (good=%d easy=%d)", goodBase, base[Easy].Card.ScheduledDays)
			}

			maximumInterval := float64(goodBase) + 0.5
			p := defaultParams()
			p.EnableShortTerm = shortTerm
			p.MaximumInterval = maximumInterval
			log, err := newScheduler(t, p).Repeat(card, now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			hard := log[Hard].Card
			good := log[Good].Card
			easy := log[Easy].Card

			if hard.ScheduledDays != base[Hard].Card.ScheduledDays || !hard.Due.Equal(base[Hard].Card.Due) {
				t.Errorf("Hard should keep its base interval: got SD=%d Due=%v", hard.ScheduledDays, hard.Due)
			}
			if good.ScheduledDays != goodBase || !good.Due.Equal(base[Good].Card.Due) {
				t.Errorf("Good should keep its base interval: got SD=%d Due=%v, want SD=%d", good.ScheduledDays, good.Due, goodBase)
			}
			if easy.ScheduledDays != goodBase {
				t.Errorf("Easy ScheduledDays=%d, want %d (truncation of fractional cap %v)", easy.ScheduledDays, goodBase, maximumInterval)
			}
			wantEasyDue := now.Add(daysToDuration(maximumInterval, maximumInterval))
			if !easy.Due.Equal(wantEasyDue) {
				t.Errorf("Easy Due=%v, want %v (fractional cap %v)", easy.Due, wantEasyDue, maximumInterval)
			}
			if !(hard.ScheduledDays < good.ScheduledDays && hard.Due.Before(good.Due)) {
				t.Errorf("expected strict Hard < Good in SD and Due, got hard=%d/%v good=%d/%v", hard.ScheduledDays, hard.Due, good.ScheduledDays, good.Due)
			}
			if !easy.Due.After(good.Due) {
				t.Errorf("expected Easy Due after Good Due, got easy=%v good=%v", easy.Due, good.Due)
			}
		})
	}
}

func TestFuzzedReviewOrderingBelowCap(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

	for _, shortTerm := range []bool{true, false} {
		name := fmt.Sprintf("shortTerm=%v", shortTerm)
		t.Run(name, func(t *testing.T) {
			p := defaultParams()
			p.EnableShortTerm = shortTerm
			p.EnableFuzz = true
			p.MaximumInterval = 36500
			f := newScheduler(t, p)

			// Same-day review: pre-bump Hard/Good intervals collide, so
			// strict ordering comes solely from the post-fuzz monotonic bumps.
			card := normalReviewCard(now)
			card.LastReview = now
			log, err := f.Repeat(card, now)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			hard := log[Hard].Card
			good := log[Good].Card
			easy := log[Easy].Card
			if !(hard.ScheduledDays < good.ScheduledDays && good.ScheduledDays < easy.ScheduledDays) {
				t.Errorf("expected strict Hard < Good < Easy ScheduledDays, got hard=%d good=%d easy=%d", hard.ScheduledDays, good.ScheduledDays, easy.ScheduledDays)
			}
			if !(hard.Due.Before(good.Due) && good.Due.Before(easy.Due)) {
				t.Errorf("expected strict Hard < Good < Easy Due, got hard=%v good=%v easy=%v", hard.Due, good.Due, easy.Due)
			}
		})
	}
}
