package simulator

import (
	"context"
	"errors"
	"math"
	"runtime"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// The search of OptimalRetention, as in fsrs-rs.
const (
	minRetention = 0.70
	maxRetention = 0.95
	// retentionTolerance is relative to the retention.
	retentionTolerance  = 0.01
	maxSearchIterations = 64
)

// ErrNoConvergence is returned by OptimalRetention when the search ends without
// settling on a retention.
var ErrNoConvergence = errors.New("simulator: the search for the optimal retention did not converge")

// OptimalRetention suggests a desired retention: the one between 0.70 and 0.95
// with the least study time per memorized card. That is the total cost of a
// simulation divided by the cards memorized on its last day, averaged over
// several seeds. It ports optimal_retention from fsrs-rs, which searches with
// Brent's method.
//
// The result is a suggestion to show or to set as SchedulerConfig.RequestRetention.
// go-fsrs does not apply it on its own. It weighs only study time, so it can be
// lower than the retention a person wants, and it is specific to the config: a
// different horizon, deck or daily limit can change it.
//
// The search stops within about 0.02 of a minimum of the averaged cost, but the
// average still has some noise. When several retentions cost nearly the same,
// the result can be any of them. A result of 0.70, or above 0.93, means that the
// cost may keep falling toward that end of the range; 0.95 itself is never
// returned.
//
// The config, the existing cards, which may be nil, and the scheduler are used
// as in Simulate, except that its RequestRetention is ignored. The config must
// let at least one card be studied or start with a studied one, and a horizon
// of at least one day, or the cost has no meaning and an error is returned.
//
// Every retention is simulated with the same seeds, so the same arguments
// always give the same result on a given platform, for any number of CPUs. The
// simulations run in parallel on up to GOMAXPROCS goroutines. When ctx is
// cancelled, they stop and the context's error is returned.
func OptimalRetention(ctx context.Context, config Config, scheduler *fsrs.Scheduler, existing []Card) (float64, error) {
	workers := runtime.GOMAXPROCS(0)
	return minimize(func(retention float64) (float64, error) {
		return averageCostPerMemorized(ctx, config, scheduler, retention, existing, workers)
	}, minRetention, maxRetention, maxSearchIterations)
}

// minimize finds a minimum of f between low and high with Brent's method: it
// fits a parabola to the best points so far, and falls back to a golden section
// step when the fit is not useful. It returns ErrNoConvergence when it needs
// more than maxIterations steps, and stops at the first error of f.
//
// Like fsrs-rs, it starts from low instead of from inside the interval, so low
// itself can be the result, while high never is.
//
// The conversions of products to float64 keep the compiler from fusing them with
// an addition, as it does on ARM. When two of the three points are the same, the
// terms of the parabola must cancel out exactly for the fit to be discarded.
// Products by a power of two are exact, so they need no conversion.
func minimize(f func(float64) (float64, error), low, high float64, maxIterations int) (float64, error) {
	const goldenSection = 0.381966

	// best, second and third are the points with the lowest values so far.
	best := low
	fBest, err := f(best)
	if err != nil {
		return 0, err
	}
	second, third := best, best
	fSecond, fThird := fBest, fBest
	// step is the last step taken, and previous the one before it.
	var step, previous float64

	for range maxIterations {
		tolerance := float64(retentionTolerance*math.Abs(best)) + 1e-10
		middle := (low + high) / 2
		if math.Abs(best-middle) < 2*tolerance-(high-low)/2 {
			return best, nil
		}

		golden := true
		if math.Abs(previous) > tolerance {
			r := float64((best - second) * (fBest - fThird))
			q := float64((best - third) * (fBest - fSecond))
			p := float64((best-third)*q) - float64((best-second)*r)
			q = 2 * (q - r)
			if q > 0 {
				p = -p
			}
			q = math.Abs(q)
			if p > q*(low-best) && p < q*(high-best) && math.Abs(p) < math.Abs(q*previous/2) {
				golden = false
				previous, step = step, p/q
				// Keep away from the bounds, which were already evaluated.
				if next := best + step; next-low < 2*tolerance || high-next < 2*tolerance {
					step = math.Copysign(tolerance, middle-best)
				}
			}
		}
		if golden {
			previous = high - best
			if best >= middle {
				previous = low - best
			}
			step = float64(goldenSection * previous)
		}
		// Move by at least the tolerance, but keep the computed step, which
		// decides whether the next fits are useful.
		move := step
		if math.Abs(step) < tolerance {
			move = tolerance
			if step < 0 {
				move = -tolerance
			}
		}

		next := best + move
		fNext, err := f(next)
		if err != nil {
			return 0, err
		}
		if fNext > fBest {
			if next < best {
				low = next
			} else {
				high = next
			}
			if fNext <= fSecond || second == best {
				third, fThird = second, fSecond
				second, fSecond = next, fNext
			} else if fNext <= fThird || third == best || third == second {
				third, fThird = next, fNext
			}
			continue
		}
		if next >= best {
			low = best
		} else {
			high = best
		}
		third, fThird = second, fSecond
		second, fSecond = best, fBest
		best, fBest = next, fNext
	}
	return 0, ErrNoConvergence
}
