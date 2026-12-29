package protocol

import (
	"encoding/json/jsontext"
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// FunctionEvents extends the ordered text grammar with an alternative
// branch. These are two additional event names, not selectors.
type FunctionEvents struct {
	Fragment string `json:"fragment"`
	Complete string `json:"complete"`
}

func (e *FunctionEvents) includes(name string) bool {
	return e != nil && (name == e.Fragment || name == e.Complete)
}

func (p Protocol) validateFunctionEvents() error {
	s, r, c := p.Stream, p.Response, p.Request.Catalog
	a, i, f := s.Order, s.Interruptions, r.Functions
	if s.Functions == nil {
		return nil
	}
	if a == nil || i == nil || f == nil || c == nil || s.Marker != "" || s.Blocks != nil || s.Phases != nil {
		return errors.New("function_events requires ordered named events and function_items")
	}
	names := []string{s.Functions.Fragment, s.Functions.Complete, s.Terminal, i.Failure.Event, i.Cancel.Event, i.Partial.Event}
	if !unique(append(names, s.Events...), contract.ID) {
		return errors.New("function event names must be distinct from the text and interruption events")
	}
	fields := []string{s.EventField, s.Envelope, i.Sequence, p.Usage.Path, r.Finish, a.Item, a.Owner, a.Index, a.Fragment, c.Name, f.Arguments}
	if !disjoint(fields) || !f.sameOrder(c, a, i) {
		return errors.New("function event fields must be distinct and match the completion profile")
	}
	return nil
}

func (f *FunctionItems) sameOrder(c *FunctionCatalog, a *TextOrder, i *Interruptions) bool {
	return i.ID == f.ID && i.Kind == c.Tag.Field && i.Object == f.Object.Field && i.ObjectValue == f.Object.Value &&
		i.Answer == f.Answer && i.Text == f.Text && i.Problem == f.Problem && i.Details == f.Details &&
		a.Role == f.Speaker.Field && a.Speaker == f.Speaker.Value && a.PartList == f.PartList && a.TextList == f.TextList
}

type invocation struct {
	id, callID, name string
	args             strings.Builder
	sealed, closed   bool
}

type invocationStream struct {
	calls    []*invocation
	reserved map[string]bool
	bytes    int
}

func (s *streamState) beginsFunction(o object) bool {
	if s.spec.Functions == nil {
		return false
	}
	item, err := o.unwrap(s.spec.Order.Item)
	return err == nil && stringValue(item[s.spec.Interruptions.Kind]) == s.Protocol.Response.Functions.Call
}

// All function frames are withheld by deliver, including complete
// arguments. Only a matching terminal envelope can produce a Result.
func (s *streamState) functionStep(o object, event string, step int) bool {
	a := s.spec.Order
	list := s.invocations
	var n int64
	if !quantity(o[a.Index], &n) || o[a.Index][0] == '-' {
		return false
	}
	n -= int64(s.itemOffset())
	if n < 0 || n >= maxCalls {
		return false
	}
	if step == beginItem {
		return n == int64(len(list.calls)) && s.openInvocation(o)
	}
	if n >= int64(len(list.calls)) {
		return false
	}
	call := list.calls[n]
	if call.closed {
		return false
	}
	if step == endItem {
		item, err := o.unwrap(a.Item)
		call.closed = call.sealed && err == nil && len(o) == 4 && call.matches(s.Exchange, item)
		return call.closed
	}
	if call.sealed || stringValue(o[a.Owner]) != call.id {
		return false
	}
	return s.argumentEvent(call, o, event)
}

func (s *streamState) openInvocation(o object) bool {
	a, c, f := s.spec.Order, s.Protocol.Request.Catalog, s.Protocol.Response.Functions
	item, err := o.unwrap(a.Item)
	if err != nil || len(o) != 4 || len(item) != 6 || stringValue(item[c.Tag.Field]) != f.Call ||
		stringValue(item[s.Protocol.Response.Finish]) != a.Active || item[f.Arguments].Kind() != '"' || stringValue(item[f.Arguments]) != "" {
		return false
	}
	call := &invocation{id: stringValue(item[f.ID]), callID: stringValue(item[f.CallID]), name: stringValue(item[c.Name])}
	if !s.AllowTools || !s.liveFunctions[call.name] {
		return false
	}
	list := s.invocations
	if list.reserved == nil {
		list.reserved = map[string]bool{}
	}
	for _, id := range []string{call.id, call.callID} {
		if !contract.ID(id) || s.seenOutputID(id) || list.reserved[id] {
			return false
		}
		list.reserved[id] = true
	}
	list.calls = append(list.calls, call)
	return true
}

func (s *streamState) argumentEvent(call *invocation, o object, event string) bool {
	e, a := s.spec.Functions, s.spec.Order
	switch event {
	case e.Fragment:
		part := stringValue(o[a.Fragment])
		if len(o) != 5 || part == "" || s.invocations.bytes+len(part) > MaxFrame {
			return false
		}
		s.invocations.bytes += len(part)
		call.args.WriteString(part)
		return true
	case e.Complete:
		f, c := s.Protocol.Response.Functions, s.Protocol.Request.Catalog
		call.sealed = len(o) == 6 && stringValue(o[c.Name]) == call.name && stringValue(o[f.Arguments]) == call.args.String() &&
			matchesArguments(c.Functions, call.name, call.args.String())
		return call.sealed
	}
	return false
}

func (v *invocation) matches(x Exchange, item object) bool {
	r, c := x.Protocol.Response, x.Protocol.Request.Catalog
	f := r.Functions
	return len(item) == 6 && stringValue(item[c.Tag.Field]) == f.Call && stringValue(item[f.ID]) == v.id &&
		stringValue(item[f.CallID]) == v.callID && stringValue(item[c.Name]) == v.name &&
		stringValue(item[f.Arguments]) == v.args.String() && stringValue(item[r.Finish]) == r.Success[0]
}

func (s *streamState) matchesFunctions(raw jsontext.Value) bool {
	list := s.invocations.calls
	index := 0
	ok := s.orderedItems(raw, len(list), func(item object) bool {
		call := list[index]
		index++
		return call.closed && call.matches(s.Exchange, item)
	})
	return ok && index == len(list)
}
