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
	if path == "" {
		return nil
	}
	first, rest, nested := strings.Cut(path, ".")
	raw := o[first]
	for nested && raw != nil {
		head, tail, more := strings.Cut(rest, ".")
		switch {
		case raw.Kind() == '{' && head != "0":
			fields, err := parseObject(raw)
			if err != nil {
				return jsontext.Value("null")
			}
			raw = fields[head]
		case raw.Kind() == '[' && head == "0":
			raw = object{"x": raw}.get("x.0")
		default:
			return jsontext.Value("null")
		}
		rest, nested = tail, more
	}
	return raw
}
