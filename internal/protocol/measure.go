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
	var invoice struct {
		Observation jsontext.Value            `json:"observation"`
		Expected    map[string]jsontext.Value `json:"expected"`
	}
	if err := json.Unmarshal(data, &invoice, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if raw, ok := invoice.Expected["image"]; ok {
		var u meter.Units
		if len(invoice.Expected) != 1 || json.Unmarshal(raw, &u.Image, json.RejectUnknownMembers(true)) != nil || !u.SingleImage() {
			return errors.New("meter_test.expected requires a single measured image")
		}
		t.Observation = invoice.Observation
		t.Expected = &u
		return nil
	}
	if raw, ok := invoice.Expected["calls"]; ok {
		if len(invoice.Expected) != 1 || string(raw) != "1" {
			return errors.New("meter_test.expected requires exactly one call")
		}
		t.Observation = invoice.Observation
		t.Expected = &meter.Units{Calls: 1}
		return nil
	}
	var v struct {
		Observation jsontext.Value `json:"observation"`
		Expected    struct {
			Input      *int64 `json:"input"`
			Cached     *int64 `json:"cached"`
			Output     *int64 `json:"output"`
			CacheWrite *int64 `json:"cache_write"`
		} `json:"expected"`
	}
	if err := json.Unmarshal(data, &v, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if v.Expected.Input == nil || v.Expected.Cached == nil || v.Expected.Output == nil {
		return errors.New("meter_test.expected: provide integer input, cached and output counts")
	}
	t.Observation = v.Observation
	t.Expected = &meter.Units{Input: *v.Expected.Input, Cached: *v.Expected.Cached, Output: *v.Expected.Output}
	if v.Expected.CacheWrite != nil {
		t.Expected.CacheWrite = *v.Expected.CacheWrite
	}
	return nil
}

func (c Connector) checkMeter(ingress UsageSpec) error {
	source := ingress
	if ingress.SeparateCacheWrite && (c.MeterTest == nil || c.Usage != nil) {
		return errors.New("separate cache writes require a meter_test and the exact ingress counters")
	}
	if c.Usage != nil {
		if c.Usage.SeparateCacheWrite {
			return errors.New("cannot add cache write units in a connector override")
		}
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

func checkInputSummary(source, ingress UsageSpec) error {
	if source.SummaryInput != "" && (source.SummaryInput != "exclusive_without_detail" ||
		!ingress.CacheIncluded || source.CacheIncluded || source.Input == ingress.Input ||
		source.Cached == ingress.Cached || source.CachedAlias == ingress.Cached ||
		source.Total == "" || !source.TotalOptional) {
		return errors.New("summary_input requires separate exclusive counters and an optional total")
	}
	return nil
}

func checkProjection(source, ingress UsageSpec) error {
	if source.IncludedOutput != "" || ingress.IncludedOutput != "" {
		return errors.New("included_output cannot be projected or overridden")
	}
	if err := checkInputSummary(source, ingress); err != nil {
		return err
	}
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
	if err != nil || t.Expected == nil || !x.validMeterFields(o) {
		return errors.New("meter_test requires observation and expected units")
	}
	if bool(source.RequireZeroWrite) && (len(o) != 1 || !closedCounts(o[source.Path], source.countPaths(), "")) {
		return errors.New("require_zero_write needs one closed invoice sample")
	}
	if f := x.Protocol.Stream.invoice(); f != nil {
		var n int64
		if !quantity(o.get(source.Path+"."+f.IncludedOutput), &n) || n == 0 {
			return errors.New("final_invoice meter_test must include a positive output subset")
		}
	}
	if source.SeparateCacheWrite && t.Expected.CacheWrite <= 0 {
		return errors.New("meter_test must include a cache write")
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
	if s.RequireZeroWrite {
		// This field is evidence of no writes, never a billable dimension.
		return string(o.measurement(s.CacheWrite)) == "0" && quantity(o.measurement(s.Cached), &u.Cached)
	}
	if s.SeparateCacheWrite {
		// Reject unknown breakdowns even when the aggregate is zero.
		for field := range o {
			if field == "" || field != s.Input && field != s.Cached && field != s.Output && field != s.CacheWrite && field != s.Total {
				return false
			}
		}
		return quantity(o[s.Cached], &u.Cached) && quantity(o[s.CacheWrite], &u.CacheWrite)
	}
	return s.readLegacyCache(o, u)
}

func (s UsageSpec) readLegacyCache(o object, u *meter.Units) bool {
	for _, write := range []string{s.CacheWrite, s.CacheWriteAlt} {
		if write == "" {
			continue
		}
		if raw := o.measurement(write); raw != nil {
			var n int64
			// These legacy selectors are guards, never priced units.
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

// A connector with its own measurement can receive extra public counters.
// Check both locations before rewriting either. A shared input or total
// selector is a single observation governed by the source convention.
func (x Exchange) corroborates(o object, units meter.Units) bool {
	u := x.Protocol.Usage
	for _, path := range []string{u.Path, u.Alternate} {
		if path == "" {
			continue
		}
		raw := o.get(path)
		if raw == nil || raw.Kind() == 'n' {
			continue
		}
		original, err := parseObject(raw)
		if err != nil || !x.matchesPublic(original, units) {
			return false
		}
	}
	return true
}

func optionalCount(o object, key string, want int64) bool {
	raw := o.measurement(key)
	if raw == nil {
		return true
	}
	var n int64
	return quantity(raw, &n) && n == want
}

func (x Exchange) matchesPublic(o object, units meter.Units) bool {
	dst, src := x.Protocol.Usage, x.source()
	if !dst.matchesWrites(o, units) || !optionalCount(o, dst.Output, units.Output) ||
		!optionalCount(o, dst.Cached, units.Cached) || !optionalCount(o, dst.CachedAlias, units.Cached) {
		return false
	}
	if src.Input == dst.Input || o.measurement(dst.Input) == nil {
		return true
	}
	input := units.Input
	if dst.CacheIncluded {
		if src.SummaryInput == "exclusive_without_detail" && dst.undetailed(o) {
			// This restricted summary must include a corroborating output.
			return o.measurement(dst.Output) != nil && optionalCount(o, dst.Input, input)
		}
		input += units.Cached
	}
	return optionalCount(o, dst.Input, input)
}

func (u UsageSpec) undetailed(o object) bool {
	detail, _, _ := strings.Cut(u.Cached, ".")
	return o.measurement(u.Total) == nil && o[detail] == nil && o.measurement(u.CachedAlias) == nil
}

func (u UsageSpec) matchesWrites(o object, units meter.Units) bool {
	if u.SeparateCacheWrite {
		return optionalCount(o, u.CacheWrite, units.CacheWrite)
	}
	writes := UsageSpec{CacheWrite: u.CacheWrite, CacheWriteAlt: u.CacheWriteAlt}
	return writes.readCache(o, &meter.Units{})
}

func (x Exchange) observe(o object, c *meter.Counter) bool {
	if !x.source().observe(o, c) {
		return false
	}
	if x.Source == nil {
		return true
	}
	dst := x.Protocol.Usage
	if evidence := c.Evidence(); evidence.State == meter.Verified && dst != *x.Source && !x.corroborates(o, evidence.Units) {
		c.Reject()
	}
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
	input, total := u.Input, u.Input+u.Output+u.CacheWrite
	if s.CacheIncluded {
		input += u.Cached
	}
	if !s.TotalExcludesCache {
		total += u.Cached
	}
	fields := map[string]int64{s.Input: input, s.Output: u.Output, s.Cached: u.Cached, s.Total: total}
	if s.SeparateCacheWrite {
		fields[s.CacheWrite] = u.CacheWrite
	}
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
