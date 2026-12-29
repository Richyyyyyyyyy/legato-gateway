package protocol

import (
	"errors"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// GroupedHistory carries a list of calls in one speaker turn. Each result
// is a separate message with a dedicated role and a reference to one call.
type GroupedHistory struct {
	Speaker   string              `json:"speaker"`
	Calls     string              `json:"calls"`
	ID        string              `json:"id"`
	Tag       ItemTag             `json:"tag"`
	Method    string              `json:"method"`
	Name      string              `json:"name"`
	Arguments string              `json:"arguments"`
	Result    string              `json:"result"`
	ResultID  string              `json:"result_id"`
	Functions map[string][]string `json:"functions"`
}

func (g GroupedHistory) validate(i TextItems) error {
	if i.Tag != nil || i.History != nil || !slices.Contains(i.Roles, g.Speaker) || !contract.ID(g.Result) {
		return errors.New("grouped_history requires untagged messages and a declared speaker")
	}
	for _, role := range i.Roles {
		if strings.EqualFold(role, g.Result) {
			return errors.New("grouped_history needs a dedicated result role")
		}
	}
	for _, fields := range [][]string{
		{i.Actor, i.Text, g.Calls, g.ResultID},
		{g.ID, g.Tag.Field, g.Method},
		{g.Name, g.Arguments},
	} {
		if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
			return errors.New("invalid or overlapping grouped_history fields")
		}
	}
	if !contract.ID(g.Tag.Value) || !validSignatures(g.Functions) {
		return errors.New("invalid grouped_history call tag or functions")
	}
	return nil
}

func (g *GroupedHistory) acceptGroup(i *TextItems, item object, s *historyState) bool {
	if !s.complete() || stringValue(item[i.Actor]) != g.Speaker {
		return false
	}
	if text := item[i.Text]; text != nil {
		if len(item) != 3 || hasValue(text) && text.Kind() != '"' {
			return false
		}
	} else if len(item) != 2 {
		return false
	}
	return validObjects(item[g.Calls], maxCalls, func(call object) bool {
		id, name, args, ok := g.call(call)
		return ok && s.open(id, name, args, g.Functions)
	})
}

func (g *GroupedHistory) call(item object) (id, name, args string, ok bool) {
	id = stringValue(item[g.ID])
	if len(item) != 3 || !g.Tag.matches(item) || !contract.ID(id) {
		return "", "", "", false
	}
	method, err := scanObject(item[g.Method], false)
	if err != nil || len(method) != 2 || method[g.Arguments].Kind() != '"' {
		return "", "", "", false
	}
	return id, stringValue(method[g.Name]), stringValue(method[g.Arguments]), true
}
