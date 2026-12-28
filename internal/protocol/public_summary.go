package protocol

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// PublicSummary is a closed final result with two text item shapes. Only
// the answer can stream early, in one named string-delta event.
type PublicSummary struct {
	When    Guard     `json:"when"`
	Kind    string    `json:"kind"`
	Text    string    `json:"text"`
	Answer  TextShape `json:"answer"`
	Summary TextShape `json:"summary"`
	Delta   string    `json:"delta,omitempty"`
}

type TextShape struct {
	Item  string `json:"item"`
	Parts string `json:"parts"`
	Part  string `json:"part"`
}

func (p Protocol) validateSummary() error {
	r, u := p.Response, p.Usage
	s := r.PublicSummary
	if s == nil {
		return nil
	}
	if !s.validShapes() || !s.validGate(p.Request) || p.Request.Tools != "" {
		return errors.New("public summary requires distinct text shapes and an approved enum option")
	}
	fields := []string{r.Model, r.Result, r.Finish, u.Path}
	if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) || u.Mode != "cumulative" {
		return errors.New("public summary requires flat result fields and cumulative usage")
	}
	for _, path := range u.countPaths() {
		if strings.Contains("."+path+".", ".0.") {
			return errors.New("public summary requires object counters")
		}
	}
	if !s.validStream(p.Stream, u) {
		return errors.New("public summary requires one named text delta and terminal usage")
	}
	return nil
}

func (s PublicSummary) validShapes() bool {
	fields := []string{s.Kind, s.Text, s.Answer.Parts, s.Summary.Parts}
	values := []string{s.Answer.Item, s.Answer.Part, s.Summary.Item, s.Summary.Part}
	return unique(fields, fieldPattern.MatchString) && disjoint(fields) && unique(values, contract.ID)
}

func (s PublicSummary) validGate(r RequestSpec) bool {
	g := s.When
	if g.Absent || !pair(g.Path) || validateGuards([]Guard{g}) != nil {
		return false
	}
	allowed := r.EnumObjects[rootOf(g.Path)][leafOf(g.Path)]
	for _, v := range g.Values {
		if !slices.Contains(allowed, v) {
			return false
		}
	}
	return true
}

func (s PublicSummary) validStream(spec *StreamSpec, u UsageSpec) bool {
	if spec == nil {
		return s.Delta == "" && u.Alternate == ""
	}
	fields := []string{spec.EventField, spec.Envelope, s.Delta, u.Path}
	return spec.Marker == "" && spec.Phases == nil && len(spec.Events) == 1 && unique(fields, fieldPattern.MatchString) &&
		disjoint(fields) && u.Alternate == spec.Envelope+"."+u.Path
}

func (s PublicSummary) frame(spec StreamSpec, o object) bool {
	if len(o) != 2 {
		return false
	}
	if stringValue(o[spec.EventField]) == spec.Terminal {
		return o[spec.Envelope].Kind() == '{'
	}
	return o[s.Delta].Kind() == '"'
}

func (x Exchange) closedResult(o object) bool {
	r, u := x.Protocol.Response, x.Protocol.Usage
	for key := range o {
		switch key {
		case r.Model, r.Result, r.Finish:
		case u.Path:
			if hasValue(o[key]) && !closedCounts(o[key], u.countPaths(), "") {
				return false
			}
		default:
			return false
		}
	}
	return r.PublicSummary.validItems(o[r.Result], x.allowSummary)
}

// Only numeric leaves at declared selectors may accompany text. Missing
// counts and contradictory totals still belong to the normal meter.
func closedCounts(raw jsontext.Value, paths []string, prefix string) bool {
	o, err := parseObject(raw)
	if err != nil {
		return false
	}
	for key, value := range o {
		if !fieldPattern.MatchString(key) {
			return false
		}
		path := prefix + key
		if slices.Contains(paths, path) {
			if hasValue(value) && value.Kind() != '0' {
				return false
			}
			continue
		}
		parent := path + "."
		if !slices.ContainsFunc(paths, func(p string) bool { return strings.HasPrefix(p, parent) }) || !closedCounts(value, paths, parent) {
			return false
		}
	}
	return true
}

func (s PublicSummary) validItems(raw jsontext.Value, allow bool) bool {
	answer := false
	remaining := 256
	budget := 64 << 10
	ok := validObjects(raw, 32, func(item object) bool {
		if len(item) != 2 {
			return false
		}
		kind := stringValue(item[s.Kind])
		shape := s.Answer
		switch {
		case kind == s.Answer.Item:
			answer = true
		case allow && kind == s.Summary.Item:
			shape = s.Summary
		default:
			return false
		}
		return validObjects(item[shape.Parts], remaining, func(part object) bool {
			remaining--
			text := stringValue(part[s.Text])
			if shape == s.Summary {
				budget -= len(text)
			}
			return len(part) == 2 && stringValue(part[s.Kind]) == shape.Part && strings.TrimSpace(text) != "" && budget >= 0
		})
	})
	return ok && answer
}
