package protocol

import (
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// CallHistory accepts only completed input records. Functions maps each
// allowed name to its exact set of required text argument fields.
type CallHistory struct {
	Call      string              `json:"call"`
	Result    string              `json:"result"`
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Arguments string              `json:"arguments"`
	Output    string              `json:"output"`
	Functions map[string][]string `json:"functions"`
}

// HasCallHistory identifies the one tool-bearing shape approved on this
// protocol. Validation makes it mutually exclusive with new definitions.
func (s RequestSpec) HasCallHistory() bool {
	return s.Items != nil && s.Items.History != nil
}

func (h CallHistory) validate(i TextItems) error {
	if i.Tag == nil || !unique([]string{i.Tag.Value, h.Call, h.Result}, contract.ID) {
		return errors.New("call history requires distinct message, call and result tags")
	}
	fields := []string{i.Actor, i.Text, i.Tag.Field, h.ID, h.Name, h.Arguments, h.Output}
	if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
		return errors.New("invalid or overlapping call history fields")
	}
	if len(h.Functions) == 0 || len(h.Functions) > maxCalls {
		return errors.New("call history requires 1 to 32 approved functions")
	}
	for name, args := range h.Functions {
		if !contract.ID(name) || args == nil || len(args) > 16 || !unique(args, fieldPattern.MatchString) || !disjoint(args) {
			return errors.New("invalid function or argument names in call history")
		}
	}
	return nil
}

// A group may contain parallel calls and results in any matching order.
// Once results start, all must arrive before the next call or message.
type historyState struct {
	seen      map[string]bool // true while the result is still missing
	pending   int
	resolving bool
	size      int
}

func (s *historyState) accept(h *CallHistory, kind string, item object) bool {
	id := stringValue(item[h.ID])
	if !contract.ID(id) {
		return false
	}
	switch kind {
	case h.Call:
		_, used := s.seen[id]
		if used || s.resolving || len(s.seen) >= maxCalls || len(item) != 4 {
			return false
		}
		args := stringValue(item[h.Arguments])
		s.size += len(args)
		if s.size > MaxFrame || !h.acceptsArgs(stringValue(item[h.Name]), args) {
			return false
		}
		if s.seen == nil {
			s.seen = make(map[string]bool)
		}
		s.seen[id] = true
		s.pending++
	case h.Result:
		if !s.seen[id] || len(item) != 3 {
			return false
		}
		output := stringValue(item[h.Output])
		s.size += len(output)
		if s.size > MaxFrame || strings.TrimSpace(output) == "" {
			return false
		}
		s.seen[id] = false
		s.pending--
		s.resolving = s.pending != 0
	default:
		return false
	}
	return true
}

func (h CallHistory) acceptsArgs(name, raw string) bool {
	fields, ok := h.Functions[name]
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
