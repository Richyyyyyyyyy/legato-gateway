package protocol

import (
	"errors"
	"strings"
)

// FinalInvoice requires a verified terminal bill for a single-answer stream.
// The optional detail is part of output and is never a separate price.
type FinalInvoice struct {
	IncludedOutput string `json:"included_output"`
}

func (s *StreamSpec) invoice() *FinalInvoice {
	if s == nil || s.SingleText == nil {
		return nil
	}
	return s.SingleText.FinalInvoice
}

func (f *FinalInvoice) valid(p Protocol) bool {
	if f == nil {
		return true
	}
	u := p.Usage
	if p.Request.groupedTools() == nil || u.IncludedOutput != "" || f.IncludedOutput == "" ||
		strings.Contains("."+f.IncludedOutput+".", ".0.") || !u.CacheIncluded || u.Cached == "" ||
		u.CachedAlias != "" || u.Total == "" || u.TotalOptional {
		return false
	}
	u.IncludedOutput = f.IncludedOutput
	return u.validate() == nil
}

func (c Connector) approvesInvoice(s *StreamSpec) bool {
	f := s.invoice()
	if f == nil {
		return c.FinalInvoice == nil
	}
	return c.Streaming && c.FinalInvoice != nil && *f == *c.FinalInvoice && c.MeterTest != nil && c.Usage == nil && c.Envelope == ""
}

func (c Connector) validateInvoice(p Protocol) error {
	if !c.approvesInvoice(p.Stream) {
		return errors.New("final_invoice requires matching streaming approval and a meter test")
	}
	if invoice := p.Stream.invoice(); invoice != nil {
		p.Usage.IncludedOutput = invoice.IncludedOutput
		return c.MeterTest.check(Exchange{Protocol: p})
	}
	return c.checkMeter(p.Usage)
}
