package policy

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
)

// Strategies rank a frozen, host-authorized set for one send. Capacity
// observations influence selection. They never grant a slot.
type Strategy struct {
	Mode               string  `json:"mode"`
	TopK               int     `json:"top_k,omitzero"`
	PreferSubscription bool    `json:"prefer_subscription,omitzero"`
	WeightedAffinity   bool    `json:"weighted_affinity,omitzero"`
	PreferRate         bool    `json:"prefer_rate,omitzero"`
	Weights            Weights `json:"weights,omitzero"`
	EscapeTTFTMS       float64 `json:"escape_ttft_ms,omitzero"`
	EscapeErrorRate    float64 `json:"escape_error_rate,omitzero"`
}

type Weights struct {
	Priority      float64 `json:"priority"`
	Load          float64 `json:"load"`
	Queue         float64 `json:"queue"`
	ErrorRate     float64 `json:"error_rate"`
	TTFT          float64 `json:"ttft"`
	Reset         float64 `json:"reset"`
	QuotaHeadroom float64 `json:"quota_headroom"`
	UpstreamCost  float64 `json:"upstream_cost"`
	Previous      float64 `json:"previous"`
	Affinity      float64 `json:"affinity"`
}

// Signals are optional for ordinary ordered rules. Headroom and Rate use
// pointers to distinguish a measured zero from an absent observation.
type Signals struct {
	Ordinal      int      `json:"ordinal,omitzero"`
	Subscription bool     `json:"subscription,omitzero"`
	LoadFactor   int      `json:"load_factor,omitzero"`
	Active       int      `json:"active"`
	Capacity     int      `json:"capacity"`
	Waiting      int      `json:"waiting,omitzero"`
	LastUsedMS   int64    `json:"last_used_ms,omitzero"`
	ErrorRate    float64  `json:"error_rate,omitzero"`
	TTFTMS       float64  `json:"ttft_ms,omitzero"`
	ResetAfterMS int64    `json:"reset_after_ms,omitzero"`
	Headroom     *float64 `json:"headroom,omitempty"`
	Rate         *float64 `json:"rate,omitempty"`
}

type Rank struct {
	ID     string  `json:"id"`
	Score  float64 `json:"score"`
	Reason string  `json:"reason"`
}

func validNumber(n, limit float64) bool { return n >= 0 && n <= limit }

func (s Signals) Validate() error {
	if s.Capacity < 1 || min(s.Active, s.Waiting, s.LoadFactor, s.Ordinal) < 0 ||
		max(s.Active, s.Waiting, s.LoadFactor, s.Ordinal, s.Capacity) > 1_000_000 {
		return errors.New("invalid capacity or occupancy signals")
	}
	if !validNumber(s.ErrorRate, 1) || !validNumber(s.TTFTMS, 1e12) ||
		min(s.LastUsedMS, s.ResetAfterMS) < 0 || max(s.LastUsedMS, s.ResetAfterMS) > 9_000_000_000_000_000 {
		return errors.New("invalid timing or reliability signals")
	}
	if (s.Headroom != nil && !validNumber(*s.Headroom, 1)) || (s.Rate != nil && !validNumber(*s.Rate, 1e6)) {
		return errors.New("invalid headroom or rate")
	}
	return nil
}

func (s Strategy) validate() error {
	switch s.Mode {
	case "least_loaded":
		if s.TopK != 0 || s.PreferSubscription || s.WeightedAffinity || s.Weights != (Weights{}) || s.EscapeErrorRate != 0 || s.EscapeTTFTMS != 0 {
			return errors.New("least_loaded only accepts prefer_rate")
		}
		return nil
	case "weighted":
		if s.TopK < 1 || s.TopK > MaxCandidates || s.PreferRate {
			return errors.New("weighted requires top_k in 1..256 and forbids prefer_rate")
		}
		if !validNumber(s.EscapeTTFTMS, 1e12) || !validNumber(s.EscapeErrorRate, 1) {
			return errors.New("invalid affinity escape thresholds")
		}
		return s.Weights.validate()
	default:
		return errors.New("unknown strategy")
	}
}

func (w Weights) validate() error {
	base := []float64{w.Priority, w.Load, w.Queue, w.ErrorRate, w.TTFT, w.Reset, w.QuotaHeadroom, w.UpstreamCost}
	for _, x := range append(base, w.Previous, w.Affinity) {
		if !validNumber(x, 1e6) {
			return errors.New("weights must be finite in 0..1000000")
		}
	}
	if slices.Max(base) == 0 {
		return errors.New("at least one base weight must be positive")
	}
	return nil
}

type entry struct {
	Candidate
	load  int
	score float64
}

func (s Strategy) decide(f Facts, d Decision) (Decision, error) {
	if err := f.Validate(); err != nil {
		return Decision{}, err
	}
	if s.Mode == "weighted" && f.Seed == 0 {
		return Decision{}, errors.New("weighted strategy requires a frozen nonzero seed")
	}
	var primary, secondary []entry
	for i, c := range f.Candidates {
		if c.Excluded != "" {
			continue
		}
		if c.Signals == nil {
			return Decision{}, fmt.Errorf("candidate %d lacks strategy signals", i)
		}
		sig := c.Signals
		divisor := sig.LoadFactor
		if divisor == 0 {
			divisor = sig.Capacity
		}
		e := entry{Candidate: c, load: (sig.Active + sig.Waiting) * 100 / divisor}
		if s.PreferSubscription && !sig.Subscription {
			secondary = append(secondary, e)
		} else {
			primary = append(primary, e)
		}
	}
	s.rankPool(primary, f, &d)
	s.rankPool(secondary, f, &d)
	d.First = s.choose(d.Ranking, f)
	d.Stop = "no_eligible_target"
	if d.First != "" {
		d.Stop = "attempt_limit"
		if f.Delegated {
			d.Stop = "single_delegation"
		}
	}
	return d, nil
}

