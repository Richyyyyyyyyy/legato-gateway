package protocol

import "github.com/Richyyyyyyyyy/legato-gateway/internal/contract"

// ReturnedSummary is client-supplied public text. It has no authority to
// resume server state, select a connector or grant a new function.
type ReturnedSummary struct {
	Shape TextShape `json:"shape"`
	Text  string    `json:"text"`
}

func (s ReturnedSummary) valid(i TextItems, h CallHistory) bool {
	tags := []string{i.Tag.Value, h.Call, h.Result, s.Shape.Item, s.Shape.Part}
	return unique(tags, contract.ID) && fieldPattern.MatchString(s.Text) && !overlaps(i.Tag.Field, s.Text)
}

func (r ReturnedCall) matchesSummary(f *FunctionItems) bool {
	if r.Summary == nil {
		return true
	}
	return f.Prefix != nil && r.Summary.Shape == f.Prefix.Shape && r.Summary.Text == f.Text
}

// A summary can open a completed call group only. While the group is
// prefixed, every call needs an item identity and a terminal status.
func (s *historyState) complete() bool { return s.pending == 0 && !s.prefixed }

func (s *historyState) acceptRecord(i *TextItems, kind string, item object) bool {
	h := i.History
	r := h.Returned
	if r == nil || r.Summary == nil || kind != r.Summary.Shape.Item {
		return s.accept(h, kind, item)
	}
	if !s.complete() || !summaryFields(item, r.Status.Field, r.Status.Value) {
		return false
	}
	id := stringValue(item[r.ID])
	if !contract.ID(id) || s.reserved[id] {
		return false
	}
	shape := r.Summary.Shape
	n, ok := summaryText(item[shape.Parts], i.Tag.Field, r.Summary.Text, shape.Part)
	if !ok || s.size+n > MaxFrame {
		return false
	}
	if s.reserved == nil {
		s.reserved = map[string]bool{}
	}
	s.reserved[id] = true
	s.prefixed, s.hasSummary = true, true
	s.size += n
	return true
}
