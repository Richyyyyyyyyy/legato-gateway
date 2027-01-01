package protocol

import (
	"encoding/json/jsontext"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// Opening counters use the ingress convention. The provisional output
// count may be absent. It is never sufficient to settle a completed stream.
func (s *streamState) openInvoice(root object) error {
	u := s.Protocol.Usage
	raw := root[u.Path]
	if raw == nil {
		return nil
	}
	original, err := parseObject(raw)
	if err != nil {
		return ErrInvalid
	}
	delete(root, u.Path)
	var v meter.Units
	output := original.measurement(u.Output)
	if !quantity(original.measurement(u.Input), &v.Input) || !u.readCache(original, &v) ||
		output != nil && !quantity(output, &v.Output) {
		s.counter.Reject()
		return nil
	}
	if !s.source().matchesWrites(original, v) {
		s.counter.Reject()
		return nil
	}
	check := u.counter()
	check.Observe(v, "")
	s.phase.initial = check.Evidence()
	if s.phase.initial.State != meter.Verified {
		s.counter.Reject()
		return nil
	}
	if !s.initialMatchesSource(original, raw) {
		s.counter.Reject()
		return nil
	}
	return u.projectOpening(root, original)
}

// If the opening names both the common and a distinct supplier format,
// the second representation must be a complete, equivalent observation.
func (s *streamState) initialMatchesSource(o object, raw jsontext.Value) bool {
	source, u := s.source(), s.Protocol.Usage
	present := false
	for _, key := range []string{source.Input, source.Cached, source.CachedAlias, source.Output} {
		if key != u.Input && key != u.Cached && key != u.Output && key != u.CachedAlias && o.measurement(key) != nil {
			present = true
		}
	}
	if !present {
		return true
	}
	rawUnits, ok := source.extract(raw)
	if !ok {
		return false
	}
	counter := source.counter()
	counter.Observe(rawUnits, "")
	return counter.Evidence() == s.phase.initial
}

// Construct a fresh public object even for a non-overriding connector.
func (u UsageSpec) projectOpening(root, original object) error {
	clean := object{}
	fields := []string{u.Input, u.Cached, u.Output}
	if u.SeparateCacheWrite {
		fields = append(fields, u.CacheWrite)
		if d := u.WriteDetail; d != nil {
			fields = append(fields, d.Field)
		}
	}
	for _, field := range fields {
		if field == "" {
			continue
		}
		raw := original.measurement(field)
		if field == u.Cached && raw == nil {
			raw = original.measurement(u.CachedAlias)
		}
		if raw != nil {
			if err := clean.put(field, raw); err != nil {
				return err
			}
		}
	}
	return root.set(u.Path, clean)
}

func (s *streamState) closeInvoice(o object) error {
	u, source := s.Protocol.Usage, s.source()
	raw := o[u.Path]
	if raw == nil {
		return nil
	}
	delete(o, u.Path)
	bill, err := parseObject(raw)
	if err != nil {
		return ErrInvalid
	}
	initial := s.phase.initial
	if source == u && initial.State == meter.Verified {
		// Only a verified opening can supply a missing input breakdown.
		if err = source.finishDetail(bill); err != nil {
			return err
		}
		if err = source.completeInput(bill, initial.Units); err != nil {
			return err
		}
	}
	// Even a valid opening sample cannot replace a missing final output.
	if bill.measurement(source.Output) == nil {
		s.counter.Reject()
		return nil
	}
	merged, err := encode(bill)
	if err != nil {
		return err
	}
	units, ok := source.extract(merged)
	if !ok {
		s.counter.Reject()
		return nil
	}
	s.counter.Observe(units, "")
	return s.sealInvoice(o, bill)
}

func (s *streamState) sealInvoice(o, bill object) error {
	initial, u := s.phase.initial, s.Protocol.Usage
	final := s.counter.Evidence()
	if final.State != meter.Verified {
		return nil
	}
	if initial.State == meter.Verified &&
		(final.Units.Input != initial.Units.Input || final.Units.Cached != initial.Units.Cached ||
			final.Units.CacheWrite != initial.Units.CacheWrite || final.Units.Output < initial.Units.Output) {
		s.counter.Reject()
		return nil
	}
	if !s.matchesPublic(bill, final.Units) {
		s.counter.Reject()
		return nil
	}
	if err := u.project(o, u.Path, final.Units); err != nil {
		return err
	}
	// The closing projection contains the four public totals. The
	// complete approved breakdown was already sent with the opening.
	u.WriteDetail = nil
	check := u.counter()
	u.observe(o, check)
	if check.Evidence() != final {
		s.counter.Reject()
		delete(o, u.Path)
		return nil
	}
	s.finalUsage = true
	return nil
}

func (u UsageSpec) completeInput(o object, units meter.Units) error {
	if o.measurement(u.Input) == nil {
		input := units.Input
		if u.CacheIncluded {
			input += units.Cached
		}
		if err := o.put(u.Input, input); err != nil {
			return err
		}
	}
	if u.SeparateCacheWrite && o[u.CacheWrite] == nil {
		if err := o.put(u.CacheWrite, units.CacheWrite); err != nil {
			return err
		}
	}
	if u.Cached != "" && o.measurement(u.Cached) == nil && o.measurement(u.CachedAlias) == nil {
		return o.put(u.Cached, units.Cached)
	}
	return nil
}
