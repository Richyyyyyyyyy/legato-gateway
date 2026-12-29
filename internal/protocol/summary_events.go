package protocol

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// SummaryEvents names the four part events of an optional public prefix.
// Item open and close use the existing ordered lifecycle.
type SummaryEvents struct {
	Position string `json:"position"`
	Begin    string `json:"begin"`
	Fragment string `json:"fragment"`
	Complete string `json:"complete"`
	End      string `json:"end"`
}

func (e *SummaryEvents) valid(p Protocol) bool {
	s := p.Stream
	if s == nil {
		return e == nil
	}
	if e == nil || s.Interruptions == nil || s.Functions == nil || s.Order == nil {
		return false
	}
	a, i := s.Order, s.Interruptions
	names := []string{e.Begin, e.Fragment, e.Complete, e.End, s.Functions.Fragment, s.Functions.Complete,
		s.Terminal, i.Failure.Event, i.Cancel.Event, i.Partial.Event}
	fields := []string{e.Position, s.EventField, s.Envelope, i.Sequence, p.Usage.Path, p.Response.Finish,
		a.Item, a.Part, a.Owner, a.Index, a.Position, a.Fragment, i.Text, a.TextList}
	return unique(append(names, s.Events...), contract.ID) && unique(fields, fieldPattern.MatchString) && disjoint(fields)
}

func (s *streamState) summaryEvent(name string) bool {
	f := s.Protocol.Response.Functions
	if f == nil || f.Prefix == nil || f.Prefix.Events == nil {
		return false
	}
	e := f.Prefix.Events
	return name == e.Begin || name == e.Fragment || name == e.Complete || name == e.End
}

type summaryStream struct {
	id                              string
	parts                           []string
	text                            strings.Builder
	bytes                           int
	open, sealed, closed, hasStatus bool
}

func (s *streamState) startsSummary(o object) bool {
	f := s.Protocol.Response.Functions
	if f == nil || f.Prefix == nil {
		return false
	}
	item, err := o.unwrap(s.spec.Order.Item)
	return err == nil && stringValue(item[s.spec.Interruptions.Kind]) == f.Prefix.Shape.Item
}

func (s *streamState) openSummary(o object) bool {
	a, r := s.spec.Order, s.Protocol.Response
	if s.prefix != nil || !s.allowSummary || len(o) != 4 || string(o[a.Index]) != "0" {
		return false
	}
	item, err := o.unwrap(a.Item)
	if err != nil || !summaryFields(item, r.Finish, a.Active) || !emptyList(item[r.Functions.Prefix.Shape.Parts]) {
		return false
	}
	id := stringValue(item[r.Functions.ID])
	if !contract.ID(id) || s.previous[id] {
		return false
	}
	s.prefix = &summaryStream{id: id}
	// Completing a prefix still requires one answer or a call group.
	s.order.next = beginItem
	return true
}

func (s *streamState) summaryStep(o object, event string, step int) bool {
	a, f, q := s.spec.Order, s.Protocol.Response.Functions, s.prefix
	if string(o[a.Index]) != "0" {
		return false
	}
	if step == endItem {
		return s.closeSummary(o)
	}
	e := f.Prefix.Events
	if len(o) != 6 || stringValue(o[a.Owner]) != q.id || string(o[e.Position]) != strconv.Itoa(len(q.parts)) {
		return false
	}
	switch event {
	case e.Begin, e.End:
		part, err := o.unwrap(a.Part)
		if err != nil || len(part) != 2 || stringValue(part[s.spec.Interruptions.Kind]) != f.Prefix.Shape.Part {
			return false
		}
		return q.part(part[f.Text], event == e.Begin)
	case e.Fragment:
		return q.appendText(stringValue(o[a.Fragment]))
	case e.Complete:
		return q.finishText(stringValue(o[f.Text]))
	}
	return false
}

func (s *streamState) closeSummary(o object) bool {
	q := s.prefix
	item, err := o.unwrap(s.spec.Order.Item)
	if err != nil || len(o) != 4 || q.open || len(q.parts) == 0 {
		return false
	}
	_, q.hasStatus = item[s.Protocol.Response.Finish]
	q.closed = q.matches(s.Exchange, item)
	return q.closed
}

func (s *streamState) seenOutputID(id string) bool {
	return s.previous[id] || s.prefix != nil && s.prefix.id == id
}

func (q *summaryStream) part(raw jsontext.Value, begin bool) bool {
	if raw.Kind() != '"' {
		return false
	}
	if begin {
		if q.open || len(q.parts) >= maxSummaryParts || stringValue(raw) != "" {
			return false
		}
		q.open = true
		return true
	}
	if !q.sealed || stringValue(raw) != q.text.String() {
		return false
	}
	q.parts = append(q.parts, q.text.String())
	q.text.Reset()
	q.open, q.sealed = false, false
	return true
}

func (q *summaryStream) appendText(delta string) bool {
	if !q.open || q.sealed || delta == "" || q.bytes+len(delta) > maxSummaryBytes {
		return false
	}
	q.bytes += len(delta)
	q.text.WriteString(delta)
	return true
}

func (q *summaryStream) finishText(value string) bool {
	if !q.open || q.sealed || strings.TrimSpace(value) == "" || value != q.text.String() {
		return false
	}
	q.sealed = true
	return true
}

func (q *summaryStream) matches(x Exchange, item object) bool {
	r, c := x.Protocol.Response, x.Protocol.Request.Catalog
	f := r.Functions
	shape := f.Prefix.Shape
	_, present := item[r.Finish]
	if present != q.hasStatus || !summaryFields(item, r.Finish, r.Success[0]) ||
		stringValue(item[c.Tag.Field]) != shape.Item || stringValue(item[f.ID]) != q.id {
		return false
	}
	n := 0
	ok := validObjects(item[shape.Parts], len(q.parts), func(part object) bool {
		text := q.parts[n]
		n++
		return len(part) == 2 && stringValue(part[c.Tag.Field]) == shape.Part && stringValue(part[f.Text]) == text
	})
	return ok && n == len(q.parts)
}

func (s *streamState) itemOffset() int {
	if s.prefix != nil {
		return 1
	}
	return 0
}

// Match the prefix exactly before comparing the terminal answer or calls.
// Without a prefix the original item count and indexing stay unchanged.
func (s *streamState) orderedItems(raw jsontext.Value, count int, accept func(object) bool) bool {
	remaining := count + s.itemOffset()
	first := s.prefix != nil
	ok := validObjects(raw, remaining, func(item object) bool {
		remaining--
		if first {
			first = false
			return s.prefix.closed && s.prefix.matches(s.Exchange, item)
		}
		return accept(item)
	})
	return ok && remaining == 0
}
