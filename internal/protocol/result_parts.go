package protocol

import (
	"encoding/json/jsontext"
	"strings"
)

func (s RequestSpec) resultPart() string {
	if s.Items == nil || s.Items.Parts == nil {
		return ""
	}
	return s.Items.Parts.Result
}

// A result may reuse one existing text representation. This permits no
// new output type, external reference, call ID or live definition.
func (s RequestSpec) validResultPart() bool {
	kind := s.resultPart()
	if kind == "" {
		return true
	}
	if !s.HasCallHistory() || s.Catalog == nil {
		return false
	}
	for _, v := range s.Items.Parts.ByRole {
		if v == kind {
			return true
		}
	}
	return false
}

// Validate in place. Only the decoded text consumes the shared history
// byte budget. Preserve every array boundary and the caller's original order.
func (h *historyState) acceptResult(raw jsontext.Value) bool {
	if raw.Kind() == '"' {
		return h.resultText(raw)
	}
	if h.parts == nil || h.parts.Result == "" {
		return false
	}
	h.resultPart = h.parts.Result
	return validObjects(raw, h.remaining, func(part object) bool {
		h.remaining--
		return len(part) == 2 && stringValue(part[h.parts.Kind]) == h.resultPart && h.resultText(part[h.parts.Text])
	})
}

func (h *historyState) resultText(raw jsontext.Value) bool {
	v := stringValue(raw)
	h.size += len(v)
	return h.size <= MaxFrame && strings.TrimSpace(v) != ""
}
