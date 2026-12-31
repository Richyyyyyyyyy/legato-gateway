package protocol

import (
	"bytes"
	"errors"
	"reflect"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// FixedAction describes one text turn. Request.Model is the approved
// public name in this profile. Neither side reads a model from the body.
type FixedAction struct {
	Events    *ActionEvents `json:"events,omitempty"`
	Settings  string        `json:"settings"`
	Actor     string        `json:"actor"`
	Sender    string        `json:"sender"`
	Responder string        `json:"responder"`
	Parts     string        `json:"parts"`
	Text      string        `json:"text"`
	Answer    string        `json:"answer"`
}

// The entire path is a pinned literal. No substitution occurs at dispatch.
func actionName(path, model string) string {
	base, action, ok := strings.Cut(path, ":")
	lower := strings.ToLower(base)
	if !ok || len(path) > 256 || !ValidPath(base) || !ValidPath(lower) ||
		lower == "/control" || strings.HasPrefix(lower, "/control/") || !contract.ID(model) || !strings.HasSuffix(base, "/"+model) ||
		!fieldPattern.MatchString(action) {
		return ""
	}
	return action
}

func (p Protocol) validateAction() error {
	s := p.Request
	a := s.Action
	if a.Events != nil && !a.Events.valid() {
		return errors.New("invalid fixed event query")
	}
	if actionName(p.Path, s.Model) == "" || p.Auth != (Header{"Authorization", "Bearer "}) || p.Discovery != nil || p.Stream != nil {
		return errors.New("fixed text requires a literal model action and bearer authentication")
	}
	// Only these declarations have defined semantics. A newly added capability
	// must be reviewed before it can be combined with this profile.
	want := RequestSpec{Action: a, Model: s.Model, Content: s.Content, ContentType: "single_text", Limit: s.Limit}
	if !reflect.DeepEqual(s, want) || !lookupFields(s.Content, a.Settings) || !lookupFields(a.Actor, a.Parts) ||
		!fieldPattern.MatchString(a.Text) || !fieldPattern.MatchString(s.Limit) ||
		!unique([]string{a.Sender, a.Responder}, contract.ID) {
		return errors.New("invalid fixed text request declaration")
	}
	return a.validateReply(p.Response, p.Usage)
}

func (a FixedAction) validateReply(r ResponseSpec, u UsageSpec) error {
	out := ResponseSpec{Model: r.Model, Result: r.Result, Finish: r.Finish, Success: r.Success}
	if !reflect.DeepEqual(r, out) || len(r.Success) != 1 || !contract.ID(r.Success[0]) ||
		!lookupFields(r.Model, r.Result, u.Path) || !lookupFields(r.Finish, a.Answer) {
		return errors.New("invalid fixed text reply declaration")
	}
	if u != (UsageSpec{Unit: "tokens", Mode: "cumulative", Path: u.Path, Input: u.Input, Cached: u.Cached, CacheIncluded: true, Output: u.Output, Total: u.Total}) ||
		!lookupFields(u.Input, u.Cached, u.Output, u.Total) {
		return errors.New("fixed text requires four distinct cumulative token counts")
	}
	return nil
}

func (c Connector) validateAction(p Protocol) error {
	s := p.Request
	name := actionName(c.Path, c.ActionModel)
	// An explicit credential header selects a direct HTTPS target. A
	// credential-free connector remains confined to the local simulator.
	if err := c.checkHeaders(); err != nil {
		return err
	}
	if s.Action == nil || !c.acceptsActionEvents(s.Action) {
		return errors.New("fixed action event approvals differ")
	}
	allowed := Connector{Path: c.Path, ActionModel: c.ActionModel, MeterTest: c.MeterTest, Auth: c.Auth, Streaming: c.Streaming, ActionEvents: c.ActionEvents}
	if name == "" || name != actionName(p.Path, s.Model) || !reflect.DeepEqual(c, allowed) || c.MeterTest == nil {
		return errors.New("fixed text requires matching direct transport and a meter test")
	}
	obs, err := scanObject(c.MeterTest.Observation, false)
	if err != nil || len(obs) != 1 {
		return ErrInvalid
	}
	if _, ok := p.Usage.actionEvidence(obs); !ok {
		return errors.New("invalid fixed text observation")
	}
	return c.checkMeter(p.Usage)
}

func (a FixedAction) accepts(message object, role string) bool {
	return len(message) == 2 && stringValue(message[a.Actor]) == role &&
		validObjects(message[a.Parts], 1, func(part object) bool {
			return len(part) == 1 && lookupText(part[a.Text], 64<<10)
		})
}

// Bind the unchanged bytes to the checked request contract and limit.
// The caller's buffer may be reused to compute the operation digest.
type actionInput struct {
	fields                   FixedAction
	model, content, limitKey string
	limit                    int64
	raw                      []byte
}

func (s RequestSpec) parseAction(raw []byte) (Input, error) {
	if len(raw) > MaxBody {
		return Input{}, ErrInvalid
	}
	obj, err := scanObject(raw, false)
	a := s.Action
	if err != nil || len(obj) != 2 ||
		!validObjects(obj[s.Content], 1, func(item object) bool { return a.accepts(item, a.Sender) }) {
		return Input{}, ErrInvalid
	}
	opts, err := scanObject(obj[a.Settings], false)
	var limit int64
	if err != nil || len(opts) != 1 || !quantity(opts[s.Limit], &limit) || limit < 1 || limit > meter.MaxCount {
		return Input{}, ErrInvalid
	}
	return Input{Model: s.Model, Limit: limit, Streaming: a.Events != nil, action: &actionInput{*a, s.Model, s.Content, s.Limit, limit, bytes.Clone(raw)}}, nil
}

func (c Connector) buildAction(s RequestSpec, in Input, model string) ([]byte, error) {
	v := in.action
	if s.Action == nil || !c.acceptsActionEvents(s.Action) {
		return nil, ErrInvalid
	}
	if c.ActionModel == "" || c.ActionModel != model || len(c.Rename) != 0 || !in.matchesAction(s) {
		return nil, ErrInvalid
	}
	return bytes.Clone(v.raw), nil
}

func (in Input) matchesAction(s RequestSpec) bool {
	v := in.action
	return v != nil && !in.Tools && !in.CallHistory && in.Streaming == (s.Action.Events != nil) &&
		in.Model == v.model && in.Limit == v.limit && s.Model == v.model && s.Content == v.content &&
		s.Limit == v.limitKey && *s.Action == v.fields
}

func (u UsageSpec) actionCounts(counts object) (meter.Units, bool) {
	var units meter.Units
	if len(counts) != 4 || !quantity(counts[u.Input], &units.Input) ||
		!quantity(counts[u.Cached], &units.Cached) || !quantity(counts[u.Output], &units.Output) ||
		!u.validTotal(counts, units) {
		return meter.Units{}, false
	}
	return units, true
}

func (u UsageSpec) actionEvidence(o object) (meter.Evidence, bool) {
	counts, err := scanObject(o[u.Path], false)
	units, ok := u.actionCounts(counts)
	if err != nil || !ok {
		return meter.Evidence{}, false
	}
	counter := u.counter()
	counter.Observe(units, "")
	e := counter.Evidence()
	return e, e.State == meter.Verified
}

func (x Exchange) actionReply(raw []byte) (Result, error) {
	if x.Protocol.Request.Action.Events != nil {
		return Result{}, ErrInvalid
	}
	o, err := scanObject(raw, false)
	r, a := x.Protocol.Response, x.Protocol.Request.Action
	if err != nil || len(o) != 3 || !x.model(o, true) || !validObjects(o[r.Result], 1, func(choice object) bool {
		if len(choice) != 2 || stringValue(choice[r.Finish]) != r.Success[0] {
			return false
		}
		msg, err := scanObject(choice[a.Answer], false)
		return err == nil && a.accepts(msg, a.Responder)
	}) {
		return Result{}, ErrInvalid
	}
	e, ok := x.Protocol.Usage.actionEvidence(o)
	if !ok {
		return Result{}, ErrInvalid
	}
	b, err := encode(o)
	if err != nil {
		return Result{}, err
	}
	return Result{final: b, Evidence: e, requireVerified: true}, nil
}
