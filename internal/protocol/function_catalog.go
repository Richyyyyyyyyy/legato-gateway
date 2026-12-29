package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// FunctionCatalog recognizes a closed list of text-only signatures.
// All native keys and tag values belong to the protocol package.
type FunctionCatalog struct {
	Tag         ItemTag             `json:"tag"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Schema      string              `json:"schema"`
	Strict      string              `json:"strict"`
	Members     string              `json:"members"`
	Required    string              `json:"required"`
	Extra       string              `json:"extra"`
	Object      string              `json:"object"`
	Text        string              `json:"text"`
	Functions   map[string][]string `json:"functions"`
}

func (c FunctionCatalog) valid() bool {
	for _, fields := range [][]string{
		{c.Tag.Field, c.Name, c.Description, c.Schema, c.Strict},
		{c.Tag.Field, c.Members, c.Required, c.Extra},
	} {
		if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
			return false
		}
	}
	if !unique([]string{c.Tag.Value, c.Object, c.Text}, contract.ID) {
		return false
	}
	return validSignatures(c.Functions)
}

// The same name and argument restrictions apply to the optional history
// grammar. A zero-argument signature is an explicit empty list.
func validSignatures(signatures map[string][]string) bool {
	if len(signatures) == 0 || len(signatures) > maxCalls {
		return false
	}
	for name, fields := range signatures {
		if !contract.ID(name) || fields == nil || len(fields) > 16 || !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
			return false
		}
	}
	return true
}

func (c FunctionCatalog) accepts(raw jsontext.Value, seen map[string]bool, group *GroupedHistory) bool {
	if len(raw) > MaxFrame {
		return false
	}
	return validObjects(raw, len(c.Functions), func(item object) bool {
		if !c.Tag.matches(item) {
			return false
		}
		required := 4
		if group != nil {
			nested, err := scanObject(item[group.Method], false)
			if len(item) != 2 || err != nil {
				return false
			}
			item, required = nested, 3
		}
		name := stringValue(item[c.Name])
		fields, known := c.Functions[name]
		if !known || seen[name] || !c.described(item, required) || item[c.Strict].Kind() != 't' {
			return false
		}
		seen[name] = true
		shape, err := parseObject(item[c.Schema])
		return err == nil && c.matchesSchema(shape, fields)
	})
}

func (tag ItemTag) matches(o object) bool { return stringValue(o[tag.Field]) == tag.Value }

func (c FunctionCatalog) described(o object, n int) bool {
	d := o[c.Description]
	if d == nil {
		return len(o) == n
	}
	return len(o) == n+1 && d.Kind() == '"' && len(d) <= 4096
}

func (c FunctionCatalog) matchesSchema(o object, fields []string) bool {
	if len(o) != 4 || stringValue(o[c.Tag.Field]) != c.Object || o[c.Extra].Kind() != 'f' {
		return false
	}
	members, err := parseObject(o[c.Members])
	if err != nil || len(members) != len(fields) || !matchesRequired(o[c.Required], fields) {
		return false
	}
	for _, key := range fields {
		v, err := parseObject(members[key])
		if err != nil || !c.described(v, 1) || stringValue(v[c.Tag.Field]) != c.Text {
			return false
		}
	}
	return true
}

func matchesRequired(raw jsontext.Value, fields []string) bool {
	var keys []string
	if raw.Kind() != '[' || json.Unmarshal(raw, &keys) != nil || len(keys) != len(fields) {
		return false
	}
	for _, field := range fields {
		if !slices.Contains(keys, field) {
			return false
		}
	}
	return true
}
