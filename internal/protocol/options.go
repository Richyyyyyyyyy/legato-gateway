package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// OptionConstraints is shared by protocol and connector declarations.
// Approval covers the complete input vocabulary, even when a request omits it.
type OptionConstraints struct {
	FunctionMode *ItemTag                       `json:"function_mode,omitempty"`
	EnumObjects  map[string]map[string][]string `json:"enum_objects,omitempty"`
	FixedFlags   map[string]*bool               `json:"fixed_flags,omitempty"`
}

func (s RequestSpec) optionNames() []string {
	keys := slices.Collect(maps.Keys(s.Options))
	if m := s.FunctionMode; m != nil {
		keys = append(keys, m.Field)
	}
	if s.Continuation != nil {
		keys = append(keys, s.Continuation.Previous)
	}
	keys = slices.AppendSeq(keys, maps.Keys(s.EnumObjects))
	return slices.AppendSeq(keys, maps.Keys(s.FixedFlags))
}

func (s RequestSpec) validateOptions() error {
	count := len(s.Options) + len(s.EnumObjects) + len(s.FixedFlags)
	if m := s.FunctionMode; m != nil {
		if s.Catalog == nil || !contract.ID(m.Value) {
			return errors.New("function_mode needs a closed function catalog and a fixed value")
		}
		count++
	}
	if count > 16 {
		return errors.New("too many optional fields")
	}
	for name, kind := range s.Options {
		switch kind {
		case "text", "boolean", "number", "probability":
		default:
			return fmt.Errorf("field %s: unsupported option type", name)
		}
	}
	for name, flag := range s.FixedFlags {
		if flag == nil {
			return fmt.Errorf("field %s: fixed flag requires a boolean", name)
		}
	}
	for name, fields := range s.EnumObjects {
		if !validEnumFields(fields) {
			return fmt.Errorf("field %s: invalid enum object", name)
		}
	}
	return nil
}

func validEnumFields(fields map[string][]string) bool {
	if len(fields) == 0 || len(fields) > 8 {
		return false
	}
	for key, values := range fields {
		if !fieldPattern.MatchString(key) || len(values) == 0 || len(values) > 16 || !unique(values, contract.ID) {
			return false
		}
	}
	return disjoint(slices.Collect(maps.Keys(fields)))
}

func (c OptionConstraints) approves(r OptionConstraints) bool {
	if a, b := c.FunctionMode, r.FunctionMode; a != b && (a == nil || b == nil || *a != *b) {
		return false
	}
	return maps.EqualFunc(c.FixedFlags, r.FixedFlags, func(a, b *bool) bool { return a != nil && b != nil && *a == *b }) &&
		maps.EqualFunc(c.EnumObjects, r.EnumObjects, func(a, b map[string][]string) bool {
			return maps.EqualFunc(a, b, slices.Equal[[]string])
		})
}

func (c OptionConstraints) accepts(name string, v jsontext.Value) bool {
	if flag := c.FixedFlags[name]; flag != nil {
		return *flag && v.Kind() == 't' || !*flag && v.Kind() == 'f'
	}
	fields, ok := c.EnumObjects[name]
	if !ok || len(v) > 4096 {
		return false
	}
	o, err := parseObject(v)
	if err != nil || len(o) == 0 || len(o) > len(fields) {
		return false
	}
	for key, value := range o {
		if !slices.Contains(fields[key], stringValue(value)) {
			return false
		}
	}
	return true
}

func remapOptions[T any](src map[string]T, field func(string) string) map[string]T {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]T, len(src))
	for k, v := range src {
		dst[field(k)] = v
	}
	return dst
}

// Parsing again rejects unsupported values. Also reject omission, insertion
// or substitution with a different allowed value after the connector mapping.
func (c Connector) sameOptions(in, wire object) bool {
	if m := c.FunctionMode; m != nil && stringValue(in[m.Field]) != stringValue(wire[c.wireName(m.Field)]) {
		return false
	}
	for name := range c.FixedFlags {
		if !bytes.Equal(in[name], wire[c.wireName(name)]) {
			return false
		}
	}
	for name := range c.EnumObjects {
		a, b := in[name], wire[c.wireName(name)]
		if bytes.Equal(a, b) {
			continue
		}
		a, b = a.Clone(), b.Clone()
		if a.Canonicalize() != nil || b.Canonicalize() != nil || !bytes.Equal(a, b) {
			return false
		}
	}
	return true
}
