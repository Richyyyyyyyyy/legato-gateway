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
	Actor string   `json:"actor"`
	Text  string   `json:"text"`
	Roles []string `json:"roles"`
}

func (s RequestSpec) validateContent() error {
	switch s.ContentType {
	case "text":
		if s.Items != nil {
			return errors.New("text content cannot declare item fields")
		}
	case "array":
		if s.Items == nil || !unique([]string{s.Items.Actor, s.Items.Text}, fieldPattern.MatchString) {
			return errors.New("array content needs distinct actor and text fields")
		}
		if len(s.Items.Roles) < 1 || len(s.Items.Roles) > 32 || !unique(s.Items.Roles, contract.ID) {
			return errors.New("invalid actor roles")
		}
	default:
		return errors.New("content_type must be array or text")
	}
	return nil
}

func (s RequestSpec) validContent(v jsontext.Value) bool {
	if s.ContentType == "text" {
		return strings.TrimSpace(stringValue(v)) != ""
	}
	if s.Items == nil {
		return false
	}
	return validObjects(v, 1024, func(item object) bool {
		actor := stringValue(item[s.Items.Actor])
		return len(item) == 2 && slices.Contains(s.Items.Roles, actor) && item[s.Items.Text].Kind() == '"'
	})
}

func validObjects(v jsontext.Value, maximum int, accept func(object) bool) bool {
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
		item, err := parseObject(raw)
		if err != nil || !accept(item) {
			return false
		}
	}
	return n > 0
}
