package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// LookupContext grants one tagged text part from one actor, only when
// accompanied by a pinned choice list and an explicit fixed boolean.
type LookupContext struct {
	Settings string  `json:"settings"`
	Choice   ItemTag `json:"choice"`
	Flag     string  `json:"flag"`
	Enabled  *bool   `json:"enabled"`

	Items string  `json:"items"`
	Tag   ItemTag `json:"tag"`
	Actor ItemTag `json:"actor"`
	Parts string  `json:"parts"`
	Kind  ItemTag `json:"kind"`
	Text  string  `json:"text"`
}

func (c LookupContext) valid(r RequestSpec) bool {
	return lookupFields(r.Model, r.Content, r.Lookup.ID, c.Settings, c.Items) &&
		lookupFields(c.Choice.Field, c.Flag) && contract.ID(c.Choice.Value) && c.Enabled != nil &&
		lookupFields(c.Tag.Field, c.Actor.Field, c.Parts) && contract.ID(c.Tag.Value) &&
		contract.ID(c.Actor.Value) && lookupFields(c.Kind.Field, c.Text) && contract.ID(c.Kind.Value)
}

func (c LookupContext) accepts(raw jsontext.Value) bool {
	settings, err := scanObject(raw, false)
	if err != nil || len(settings) != 2 || c.Enabled == nil {
		return false
	}
	flag := settings[c.Flag].Kind()
	if (*c.Enabled && flag != 't') || (!*c.Enabled && flag != 'f') {
		return false
	}
	var choices [1]string
	return json.Unmarshal(settings[c.Choice.Field], &choices) == nil && choices[0] == c.Choice.Value
}

func (c LookupContext) parse(o object, in *Input) bool {
	if !c.accepts(o[c.Settings]) {
		return false
	}
	return validObjects(o[c.Items], 1, func(item object) bool {
		if len(item) != 3 || !c.Tag.matches(item) || !c.Actor.matches(item) {
			return false
		}
		return validObjects(item[c.Parts], 1, func(part object) bool {
			text := stringValue(part[c.Text])
			in.ContentBytes += len(text)
			return len(part) == 2 && c.Kind.matches(part) && strings.TrimSpace(text) != ""
		})
	})
}
