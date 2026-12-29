package protocol

import (
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// Only a protocol declaring both grouped history and new definitions
// uses the closed message and fragment grammar.
func (s RequestSpec) groupedTools() *GroupedHistory {
	if s.Items == nil || s.Tools == "" {
		return nil
	}
	return s.Items.Grouped
}

func (g *GroupedHistory) validateOutput(p Protocol) error {
	r, s, u := p.Response, p.Stream, p.Usage
	if r.Tools == nil || s == nil || s.Tools == nil || s.SingleText == nil ||
		!contract.ID(r.Tools.Object) || r.Tools.Object == s.SingleText.Value ||
		u.Unit != "tokens" || u.SeparateCacheWrite {
		return errors.New("grouped tools require a distinct JSON object tag, single_text and cumulative token usage")
	}
	if !g.consistentMessage(p) {
		return errors.New("grouped tools require one choice and consistent speaker, text and finish fields")
	}
	if !g.consistentSelectors(s, r) {
		return errors.New("grouped tool selectors must match the returned history")
	}
	for _, path := range u.countPaths() {
		if strings.Contains("."+path+".", ".0.") {
			return errors.New("grouped tools require object counters")
		}
	}
	return nil
}

func (g *GroupedHistory) consistentMessage(p Protocol) bool {
	r, s := p.Response, p.Stream
	t, c := s.SingleText, p.Request.Items
	group, message, ok := strings.Cut(r.Result, ".0.")
	chunk, delta, _ := strings.Cut(s.Chunk, ".0.")
	_, finish, _ := strings.Cut(r.Finish, ".0.")
	return ok && group == chunk && fieldPattern.MatchString(message) &&
		disjoint([]string{message, delta, finish, t.Index, t.NullField}) &&
		c.Actor == t.Role && c.Text == t.Text && g.Speaker == t.Speaker && t.FirstTextOn != r.Tools.Finish
}

func (g *GroupedHistory) consistentSelectors(s *StreamSpec, r ResponseSpec) bool {
	return fieldPattern.MatchString(s.Tools.Index) && disjoint([]string{s.Tools.Index, g.ID, g.Tag.Field, g.Method}) &&
		r.Tools.Items == r.Result+"."+g.Calls && s.Tools.Items == s.Chunk+"."+g.Calls &&
		r.Tools.ID == g.ID && s.Tools.ID == g.ID && r.Tools.Arguments == g.Method+"."+g.Arguments && s.Tools.Fragment == r.Tools.Arguments
}

func (x Exchange) validGroupedResult(o object) bool {
	r := x.Protocol.Response
	group, message, _ := strings.Cut(r.Result, ".0.")
	_, finish, _ := strings.Cut(r.Finish, ".0.")
	// Apply the same identity, metadata, choice and usage checks as a stream.
	s := streamState{Exchange: x, spec: *x.Protocol.Stream}
	t := s.spec.SingleText
	if !s.sameAnswer(o, group, r.Tools.Object) {
		return false
	}
	return validObjects(o[group], 1, func(choice object) bool {
		if !t.validChoice(choice, message, finish) {
			return false
		}
		item, err := choice.unwrap(message)
		if err != nil || stringValue(item[t.Role]) != t.Speaker {
			return false
		}
		if stringValue(choice[finish]) != r.Tools.Finish {
			return len(item) == 2 && strings.TrimSpace(stringValue(item[t.Text])) != ""
		}
		return x.validGroupedCalls(item)
	})
}

func (x Exchange) validGroupedCalls(item object) bool {
	i := x.Protocol.Request.Items
	g := i.Grouped
	if !x.AllowTools || !emptyCallText(item, i.Text) {
		return false
	}
	var group historyState
	return validObjects(item[g.Calls], maxCalls, func(call object) bool {
		id, name, args, ok := g.call(call)
		return ok && x.approvedCall(id, name) && group.open(id, name, args, g.Functions)
	})
}

func emptyCallText(item object, field string) bool {
	text := item[field]
	if text == nil {
		return len(item) == 2
	}
	return len(item) == 3 && (!hasValue(text) || text.Kind() == '"' && stringValue(text) == "")
}

func (x Exchange) approvedCall(id, name string) bool {
	_, previous := x.previous[id]
	return x.AllowTools && !previous && x.liveFunctions[name]
}
