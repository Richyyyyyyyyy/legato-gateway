package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"strings"
)

// v1 selectors inspect at most one result. Check every array traversed by
// an index, including the arrays in a named progress event's envelope.
func (o object) oneResult(paths ...string) bool {
	for _, path := range paths {
		parts := strings.Split(path, ".")
		for i, part := range parts {
			if part != "0" {
				continue
			}
			if i == 0 || !singleOrEmpty(o.get(strings.Join(parts[:i], "."))) {
				return false
			}
		}
	}
	return true
}

func singleOrEmpty(raw jsontext.Value) bool {
	if raw == nil {
		return true
	}
	if raw.Kind() != '[' {
		return false
	}
	reader := jsontext.NewDecoder(bytes.NewReader(raw))
	if _, err := reader.ReadToken(); err != nil {
		return false
	}
	if reader.PeekKind() == ']' {
		return true
	}
	return reader.SkipValue() == nil && reader.PeekKind() == ']'
}
