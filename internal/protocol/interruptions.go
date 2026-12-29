package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// Interruptions declares a closed subset of named, unsuccessful text events.
// No part of these events is emitted or used as a supplier invoice.
type Interruptions struct {
	Sequence    string    `json:"sequence"`
	ID          string    `json:"id"`
	Object      string    `json:"object"`
	ObjectValue string    `json:"object_value"`
	Failure     StopEvent `json:"failure"`
	Cancel      StopEvent `json:"cancel"`
	Partial     StopEvent `json:"partial"`
	Problem     string    `json:"problem"`
	Code        string    `json:"code"`
	Message     string    `json:"message"`
	Details     string    `json:"details"`
	Reason      string    `json:"reason"`
	Reasons     []string  `json:"reasons"`
	Kind        string    `json:"kind"`
	Text        string    `json:"text"`
	Answer      TextShape `json:"answer"`
}

type StopEvent struct {
	Event  string `json:"event"`
	Status string `json:"status"`
}

// Interruption carries only a fixed reason and quantities for the admission
// bound check. It cannot complete, authorize a successor or disclose a message.
type Interruption struct {
	reason string
	Units  meter.Units
}

func (e *Interruption) Error() string { return e.reason }

func (i *Interruptions) validate(p Protocol) error {
	s, r, u := p.Stream, p.Response, p.Usage
	if s.Marker != "" || s.Phases != nil || r.PublicSummary != nil || p.Request.Tools != "" && s.Functions == nil ||
		u.Mode != "cumulative" || u.Alternate != s.Envelope+"."+u.Path {
		return errors.New("interruptions require a named text stream with cumulative envelope usage")
	}
	for _, path := range u.countPaths() {
		if strings.Contains("."+path+".", ".0.") {
			return errors.New("interruptions require object counters")
		}
	}
	if !i.validFields(s, r, u) || !i.validValues(s, r) {
		return errors.New("invalid or ambiguous interruption contract")
	}
	return nil
}

func (i *Interruptions) validFields(s *StreamSpec, r ResponseSpec, u UsageSpec) bool {
	for _, fields := range [][]string{
		{s.EventField, s.Envelope, i.Sequence, u.Path, r.Finish},
		{r.Model, r.Finish, r.Result, u.Path, i.Problem, i.Details, i.ID, i.Object},
		{i.Code, i.Message}, {i.Reason}, {i.Kind, i.Text, i.Answer.Parts},
	} {
		if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
			return false
		}
	}
	// Positive output must already exclude both diagnostic branches.
	for _, k := range []string{i.Problem, i.Details} {
		if !slices.ContainsFunc(r.Guards, func(g Guard) bool { return g.Absent && g.Path == s.Envelope+"."+k }) {
			return false
		}
	}
	return true
}

func (i *Interruptions) validValues(s *StreamSpec, r ResponseSpec) bool {
	for _, e := range []*StopEvent{&i.Failure, &i.Cancel, &i.Partial} {
		if e.Event == s.Terminal || slices.Contains(s.Events, e.Event) || slices.Contains(r.Success, e.Status) {
			return false
		}
	}
	return contract.ID(i.ObjectValue) && unique([]string{i.Failure.Event, i.Cancel.Event, i.Partial.Event}, contract.ID) &&
		unique([]string{i.Failure.Status, i.Cancel.Status, i.Partial.Status}, contract.ID) &&
		unique([]string{i.Answer.Item, i.Answer.Part}, contract.ID) && len(i.Reasons) > 0 && len(i.Reasons) <= 8 && unique(i.Reasons, contract.ID)
}

func (i *Interruptions) match(kind string) *StopEvent {
	for _, e := range []*StopEvent{&i.Failure, &i.Cancel, &i.Partial} {
		if e.Event == kind {
			return e
		}
	}
	return nil
}

func (s *streamState) validStopHeader(name string, o object, stop *StopEvent) bool {
	var seq int64
	return (name == "" || name == stop.Event) && len(o) == 3 && quantity(o[s.spec.Interruptions.Sequence], &seq) &&
		s.spec.exactEvent(o) && s.validMeterFields(o)
}

func (s *streamState) interrupt(name string, o object, stop *StopEvent) error {
	i, r, u := s.spec.Interruptions, s.Protocol.Response, s.Protocol.Usage
	if !s.validStopHeader(name, o, stop) {
		return ErrInvalid
	}
	body, err := o.unwrap(s.spec.Envelope)
	if err != nil || !i.validBody(body, r, u.Path) || !s.validStopOutput(body[r.Result], stop.Status) || stringValue(body[r.Model]) != s.Native || stringValue(body[r.Finish]) != stop.Status {
		return ErrInvalid
	}
	reason := i.classify(body, stop)
	if reason == "" {
		return ErrInvalid
	}
	// Validate the rest of the frame with the normal protocol guards after
	// checking the two diagnostic fields under this stricter contract.
	delete(body, i.Problem)
	delete(body, i.Details)
	if o.set(s.spec.Envelope, body) != nil || !s.Protocol.accepts(o) {
		return ErrInvalid
	}
	if hasValue(body[u.Path]) && (!closedCounts(body[u.Path], u.countPaths(), "") || !s.observe(o, s.counter)) {
		return ErrInvalid
	}
	e := s.counter.Evidence()
	if e.State == meter.Conflict {
		return ErrInvalid
	}
	return &Interruption{reason: reason, Units: e.Units}
}

func (i *Interruptions) validBody(o object, r ResponseSpec, usage string) bool {
	for key := range o {
		switch key {
		case r.Model, r.Result, r.Finish, i.Problem, i.Details, usage, i.ID, i.Object:
		default:
			return false
		}
	}
	if (o[i.ID] != nil || o[i.Object] != nil) && (!contract.ID(stringValue(o[i.ID])) || stringValue(o[i.Object]) != i.ObjectValue) {
		return false
	}
	return true
}

func (s *streamState) validStopOutput(out jsontext.Value, status string) bool {
	i := s.spec.Interruptions
	if out.Kind() != '[' {
		return false
	}
	if len(bytes.TrimSpace(out[1:len(out)-1])) == 0 {
		return true
	}
	if s.invocations != nil || s.prefix != nil {
		return false
	}
	if s.spec.Order != nil {
		return s.orderedOutput(out, status)
	}
	shape := PublicSummary{Kind: i.Kind, Text: i.Text, Answer: i.Answer}
	return shape.validItems(out, false)
}

func (i *Interruptions) classify(o object, e *StopEvent) string {
	problem, detail := o[i.Problem], o[i.Details]
	switch e.Event {
	case i.Cancel.Event:
		if !hasValue(problem) && !hasValue(detail) {
			return "peer_cancelled"
		}
	case i.Partial.Event:
		d, err := parseObject(detail)
		if !hasValue(problem) && err == nil && len(d) == 1 && slices.Contains(i.Reasons, stringValue(d[i.Reason])) {
			return "peer_partial"
		}
	case i.Failure.Event:
		if !hasValue(detail) && i.validProblem(problem) {
			return "peer_failed"
		}
	}
	return ""
}

func (i *Interruptions) validProblem(raw jsontext.Value) bool {
	d, err := parseObject(raw)
	if err != nil || len(d) != 2 || !contract.ID(stringValue(d[i.Code])) {
		return false
	}
	text := stringValue(d[i.Message])
	return len(text) <= 4096 && strings.TrimSpace(text) != ""
}
