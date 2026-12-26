package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
)

// v1 selectors inspect at most one result. A second item or a case variant
// could otherwise make a downstream decoder see a different result.
func (o object) oneResult(paths ...string) bool {
	for _, path := range paths {
		if !o.unambiguous(path) {
			return false
		}
	}
	return true
}

func (o object) unambiguous(path string) bool {
	head, tail, more := strings.Cut(path, ".")
	if head == "0" {
		return false
	}
	raw, ok := o.exactField(head)
	for ok && more && raw != nil {
		head, tail, more = strings.Cut(tail, ".")
		if head == "0" {
			raw, ok = onlyElement(raw)
			continue
		}
		var nested object
		if raw.Kind() != '{' || json.Unmarshal(raw, &nested) != nil {
			return false
		}
		raw, ok = nested.exactField(head)
	}
	return ok
}

func onlyElement(raw jsontext.Value) (jsontext.Value, bool) {
	if raw.Kind() != '[' {
		return nil, false
	}
	reader := jsontext.NewDecoder(bytes.NewReader(raw))
	if _, err := reader.ReadToken(); err != nil {
		return nil, false
	}
	if reader.PeekKind() == ']' {
		return nil, true
	}
	start := reader.InputOffset()
	if reader.SkipValue() != nil {
		return nil, false
	}
	return raw[start:reader.InputOffset()], reader.PeekKind() == ']'
}
