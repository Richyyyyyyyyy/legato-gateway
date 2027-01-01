package protocol

import (
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// WriteDetail corroborates the existing write counter. Only one
// component may contribute. Neither component creates a new bill.
type WriteDetail struct {
	Field   string `json:"field"`
	Charged string `json:"charged"`
	Zero    string `json:"zero"`
}

func (p Protocol) validWriteDetail() bool {
	u := p.Usage
	d := u.WriteDetail
	if d == nil {
		return true
	}
	if !u.SeparateCacheWrite || p.Stream == nil || p.Stream.Phases == nil {
		return false
	}
	names := []string{u.Input, u.Cached, u.CacheWrite, u.Output, d.Field}
	members := []string{d.Charged, d.Zero}
	return unique(names, fieldPattern.MatchString) && disjoint(names) && unique(members, fieldPattern.MatchString) && disjoint(members)
}

func (c Connector) approvesWriteDetail(u UsageSpec) bool {
	if c.Usage != nil && c.Usage.WriteDetail != nil {
		return false
	}
	if u.WriteDetail == nil {
		return c.WriteDetail == nil
	}
	return c.WriteDetail != nil && *c.WriteDetail == *u.WriteDetail && c.Streaming && c.MeterTest != nil && c.Usage == nil && c.Envelope == ""
}

func (u UsageSpec) requiresInvoice() bool { return bool(u.RequireZeroWrite) || u.WriteDetail != nil }

func (u UsageSpec) separateCounts(o object, v *meter.Units) bool {
	if !quantity(o[u.Cached], &v.Cached) || !quantity(o[u.CacheWrite], &v.CacheWrite) {
		return false
	}
	for f := range o {
		if f != "" && (f == u.Input || f == u.Cached || f == u.Output || f == u.CacheWrite || f == u.Total) {
			continue
		}
		if u.WriteDetail == nil || f != u.WriteDetail.Field {
			return false
		}
	}
	return u.WriteDetail.matches(o, v.CacheWrite)
}

func (d *WriteDetail) matches(o object, total int64) bool {
	if d == nil {
		return true
	}
	parts, err := parseObject(o[d.Field])
	var charged int64
	return err == nil && len(parts) == 2 && quantity(parts[d.Charged], &charged) && charged == total && string(parts[d.Zero]) == "0"
}

// The phase seal checks the final aggregate against the opening again.
// A repeated breakdown must carry its own total. Never complete a fragment.
func (u *UsageSpec) finishDetail(o object) error {
	if u.WriteDetail == nil {
		return nil
	}
	if o[u.WriteDetail.Field] == nil {
		u.WriteDetail = nil
	} else if o[u.CacheWrite] == nil {
		return ErrInvalid
	}
	return nil
}
