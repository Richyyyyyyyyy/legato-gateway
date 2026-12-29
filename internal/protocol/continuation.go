package protocol

import (
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// Continuation permits one previous response ID on explicitly stored text
// requests. The package owns the names. The journal owns the routing proof.
type Continuation struct {
	Previous string `json:"previous"`
	Store    string `json:"store"`
	Prefix   string `json:"prefix"`
	Seconds  int    `json:"seconds"`
}

func (c Continuation) valid(p Protocol) bool {
	r, s := p.Request, p.Stream
	flag := r.FixedFlags[c.Store]
	return c.Prefix == p.Response.ReferencePrefix && c.Seconds > 0 && c.Seconds <= 3600 &&
		flag != nil && *flag && len(r.optionNames()) == 2 && r.ContentType == "text" && r.Tools == "" &&
		p.Response.Functions == nil && p.Response.PublicSummary == nil &&
		s != nil && s.Order != nil && s.Interruptions != nil
}

func (c Connector) acceptsContinuation(r RequestSpec) bool {
	if r.Continuation == nil {
		return !c.Continuation && !c.HTTPSContinuation
	}
	return c.Continuation && c.ResponseReference && c.SessionHeader == "" && (c.Auth != nil) == c.HTTPSContinuation &&
		c.Decline == nil && len(c.Rename) == 0 && c.AttemptHeader == "" && len(c.Headers) == 0
}

func (c *Continuation) identify(in *Input) bool {
	if c == nil {
		return true
	}
	if in.body[c.Store].Kind() != 't' {
		return false
	}
	raw := in.body[c.Previous]
	if raw == nil {
		return true
	}
	id := stringValue(raw)
	if !contract.ID(id) || !strings.HasPrefix(id, c.Prefix) || len(id) <= len(c.Prefix) {
		return false
	}
	in.parent = referenceDigest(id)
	return true
}

func (in Input) HasParent() bool        { return in.parent != ([32]byte{}) }
func (in Input) ParentDigest() [32]byte { return in.parent }

func (p Protocol) responseDigest(o object) [32]byte {
	if p.Response.ReferencePrefix == "" {
		return [32]byte{}
	}
	if p.Request.Continuation != nil {
		return referenceDigest(stringValue(o[p.Stream.Interruptions.ID]))
	}
	return referenceDigest(stringValue(o[p.Response.Functions.ID]))
}

// Buffered and streamed replies must close the same single text shape.
// Order and interruption declarations already bind the identity fields.
func (p Protocol) validStoredReply(o object) bool {
	i, a, r, u := p.Stream.Interruptions, p.Stream.Order, p.Response, p.Usage
	id := stringValue(o[i.ID])
	if !i.validBody(o, r, u.Path) || !r.validResponseID(id) || hasValue(o[i.Problem]) || hasValue(o[i.Details]) {
		return false
	}
	if hasValue(o[u.Path]) && !closedCounts(o[u.Path], u.countPaths(), "") {
		return false
	}
	answer := FunctionItems{Speaker: ItemTag{Field: a.Role, Value: a.Speaker}, Answer: i.Answer, Text: i.Text, PartList: a.PartList, TextList: a.TextList}
	return validObjects(o[r.Result], 1, func(item object) bool {
		itemID := stringValue(item[i.ID])
		return contract.ID(itemID) && itemID != id && stringValue(item[i.Kind]) == i.Answer.Item &&
			stringValue(item[r.Finish]) == r.Success[0] && answer.answer(item, i.Kind)
	})
}
