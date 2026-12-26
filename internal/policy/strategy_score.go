package policy

import (
	"math"
	"slices"
)

type span struct {
	low, high float64
	set       bool
}

func (s *span) add(n float64) {
	if !s.set {
		s.low = n
		s.high = n
		s.set = true
		return
	}
	s.low = min(s.low, n)
	s.high = max(s.high, n)
}

func (s span) preferLower(n, equal float64) float64 {
	if s.high == s.low {
		return equal
	}
	return 1 - (n-s.low)/(s.high-s.low)
}

type baseline struct {
	priority, delay, reset span
	queue                  int
}

func measure(pool []entry) baseline {
	b := baseline{queue: 1}
	for _, e := range pool {
		b.priority.add(float64(e.Priority))
		b.queue = max(b.queue, e.Signals.Waiting)
		if e.Signals.TTFTMS > 0 {
			b.delay.add(e.Signals.TTFTMS)
		}
		if e.Signals.ResetAfterMS > 0 {
			b.reset.add(float64(e.Signals.ResetAfterMS))
		}
	}
	return b
}

func (b baseline) score(e entry, w Weights) float64 {
	x := e.Signals
	delay, reset, headroom := 0.5, 0.0, 0.5
	if x.TTFTMS > 0 {
		delay = b.delay.preferLower(x.TTFTMS, 0.5)
	}
	if x.ResetAfterMS > 0 {
		reset = b.reset.preferLower(float64(x.ResetAfterMS), 1)
	}
	if x.Headroom != nil {
		headroom = *x.Headroom
	}
	return w.Priority*b.priority.preferLower(float64(e.Priority), 1) +
		w.Load*(1-min(1, float64(e.load)/100)) +
		w.Queue*(1-float64(x.Waiting)/float64(b.queue)) +
		w.ErrorRate*(1-x.ErrorRate) +
		w.TTFT*delay + w.Reset*reset + w.QuotaHeadroom*headroom
}

// Normalize within one partition. Centered rate is separate from the
// maximum amount the operator must commit for each attempt.
func (s Strategy) score(pool []entry, f Facts) bool {
	b := measure(pool)
	var rates rateScale
	if s.Weights.UpstreamCost > 0 {
		rates = scaleRates(pool)
	}
	overflow := false
	for i, e := range pool {
		factor := rates.adjustment(e.Signals.Rate)
		overflow = overflow || factor != 0
		score := b.score(e, s.Weights) + s.Weights.UpstreamCost*factor
		if s.WeightedAffinity {
			if e.ID == f.Previous {
				score += s.Weights.Previous
			}
			if e.ID == f.Affinity {
				score += s.Weights.Affinity
			}
		}
		pool[i].score = score
	}
	return overflow
}

func comparableRates(pool []entry) bool {
	var first *float64
	for _, e := range pool {
		r := e.Signals.Rate
		if r == nil {
			continue
		}
		if first != nil && *first != *r {
			return true
		}
		first = r
	}
	return false
}

type rateScale struct{ center, coverage float64 }

func scaleRates(pool []entry) rateScale {
	if !comparableRates(pool) {
		return rateScale{}
	}
	var logs []float64
	known := 0
	for _, e := range pool {
		if r := e.Signals.Rate; r != nil {
			known++
			if *r > 0 {
				logs = append(logs, math.Log(*r))
			}
		}
	}
	slices.Sort(logs)
	n := len(logs)
	// Distinct, nonnegative rates imply at least one positive observation.
	midpoint := (logs[(n-1)/2] + logs[n/2]) / 2
	return rateScale{center: math.Exp(midpoint), coverage: float64(known) / float64(len(pool))}
}

func (r rateScale) adjustment(rate *float64) float64 {
	if rate == nil || r.center <= 0 {
		return 0
	}
	fraction := 1 / (1 + *rate/r.center)
	return (0.5 + r.coverage*(fraction-0.5)) - 0.5
}
