package protocol

import (
	"encoding/json/jsontext"
	"errors"
	"maps"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// CallHistory accepts only completed input records. Functions maps each
// allowed name to its exact set of required text argument fields.
type CallHistory struct {
	Returned  *ReturnedCall       `json:"returned,omitempty"`
	Call      string              `json:"call"`
	Result    string              `json:"result"`
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Arguments string              `json:"arguments"`
	Output    string              `json:"output"`
	Functions map[string][]string `json:"functions"`
}

// ReturnedCall permits a previously completed item to retain its item
// identity and status. The peer still receives client-supplied history.
type ReturnedCall struct {
	Message *ReturnedMessage `json:"message,omitempty"`
	Summary *ReturnedSummary `json:"summary,omitempty"`
	Decoded string           `json:"decoded_arguments,omitempty"`
	ID      string           `json:"id"`
	Status  ItemTag          `json:"status"`
}

// HasCallHistory is independent of whether a live catalog was supplied.
func (s RequestSpec) HasCallHistory() bool {
	return s.Items != nil && (s.Items.History != nil || s.Items.Grouped != nil)
}

func (h CallHistory) validate(i TextItems) error {
	if i.Tag == nil || !unique([]string{i.Tag.Value, h.Call, h.Result}, contract.ID) {
		return errors.New("call history requires distinct message, call and result tags")
	}
	fields := []string{i.Actor, i.Text, i.Tag.Field, h.ID, h.Name, h.Arguments, h.Output}
	if h.Returned != nil {
		if s := h.Returned.Summary; s != nil {
			if !s.valid(i, h) {
				return errors.New("invalid returned summary fields")
			}
			fields = append(fields, s.Shape.Parts)
		}
		fields = append(fields, h.Returned.ID, h.Returned.Status.Field)
		if h.Returned.Decoded != "" {
			fields = append(fields, h.Returned.Decoded)
		}
		if !contract.ID(h.Returned.Status.Value) {
			return errors.New("invalid returned call status")
		}
	}
	if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
		return errors.New("invalid or overlapping call history fields")
	}
	if !validSignatures(h.Functions) {
		return errors.New("invalid function or argument names in call history")
	}
	return nil
}

func (s RequestSpec) compatibleHistory() bool {
	if g := s.groupedTools(); g != nil {
		c := s.Catalog
		return c != nil && c.Tag == g.Tag && c.Name == g.Name &&
			maps.EqualFunc(c.Functions, g.Functions, slices.Equal[[]string])
	}
	if s.Items == nil || s.Items.History == nil {
		return true
	}
	h := s.Items.History
	if s.Tools == "" {
		return h.Returned == nil
	}
	c := s.Catalog
	return c != nil && h.Returned != nil && s.Items.Tag != nil && s.Items.Tag.Field == c.Tag.Field && h.Name == c.Name &&
		maps.EqualFunc(c.Functions, h.Functions, slices.Equal[[]string])
}

func (p Protocol) compatibleRoundTrip() bool {
	if p.Request.Items == nil || p.Request.Items.History == nil || p.Request.Tools == "" {
		return true
	}
	f, r := p.Response.Functions, p.Response
	h := p.Request.Items.History
	return f != nil && h.Returned != nil && h.Returned.matchesSummary(f) && h.Returned.ID == f.ID && h.Returned.Status.Field == r.Finish &&
		len(r.Success) == 1 && h.Returned.Status.Value == r.Success[0] && h.Call == f.Call && h.ID == f.CallID && h.Arguments == f.Arguments &&
		p.Request.Items.Tag.Value == f.Answer.Item
}

// A group may contain parallel calls and results in any matching order.
// Once results start, all must arrive before the next call or message.
type historyState struct {
	parts                *TextParts
	remaining            int
	resultPart           string
	prefixed, hasSummary bool
	project              bool
	reserved             map[string]bool
	seen                 map[string]bool // true while the result is still missing
	pending              int
	resolving            bool
	size                 int
	messageBytes         int // Keep returned text separate from the call and summary budget.
}

func (s *historyState) accept(h *CallHistory, kind string, item object) bool {
	id := stringValue(item[h.ID])
	if !contract.ID(id) {
		return false
	}
	switch kind {
	case h.Call:
		return s.acceptCall(h, item, id)
	case h.Result:
		return len(item) == 3 && s.resolve(id, item[h.Output])
	default:
		return false
	}
}

func (s *historyState) resolve(id string, output jsontext.Value) bool {
	if !s.seen[id] || !s.acceptResult(output) {
		return false
	}
	s.seen[id] = false
	s.pending--
	s.resolving = s.pending != 0
	if !s.resolving {
		s.prefixed = false
	}
	return true
}

func (s *historyState) acceptCall(h *CallHistory, item object, id string) bool {
	if s.prefixed && len(item) == 4 {
		return false
	}
	if h.Returned == nil {
		if len(item) != 4 {
			return false
		}
	} else if !s.checkCopy(h, item) || !s.reserveIDs(h.Returned, item, id) {
		return false
	}
	return s.open(id, stringValue(item[h.Name]), stringValue(item[h.Arguments]), h.Functions)
}

func (s *historyState) open(id, name, args string, functions map[string][]string) bool {
	if _, used := s.seen[id]; used || s.resolving || len(s.seen) >= maxCalls {
		return false
	}
	s.size += len(args)
	if s.size > MaxFrame || !matchesArguments(functions, name, args) {
		return false
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	s.seen[id] = true
	s.pending++
	return true
}

func (s *historyState) reserveIDs(r *ReturnedCall, item object, callID string) bool {
	if s.reserved == nil {
		s.reserved = map[string]bool{}
	}
	if s.reserved[callID] {
		return false
	}
	s.reserved[callID] = true
	if len(item) == 4 {
		return true
	}
	id := stringValue(item[r.ID])
	if len(item) != 6 || !r.Status.matches(item) || !contract.ID(id) || s.reserved[id] {
		return false
	}
	s.reserved[id] = true
	return true
}

func matchesArguments(signatures map[string][]string, name, raw string) bool {
	fields, ok := signatures[name]
	if !ok {
		return false
	}
	args, err := parseObject([]byte(raw))
	if err != nil || len(args) != len(fields) {
		return false
	}
	for _, field := range fields {
		if args[field].Kind() != '"' {
			return false
		}
	}
	return true
}
