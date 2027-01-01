package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"strings"
)

type Input struct {
	resultPart          string
	image               *imageInput
	action              *actionInput
	parent              [32]byte
	projected           jsontext.Value
	functions, previous map[string]bool
	ContentBytes        int
	Model               string
	Limit               int64
	Streaming           bool
	Tools               bool
	CallHistory         bool
	summaryHistory      bool
	returnedMessages    int
	body                object
}

// AcceptsToolInput checks transport permissions independently. Only
// a live definition can authorize tool output in Exchange.
func (c Connector) AcceptsToolInput(in Input) bool {
	return (in.resultPart == "" || in.resultPart == c.ResultPart) && (!in.Tools || c.Tools) &&
		(!in.CallHistory || c.CallHistory) && (!in.summaryHistory || c.PublicSummary) &&
		(in.returnedMessages == 0 || bool(c.ReturnedMessage) && in.returnedMessages <= c.ReturnedLimit.bound())
}

func (s RequestSpec) Parse(raw []byte) (Input, error) {
	if s.Image != nil && len(raw) > MaxBody {
		return Input{}, ErrInvalid
	}
	if s.Action != nil {
		return s.parseAction(raw)
	}
	obj, err := parseObject(raw)
	if err != nil {
		return Input{}, err
	}
	if s.Image != nil {
		return s.parseImage(obj)
	}
	if s.Lookup != nil {
		return s.Lookup.parse(s, obj)
	}
	return s.parseText(obj)
}

func (s RequestSpec) parseText(obj object) (Input, error) {
	// Normalize only the parsed view. The original body still owns the
	// operation digest, and every attempt starts from one approved limit.
	if alias := s.LimitAlias; alias != "" && obj[alias] != nil {
		if obj[s.Limit] != nil {
			return Input{}, ErrInvalid
		}
		obj[s.Limit] = obj[alias]
		delete(obj, alias)
	}
	in := Input{Model: stringValue(obj[s.Model]), Limit: s.DefaultLimit, body: obj}
	if !s.Continuation.identify(&in) {
		return Input{}, ErrInvalid
	}
	if in.Model == "" || len(in.Model) > 128 || !s.validContent(obj[s.Content], &in) {
		return Input{}, ErrInvalid
	}
	for k, v := range obj {
		if k == "" || !s.readField(k, v, &in) {
			return Input{}, ErrInvalid
		}
	}
	if s.StreamFlag != nil && obj[s.StreamFlag.Field] != nil && !in.Streaming {
		return Input{}, ErrInvalid
	}
	return in, nil
}

func (s RequestSpec) readField(k string, v jsontext.Value, in *Input) bool {
	switch k {
	case s.Model, s.Content:
		return true
	case s.Stream:
		return (v.Kind() == 't' || v.Kind() == 'f') && json.Unmarshal(v, &in.Streaming) == nil
	case s.Limit:
		return v.Kind() == '0' && json.Unmarshal(v, &in.Limit) == nil && in.Limit > 0
	case s.Tools:
		if s.Catalog != nil {
			in.functions = make(map[string]bool)
			in.Tools = s.Catalog.accepts(v, in.functions, s.groupedTools())
			return in.Tools
		}
		in.Tools = validObjects(v, maxCalls, func(item object) bool { return len(item) > 0 })
		return in.Tools
	}
	if flag := s.StreamFlag; flag != nil && k == flag.Field {
		var opts object
		return json.Unmarshal(v, &opts) == nil && len(opts) == 1 && opts[flag.Key].Kind() == 't'
	}
	return s.permittedOption(k, v, in)
}

func (s RequestSpec) permittedOption(k string, v jsontext.Value, in *Input) bool {
	// Presence is order independent. readField validates all current
	// definitions separately, including the closed function signatures.
	if m := s.FunctionMode; m != nil && k == m.Field {
		return in.body[s.Tools] != nil && stringValue(v) == m.Value
	}
	if s.Continuation != nil && k == s.Continuation.Previous {
		return in.HasParent()
	}
	return validOption(s.Options[k], v) || s.accepts(k, v)
}

