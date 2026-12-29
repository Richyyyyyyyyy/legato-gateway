package protocol

import (
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// SummaryPrefix enables one public text summary before a closed answer
// or group of calls. A prefix alone never completes a response.
type SummaryPrefix struct {
	When  Guard     `json:"when"`
	Shape TextShape `json:"shape"`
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
	if p.Stream != nil || !s.When.optionGate(p.Request) {
		return errors.New("summary_prefix requires an approved enum option and a non-streaming operation")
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

func (s *functionResults) summary(x Exchange, item object, id string) bool {
	if !x.allowSummary || s.prefix != "" || len(s.seen) != 0 {
		return false
	}
	r := x.Protocol.Response
	f := r.Functions
	size := 3
	if status, ok := item[r.Finish]; ok {
		if stringValue(status) != r.Success[0] {
			return false
		}
		size++
	}
	if len(item) != size {
		return false
	}
	shape := f.Prefix.Shape
	tag := x.Protocol.Request.Catalog.Tag.Field
	total := 0
	ok := validObjects(item[shape.Parts], maxSummaryParts, func(part object) bool {
		text := stringValue(part[f.Text])
		total += len(text)
		return len(part) == 2 && stringValue(part[tag]) == shape.Part && strings.TrimSpace(text) != "" && total <= maxSummaryBytes
	})
	if ok {
		s.prefix = id
	}
	return ok
}
