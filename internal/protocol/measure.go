package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// MeterTest is a synthetic, independently specified invoice. It is part of
// the pinned connector bytes, so moving a counter changes release approval.
type MeterTest struct {
	Observation jsontext.Value `json:"observation"`
	Expected    *meter.Units   `json:"expected"`
}

func (t *MeterTest) UnmarshalJSON(data []byte) error {
	var v struct {
		Observation jsontext.Value `json:"observation"`
		Expected    struct {
			Input  *int64 `json:"input"`
			Cached *int64 `json:"cached"`
			Output *int64 `json:"output"`
		} `json:"expected"`
	}
	if err := json.Unmarshal(data, &v, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if v.Expected.Input == nil || v.Expected.Cached == nil || v.Expected.Output == nil {
		return errors.New("meter_test.expected: provide all three disjoint integer quantities")
	}
	t.Observation = v.Observation
	t.Expected = &meter.Units{Input: *v.Expected.Input, Cached: *v.Expected.Cached, Output: *v.Expected.Output}
	return nil
}

func (c Connector) checkMeter(ingress UsageSpec) error {
	source := ingress
	if c.Usage != nil {
		source = *c.Usage
		if err := source.validate(); err != nil {
			return err
		}
		if source.Mode != "cumulative" || ingress.Mode != source.Mode || source.Path != ingress.Path || source.Alternate != ingress.Alternate {
			return errors.New("usage override must share cumulative evidence locations with the ingress")
		}
		if c.MeterTest == nil {
			return errors.New("usage override requires a meter_test with independently normalized quantities")
		}
		if err := checkProjection(source, ingress); err != nil {
			return err
		}
	}
	if c.MeterTest == nil {
		return nil
	}
	return c.MeterTest.check(Exchange{Protocol: Protocol{Usage: ingress}, Source: c.Usage})
}

func checkProjection(source, ingress UsageSpec) error {
	if source.Total != ingress.Total {
		return errors.New("keep the total selector and use total_optional for peers that omit it")
	}
	if (source.Cached == "") != (ingress.Cached == "") {
		return errors.New("usage override must retain cache evidence")
	}
	for _, path := range []string{ingress.Path, ingress.Alternate, ingress.Input, ingress.Output, ingress.Cached, ingress.Total} {
		if strings.Contains("."+path+".", ".0.") {
			return errors.New("usage projection requires object selectors")
		}
	}
	return nil
}

func (t MeterTest) check(x Exchange) error {
	source := x.source()
	o, err := parseObject(t.Observation)
	if err != nil || t.Expected == nil {
		return errors.New("meter_test requires observation and expected units")
	}
	if source.Cached != "" && t.Expected.Cached <= 0 {
		return errors.New("meter_test must include a cache hit")
	}
	counter := source.counter()
	x.observe(o, counter)
	if counter.Evidence() != (meter.Evidence{State: meter.Verified, Units: *t.Expected}) {
		return errors.New("meter_test: observed units disagree with the approved contract")
	}
	return nil
}

func (s UsageSpec) readCache(o object, u *meter.Units) bool {
	for _, write := range []string{s.CacheWrite, s.CacheWriteAlt} {
		if write == "" {
			continue
		}
		if raw := o.measurement(write); raw != nil {
			var n int64
			// There is no write-rate dimension in the v1 ledger. Never zero-price it.
			if !quantity(raw, &n) || n != 0 {
				return false
			}
		}
	}
	if s.Cached == "" {
		return true
	}
	first := o.measurement(s.Cached)
	if s.CachedAlias != "" {
		alternate := o.measurement(s.CachedAlias)
		if first == nil {
			first = alternate
		} else if alternate != nil {
			var a, b int64
			if !quantity(first, &a) || !quantity(alternate, &b) || a != b {
				return false
			}
		}
	}
	return quantity(first, &u.Cached)
}

func (x Exchange) source() UsageSpec {
	if x.Source != nil {
		return *x.Source
	}
	return x.Protocol.Usage
}

func (x Exchange) observe(o object, c *meter.Counter) bool {
	if !x.source().observe(o, c) {
		return false
	}
	if x.Source == nil {
		return true
	}
	dst := x.Protocol.Usage
	for _, path := range []string{dst.Path, dst.Alternate} {
		if path == "" || o.get(path) == nil || o.get(path).Kind() == 'n' {
			continue
		}
		if c.Evidence().State != meter.Verified {
			_ = o.put(path, nil)
			continue
		}
		if err := dst.project(o, path, c.Evidence().Units); err != nil {
			c.Reject()
			_ = o.put(path, nil)
		}
	}
	// Read the actual egress shape back through the public contract, including
	// cache inclusion and totals. Do not let the legacy biller normalize twice.
	verify := dst.counter()
	dst.observe(o, verify)
	if verify.Evidence() != c.Evidence() {
		c.Reject()
	}
	return true
}

func (s UsageSpec) project(o object, path string, u meter.Units) error {
	// Only public counters cross a connector mapping. In particular, never
	// expose procurement fields or vendor account metadata embedded in usage.
	counters := object{}
	input, total := u.Input, u.Input+u.Output
	if s.CacheIncluded {
		input += u.Cached
	}
	if !s.TotalExcludesCache {
		total += u.Cached
	}
	fields := map[string]int64{s.Input: input, s.Output: u.Output, s.Cached: u.Cached, s.Total: total}
	for field, n := range fields {
		if field != "" {
			if err := counters.put(field, n); err != nil {
				return err
			}
		}
	}
	return o.put(path, counters)
}

func (o object) put(path string, value any) error {
	first, tail, more := strings.Cut(path, ".")
	if !more {
		return o.set(first, value)
	}
	nested := object{}
	if raw := o[first]; raw != nil {
		var err error
		nested, err = parseObject(raw)
		if err != nil {
			return err
		}
	}
	if err := nested.put(tail, value); err != nil {
		return err
	}
	return o.set(first, nested)
}
