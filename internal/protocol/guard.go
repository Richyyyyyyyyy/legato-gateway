package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// Guard restricts an optional response branch before it becomes visible.
// A present parent requires the declared leaf. '*' walks a bounded array.
type Guard struct {
	Path   string   `json:"path"`
	Values []string `json:"values,omitempty"`
	Absent bool     `json:"absent,omitzero"`
}

func validateGuards(guards []Guard) error {
	if len(guards) > 24 {
		return errors.New("at most 24 response guards")
	}
	seen := map[string]bool{}
	for _, g := range guards {
		parts := strings.Split(g.Path, ".")
		if len(parts) > 8 || parts[len(parts)-1] == "*" || !fieldPattern.MatchString(parts[0]) || seen[g.Path] {
			return errors.New("invalid or repeated response guard path")
		}
		seen[g.Path] = true
		for _, part := range parts[1:] {
			if part != "*" && !fieldPattern.MatchString(part) {
				return errors.New("invalid response guard segment")
			}
		}
		if g.Absent == (len(g.Values) > 0) || len(g.Values) > 32 || !unique(g.Values, contract.ID) {
			return errors.New("each guard requires absent or a finite set of values")
		}
	}
	return nil
}

func (p Protocol) accepts(o object) bool {
	remaining := 2048
	for _, guard := range p.Response.Guards {
		head, tail, more := strings.Cut(guard.Path, ".")
		value, exact := o.exactField(head)
		if !exact {
			return false
		}
		if value == nil {
			continue
		}
		if !more {
			if !guard.allows(value) {
				return false
			}
			continue
		}
		if !guard.match(value, tail, &remaining) {
			return false
		}
	}
	return true
}

func (g Guard) allows(raw jsontext.Value) bool {
	if g.Absent {
		return raw == nil || raw.Kind() == 'n'
	}
	return slices.Contains(g.Values, stringValue(raw))
}

func (g Guard) match(v jsontext.Value, path string, remaining *int) bool {
	*remaining--
	if *remaining < 0 {
		return false
	}
	head, tail, more := strings.Cut(path, ".")
	if head == "*" {
		return g.array(v, tail, remaining)
	}
	obj, err := parseObject(v)
	if err != nil {
		return false
	}
	next, exact := obj.exactField(head)
	if !exact {
		return false
	}
	if !more {
		return g.allows(next)
	}
	if next == nil {
		return true
	}
	return g.match(next, tail, remaining)
}

func (g Guard) array(v jsontext.Value, tail string, remaining *int) bool {
	if v.Kind() != '[' || tail == "" {
		return false
	}
	d := jsontext.NewDecoder(bytes.NewReader(v))
	if _, err := d.ReadToken(); err != nil {
		return false
	}
	for d.PeekKind() != ']' {
		value, err := d.ReadValue()
		if err != nil || !g.match(value, tail, remaining) {
			return false
		}
	}
	return true
}
