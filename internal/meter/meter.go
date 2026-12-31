// Package meter is the only place where overlapping counts become disjoint
// quantities. The gateway never infers a zero price from missing evidence.
package meter

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
)

const (
	MaxCount  = 100_000_000
	MaxRate   = 1_000_000
	MaxEvents = 4096
)

// Image records the measured dimensions of one upstream result.
// A request count or requested dimensions cannot supply this evidence.
type Image struct {
	Count  int64 `json:"count"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

type Units struct {
	Image      Image `json:"image,omitzero"`
	Calls      int64 `json:"calls,omitzero"`
	Input      int64 `json:"input"`
	Cached     int64 `json:"cached"`
	Output     int64 `json:"output"`
	CacheWrite int64 `json:"cache_write,omitzero"`
}

// Rates are integer test credits per disjoint unit. No currency conversion.
type Rates struct {
	Image      *int64 `json:"image,omitzero"`
	Call       *int64 `json:"call,omitzero"`
	Input      int64  `json:"input"`
	Cached     int64  `json:"cached"`
	Output     int64  `json:"output"`
	CacheWrite *int64 `json:"cache_write,omitzero"`
}

// Retain the token shape for old receipts and package hashes. MarshalEncode
// also preserves the control plane's string representation of quantities.
func (u Units) MarshalJSONTo(enc *jsontext.Encoder) error {
	if u.Image != (Image{}) {
		if !u.SingleImage() {
			return errors.New("invalid image invoice")
		}
		return json.MarshalEncode(enc, struct {
			Image Image `json:"image"`
		}{u.Image})
	}
	if u.Calls == 0 {
		type tokens Units
		return json.MarshalEncode(enc, tokens(u))
	}
	if !u.SingleCall() {
		return errors.New("invalid call invoice")
	}
	return json.MarshalEncode(enc, struct {
		Calls int64 `json:"calls"`
	}{u.Calls})
}

func (u Units) SingleCall() bool { return u == (Units{Calls: 1}) }

func (u Units) SingleImage() bool {
	v := u.Image
	return u == (Units{Image: v}) && v.Count == 1 && min(v.Width, v.Height) > 0 && max(v.Width, v.Height) <= MaxCount
}

// Unit reports the billing dimension of a validated rate card.
func (r Rates) Unit() string {
	if r.Image != nil {
		return "image"
	}
	if r.Call != nil {
		return "call"
	}
	return "tokens"
}

func (r Rates) MarshalJSON() ([]byte, error) {
	if r.Call == nil && r.Image == nil {
		type tokens Rates
		return json.Marshal(tokens(r))
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		Call  *int64 `json:"call,omitzero"`
		Image *int64 `json:"image,omitzero"`
	}{r.Call, r.Image})
}

// Explicit zero is a free unit. An absent or null rate is not a quote.
func (r *Rates) UnmarshalJSON(data []byte) error {
	var obj map[string]jsontext.Value
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	for _, unit := range []string{"call", "image"} {
		if v, ok := obj[unit]; ok {
			var rate int64
			if len(obj) != 1 || v.Kind() != '0' || json.Unmarshal(v, &rate) != nil {
				return fmt.Errorf("%s requires a single explicit integer rate", unit)
			}
			if unit == "image" {
				*r = Rates{Image: &rate}
			} else {
				*r = Rates{Call: &rate}
			}
			return r.Validate()
		}
	}
	var fields struct {
		Input      *int64 `json:"input"`
		Cached     *int64 `json:"cached"`
		Output     *int64 `json:"output"`
		CacheWrite *int64 `json:"cache_write"`
	}
	if err := json.Unmarshal(data, &fields, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if fields.Input == nil || fields.Cached == nil || fields.Output == nil {
		return errors.New("input, cached and output rates must be explicit")
	}
	*r = Rates{Input: *fields.Input, Cached: *fields.Cached, Output: *fields.Output, CacheWrite: fields.CacheWrite}
	return r.Validate()
}

func (r Rates) validateFixed() error {
	if r.Call != nil && r.Image != nil || r.Input != 0 || r.Cached != 0 || r.Output != 0 || r.CacheWrite != nil {
		return errors.New("mixed billing units")
	}
	rate := r.Call
	if rate == nil {
		rate = r.Image
	}
	if rate == nil || *rate < 0 || *rate > MaxRate {
		return errors.New("invalid fixed rate")
	}
	return nil
}

func (r Rates) Validate() error {
	if r.Image != nil || r.Call != nil {
		return r.validateFixed()
	}
	if min(r.Input, r.Cached, r.Output) < 0 || max(r.Input, r.Cached, r.Output) > MaxRate ||
		r.CacheWrite != nil && (*r.CacheWrite < 0 || *r.CacheWrite > MaxRate) {
		return fmt.Errorf("rates must be between 0 and %d", MaxRate)
	}
	return nil
}

// Cost only accepts validated counters. The limits keep products and sums
// below MaxInt64, including the upper bound used for admission.
func (r Rates) Cost(u Units) (int64, error) {
	if !r.Accepts(u) || r.Validate() != nil {
		return 0, errors.New("invalid or mismatched quantity or rate")
	}
	if r.Image != nil {
		return *r.Image, nil
	}
	if r.Call != nil {
		return *r.Call, nil
	}
	amount := r.Input*u.Input + r.Cached*u.Cached + r.Output*u.Output
	if u.CacheWrite != 0 {
		if r.CacheWrite == nil {
			return 0, errors.New("missing cache write rate")
		}
		amount += *r.CacheWrite * u.CacheWrite
	}
	return amount, nil
}

func (r Rates) Bound(input, output int64) (int64, error) {
	if r.Image != nil {
		if output != 1 || r.Validate() != nil {
			return 0, errors.New("invalid image ceiling")
		}
		return *r.Image, nil
	}
	if r.Call != nil {
		return r.Cost(Units{Calls: 1})
	}
	u := Units{Input: input, Output: output}
	if r.CacheWrite != nil && *r.CacheWrite > max(r.Input, r.Cached) {
		u.Input, u.CacheWrite = 0, input
	} else if r.Cached > r.Input {
		u.Input, u.Cached = 0, input
	}
	return r.Cost(u)
}

// Accepts checks a counter against the selected unit. It does not verify
// delivery, a spending limit or the authenticity of the observation.
func (r Rates) Accepts(u Units) bool {
	if r.Image != nil {
		return r.Call == nil && u.SingleImage()
	}
	if r.Call != nil {
		return u.SingleCall()
	}
	return u.TokensOnly() && u.valid()
}

func (u Units) TokensOnly() bool { return u.Calls == 0 && u.Image == (Image{}) }

func (u Units) valid() bool {
	if u.Image != (Image{}) {
		return u.SingleImage()
	}
	if u.Calls != 0 {
		return u.SingleCall()
	}
	return min(u.Input, u.Cached, u.CacheWrite, u.Output) >= 0 && max(u.Input, u.Cached, u.CacheWrite, u.Output) <= MaxCount
}

type Evidence struct {
	State string `json:"state"`
	Units Units  `json:"units"`
}

const (
	Verified = "verified"
	Missing  = "missing"
	Conflict = "conflict"
)

type Counter struct {
	included bool
	delta    bool
	seen     map[string]Units
	total    Units
	state    string
}

func New(included, delta bool) *Counter {
	return &Counter{included: included, delta: delta, state: Missing}
}

// Reject is sticky. A later well-formed observation cannot repair a gap.
func (c *Counter) Reject() { c.state = Conflict }

func (c *Counter) compatible(raw Units) bool {
	if raw.Image != (Image{}) || c.total.Image != (Image{}) {
		return !c.included && !c.delta && (c.state != Verified || raw == c.total)
	}
	return (raw.Calls == 0 || !c.included && !c.delta) && (c.state != Verified || raw.Calls == c.total.Calls)
}

func (c *Counter) Observe(raw Units, eventID string) {
	if c.state == Conflict {
		return
	}
	if !raw.valid() || !c.compatible(raw) {
		c.Reject()
		return
	}
	if c.included {
		raw.Input -= raw.Cached
	}
	if !raw.valid() {
		c.Reject()
		return
	}
	if c.delta {
		if !c.add(raw, eventID) {
			c.Reject()
			return
		}
	} else {
		if raw.Input < c.total.Input || raw.Cached < c.total.Cached || raw.CacheWrite < c.total.CacheWrite || raw.Output < c.total.Output {
			c.Reject()
			return
		}
		c.total = raw
	}
	c.state = Verified
}

func (c *Counter) add(u Units, id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	if c.seen == nil {
		c.seen = make(map[string]Units)
	}
	if prev, ok := c.seen[id]; ok {
		return prev == u
	}
	if len(c.seen) >= MaxEvents {
		return false
	}
	c.seen[id] = u
	c.total.Input += u.Input
	c.total.Cached += u.Cached
	c.total.CacheWrite += u.CacheWrite
	c.total.Output += u.Output
	return c.total.valid()
}

func (c *Counter) Evidence() Evidence {
	if c.state != Verified {
		return Evidence{State: c.state}
	}
	return Evidence{State: Verified, Units: c.total}
}
