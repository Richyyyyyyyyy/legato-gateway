package protocol

import (
	"encoding/json/v2"
	"regexp"
)

// OrderedMetadata permits a response timestamp and text-fragment padding.
// Neither field is a counter, a sequence number or a source of output text.
type OrderedMetadata struct {
	Opened  string `json:"opened"`
	Padding string `json:"padding"`
}

func (s *StreamSpec) metadata() *OrderedMetadata {
	if s == nil || s.Order == nil {
		return nil
	}
	return s.Order.Metadata
}

func (c Connector) approvesMetadata(s *StreamSpec) bool {
	m := s.metadata()
	if m == nil {
		return c.OrderedMetadata == nil
	}
	return c.Streaming && c.OrderedMetadata != nil && *m == *c.OrderedMetadata && c.MeterTest != nil
}

func (m OrderedMetadata) valid(p Protocol) bool {
	r, s, u := p.Response, p.Stream, p.Usage
	if r.Functions == nil || r.ReferencePrefix != "" || u.IncludedOutput == "" ||
		!u.CacheIncluded || u.Cached == "" || u.CachedAlias != "" || u.Total == "" || u.TotalOptional {
		return false
	}
	i, a := s.Interruptions, s.Order
	names := []string{m.Opened, m.Padding, r.Model, r.Result, r.Finish, i.ID, i.Object, i.Problem, i.Details,
		u.Path, s.Envelope, s.EventField, i.Sequence, a.Owner, a.Index, a.Position, a.Fragment, i.Text, a.TextList, a.Item, a.Part, a.Role, a.PartList, i.Kind, i.Answer.Parts}
	return fieldPattern.MatchString(m.Opened) && fieldPattern.MatchString(m.Padding) && disjoint(names[:2]) &&
		distinctMetadata(names)
}

func distinctMetadata(names []string) bool {
	for _, extra := range names[:2] {
		for _, name := range names[2:] {
			if overlaps(extra, name) {
				return false
			}
		}
	}
	return true
}

// The borrowed view is discarded after validation. The original envelope
// still carries the timestamp to the client. Missing later stamps are fine.
func (s *streamState) lifecycleBody(b object) bool {
	if m := s.spec.metadata(); m != nil {
		if value, present := b[m.Opened]; present {
			var at int64
			if json.Unmarshal(value, &at) != nil || at <= 0 || at > 253402300799 || s.order.opened != 0 && s.order.opened != at {
				return false
			}
			s.order.opened = at
			delete(b, m.Opened)
		}
	}
	return s.spec.Interruptions.validBody(b, s.Protocol.Response, s.Protocol.Usage.Path)
}

// Only the lifecycle checker has authority to admit the optional timestamp.
// The original closed item validator still sees exactly its ordinary fields.
func (s *streamState) completeEnvelope(b object) bool {
	if m := s.spec.metadata(); m != nil {
		if at, ok := b[m.Opened]; ok {
			delete(b, m.Opened)
			defer func() { b[m.Opened] = at }()
		}
	}
	return s.complete(b)
}

var fragmentPadding = regexp.MustCompile(`^[A-Za-z0-9_+/=-]{1,128}$`)

func (s *streamState) validTextFrame(o object, stage int) bool {
	if m := s.spec.metadata(); m != nil {
		if v, ok := o[m.Padding]; ok {
			return stage == appendText && len(o) == 8 && fragmentPadding.MatchString(stringValue(v))
		}
	}
	return len(o) == 7
}
