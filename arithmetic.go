package fsrs

import (
	"math"
)

// Memory-state bounds used by the scheduler and by input validation.
//
// SMin and SMax bound a card's stability. SMin is the minimum stability
// accepted for non-New cards; SMax is the maximum stability the scheduler
// produces. DMin and DMax bound a card's difficulty.
const (
	SMin = 0.001
	SMax = 36500.0
	DMin = 1.0
	DMax = 10.0
)

func constrainDifficulty(d float64) float64 {
	return min(max(d, DMin), DMax)
}

func constrainStability(s float64) float64 {
	return min(max(s, SMin), SMax)
}

func linearDamping(deltaD float64, oldD float64) float64 {
	return (10.0 - oldD) * deltaD / 9.0
}

func defaultDecayAndFactor() (float64, float64) {
	w := DefaultWeights()
	decay := -w[20]
	factor := math.Pow(0.9, 1.0/decay) - 1.0
	return decay, factor
}

func (p *Parameters) decayAndFactor() (float64, float64) {
	// Only the decay inputs decide the fallback. A fitted W[20] stays in use
	// when another field fails validation, e.g. a zero RequestRetention on a
	// directly-constructed Parameters (#106).
	if w20 := p.W[20]; !isFinite(w20) || w20 <= 0 {
		return defaultDecayAndFactor()
	}

	decay := -p.W[20]
	factor := math.Pow(0.9, 1.0/decay) - 1.0

	if math.IsNaN(factor) || math.IsInf(factor, 0) || factor == 0 {
		return defaultDecayAndFactor()
	}

	return decay, factor
}

func (p *Parameters) initStability(r Rating) float64 {
	return min(max(p.W[r-1], 0.1), SMax)
}

func (p *Parameters) initDifficulty(r Rating) float64 {
	return p.W[4] - math.Exp(p.W[5]*float64(r-1)) + 1
}

func stabilityToInterval(s, decay, factor, retention float64) float64 {
	return s / factor * (math.Pow(retention, 1/decay) - 1)
}

func (p *Parameters) nextInterval(s, elapsedDays float64) float64 {
	decay, factor := p.decayAndFactor()
	s = constrainStability(s)
	newInterval := stabilityToInterval(s, decay, factor, p.RequestRetention)
	interval := max(min(math.Round(newInterval), p.MaximumInterval), 1)
	if !p.EnableFuzz || interval < 2.5 {
		return interval
	}
	return applyFuzz(interval, elapsedDays, p.MaximumInterval, p.seed)
}

func (p *Parameters) nextIntervalRaw(s float64) float64 {
	decay, factor := p.decayAndFactor()
	s = constrainStability(s)
	return stabilityToInterval(s, decay, factor, p.RequestRetention)
}

// capInterval limits a computed interval to the configured maximum. It is
// applied after the schedulers' monotonic Hard/Good/Easy adjustments, which
// can otherwise push an interval past MaximumInterval. The one-day floor
// mirrors nextInterval, so a sub-day MaximumInterval cannot turn a Review
// outcome into ScheduledDays 0.
func capInterval(interval, maximumInterval float64) float64 {
	return max(min(interval, maximumInterval), 1)
}

func (p *Parameters) nextDifficulty(d float64, r Rating) float64 {
	deltaD := -p.W[6] * float64(r-3)
	nextD := d + linearDamping(deltaD, d)
	return constrainDifficulty(p.meanReversion(p.initDifficulty(Easy), nextD))
}

func (p *Parameters) shortTermStability(s float64, r Rating) float64 {
	s = constrainStability(s)
	sinc := math.Exp(p.W[17]*(float64(r-3)+p.W[18])) * math.Pow(s, -p.W[19])
	if r >= Hard && sinc < 1.0 {
		sinc = 1.0
	}
	return constrainStability(s * sinc)
}

func (p *Parameters) meanReversion(init float64, current float64) float64 {
	return p.W[7]*init + (1-p.W[7])*current
}

func (p *Parameters) nextRecallStability(d float64, s float64, retrievability float64, rating Rating) float64 {
	var hardPenalty, easyBonus float64
	if rating == Hard {
		hardPenalty = p.W[15]
	} else {
		hardPenalty = 1
	}
	if rating == Easy {
		easyBonus = p.W[16]
	} else {
		easyBonus = 1
	}
	newS := s * (1 + math.Exp(p.W[8])*
		(11-d)*
		math.Pow(s, -p.W[9])*
		(math.Exp((1-retrievability)*p.W[10])-1)*
		hardPenalty*
		easyBonus)

	return constrainStability(newS)
}

func (p *Parameters) nextForgetStability(d float64, s float64, retrievability float64) float64 {
	newS := p.W[11] *
		math.Pow(d, -p.W[12]) *
		(math.Pow(s+1, p.W[13]) - 1) *
		math.Exp((1-retrievability)*p.W[14])
	var sCeil float64
	if p.EnableShortTerm {
		sCeil = s / math.Exp(p.W[17]*p.W[18])
	} else {
		sCeil = s
	}
	return constrainStability(min(newS, sCeil))
}
