package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// TextOrder assigns lifecycle roles to the eight declared events in order.
// The public event names, field names and typed text shape are package data.
type TextOrder struct {
	Metadata *OrderedMetadata `json:"metadata,omitempty"`
	Active   string           `json:"active"`
	Item     string           `json:"item"`
	Part     string           `json:"part"`
	Owner    string           `json:"owner"`
	Index    string           `json:"index"`
	Position string           `json:"position"`
	Fragment string           `json:"fragment"`
	Role     string           `json:"role"`
	Speaker  string           `json:"speaker"`
	PartList string           `json:"part_list"`
	TextList string           `json:"text_list"`
}

const (
	beginResponse = iota
	progressResponse
	beginItem
	beginPart
	appendText
	endText
	endPart
	endItem
	endResponse
)

func (o TextOrder) valid(p Protocol) bool {
	s, r := p.Stream, p.Response
	i := s.Interruptions
	if i == nil || len(s.Events) != endResponse || len(r.Success) != 1 || !contract.ID(o.Active) || !contract.ID(o.Speaker) {
		return false
	}
	if slices.Contains([]string{r.Success[0], i.Failure.Status, i.Cancel.Status, i.Partial.Status}, o.Active) {
		return false
	}
	for _, fields := range [][]string{
		{s.EventField, s.Envelope, i.Sequence, p.Usage.Path, r.Finish, o.Item, o.Part, o.Owner, o.Index, o.Position, o.Fragment, i.Text, o.TextList},
		{i.ID, i.Kind, r.Finish, o.Role, i.Answer.Parts},
		{i.Kind, i.Text, o.PartList, o.TextList},
	} {
		if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
			return false
		}
	}
	return o.Metadata == nil || o.Metadata.valid(p)
}

type textOrderState struct {
	opened         int64
	next           int
	sequence       int64
	response, item string
	text           strings.Builder
}

// A compact text operation permits at most one progress event and one or
// more consecutive fragments. The first event can be numbered zero or one.
func (state *textOrderState) acceptNumber(raw jsontext.Value) bool {
	var n int64
	if !quantity(raw, &n) || raw[0] == '-' || state.next == beginResponse && n > 1 || state.next != beginResponse && n != state.sequence {
		return false
	}
	state.sequence = n + 1
	return true
}

func (state *textOrderState) acceptsStep(step int) bool {
	return step == state.next || state.next == progressResponse && step == beginItem || state.next == endText && step == appendText
}

func (s *streamState) inOrder(o object, event string, stopping bool) bool {
	state := &s.order
	if !state.acceptNumber(o[s.spec.Interruptions.Sequence]) {
		return false
	}
	if stopping {
		b, err := o.unwrap(s.spec.Envelope)
		return err == nil && s.sameResponse(b, state.next == beginResponse)
	}
	if event == s.spec.Terminal {
		return state.next == endResponse && s.orderedResponse(o, endResponse)
	}
	return s.orderedStep(o, event, slices.Index(s.spec.Events, event))
}

func (s *streamState) orderedStep(o object, event string, step int) bool {
	state := &s.order
	if s.prefix != nil && !s.prefix.closed {
		return s.summaryStep(o, event, step)
	}
	if s.invocations != nil {
		return s.functionStep(o, event, step)
	}
	if !state.acceptsStep(step) {
		return false
	}
	if step == beginItem && s.startsSummary(o) {
		return s.openSummary(o)
	}
	if step == beginItem && s.beginsFunction(o) {
		state.next = endResponse
		s.invocations = new(invocationStream)
		return s.functionStep(o, event, step)
	}
	state.next = step + 1
	switch step {
	case beginResponse, progressResponse:
		return s.orderedResponse(o, step)
	case beginItem, endItem:
		return s.orderedItemEvent(o, step)
	default:
		return s.orderedPartEvent(o, step)
	}
}

func (s *streamState) sameResponse(b object, opening bool) bool {
	i := s.spec.Interruptions
	id := stringValue(b[i.ID])
	if !s.Protocol.Response.validResponseID(id) || stringValue(b[i.Object]) != i.ObjectValue {
		return false
	}
	if opening {
		s.order.response = id
	}
	return id == s.order.response
}

