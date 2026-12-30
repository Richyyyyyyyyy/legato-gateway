package protocol

import (
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// FunctionItems declares a closed final object. The result is either one
// text answer or a nonempty list of calls with independently checked IDs.
// Item kind and method fields use the request catalog's vocabulary.
type FunctionItems struct {
	Prefix    *SummaryPrefix `json:"summary_prefix,omitempty"`
	Object    ItemTag        `json:"object"`
	ID        string         `json:"id"`
	Call      string         `json:"call"`
	CallID    string         `json:"call_id"`
	Arguments string         `json:"arguments"`
	Speaker   ItemTag        `json:"speaker"`
	Answer    TextShape      `json:"answer"`
	Text      string         `json:"text"`
	PartList  string         `json:"part_list"`
	TextList  string         `json:"text_list"`
	Problem   string         `json:"problem"`
	Details   string         `json:"details"`
}

func (f FunctionItems) validate(p Protocol) error {
	r, u, c := p.Response, p.Usage, p.Request.Catalog
	if c == nil || r.PublicSummary != nil || len(r.Success) != 1 ||
		u.Unit != "tokens" || u.Mode != "cumulative" || !functionFraming(p.Stream, u) {
		return errors.New("function_items requires a function catalog, one outcome and approved cumulative token framing")
	}
	for _, path := range u.countPaths() {
		if strings.Contains("."+path+".", ".0.") {
			return errors.New("function_items requires object counters")
		}
	}
	if f.Prefix != nil {
		if err := f.Prefix.validate(p); err != nil {
			return err
		}
	}
	return f.validateFields(r, u.Path, c)
}

func functionFraming(s *StreamSpec, u UsageSpec) bool {
	if s == nil {
		return u.Alternate == ""
	}
	return s.Functions != nil && u.Alternate == s.Envelope+"."+u.Path
}

func (f FunctionItems) validateFields(r ResponseSpec, usage string, c *FunctionCatalog) error {
	for _, fields := range [][]string{
		{r.Model, r.Result, r.Finish, usage, f.Object.Field, f.ID, f.Problem, f.Details},
		{c.Tag.Field, f.ID, r.Finish, c.Name, f.CallID, f.Arguments, f.Speaker.Field, f.Answer.Parts},
		{c.Tag.Field, f.Text, f.PartList, f.TextList},
	} {
		if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
			return errors.New("function_items requires distinct flat fields")
		}
	}
	if !unique([]string{f.Call, f.Answer.Item, f.Answer.Part}, contract.ID) || !contract.ID(f.Object.Value) || !contract.ID(f.Speaker.Value) {
		return errors.New("function_items requires distinct item tags and valid object and speaker values")
	}
	return nil
}

func (x Exchange) validFunctionItems(body object) bool {
	r, u := x.Protocol.Response, x.Protocol.Usage
	f := r.Functions
	responseID := stringValue(body[f.ID])
	if !f.Object.matches(body) || !r.validResponseID(responseID) {
		return false
	}
	for k, v := range body {
		switch k {
		case r.Model, r.Finish, r.Result, f.ID, f.Object.Field:
		case f.Problem, f.Details:
			if hasValue(v) {
				return false
			}
		case u.Path:
			if hasValue(v) && !closedCounts(v, u.countPaths(), "") {
				return false
			}
		default:
			return false
		}
	}
	var results functionResults
	limit := maxCalls
	if f.Prefix != nil {
		limit++
	}
	ok := validObjects(body[r.Result], limit, func(item object) bool {
		return r.distinctReference(item, responseID) && results.accept(x, item)
	})
	return ok && (results.text || len(results.seen) > 0)
}

type functionResults struct {
	prefix string
	text   bool
	seen   map[string]bool
	bytes  int
}

func (s *functionResults) accept(x Exchange, item object) bool {
	r, c := x.Protocol.Response, x.Protocol.Request.Catalog
	f := r.Functions
	id := stringValue(item[f.ID])
	if s.text || !contract.ID(id) || s.seen[id] || x.previous[id] || id == s.prefix {
		return false
	}
	kind := stringValue(item[c.Tag.Field])
	if f.Prefix != nil && kind == f.Prefix.Shape.Item {
		return s.summary(x, item, id)
	}
	if stringValue(item[r.Finish]) != r.Success[0] {
		return false
	}
	switch kind {
	case f.Answer.Item:
		s.text = true
		return len(s.seen) == 0 && f.answer(item, c.Tag.Field)
	case f.Call:
		return s.call(x, item, id)
	default:
		return false
	}
}

func (s *functionResults) call(x Exchange, item object, id string) bool {
	f, c := x.Protocol.Response.Functions, x.Protocol.Request.Catalog
	key, name := stringValue(item[f.CallID]), stringValue(item[c.Name])
	if !x.AllowTools || !x.liveFunctions[name] || len(item) != 6 || !contract.ID(key) || key == id || key == s.prefix || s.seen[key] || x.previous[key] || len(s.seen) >= 2*maxCalls {
		return false
	}
	args := stringValue(item[f.Arguments])
	s.bytes += len(args)
	if s.bytes > MaxFrame || !matchesArguments(c.Functions, name, args) {
		return false
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	s.seen[id], s.seen[key] = true, true
	return true
}

func (f FunctionItems) answer(item object, kind string) bool {
	if len(item) != 5 || !f.Speaker.matches(item) {
		return false
	}
	shape := answerPart{ItemTag{kind, f.Answer.Part}, f.Text, f.PartList, f.TextList}
	return validObjects(item[f.Answer.Parts], 1, func(part object) bool { return shape.textBytes(part) > 0 })
}

// Completed output and returned history share one closed text grammar.
type answerPart struct {
	Kind                     ItemTag
	Text, PartList, TextList string
}

// A valid part is never blank, so zero denotes an invalid part.
func (f answerPart) textBytes(part object) int {
	if len(part) != 3 && (len(part) != 4 || !emptyList(part[f.TextList])) {
		return 0
	}
	text := stringValue(part[f.Text])
	if !f.Kind.matches(part) || !emptyList(part[f.PartList]) || len(text) > 64<<10 || strings.TrimSpace(text) == "" {
		return 0
	}
	return len(text)
}
