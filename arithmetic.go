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

func (m *FSRS6) initStability(r Rating) float64 {
	return min(max(m.config.Weights[r-1], 0.1), SMax)
}

func (m *FSRS6) initDifficulty(r Rating) float64 {
	return m.config.Weights[4] - math.Exp(m.config.Weights[5]*float64(r-1)) + 1
}

// capInterval limits a computed interval to the configured maximum. It is also
// applied after the schedulers' monotonic Hard/Good/Easy adjustments, which can
// otherwise push an interval past MaximumInterval. The one-day floor keeps a
// sub-day MaximumInterval from turning a Review outcome into ScheduledDays 0.
func capInterval(interval, maximumInterval float64) float64 {
	return max(min(interval, maximumInterval), 1)
}

func (m *FSRS6) nextDifficulty(d float64, r Rating) float64 {
	deltaD := -m.config.Weights[6] * float64(r-3)
	nextD := d + linearDamping(deltaD, d)
	return constrainDifficulty(m.meanReversion(m.initDifficulty(Easy), nextD))
}

func (m *FSRS6) shortTermStability(s float64, r Rating) float64 {
	s = constrainStability(s)
	sinc := math.Exp(m.config.Weights[17]*(float64(r-3)+m.config.Weights[18])) * math.Pow(s, -m.config.Weights[19])
	if r >= Hard && sinc < 1.0 {
		sinc = 1.0
	}
	return constrainStability(s * sinc)
}

func (m *FSRS6) meanReversion(init float64, current float64) float64 {
	return m.config.Weights[7]*init + (1-m.config.Weights[7])*current
}

func (m *FSRS6) nextRecallStability(d float64, s float64, retrievability float64, rating Rating) float64 {
	var hardPenalty, easyBonus float64
	if rating == Hard {
		hardPenalty = m.config.Weights[15]
	} else {
		hardPenalty = 1
	}
	if rating == Easy {
		easyBonus = m.config.Weights[16]
	} else {
		easyBonus = 1
	}
	newS := s * (1 + math.Exp(m.config.Weights[8])*
		(11-d)*
		math.Pow(s, -m.config.Weights[9])*
		(math.Exp((1-retrievability)*m.config.Weights[10])-1)*
		hardPenalty*
		easyBonus)

	return constrainStability(newS)
}

func (m *FSRS6) nextForgetStability(d float64, s float64, retrievability float64) float64 {
	newS := m.config.Weights[11] *
		math.Pow(d, -m.config.Weights[12]) *
		(math.Pow(s+1, m.config.Weights[13]) - 1) *
		math.Exp((1-retrievability)*m.config.Weights[14])
	var sCeil float64
	if m.config.EnableShortTerm {
		sCeil = s / math.Exp(m.config.Weights[17]*m.config.Weights[18])
	} else {
		sCeil = s
	}
	return constrainStability(min(newS, sCeil))
}
