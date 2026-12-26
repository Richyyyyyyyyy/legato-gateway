package protocol

import (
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

const maxGuards = 24

func validateGuards(guards []Guard) error {
	if len(guards) > maxGuards {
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
	guards := p.Response.Guards
	if len(guards) == 0 {
		return true
	}
	if len(guards) > maxGuards {
		return false
	}
	var checks [maxGuards]pathCheck
	for i := range guards {
		checks[i] = checkPath(guards[i].Path, &guards[i])
	}
	remaining := 2048
	return pathChecks(checks[:len(guards)]).root(o, &remaining)
}

func (g Guard) allows(raw jsontext.Value) bool {
	if g.Absent {
		return raw == nil || raw.Kind() == 'n'
	}
	return slices.Contains(g.Values, stringValue(raw))
}
