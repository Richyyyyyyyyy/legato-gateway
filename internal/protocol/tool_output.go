package protocol

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
)

// ToolOutput binds a complete call list to a dedicated completion value.
// The request and the selected connector independently have to permit it.
type ToolOutput struct {
	Object    string `json:"object,omitempty"`
	Items     string `json:"items"`
	ID        string `json:"id"`
	Arguments string `json:"arguments"`
	Finish    string `json:"finish"`
}

func (p Protocol) validateToolOutput() error {
	if m := p.Request.Items.returnedMessage(); m != nil && !m.valid(p) {
		return errors.New("returned message requires the completed text shape and a fixed storage opt-out")
	}
	if !p.validReferenceContract() {
		return errors.New("reference_prefix requires closed function items or an approved text continuation profile")
	}
	if g := p.Request.groupedTools(); g != nil {
		if err := g.validateOutput(p); err != nil {
			return err
		}
	} else if t := p.Response.Tools; t != nil && t.Object != "" {
		return errors.New("response.tools.object requires a grouped function catalog")
	}
	if !p.compatibleRoundTrip() {
		return errors.New("returned call history must match the completed function item fields")
	}
	if f := p.Response.Functions; f != nil {
		if p.Response.Tools != nil {
			return errors.New("response.tools and response.function_items are mutually exclusive")
		}
		return f.validate(p)
	}
	return p.validateCallList()
}

func (p Protocol) validateCallList() error {
	t := p.Response.Tools
	s := p.Stream
	if p.Request.Tools == "" {
		if t != nil || s != nil && s.Tools != nil {
			return errors.New("tool output requires a request tools field")
		}
		return nil
	}
	if t == nil {
		return errors.New("request.tools requires exactly one of response.tools and response.function_items")
	}
	if !directChild(p.Response.Result, t.Items) || len(p.Response.Success) < 2 || !slices.Contains(p.Response.Success, t.Finish) ||
		!selector(t.ID) || !selector(t.Arguments) || !disjoint([]string{t.ID, t.Arguments}) {
		return errors.New("response.tools requires a result field, distinct ID and argument selectors and a dedicated finish value")
	}
	if overlaps(t.Items, p.Response.Finish) || overlaps(t.Items, p.Response.Model) {
		return errors.New("tool output overlaps a protected response field")
	}
	if s != nil {
		return s.validateToolFields(p.Response)
	}
	return nil
}

func (s StreamSpec) validateToolFields(r ResponseSpec) error {
	if s.Marker == "" || s.Tools == nil || !directChild(s.Chunk, s.Tools.Items) ||
		!disjoint([]string{r.Tools.Items, s.Tools.Items, r.Finish, r.Model}) ||
		!disjoint([]string{s.Tools.Index, s.Tools.ID, s.Tools.Fragment}) {
		return errors.New("streaming tools require distinct fragment fields inside a marker chunk")
	}
	return nil
}

// A list is a direct field of the approved result or chunk. Its parent has
// already been checked for multiple results, including intermediate arrays.
func directChild(parent, path string) bool {
	field, ok := strings.CutPrefix(path, parent+".")
	return ok && fieldPattern.MatchString(field) && selector(path)
}

func hasValue(raw jsontext.Value) bool {
	return raw != nil && raw.Kind() != 'n'
}

func (x Exchange) validToolResult(o object) bool {
	if x.Protocol.Response.Functions != nil {
		return x.validFunctionItems(o)
	}
	if x.Protocol.Request.groupedTools() != nil {
		return x.validGroupedResult(o)
	}
	return x.validCallList(o)
}

func (x Exchange) validCallList(o object) bool {
	t := x.Protocol.Response.Tools
	if t == nil {
		return true
	}
	if s := x.Protocol.Stream; s != nil && s.Tools != nil {
		if !o.oneResult(s.Tools.Items) || hasValue(o.get(s.Tools.Items)) {
			return false
		}
	}
	if !o.oneResult(t.Items) {
		return false
	}
	items := o.get(t.Items)
	marked := stringValue(o.get(x.Protocol.Response.Finish)) == t.Finish
	if !hasValue(items) {
		return !marked
	}
	if !x.AllowTools || !marked {
		return false
	}
	seen := map[string]bool{}
	size := 0
	return validObjects(items, maxCalls, func(item object) bool {
		if !item.oneResult(t.ID, t.Arguments) {
			return false
		}
		id, args := stringValue(item.get(t.ID)), stringValue(item.get(t.Arguments))
		size += len(args)
		if id == "" || len(id) > 128 || seen[id] || size > MaxFrame {
			return false
		}
		seen[id] = true
		_, err := parseObject([]byte(args))
		return err == nil
	})
}

// This runs on every marker frame, including a usage-only tail. A complete
// call in the JSON branch cannot bypass fragment validation in a stream.
func (s *streamState) checkToolFrame(o object, cursor *pathCursor, finish jsontext.Value) error {
	t := s.Protocol.Response.Tools
	if t == nil {
		return nil
	}
	if t.Object != "" {
		return s.checkGroupedFinish(finish, t.Finish)
	}
	if !o.oneResult(t.Items) || hasValue(o.getWith(t.Items, cursor)) {
		return ErrInvalid
	}
	spec := s.spec.Tools
	if spec == nil || !o.oneResult(spec.Items) {
		return ErrInvalid
	}
	if items := o.getWith(spec.Items, cursor); hasValue(items) {
		if !s.AllowTools {
			return ErrInvalid
		}
		if err := s.tools.append(*spec, items); err != nil {
			return err
		}
	}
	if hasValue(finish) && (stringValue(finish) == t.Finish) != s.tools.started {
		return ErrInvalid
	}
	return nil
}
