package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

type Exchange struct {
	writeApproved           bool
	imageApproved           bool
	metadataApproved        bool
	invoiceApproved         bool
	actionEvents            bool
	liveFunctions, previous map[string]bool
	firstTextOn             string
	closedEnvelope          bool
	recordLimit             int64
	lookupAllowed           bool
	allowSummary            bool
	AllowTools              bool
	Source                  *UsageSpec
	Protocol                Protocol
	Envelope                string
	Native                  string
	Public                  string
}

// Exchange creates an output contract for one physical attempt. A shared
// protocol cannot grant a connector or a caller extra capabilities.
func (p Protocol) Exchange(c Connector, in Input, native string) Exchange {
	gate := p.Response.summaryGate()
	return Exchange{
		writeApproved:    c.approvesZeroWrite(p.Usage) && c.approvesWriteDetail(p.Usage),
		imageApproved:    c.acceptsImage(p.Request, in),
		metadataApproved: c.approvesMetadata(p.Stream),
		invoiceApproved:  c.approvesInvoice(p.Stream),
		actionEvents:     p.Request.Action != nil && in.Streaming && c.ActionModel == native && c.acceptsActionEvents(p.Request.Action),
		liveFunctions:    in.functions, previous: in.previous,
		recordLimit: in.Limit, lookupAllowed: c.Lookup && c.acceptsLookup(p.Request),
		allowSummary: c.PublicSummary && gate != nil && gate.allows(in.body.get(gate.Path)),
		Protocol:     p, Source: c.Usage, firstTextOn: c.FirstTextOn, Envelope: c.Envelope, closedEnvelope: bool(c.ClosedEnvelope),
		Native: native, Public: in.Model, AllowTools: in.Tools && c.Tools && c.paired(p.Request),
	}
}

// Check the paired grant before unwrapping a connector response. Named
// event envelopes and content blocks have their own validation.
func (x Exchange) payload(o object) (object, error) {
	if x.Protocol.Usage.requiresInvoice() && !x.writeApproved {
		return nil, ErrInvalid
	}
	if x.closedEnvelope && (x.Envelope == "" || len(o) != 1) {
		return nil, ErrInvalid
	}
	return o.unwrap(x.Envelope)
}

func (x Exchange) Response(raw []byte) (Result, error) {
	if x.Protocol.Request.Image != nil {
		return x.imageReply(raw)
	}
	if x.Protocol.Request.Action != nil {
		return x.actionReply(raw)
	}
	o, err := parseObject(raw)
	if err != nil {
		return Result{}, err
	}
	o, err = x.payload(o)
	if err != nil || !x.Protocol.accepts(o) || !x.validMeterFields(o) || !x.complete(o) {
		return Result{}, ErrInvalid
	}
	counter := x.source().counter()
	observed := x.observe(o, counter)
	// A lookup answer is withheld unless this exact reply proves one call.
	// The original records profile keeps its missing/conflict behavior.
	if refs := x.Protocol.Response.Lookup; refs != nil {
		e := counter.Evidence()
		if e.State != meter.Verified || !e.Units.SingleCall() {
			return Result{}, ErrInvalid
		}
		if refs.ProjectAnswer {
			body, err := encode(x.Protocol.Response.lookupAnswer(o))
			if err != nil {
				return Result{}, err
			}
			return Result{final: body, Evidence: e, requireVerified: true}, nil
		}
	}
	body, err := encode(o)
	if err != nil {
		return Result{}, err
	}
	result := Result{final: body, Evidence: counter.Evidence(), requireVerified: x.Protocol.Usage.requiresInvoice()}
	result.reference = x.Protocol.responseDigest(o)
	if observed {
		result.track(x.Protocol.Usage, 0, len(body))
	}
	return result, nil
}

func (x Exchange) complete(o object) bool {
	r := x.Protocol.Response
	if x.Protocol.Request.Continuation != nil && !x.Protocol.validStoredReply(o) {
		return false
	}
	if x.Protocol.Usage.Unit == "call" && !x.validRecords(o) {
		return false
	}
	if r.PublicSummary != nil && !x.closedResult(o) {
		return false
	}
	if !o.oneResult(r.Result, r.Finish) || !x.validToolResult(o) {
		return false
	}
	result := o.get(r.Result)
	if result == nil || result.Kind() == 'n' || !slices.Contains(r.Success, stringValue(o.get(r.Finish))) {
		return false
	}
	if stream := x.Protocol.Stream; stream != nil && stream.Blocks != nil && !stream.Blocks.validResult(result) {
		return false
	}
	return x.model(o, true)
}

func (x Exchange) model(o object, required bool) bool {
	key := x.Protocol.Response.Model
	raw, exact := o.exactField(key)
	if !exact {
		return false
	}
	if raw == nil {
		return !required
	}
	if stringValue(raw) != x.Native {
		return false
	}
	return o.set(key, x.Public) == nil
}

func (s UsageSpec) counter() *meter.Counter {
	return meter.New(s.CacheIncluded, s.Mode == "delta")
}

func (s UsageSpec) observe(o object, c *meter.Counter) bool {
	var found bool
	var previous meter.Units
	for _, field := range []string{s.Path, s.Alternate} {
		if field == "" {
			continue
		}
		raw := o.get(field)
		if raw == nil || raw.Kind() == 'n' {
			continue
		}
		u, ok := s.extract(raw)
		if !ok || found && previous != u {
			c.Reject()
			return true
		}
		found = true
		previous = u
	}
	if found {
		c.Observe(previous, stringValue(o.get(s.EventID)))
	}
	return found
}

func (s UsageSpec) extract(raw jsontext.Value) (meter.Units, bool) {
	var o object
	var u meter.Units
	if raw.Kind() != '{' || json.Unmarshal(raw, &o) != nil {
		return u, false
	}
	if s.Unit == "call" {
		return meter.Units{Calls: 1}, len(o) == 1 && string(o[s.Calls]) == "1"
	}
	if !quantity(o.get(s.Input), &u.Input) || !quantity(o.get(s.Output), &u.Output) {
		return u, false
	}
	if !s.validIncludedOutput(o, u.Output) || !s.readCache(o, &u) {
		return u, false
	}
	if !s.validTotal(o, u) {
		return meter.Units{}, false
	}
	return u, true
}

func (s UsageSpec) validTotal(o object, u meter.Units) bool {
	if s.Total != "" && (!s.TotalOptional || o.measurement(s.Total) != nil) {
		var total int64
		expected := u.Input + u.Output + u.CacheWrite
		if !s.CacheIncluded && !s.TotalExcludesCache {
			expected += u.Cached
		}
		if !quantity(o.measurement(s.Total), &total) || total != expected {
			return false
		}
	}
	return true
}

// A reported subset is already in output. Check it for plausibility
// without adding a second billable dimension.
func (s UsageSpec) validIncludedOutput(o object, output int64) bool {
	if s.IncludedOutput == "" {
		return true
	}
	raw := o.measurement(s.IncludedOutput)
	if raw == nil {
		return true
	}
	var n int64
	return quantity(raw, &n) && n <= output
}

func quantity(v jsontext.Value, out *int64) bool {
	return v.Kind() == '0' && json.Unmarshal(v, out) == nil && *out >= 0 && *out <= 3*meter.MaxCount
}