func (s Strategy) rankPool(pool []entry, f Facts, d *Decision) {
	if len(pool) == 0 {
		return
	}
	if s.Mode == "least_loaded" {
		byRate := s.PreferRate && comparableRates(pool)
		slices.SortFunc(pool, func(a, b entry) int { return leastLoaded(a, b, byRate) })
		s.record(pool, len(pool), false, f, d)
		return
	}
	overflow := s.score(pool, f)
	slices.SortFunc(pool, byScore)
	k := min(len(pool), s.TopK)
	if !s.WeightedAffinity || !promote(pool[:k], f.Previous, f.Affinity) {
		sample(pool[:k], f.Seed)
	}
	s.record(pool, k, overflow, f, d)
}

func leastLoaded(a, b entry, byRate bool) int {
	if byRate {
		x, y := a.Signals.Rate, b.Signals.Rate
		switch {
		case x == nil && y != nil:
			return 1
		case x != nil && y == nil:
			return -1
		case x != nil && y != nil && *x != *y:
			return cmp.Compare(*x, *y)
		}
	}
	return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.load, b.load),
		cmp.Compare(a.Signals.LastUsedMS, b.Signals.LastUsedMS), tie(a, b))
}

func byScore(a, b entry) int {
	return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.Priority, b.Priority),
		cmp.Compare(a.load, b.load), cmp.Compare(a.Signals.Waiting, b.Signals.Waiting), tie(a, b))
}

func tie(a, b entry) int {
	return cmp.Or(cmp.Compare(a.Signals.Ordinal, b.Signals.Ordinal), cmp.Compare(a.ID, b.ID))
}

func promote(pool []entry, ids ...string) bool {
	for _, id := range ids {
		for i, e := range pool {
			if e.ID == id {
				copy(pool[1:], pool[:i])
				pool[0] = e
				return true
			}
		}
	}
	return false
}

// A previous target here is a portable preference. An operation with strict
// ownership must already be limited to its owner by the eligibility layer.
func (s Strategy) record(pool []entry, k int, overflow bool, f Facts, d *Decision) {
	for i, e := range pool {
		reason := s.reason(e, i, k, overflow)
		if !s.WeightedAffinity && e.Signals.Active < e.Signals.Capacity {
			switch e.ID {
			case f.Previous:
				reason = "previous"
			case f.Affinity:
				if s.escape(e) {
					d.AffinityReason = "degraded"
				} else {
					reason = "affinity"
				}
			}
		}
		d.Ranking = append(d.Ranking, Rank{ID: e.ID, Score: e.score, Reason: reason})
	}
}

func (s Strategy) choose(ranking []Rank, f Facts) string {
	// Portable hints take precedence across partitions in unweighted mode.
	if !s.WeightedAffinity {
		promoteRank(ranking, f.Affinity, "affinity")
		promoteRank(ranking, f.Previous, "previous")
	}
	for _, r := range ranking {
		switch r.Reason {
		case "ranked", "overflow", "affinity", "previous":
			return r.ID
		}
	}
	if s.WeightedAffinity {
		for _, id := range []string{f.Previous, f.Affinity} {
			if promoteRank(ranking, id, "outside_top_k") {
				ranking[0].Reason = "affinity_fallback"
				return id
			}
		}
	}
	return ""
}

func promoteRank(ranking []Rank, id, reason string) bool {
	for i, r := range ranking {
		if r.ID == id && r.Reason == reason {
			copy(ranking[1:], ranking[:i])
			ranking[0] = r
			return true
		}
	}
	return false
}

func (s Strategy) reason(e entry, i, k int, overflow bool) string {
	switch {
	case e.Signals.Active >= e.Signals.Capacity:
		return "full"
	case s.Mode == "least_loaded" && e.load >= 100:
		return "saturated"
	case i < k:
		return "ranked"
	case overflow:
		return "overflow"
	default:
		return "outside_top_k"
	}
}

func (s Strategy) escape(e entry) bool {
	return (s.EscapeTTFTMS > 0 && e.Signals.TTFTMS > s.EscapeTTFTMS) ||
		(s.EscapeErrorRate > 0 && e.Signals.ErrorRate > s.EscapeErrorRate)
}

// Weighted sampling without replacement. Stable sorted input and a fixed
// xorshift64* stream keep a recorded draw independent of wall time.
func sample(pool []entry, seed uint64) {
	if len(pool) < 2 {
		return
	}
	floor := pool[len(pool)-1].score
	for i := range len(pool) - 1 {
		var sum float64
		for _, e := range pool[i:] {
			sum += e.score - floor + 1
		}
		seed ^= seed >> 12
		seed ^= seed << 25
		seed ^= seed >> 27
		value := (seed * 2685821657736338717) >> 11
		target := math.Ldexp(float64(value), -53) * sum
		var cumulative float64
		for j := i; j < len(pool); j++ {
			cumulative += pool[j].score - floor + 1
			if cumulative >= target {
				pick := pool[j]
				copy(pool[i+1:j+1], pool[i:j])
				pool[i] = pick
				break
			}
		}
	}
}
