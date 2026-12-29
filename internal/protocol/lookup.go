package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// LookupCommand binds a single text query inside a named one-element
// list. The optional client ID is data, never a receipt or affinity key.
type LookupCommand struct {
	ID      string         `json:"id"`
	Items   string         `json:"items"`
	Text    string         `json:"text"`
	Number  string         `json:"number"`
	Maximum int64          `json:"maximum"`
	Context *LookupContext `json:"context,omitempty"`
}

// LookupReferences describes optional, bounded metadata attached to a
// complete answer. Locator values are opaque text and are never fetched.
type LookupReferences struct {
	ProjectAnswer optIn   `json:"project_answer,omitzero"`
	Items         string  `json:"items"`
	Tag           ItemTag `json:"tag"`
	ID            string  `json:"id"`
	Locator       string  `json:"locator"`
	Title         string  `json:"title"`
}

func (q LookupCommand) validate(r RequestSpec) error {
	if r.ContentType != "lookup" || r.Limit != "" || r.LimitAlias != "" || r.DefaultLimit < 1 || r.DefaultLimit > MaxRecords ||
		r.Stream != "" || r.StreamFlag != nil || r.Items != nil || r.Tools != "" || r.Catalog != nil || len(r.optionNames()) != 0 {
		return errors.New("lookup requires a fixed reference bound without other input capabilities")
	}
	return q.validateFields(r)
}

func (q LookupCommand) validateFields(r RequestSpec) error {
	if q.Context != nil && !q.Context.valid(r) {
		return errors.New("invalid lookup context fields or fixed values")
	}
	if !lookupFields(r.Model, r.Content, q.ID) || !fieldPattern.MatchString(q.Items) ||
		!lookupFields(q.Text, q.Number) || q.Maximum < 1 || q.Maximum > 100000000 {
		return errors.New("invalid lookup command fields or number bound")
	}
	return nil
}

func lookupFields(names ...string) bool {
	return unique(names, fieldPattern.MatchString) && disjoint(names)
}

func (p Protocol) validateLookup() error {
	r, u := p.Response, p.Usage
	refs := r.Lookup
	if p.Request.Lookup == nil || refs == nil || u.Unit != "call" || len(r.RecordFields) != 0 ||
		r.PublicSummary != nil || r.Tools != nil || len(r.Success) != 1 {
		return errors.New("lookup requires matching input and response, one success value and call billing")
	}
	if !lookupFields(r.Model, r.Finish, r.Result, u.Path, refs.Items) ||
		!lookupFields(refs.ID, refs.Tag.Field, refs.Locator, refs.Title) || !contract.ID(refs.Tag.Value) {
		return errors.New("invalid or overlapping lookup response fields")
	}
	return nil
}

func (c Connector) acceptsLookup(s RequestSpec) bool {
	if s.Lookup == nil {
		return !c.Lookup && c.LookupContext == nil
	}
	return c.Lookup && len(c.Rename) == 0 && reflect.DeepEqual(c.LookupContext, s.Lookup.Context)
}

func (q LookupCommand) parse(s RequestSpec, o object) (Input, error) {
	in := Input{Model: stringValue(o[s.Model]), Limit: s.DefaultLimit, body: o}
	if in.Model == "" || len(in.Model) > 128 {
		return Input{}, ErrInvalid
	}
	if !q.extras(o, &in) {
		return Input{}, ErrInvalid
	}
	cmd, err := scanObject(o[s.Content], false)
	if err != nil || len(cmd) != 1 || !validObjects(cmd[q.Items], 1, func(item object) bool {
		text := stringValue(item[q.Text])
		in.ContentBytes += len(text)
		if in.ContentBytes > MaxQueryBytes || strings.TrimSpace(text) == "" {
			return false
		}
		return q.validNumber(item)
	}) {
		return Input{}, ErrInvalid
	}
	return in, nil
}

func (q LookupCommand) extras(o object, in *Input) bool {
	fields := 2 // Model and command are both required.
	if id, ok := o[q.ID]; ok {
		if !contract.ID(stringValue(id)) {
			return false
		}
		fields++
	}
	if len(o) == fields {
		return true
	}
	return len(o) == fields+2 && q.Context != nil && q.Context.parse(o, in)
}

func (q LookupCommand) validNumber(item object) bool {
	if n, ok := item[q.Number]; ok {
		var count int64
		return len(item) == 2 && quantity(n, &count) && count >= 1 && count <= q.Maximum
	}
	return len(item) == 1
}

// The reference bound is local. Only the model may change. Retain the
// command, identifier and context exactly, including optional omissions.
func (s RequestSpec) sameBounds(in, wire object) bool {
	if s.Lookup == nil {
		return wire[s.Limit] != nil
	}
	if len(in) != len(wire) {
		return false
	}
	for name, value := range in {
		if name == s.Model || bytes.Equal(value, wire[name]) {
			continue
		}
		a, b := value.Clone(), wire[name].Clone()
		if a.Canonicalize() != nil || b.Canonicalize() != nil || !bytes.Equal(a, b) {
			return false
		}
	}
	return true
}

func (x Exchange) validLookup(o object) bool {
	r := x.Protocol.Response
	refs := r.Lookup
	if !x.lookupAllowed || !lookupText(o[r.Result], 64<<10) || x.recordLimit < 1 || x.recordLimit > MaxRecords {
		return false
	}
	for name := range o {
		switch name {
		case r.Result, r.Model, r.Finish, refs.Items, x.Protocol.Usage.Path:
		default:
			return false
		}
	}
	raw, ok := o[refs.Items]
	if !ok {
		return true
	}
	seen := map[string]bool{}
	return objectArray(raw, int(x.recordLimit), true, func(item object) bool {
		id := stringValue(item[refs.ID])
		if !contract.ID(id) || seen[id] || !refs.Tag.matches(item) || !lookupText(item[refs.Locator], 2048) {
			return false
		}
		seen[id] = true
		if title, present := item[refs.Title]; present {
			return len(item) == 4 && lookupText(title, 1024)
		}
		return len(item) == 3
	})
}

func lookupText(raw jsontext.Value, max int) bool {
	text := stringValue(raw)
	return len(text) <= max && strings.TrimSpace(text) != ""
}

// Only after validating the whole reply and its invoice, project the
// approved text and any nonempty list. Never copy other top-level fields.
func (r ResponseSpec) lookupAnswer(o object) object {
	out := object{r.Result: o[r.Result]}
	name := r.Lookup.Items
	// validLookup already checked both array delimiters and every record.
	if raw := o[name]; len(raw) > 2 && len(bytes.TrimSpace(raw[1:len(raw)-1])) > 0 {
		out[name] = raw
	}
	return out
}
