package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// TextItems keeps the wire names and accepted speaker values in the protocol.
// A text-only route cannot silently pass through file references or media.
type TextItems struct {
	Actor   string          `json:"actor"`
	Text    string          `json:"text"`
	Roles   []string        `json:"roles"`
	Tag     *ItemTag        `json:"tag,omitempty"`
	Parts   *TextParts      `json:"parts,omitempty"`
	History *CallHistory    `json:"call_history,omitempty"`
	Grouped *GroupedHistory `json:"grouped_history,omitempty"`
}

// ItemTag permits one optional discriminator with a fixed value.
type ItemTag struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// TextParts grants a single part kind per role. Omitted roles stay string-only.
type TextParts struct {
	Result string            `json:"result,omitempty"`
	Kind   string            `json:"kind"`
	Text   string            `json:"text"`
	ByRole map[string]string `json:"by_role"`
}

func (s RequestSpec) validateContent() error {
	switch s.ContentType {
	case "text":
		if s.Items != nil {
			return errors.New("text content cannot declare item fields")
		}
		return nil
	case "array", "text_or_array":
		if s.Items == nil {
			return errors.New("array content requires items")
		}
		if !s.compatibleHistory() || !s.validResultPart() {
			return errors.New("history with tools requires matching call fields and a closed function catalog")
		}
		return s.Items.validate()
	default:
		return errors.New("content_type must be array, text or text_or_array")
	}
}

func (i TextItems) validate() error {
	fields := []string{i.Actor, i.Text}
	if i.Tag != nil {
		if !contract.ID(i.Tag.Value) {
			return errors.New("invalid item tag value")
		}
		fields = append(fields, i.Tag.Field)
	}
	if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
		return errors.New("invalid or overlapping item fields")
	}
	if len(i.Roles) < 1 || len(i.Roles) > 32 || !unique(i.Roles, contract.ID) {
		return errors.New("invalid actor roles")
	}
	if i.History != nil {
		if err := i.History.validate(i); err != nil {
			return err
		}
	}
	if i.Grouped != nil {
		if err := i.Grouped.validate(i); err != nil {
			return err
		}
	}
	if i.Parts != nil {
		return i.Parts.validate(i.Roles)
	}
	return nil
}

func (p TextParts) validate(roles []string) error {
	if !fieldPattern.MatchString(p.Kind) || !fieldPattern.MatchString(p.Text) || overlaps(p.Kind, p.Text) {
		return errors.New("invalid or overlapping part fields")
	}
	if len(p.ByRole) == 0 || len(p.ByRole) > len(roles) {
		return errors.New("parts require a kind for at least one declared role")
	}
	for role, kind := range p.ByRole {
		if !slices.Contains(roles, role) || !contract.ID(kind) {
			return errors.New("invalid part role or kind")
		}
	}
	return nil
}

func (s RequestSpec) validContent(v jsontext.Value, in *Input) bool {
	if v.Kind() == '"' {
		text := stringValue(v)
		in.ContentBytes = len(text)
		return (s.ContentType == "text" || s.ContentType == "text_or_array") && strings.TrimSpace(text) != ""
	}
	i := s.Items
	if i == nil || (s.ContentType != "array" && s.ContentType != "text_or_array") {
		return false
	}
	return i.validTranscript(v, in)
}

func (i *TextItems) validTranscript(v jsontext.Value, in *Input) bool {
	history := historyState{parts: i.Parts, remaining: 1024} // One budget for all text part arrays.
	ok := validObjects(v, 1024, func(item object) bool {
		if g := i.Grouped; g != nil {
			if item[g.Calls] != nil {
				return g.acceptGroup(i, item, &history)
			}
			if stringValue(item[i.Actor]) == g.Result {
				return len(item) == 3 && history.resolve(stringValue(item[g.ResultID]), item[i.Text])
			}
		}
		if i.History != nil && i.Tag != nil && item[i.Tag.Field] != nil {
			if kind := stringValue(item[i.Tag.Field]); kind != i.Tag.Value {
				return history.acceptRecord(i, kind, item)
			}
		}
		return history.complete() && i.acceptMessage(item, &history, in, &history.remaining)
	})
	in.CallHistory = len(history.seen) != 0
	in.summaryHistory = history.hasSummary
	in.resultPart = history.resultPart
	in.previous = history.reserved
	if i.Grouped != nil {
		// Completed calls have false pending flags. Preserve their IDs.
		in.previous = history.seen
	}
	if !ok || !history.complete() {
		return false
	}
	if history.project {
		data, err := i.withoutCopies(v)
		if err != nil {
			return false
		}
		in.projected = data
	}
	return true
}

func (i TextItems) validMessage(item object, remaining *int) bool {
	actor := stringValue(item[i.Actor])
	if !slices.Contains(i.Roles, actor) || !i.validShape(item) {
		return false
	}
	content := item[i.Text]
	if content.Kind() == '"' {
		return true
	}
	p := i.Parts
	if p == nil || p.ByRole[actor] == "" {
		return false
	}
	return validObjects(content, *remaining, func(part object) bool {
		(*remaining)--
		return len(part) == 2 && stringValue(part[p.Kind]) == p.ByRole[actor] && stringValue(part[p.Text]) != ""
	})
}

func (i TextItems) validShape(item object) bool {
	return len(item) == 2 || len(item) == 3 && i.Tag != nil && stringValue(item[i.Tag.Field]) == i.Tag.Value
}

func validObjects(v jsontext.Value, maximum int, accept func(object) bool) bool {
	return objectArray(v, maximum, false, accept)
}

// Objects passed to accept borrow their value bytes until it returns.
// Callers retaining a raw field must clone it first.
func objectArray(v jsontext.Value, maximum int, allowEmpty bool, accept func(object) bool) bool {
	if v.Kind() != '[' {
		return false
	}
	// Decode directly from this complete, read-only array. Each item is
	// consumed before the next decoder operation.
	d := jsontext.NewDecoder(bytes.NewBuffer(v))
	if _, err := d.ReadToken(); err != nil {
		return false
	}
	n := 0
	for d.PeekKind() != ']' {
		n++
		if n > maximum {
			return false
		}
		raw, err := d.ReadValue()
		if err != nil {
			return false
		}
		// The callback must finish before the array decoder advances.
		item, err := scanObject(raw, false)
		if err != nil || !accept(item) {
			return false
		}
	}
	return allowEmpty || n > 0
}