func (s *streamState) orderedResponse(o object, stage int) bool {
	b, err := o.unwrap(s.spec.Envelope)
	r, u := s.Protocol.Response, s.Protocol.Usage
	if err != nil || len(o) != 3 || !s.lifecycleBody(b) || !s.sameResponse(b, stage == beginResponse) || stringValue(b[r.Model]) != s.Native {
		return false
	}
	if stage != endResponse {
		return stringValue(b[r.Finish]) == s.spec.Order.Active && emptyList(b[r.Result]) && !hasValue(b[u.Path])
	}
	if hasValue(b[u.Path]) && !closedCounts(b[u.Path], u.countPaths(), "") {
		return false
	}
	if s.invocations != nil {
		return s.matchesFunctions(b[r.Result])
	}
	return s.orderedOutput(b[r.Result], r.Success[0])
}

func emptyList(raw jsontext.Value) bool {
	return raw.Kind() == '[' && len(bytes.TrimSpace(raw[1:len(raw)-1])) == 0
}

func (s *streamState) orderedOutput(raw jsontext.Value, status string) bool {
	return s.orderedItems(raw, 1, func(item object) bool { return s.orderedItem(item, status, false) })
}

func (s *streamState) orderedItemEvent(o object, step int) bool {
	a := s.spec.Order
	item, err := o.unwrap(a.Item)
	if len(o) != 4 || err != nil || string(o[a.Index]) != strconv.Itoa(s.itemOffset()) {
		return false
	}
	if step == beginItem {
		return s.orderedItem(item, a.Active, true)
	}
	return s.orderedItem(item, s.Protocol.Response.Success[0], false)
}

func (s *streamState) orderedItem(item object, status string, opening bool) bool {
	a, i := s.spec.Order, s.spec.Interruptions
	id := stringValue(item[i.ID])
	if len(item) != 5 || !contract.ID(id) || s.seenOutputID(id) || stringValue(item[i.Kind]) != i.Answer.Item ||
		stringValue(item[a.Role]) != a.Speaker || stringValue(item[s.Protocol.Response.Finish]) != status {
		return false
	}
	parts := item[i.Answer.Parts]
	if opening {
		s.order.item = id
		return emptyList(parts)
	}
	return id == s.order.item && validObjects(parts, 1, func(part object) bool { return s.orderedPart(part, false) })
}

func (s *streamState) orderedPartEvent(o object, stage int) bool {
	a, i := s.spec.Order, s.spec.Interruptions
	if string(o[a.Index]) != strconv.Itoa(s.itemOffset()) || string(o[a.Position]) != "0" || stringValue(o[a.Owner]) != s.order.item {
		return false
	}
	if stage == beginPart || stage == endPart {
		part, err := o.unwrap(a.Part)
		return err == nil && len(o) == 6 && s.orderedPart(part, stage == beginPart)
	}
	if !s.validTextFrame(o, stage) || !emptyList(o[a.TextList]) {
		return false
	}
	if stage == endText {
		return stringValue(o[i.Text]) == s.order.text.String() && strings.TrimSpace(s.order.text.String()) != ""
	}
	fragment := stringValue(o[a.Fragment])
	if fragment == "" || s.order.text.Len()+len(fragment) > 64<<10 {
		return false
	}
	s.order.text.WriteString(fragment)
	return true
}

func (s *streamState) orderedPart(part object, opening bool) bool {
	a, i := s.spec.Order, s.spec.Interruptions
	if stringValue(part[i.Kind]) != i.Answer.Part || !emptyList(part[a.PartList]) || part[i.Text].Kind() != '"' {
		return false
	}
	if len(part) != 3 && (len(part) != 4 || !emptyList(part[a.TextList])) {
		return false
	}
	text := stringValue(part[i.Text])
	if opening {
		return text == ""
	}
	return text != "" && text == s.order.text.String()
}

func (s *streamState) checkLifecycle(name string, o object) error {
	if i := s.spec.Interruptions; i != nil {
		event := stringValue(o[s.spec.EventField])
		stop := i.match(event)
		if s.spec.Order != nil && !s.inOrder(o, event, stop != nil) {
			return ErrInvalid
		}
		if stop != nil {
			return s.interrupt(name, o, stop)
		}
	}
	return nil
}