func validOption(kind string, v jsontext.Value) bool {
	switch kind {
	case "text":
		return v.Kind() == '"'
	case "boolean":
		return v.Kind() == 't' || v.Kind() == 'f'
	case "number", "probability":
		var n float64
		if v.Kind() != '0' || json.Unmarshal(v, &n) != nil {
			return false
		}
		if kind == "probability" {
			return n >= 0 && n <= 1
		}
		return n >= 0 && n <= 2
	default:
		return false
	}
}

func (c Connector) paired(s RequestSpec) bool {
	return !s.HasCallHistory() || s.Tools == "" || c.CallHistory == c.Tools
}

func (c Connector) acceptsDefinitions(s RequestSpec, in Input) bool {
	if s.Catalog != nil {
		return c.paired(s) && c.AcceptsToolInput(in)
	}
	return !in.CallHistory || c.CallHistory
}

// Build constructs each attempt from the original authorized view. No mutable
// map, request header or peer-specific patch is inherited from an earlier send.
func (s RequestSpec) Build(in Input, model string) ([]byte, error) {
	return (Connector{}).Build(s, in, model)
}

func (c Connector) Build(s RequestSpec, in Input, model string) ([]byte, error) {
	if c.Image != nil || s.Image != nil || in.image != nil {
		return c.buildImage(s, in, model)
	}
	if s.Action != nil || c.ActionModel != "" || in.action != nil {
		return c.buildAction(s, in, model)
	}
	return c.buildMapped(s, in, model)
}

func (c Connector) buildMapped(s RequestSpec, in Input, model string) ([]byte, error) {
	if !c.acceptsContinuation(s) || !c.acceptsLookup(s) || !c.acceptsReturnedMessage(s) {
		return nil, ErrInvalid
	}
	o := maps.Clone(in.body)
	if o == nil || model == "" || !c.acceptsDefinitions(s, in) || !c.approves(s.OptionConstraints) {
		return nil, ErrInvalid
	}
	if err := o.set(s.Model, model); err != nil {
		return nil, err
	}
	if err := s.applyLimits(o, in); err != nil {
		return nil, err
	}
	if in.projected != nil {
		o[s.Content] = in.projected
	}
	wire := c.wireSpec(s, o)
	out, err := encode(o)
	if err != nil || len(out) > MaxBody {
		return nil, ErrInvalid
	}
	return out, c.check(wire, out, in, model)
}

func (s RequestSpec) applyLimits(o object, in Input) error {
	if s.Lookup != nil {
		return nil
	}
	if err := o.set(s.Limit, in.Limit); err != nil {
		return err
	}
	if f := s.StreamFlag; in.Streaming && f != nil {
		return o.set(f.Field, map[string]bool{f.Key: true})
	}
	return nil
}

func (c Connector) check(s RequestSpec, out []byte, in Input, model string) error {
	check, err := s.Parse(out)
	if err != nil || check.Model != model || !check.sameCapabilities(in) {
		return ErrInvalid
	}
	if check.parent != in.parent || !s.sameBounds(in.body, check.body) || check.projected != nil || !c.sameOptions(in.body, check.body) {
		return ErrInvalid
	}
	if !c.sameHistory(s.Content, in, check) {
		return ErrInvalid
	}
	if flag := s.StreamFlag; in.Streaming && flag != nil && check.body[flag.Field] == nil {
		return ErrInvalid
	}
	return nil
}

func (in Input) sameCapabilities(other Input) bool {
	return in.Limit == other.Limit && in.Streaming == other.Streaming && in.Tools == other.Tools &&
		in.resultPart == other.resultPart && in.CallHistory == other.CallHistory && in.summaryHistory == other.summaryHistory && in.returnedMessages == other.returnedMessages
}

func (c Connector) Declined(status int, body []byte) bool {
	if c.Decline == nil || c.Decline.Status != status {
		return false
	}
	// A single unambiguous leaf is the entire approved receipt. A body that
	// also describes execution or usage must never grant a second send.
	var value jsontext.Value = body
	for _, field := range strings.Split(c.Decline.Field, ".") {
		obj, err := parseObject(value)
		if err != nil || len(obj) != 1 {
			return false
		}
		value = obj[field]
	}
	return stringValue(value) == c.Decline.Equals
}
