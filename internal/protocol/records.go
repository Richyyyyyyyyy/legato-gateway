package protocol

import (
	"errors"
	"strings"
)

// The result limit counts records. It never sets the number of billed calls.
const (
	MaxRecords    = 64
	MaxQueryBytes = 16384
)

func (p Protocol) validateRecords() error {
	if p.Request.Lookup != nil || p.Response.Lookup != nil {
		return p.validateLookup()
	}
	r := p.Response
	if p.Usage.Unit != "call" {
		if len(r.RecordFields) != 0 {
			return errors.New("record_fields requires call usage")
		}
		return nil
	}
	if !p.Request.recordInput() {
		return errors.New("call requests require bounded text and a record limit")
	}
	keys := []string{r.Model, r.Finish, r.Result, p.Usage.Path}
	if r.Tools != nil || r.PublicSummary != nil || !unique(keys, fieldPattern.MatchString) || !disjoint(keys) ||
		len(r.RecordFields) < 1 || len(r.RecordFields) > 8 || !unique(r.RecordFields, fieldPattern.MatchString) || !disjoint(r.RecordFields) {
		return errors.New("call responses require a closed array of text records")
	}
	return nil
}

func (s RequestSpec) recordInput() bool {
	return s.ContentType == "text" && s.LimitAlias == "" && s.Tools == "" && s.Stream == "" && len(s.optionNames()) == 0 && s.DefaultLimit <= MaxRecords
}

func (x Exchange) validRecords(o object) bool {
	if x.Protocol.Response.Lookup != nil {
		return x.validLookup(o)
	}
	r := x.Protocol.Response
	for name := range o {
		switch name {
		case r.Model, r.Finish, r.Result, x.Protocol.Usage.Path:
		default:
			return false
		}
	}
	if x.recordLimit < 1 || x.recordLimit > MaxRecords {
		return false
	}
	return objectArray(o[r.Result], int(x.recordLimit), true, func(item object) bool {
		if len(item) != len(r.RecordFields) {
			return false
		}
		for _, name := range r.RecordFields {
			value := stringValue(item[name])
			if len(value) > 16384 || strings.TrimSpace(value) == "" {
				return false
			}
		}
		return true
	})
}
