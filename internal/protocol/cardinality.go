package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"strings"
)

// v1 selectors inspect at most one result. A second item or a case variant
// could otherwise make a downstream decoder see a different result.
func (o object) oneResult(paths ...string) bool {
	checks := make(pathChecks, len(paths))
	for i, path := range paths {
		checks[i] = checkPath(path, nil)
		if checks[i].field == "0" {
			return false
		}
	}
	return checks.root(o, nil)
}

// A selector checks only shape and spelling. A guard also constrains its leaf.
// Walk all checks sharing a prefix together, keeping state local to the frame.
type pathCheck struct {
	field, tail string
	guard       *Guard
}

type pathChecks []pathCheck

func checkPath(path string, guard *Guard) pathCheck {
	field, tail, _ := strings.Cut(path, ".")
	return pathCheck{field, tail, guard}
}

// Top-level fields are optional even for a guard with a set of allowed values.
func (checks pathChecks) root(o object, remaining *int) bool {
	var next [maxGuards]pathCheck
	for key, raw := range o {
		children, guard, ok := checks.field(key, next[:0], nil)
		if !ok || guard != nil && !guard.allows(raw) {
			return false
		}
		if len(children) != 0 {
			// parseObject already validated this document. One decoder can now
			// walk all the checks for this field directly from the original bytes.
			d := jsontext.NewDecoder(bytes.NewBuffer(raw))
			if !children.match(d, remaining) {
				return false
			}
		}
	}
	return true
}

// Collect exact matches and reject every shadow, even after the exact field.
func (checks pathChecks) field(key string, dst pathChecks, seen *[maxGuards]bool) (pathChecks, *Guard, bool) {
	var leaf *Guard
	for i, c := range checks {
		if key != c.field {
			if strings.EqualFold(key, c.field) {
				return nil, nil, false
			}
			continue
		}
		if c.tail != "" {
			dst = append(dst, checkPath(c.tail, c.guard))
		} else if c.guard != nil {
			leaf = c.guard
			if seen != nil {
				seen[i] = true
			}
		}
	}
	// An allowed string or null can never satisfy a nested guard too.
	return dst, leaf, leaf == nil || len(dst) == 0
}

func (checks pathChecks) match(d *jsontext.Decoder, remaining *int) bool {
	if len(checks) == 0 {
		return d.SkipValue() == nil
	}
	if remaining != nil {
		// Each guard still consumes its own visit, even on a shared prefix.
		*remaining -= len(checks)
		if *remaining < 0 {
			return false
		}
	}
	t, err := d.ReadToken()
	if err != nil {
		return false
	}
	var ok bool
	switch t.Kind() {
	case '[':
		ok = checks.array(d, remaining)
	case '{':
		ok = checks.object(d, remaining)
	}
	if !ok {
		return false
	}
	_, err = d.ReadToken() // closing delimiter
	return err == nil
}

func (checks pathChecks) object(d *jsontext.Decoder, remaining *int) bool {
	var next [maxGuards]pathCheck
	var seen [maxGuards]bool
	for d.PeekKind() != '}' {
		name, err := d.ReadToken()
		if err != nil {
			return false
		}
		children, guard, ok := checks.field(name.String(), next[:0], &seen)
		if !ok {
			return false
		}
		if guard != nil {
			v, err := d.ReadValue()
			if err != nil || !guard.allows(v) {
				return false
			}
		} else if !children.match(d, remaining) {
			return false
		}
	}
	return checks.complete(&seen)
}

func (checks pathChecks) complete(seen *[maxGuards]bool) bool {
	for i, c := range checks {
		if c.field == "0" || c.field == "*" {
			return false
		}
		if c.guard != nil && c.tail == "" && !seen[i] && !c.guard.Absent {
			return false
		}
	}
	return true
}

func (checks pathChecks) array(d *jsontext.Decoder, remaining *int) bool {
	var next [maxGuards]pathCheck
	index := "*"
	if remaining == nil {
		index = "0"
	}
	children := pathChecks(next[:0])
	for _, c := range checks {
		if c.field != index || index == "*" && c.tail == "" {
			return false
		}
		if c.tail != "" {
			children = append(children, checkPath(c.tail, c.guard))
		}
	}
	for d.PeekKind() != ']' {
		if !children.match(d, remaining) {
			return false
		}
		if index == "0" && d.PeekKind() != ']' {
			return false
		}
	}
	return true
}
