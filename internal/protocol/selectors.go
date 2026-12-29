package protocol

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
)

// A wire path must not alias another path, or own any of its ancestors.
// Treat case-only differences as aliases across JSON decoder conventions.
func overlaps(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	left, right := strings.ToLower(a)+".", strings.ToLower(b)+"."
	return strings.HasPrefix(left, right) || strings.HasPrefix(right, left)
}

func disjoint(paths []string) bool {
	for i, path := range paths {
		for _, other := range paths[:i] {
			if overlaps(path, other) {
				return false
			}
		}
	}
	return true
}

// A decoder cannot unambiguously check sibling counters if two selectors
// use different spellings of their shared parent at any depth.
func consistentNames(left, right string) bool {
	for left != "" && right != "" {
		a, restA, _ := strings.Cut(left, ".")
		b, restB, _ := strings.Cut(right, ".")
		if a != b {
			return !strings.EqualFold(a, b)
		}
		left, right = restA, restB
	}
	return true
}

func (p Protocol) validateSelectors() error {
	if err := p.validateToolOutput(); err != nil {
		return err
	}
	protected := []string{p.Response.Model, p.Response.Finish, p.Response.Result}
	usage := []string{p.Usage.Path, p.Usage.Alternate}
	if !disjoint(usage) {
		return errors.New("usage selector locations must not overlap")
	}
	for _, path := range usage {
		for _, field := range protected {
			if overlaps(path, field) {
				return errors.New("usage selectors cannot cover a model, result or finish signal")
			}
		}
	}
	if s := p.Stream; s != nil {
		stream := []string{s.Chunk, s.EventField}
		if s.Tools != nil {
			stream = append(stream, s.Tools.Items)
		}
		if s.Envelope != "" {
			for _, field := range protected {
				stream = append(stream, s.Envelope+"."+field)
			}
		}
		for _, path := range usage {
			for _, field := range stream {
				if overlaps(path, field) {
					return errors.New("usage selector overlaps a protected stream field")
				}
			}
		}
	}
	return nil
}

// An absent optional measurement may have an alternate source. A malformed
// intermediate object is present but invalid, so it must block that fallback.
func (o object) measurement(path string) jsontext.Value {
	raw, exact := o.checkedMeasurement(path)
	if !exact {
		return jsontext.Value("null")
	}
	return raw
}

// Distinguish an ambiguous wire name from a bad count. A bad count can be
// withheld, but shadow fields cannot be safely projected to another decoder.
// Unlike result selectors, an indexed measurement may have unrelated siblings.
func (o object) checkedMeasurement(path string) (jsontext.Value, bool) {
	if path == "" {
		return nil, true
	}
	first, rest, nested := strings.Cut(path, ".")
	raw, exact := o.exactField(first)
	for exact && nested && raw != nil {
		head, tail, more := strings.Cut(rest, ".")
		switch {
		case raw.Kind() == '{' && head != "0":
			fields, err := parseObject(raw)
			if err != nil {
				return nil, false
			}
			raw, exact = fields.exactField(head)
		case raw.Kind() == '[' && head == "0":
			raw = object{"x": raw}.get("x.0")
		case head == "0" && raw.Kind() == '{':
			return nil, false
		default:
			return jsontext.Value("null"), true
		}
		rest, nested = tail, more
	}
	return raw, exact
}
