package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Some clients retain a decoded object beside the original argument
// string when returning a completed call. The copy is never authority.
func (s *historyState) checkCopy(h *CallHistory, item object) bool {
	field := h.Returned.Decoded
	if field == "" || item[field] == nil {
		return true
	}
	if len(item) != 7 || len(item[field]) > MaxFrame {
		return false
	}
	raw, err := parseObject([]byte(stringValue(item[h.Arguments])))
	if err != nil || !sameTextFields(raw, item[field]) {
		return false
	}
	// This map belongs to the validation callback. The original request
	// bytes remain unchanged, and normal four/six-field validation follows.
	delete(item, field)
	s.project = true
	return true
}

func sameTextFields(args object, copyValue jsontext.Value) bool {
	other, err := parseObject(copyValue)
	if err != nil || len(args) != len(other) {
		return false
	}
	for key, v := range args {
		if v.Kind() != '"' || other[key].Kind() != '"' || stringValue(v) != stringValue(other[key]) {
			return false
		}
	}
	return true
}

// Project only the validated client-only field. Do not rebuild ordinary
// text or history unless a completed item actually contained a copy.
func (i TextItems) withoutCopies(raw jsontext.Value) (jsontext.Value, error) {
	var items []object
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, ErrInvalid
	}
	h := i.History
	for _, item := range items {
		if stringValue(item[i.Tag.Field]) == h.Call {
			delete(item, h.Returned.Decoded)
		}
		if msg := i.returnedMessage(); msg != nil && len(item) == 5 && i.Tag.matches(item) {
			if err := msg.removeCopy(item, i.Text); err != nil {
				return nil, err
			}
		}
	}
	return json.Marshal(items, json.Deterministic(true))
}
