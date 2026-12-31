package protocol

import (
	"encoding/json/v2"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// SingleText binds a marker stream to one answer and at most one invoice.
// The array, delta and finish fields come from the existing selectors.
type SingleText struct {
	FinalInvoice *FinalInvoice `json:"final_invoice,omitempty"`
	FirstTextOn  string        `json:"first_text_on,omitempty"`
	ID           string        `json:"id"`
	Created      string        `json:"created"`
	Kind         string        `json:"kind"`
	Value        string        `json:"value"`
	Index        string        `json:"index"`
	Role         string        `json:"role"`
	Speaker      string        `json:"speaker"`
	Text         string        `json:"text"`
	NullField    string        `json:"null_field"`
	Metadata     []string      `json:"metadata,omitempty"`
}

func (t SingleText) valid(p Protocol) bool {
	s, r, u := p.Stream, p.Response, p.Usage
	if s.Marker == "" || p.Request.Tools != "" && p.Request.groupedTools() == nil || u.Mode != "cumulative" || u.Alternate != "" ||
		len(t.Metadata) > 4 || !contract.ID(t.Value) || !contract.ID(t.Speaker) {
		return false
	}
	if t.FirstTextOn != "" && !slices.Contains(r.Success, t.FirstTextOn) {
		return false
	}
	group, delta, _ := strings.Cut(s.Chunk, ".0.")
	fgroup, finish, _ := strings.Cut(r.Finish, ".0.")
	if fgroup != group {
		return false
	}
	for _, fields := range [][]string{
		append([]string{group, r.Model, u.Path, t.ID, t.Created, t.Kind}, t.Metadata...),
		{delta, finish, t.Index, t.NullField}, {t.Role, t.Text},
	} {
		if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
			return false
		}
	}
	return t.FinalInvoice.valid(p)
}

type singleTextState struct {
	hasText  bool
	roleOnly bool
	id       string
	created  int64
	visible  bool
}

func (s *streamState) validChunk(o object, observed bool) bool {
	t := s.spec.SingleText
	if t == nil {
		return true
	}
	group, delta, _ := strings.Cut(s.spec.Chunk, ".0.")
	_, finish, _ := strings.Cut(s.Protocol.Response.Finish, ".0.")
	first := s.single.id == ""
	if !s.sameAnswer(o, group, t.Value) {
		return false
	}
	if emptyList(o[group]) {
		return s.finished && observed && !s.finalUsage
	}
	if s.finished {
		return false
	}
	return validObjects(o[group], 1, func(choice object) bool {
		if !t.validChoice(choice, delta, finish) {
			return false
		}
		last := hasValue(choice[finish])
		d, err := choice.unwrap(delta)
		if err != nil || !last && observed || !s.validDelta(d, first, last) {
			return false
		}
		s.single.roleOnly = first && !last && s.firstTextOn != "" && t.roleOnly(o, d)
		return true
	})
}

func (s *streamState) sameAnswer(o object, group, kind string) bool {
	t := s.spec.SingleText
	for key, raw := range o {
		switch key {
		case group, s.Protocol.Response.Model, s.Protocol.Usage.Path, t.ID, t.Created, t.Kind:
		default:
			if !slices.Contains(t.Metadata, key) || hasValue(raw) && !contract.ID(stringValue(raw)) {
				return false
			}
		}
	}
	if stringValue(o[t.Kind]) != kind || stringValue(o[s.Protocol.Response.Model]) != s.Native {
		return false
	}
	id, raw := stringValue(o[t.ID]), o[t.Created]
	var created int64
	if !contract.ID(id) || raw.Kind() != '0' || raw[0] == '-' || json.Unmarshal(raw, &created) != nil || created > 1<<53-1 {
		return false
	}
	if s.single.id == "" {
		s.single.id, s.single.created = id, created
	}
	return id == s.single.id && created == s.single.created
}

func (s *streamState) textDelta(d object, first, last bool) bool {
	t := s.spec.SingleText
	for key, raw := range d {
		switch key {
		case t.Role:
			if !first || stringValue(raw) != t.Speaker {
				return false
			}
		case t.Text:
			if hasValue(raw) && raw.Kind() != '"' {
				return false
			}
			text := stringValue(raw)
			s.single.hasText = s.single.hasText || text != ""
			if strings.TrimSpace(text) != "" {
				s.single.visible = true
			}
		default:
			return false
		}
	}
	return !last || s.single.visible
}

func (t SingleText) validChoice(choice object, delta, finish string) bool {
	for key := range choice {
		switch key {
		case t.Index, delta, finish:
		case t.NullField:
			if hasValue(choice[key]) {
				return false
			}
		default:
			return false
		}
	}
	return string(choice[t.Index]) == "0" && choice[finish] != nil
}
