package protocol

import (
	"encoding/json/jsontext"
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// SummaryPrefix enables one public text summary before a closed answer
// or group of calls. A prefix alone never completes a response.
type SummaryPrefix struct {
	Events *SummaryEvents `json:"events,omitempty"`
	When   Guard          `json:"when"`
	Shape  TextShape      `json:"shape"`
}

const maxSummaryParts = 8
const maxSummaryBytes = 64 << 10

func (r ResponseSpec) summaryGate() *Guard {
	if r.PublicSummary != nil {
		return &r.PublicSummary.When
	}
	if r.Functions != nil && r.Functions.Prefix != nil {
		return &r.Functions.Prefix.When
	}
	return nil
}

func (s SummaryPrefix) validate(p Protocol) error {
	if !s.When.optionGate(p.Request) || !s.Events.valid(p) {
		return errors.New("summary_prefix requires an approved enum option and matching event declarations")
	}
	r, c := p.Response, p.Request.Catalog
	f := r.Functions
	fields := []string{c.Tag.Field, f.ID, r.Finish, c.Name, f.CallID, f.Arguments, f.Speaker.Field, f.Answer.Parts, s.Shape.Parts}
	if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
		return errors.New("summary_prefix requires a distinct flat parts field")
	}
	tags := []string{f.Answer.Item, f.Answer.Part, f.Call, s.Shape.Item, s.Shape.Part}
	if !unique(tags, contract.ID) {
		return errors.New("summary_prefix requires distinct item and part tags")
	}
	return nil
}

// The compact shape can omit status. When present it must name the
// expected stage, with no other item fields beyond tag, ID and parts.
func summaryFields(item object, field, status string) bool {
	value, present := item[field]
	if !present {
		return len(item) == 3
	}
	return len(item) == 4 && stringValue(value) == status
}

func (s *functionResults) summary(x Exchange, item object, id string) bool {
	if !x.allowSummary || s.prefix != "" || len(s.seen) != 0 {
		return false
	}
	r := x.Protocol.Response
	f := r.Functions
	if !summaryFields(item, r.Finish, r.Success[0]) {
		return false
	}
	shape := f.Prefix.Shape
	_, ok := summaryText(item[shape.Parts], x.Protocol.Request.Catalog.Tag.Field, f.Text, shape.Part)
	if ok {
		s.prefix = id
	}
	return ok
}

func summaryText(raw jsontext.Value, tag, textField, kind string) (int, bool) {
	total := 0
	ok := validObjects(raw, maxSummaryParts, func(part object) bool {
		text := stringValue(part[textField])
		total += len(text)
		return len(part) == 2 && stringValue(part[tag]) == kind && strings.TrimSpace(text) != "" && total <= maxSummaryBytes
	})
	return total, ok
}
