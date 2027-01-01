// Package protocol implements a closed vocabulary for JSON operations and
// finite SSE streams. It has no network access or settlement authority.
package protocol

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

const (
	MaxBody     = 2 << 20
	MaxResponse = 8 << 20
	MaxFrame    = 512 << 10
	MaxStream   = 32 << 20
	MaxFrames   = 16384
)

type Header struct {
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
}

type Protocol struct {
	Path      string       `json:"path"`
	Auth      Header       `json:"auth"`
	Request   RequestSpec  `json:"request"`
	Response  ResponseSpec `json:"response"`
	Stream    *StreamSpec  `json:"stream,omitempty"`
	Usage     UsageSpec    `json:"usage"`
	Discovery *Discovery   `json:"discovery,omitempty"`
}

type RequestSpec struct {
	Image  *ImageProfile `json:"single_image,omitempty"`
	Action *FixedAction  `json:"fixed_action,omitempty"`
	OptionConstraints
	Lookup       *LookupCommand    `json:"lookup,omitempty"`
	Continuation *Continuation     `json:"continuation,omitempty"`
	Catalog      *FunctionCatalog  `json:"function_catalog,omitempty"`
	Model        string            `json:"model"`
	Content      string            `json:"content"`
	ContentType  string            `json:"content_type"`
	Items        *TextItems        `json:"items,omitempty"`
	Limit        string            `json:"limit,omitempty"`
	LimitAlias   string            `json:"limit_alias,omitempty"`
	DefaultLimit int64             `json:"default_limit"`
	Stream       string            `json:"stream,omitempty"`
	Tools        string            `json:"tools,omitempty"`
	Options      map[string]string `json:"options,omitempty"`
	StreamFlag   *Flag             `json:"stream_flag,omitempty"`
}

// Flag allows exactly one host-supplied true flag inside a top-level object.
// The caller cannot supply arbitrary sibling values or override the flag.
type Flag struct {
	Field string `json:"field"`
	Key   string `json:"key"`
}

type ResponseSpec struct {
	Lookup          *LookupReferences `json:"lookup,omitempty"`
	ReferencePrefix string            `json:"reference_prefix,omitempty"`
	Functions       *FunctionItems    `json:"function_items,omitempty"`
	RecordFields    []string          `json:"record_fields,omitempty"`
	PublicSummary   *PublicSummary    `json:"public_summary,omitempty"`
	Tools           *ToolOutput       `json:"tools,omitempty"`
	Guards          []Guard           `json:"guards,omitempty"`
	Model           string            `json:"model"`
	Result          string            `json:"result"`
	Finish          string            `json:"finish"`
	Success         []string          `json:"success"`
}

type StreamSpec struct {
	Functions     *FunctionEvents `json:"function_events,omitempty"`
	SingleText    *SingleText     `json:"single_text,omitempty"`
	Order         *TextOrder      `json:"order,omitempty"`
	Interruptions *Interruptions  `json:"interruptions,omitempty"`
	Phases        *PhaseSpec      `json:"phases,omitempty"`
	Blocks        *BlockSpec      `json:"blocks,omitempty"`
	Marker        string          `json:"marker,omitempty"`
	Chunk         string          `json:"chunk,omitempty"`
	Tools         *ToolSpec       `json:"tools,omitempty"`

	EventField string   `json:"event_field,omitempty"`
	Events     []string `json:"events,omitempty"`
	Terminal   string   `json:"terminal,omitempty"`
	Envelope   string   `json:"envelope,omitempty"`
}

type ToolSpec struct {
	Items    string `json:"items"`
	Index    string `json:"index"`
	ID       string `json:"id"`
	Fragment string `json:"fragment"`
}

type UsageSpec struct {
	WriteDetail        *WriteDetail `json:"write_detail,omitempty"`
	RequireZeroWrite   optIn        `json:"require_zero_write,omitzero"`
	IncludedOutput     string       `json:"included_output,omitempty"`
	Calls              string       `json:"calls,omitempty"`
	SeparateCacheWrite bool         `json:"separate_cache_write,omitzero"`
	SummaryInput       string       `json:"summary_input,omitempty"`
	CacheWriteAlt      string       `json:"cache_write_alt,omitempty"`
	TotalOptional      bool         `json:"total_optional,omitzero"`
	CachedAlias        string       `json:"cached_alias,omitempty"`
	CacheWrite         string       `json:"cache_write,omitempty"`
	TotalExcludesCache bool         `json:"total_excludes_cache,omitzero"`
	Path               string       `json:"path"`
	Alternate          string       `json:"alternate,omitempty"`
	Unit               string       `json:"unit"`
	Mode               string       `json:"mode"`
	EventID            string       `json:"event_id,omitempty"`
	Input              string       `json:"input,omitempty"`
	Cached             string       `json:"cached,omitempty"`
	CacheIncluded      bool         `json:"cache_included"`
	Output             string       `json:"output,omitempty"`
	Total              string       `json:"total,omitempty"`
}

// Omission preserves the existing contract. A present flag must
// explicitly select the stricter contract.
type optIn bool

func (f *optIn) UnmarshalJSON(raw []byte) error {
	if string(raw) != "true" {
		return errors.New("optional capability must be true when present")
	}
	*f = true
	return nil
}

type Connector struct {
	WriteDetail     *WriteDetail     `json:"write_detail,omitempty"`
	ResultPart      string           `json:"result_part,omitempty"`
	ZeroWrite       string           `json:"zero_write,omitempty"`
	FinalInvoice    *FinalInvoice    `json:"final_invoice,omitempty"`
	Image           *ImageProfile    `json:"single_image,omitempty"`
	OrderedMetadata *OrderedMetadata `json:"ordered_metadata,omitempty"`
	ActionEvents    *ActionEvents    `json:"action_events,omitempty"`
	ActionModel     string           `json:"action_model,omitempty"`
	OptionConstraints
	ReturnedMessage   optIn             `json:"returned_message,omitzero"`
	ReturnedLimit     messageLimit      `json:"max_returned_messages,omitzero"`
	Lookup            bool              `json:"lookup,omitzero"`
	LookupContext     *LookupContext    `json:"lookup_context,omitempty"`
	Continuation      bool              `json:"continuation,omitzero"`
	HTTPSContinuation bool              `json:"https_continuation,omitzero"`
	ResponseReference bool              `json:"response_reference,omitzero"`
	FirstTextOn       string            `json:"first_text_on,omitempty"`
	PublicSummary     bool              `json:"public_summary,omitzero"`
	CallHistory       bool              `json:"call_history,omitzero"`
	AttemptHeader     string            `json:"attempt_header,omitempty"`
	Headers           map[string]string `json:"headers,omitempty"`
	SessionHeader     string            `json:"session_header,omitempty"`
	Rename            map[string]string `json:"rename,omitempty"`
	Usage             *UsageSpec        `json:"usage,omitempty"`
	MeterTest         *MeterTest        `json:"meter_test,omitempty"`
	Path              string            `json:"path"`
	Auth              *Header           `json:"auth,omitempty"`
	Envelope          string            `json:"envelope,omitempty"`
	ClosedEnvelope    optIn             `json:"closed_envelope,omitzero"`
	Decline           *Refusal          `json:"decline,omitempty"`
	Tools             bool              `json:"tools"`
	Streaming         bool              `json:"streaming"`
}

type Refusal struct {
	Status int    `json:"status"`
	Field  string `json:"field"`
	Equals string `json:"equals"`
}

var (
	pathPattern  = regexp.MustCompile(`^/[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*(?:/[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*)*$`)
	fieldPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)
)

// ValidPath accepts only a fixed, non-reserved path with no URL encoding.
func ValidPath(s string) bool {
	return len(s) <= 256 && pathPattern.MatchString(s) && !strings.HasPrefix(s, "/_legato") && s != "/livez" && s != "/readyz"
}

func selector(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) > 8 || parts[0] == "0" {
		return false
	}
	for _, p := range parts {
		if !fieldPattern.MatchString(p) && p != "0" {
			return false
		}
	}
	return true
}

func unique(names []string, accept func(string) bool) bool {
	for i, n := range names {
		if !accept(n) || slices.Contains(names[:i], n) {
			return false
		}
	}
	return true
}

func (h Header) valid() bool {
	return fieldPattern.MatchString(h.Name) &&
		!reserved(h.Name) && credentialHeader(h.Name) &&
		(h.Prefix == "" || h.Prefix == "Bearer ")
}

func (p Protocol) validateIngress() error {
	if !ValidPath(p.Path) || !p.Auth.valid() {
		return errors.New("invalid ingress path or credential header")
	}
	if p.Discovery != nil {
		if err := p.Discovery.validate(); err != nil {
			return err
		}
	}
	return p.Request.validate()
}

func (p Protocol) Validate() error {
	if !p.validWriteDetail() {
		return errors.New("write_detail requires a closed pair on separate phased text usage")
	}
	if bool(p.Usage.RequireZeroWrite) && !p.zeroWriteProfile() {
		return errors.New("require_zero_write needs closed ordered input, read, output, write and total counters")
	}
	if p.Request.Image != nil {
		return p.validateImage()
	}
	if p.Request.Action != nil {
		return p.validateAction()
	}
	return p.validateOperation()
}

func (p Protocol) validateOperation() error {
	if err := p.validateIngress(); err != nil {
		return err
	}
	r := p.Response
	if err := validateGuards(r.Guards); err != nil {
		return err
	}
	if !fieldPattern.MatchString(r.Model) || !unique([]string{r.Result, r.Finish, r.Model}, selector) ||
		len(r.Success) < 1 || len(r.Success) > 8 || !unique(r.Success, contract.ID) {
		return errors.New("invalid response model, result or completion condition")
	}
	if err := p.validateStream(); err != nil {
		return err
	}
	if p.Usage.IncludedOutput != "" && (p.Response.Functions == nil || p.Usage.SeparateCacheWrite) {
		return errors.New("included_output requires closed cumulative function usage without separate cache writes")
	}
	if err := p.Usage.validateIngress(); err != nil {
		return err
	}
	if err := p.validateSelectors(); err != nil {
		return err
	}
	if err := p.validateRecords(); err != nil {
		return err
	}
	return p.validateSummary()
}

func (p Protocol) validateStream() error {
	if (p.Stream != nil) != (p.Request.Stream != "") {
		return errors.New("streaming requires an input flag and an event contract")
	}
	if p.Stream != nil {
		if err := p.Stream.validate(); err != nil {
			return err
		}
		if text := p.Stream.SingleText; text != nil && !text.valid(p) {
			return errors.New("single_text requires one flat marker choice and distinct text fields")
		}
		if ord := p.Stream.Order; ord != nil && !ord.valid(p) {
			return errors.New("order requires a single named text lifecycle with distinct event fields")
		}
		if i := p.Stream.Interruptions; i != nil {
			if err := i.validate(p); err != nil {
				return err
			}
		}
		if err := p.validateFunctionEvents(); err != nil {
			return err
		}
		if err := p.validatePhases(); err != nil {
			return err
		}
	}
	return nil
}

func (r RequestSpec) validate() error {
	if r.Lookup != nil {
		return r.Lookup.validate(r)
	}
	return r.validateText()
}

func (r RequestSpec) validateText() error {
	if err := r.validateContent(); err != nil {
		return err
	}
	if r.DefaultLimit < 1 || r.DefaultLimit > meter.MaxCount {
		return errors.New("invalid default_limit")
	}
	fields := []string{r.Model, r.Content, r.Limit}
	for _, field := range []string{r.Stream, r.Tools, r.LimitAlias} {
		if field != "" {
			fields = append(fields, field)
		}
	}
	if r.StreamFlag != nil {
		if r.Stream == "" || !fieldPattern.MatchString(r.StreamFlag.Key) {
			return errors.New("invalid stream_flag")
		}
		fields = append(fields, r.StreamFlag.Field)
	}
	if r.Catalog != nil && (r.Tools == "" || !r.Catalog.valid()) {
		return errors.New("function_catalog requires tools, distinct fields and closed text signatures")
	}
	if err := r.validateOptions(); err != nil {
		return err
	}
	fields = append(fields, r.optionNames()...)
	if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
		return errors.New("invalid or overlapping request fields")
	}
	return nil
}

func (s StreamSpec) validate() error {
	if s.Marker != "" {
		if len(s.Marker) > 64 || strings.ContainsAny(s.Marker, "\x00\r\n") || !selector(s.Chunk) ||
			s.EventField != "" || len(s.Events) > 0 || s.Terminal != "" || s.Envelope != "" {
			return errors.New("invalid marker stream")
		}
		if t := s.Tools; t != nil && (!selector(t.Items) || !unique([]string{t.Index, t.ID, t.Fragment}, selector)) {
			return errors.New("invalid tool fragments")
		}
		return nil
	}
	return s.validateEvents()
}

func (s StreamSpec) validateEvents() error {
	if !fieldPattern.MatchString(s.EventField) || !fieldPattern.MatchString(s.Envelope) ||
		!contract.ID(s.Terminal) || len(s.Events) == 0 || len(s.Events) > 64 || !unique(s.Events, contract.ID) ||
		slices.Contains(s.Events, s.Terminal) || s.Chunk != "" || s.Tools != nil {
		return errors.New("invalid named events or terminal envelope")
	}
	return nil
}

func (u UsageSpec) validateIngress() error {
	if u.Unit == "call" {
		if u != (UsageSpec{Unit: "call", Mode: "cumulative", Path: u.Path, Calls: u.Calls}) || !fieldPattern.MatchString(u.Path) || !fieldPattern.MatchString(u.Calls) {
			return errors.New("call usage requires one flat cumulative count")
		}
		return nil
	}
	if u.SummaryInput != "" {
		return errors.New("summary_input is a connector-only observation rule")
	}
	return u.validate()
}

func (u UsageSpec) validate() error {
	if u.Calls != "" || u.Unit != "tokens" || (u.Mode != "cumulative" && u.Mode != "delta") {
		return errors.New("unsupported usage unit or mode")
	}
	if u.Mode == "delta" && !selector(u.EventID) || u.Mode == "cumulative" && u.EventID != "" {
		return errors.New("only delta events require an event_id selector")
	}
	if u.TotalOptional && u.Total == "" {
		return errors.New("total_optional requires a total selector")
	}
	if !selector(u.Path) || u.Alternate != "" && (!selector(u.Alternate) || u.Alternate == u.Path) {
		return errors.New("invalid usage location")
	}
	return u.validateQuantities()
}

func (u UsageSpec) validateQuantities() error {
	if u.SeparateCacheWrite {
		// A single disjoint price cannot account for write tiers or an
		// unspecified overlap with ordinary input. Keep this shape closed.
		if u.CacheIncluded || u.CachedAlias != "" || u.CacheWriteAlt != "" || u.TotalExcludesCache || u.TotalOptional || u.SummaryInput != "" {
			return errors.New("separate_cache_write requires disjoint counters without aliases or summaries")
		}
		fields := []string{u.Input, u.Cached, u.CacheWrite, u.Output}
		if u.Total != "" {
			fields = append(fields, u.Total)
		}
		if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
			return errors.New("separate_cache_write requires distinct flat input, cached, cache_write, output and optional total fields")
		}
		return nil
	}
	if u.IncludedOutput != "" {
		for _, path := range u.countPaths() {
			if !consistentNames(path, u.IncludedOutput) {
				return errors.New("included_output conflicts with a shared counter field")
			}
		}
	}
	return u.validateReadCounters()
}

func (u UsageSpec) validateReadCounters() error {
	fields := []string{u.Input, u.Output}
	for _, field := range []string{u.Cached, u.Total, u.CachedAlias, u.CacheWrite, u.CacheWriteAlt, u.IncludedOutput} {
		if field != "" {
			fields = append(fields, field)
		}
	}
	if (u.CachedAlias != "" || u.TotalExcludesCache) && u.Cached == "" {
		return errors.New("cache selector required")
	}
	if u.TotalExcludesCache && (u.CacheIncluded || u.Total == "") {
		return errors.New("total_excludes_cache requires exclusive input and a total selector")
	}
	if !unique(fields, selector) || !disjoint(fields) || u.CacheIncluded && u.Cached == "" {
		return errors.New("ambiguous usage quantities")
	}
	return nil
}

func (r Refusal) valid() bool {
	if !slices.Contains([]int{409, 429, 503}, r.Status) || !contract.ID(r.Equals) {
		return false
	}
	parts := strings.Split(r.Field, ".")
	if len(parts) > 8 {
		return false
	}
	for _, part := range parts {
		if !fieldPattern.MatchString(part) {
			return false
		}
	}
	return true
}

func (c Connector) Validate(p Protocol) error {
	if !c.approvesWriteDetail(p.Usage) {
		return errors.New("write_detail requires identical direct streaming approval and a positive meter test")
	}
	if !c.approvesZeroWrite(p.Usage) {
		return errors.New("zero_write requires a matching protocol selector and a direct streaming meter test")
	}
	if c.Image != nil || p.Request.Image != nil {
		return c.validateImage(p)
	}
	if !c.approvesMetadata(p.Stream) {
		return errors.New("ordered metadata requires matching streaming approval and a meter test")
	}
	if p.Request.Action != nil || c.ActionModel != "" || c.ActionEvents != nil {
		return c.validateAction(p)
	}
	return c.validateMapped(p)
}

func (c Connector) validateMapped(p Protocol) error {
	if !ValidPath(c.Path) {
		return errors.New("connector path must be fixed, without a query, fragment or traversal")
	}
	if err := c.checkHeaders(); err != nil {
		return err
	}
	if err := c.checkMapping(p.Request); err != nil {
		return err
	}
	if (c.Envelope != "" || bool(c.ClosedEnvelope)) && !fieldPattern.MatchString(c.Envelope) {
		return errors.New("invalid connector envelope")
	}
	if err := c.checkCapabilities(p); err != nil {
		return err
	}
	if c.Decline != nil && !c.Decline.valid() {
		return errors.New("a decline requires an error status and exact rejection code")
	}
	return c.validateMetering(p)
}

func (c Connector) validateMetering(p Protocol) error {
	if p.Response.Functions != nil && (c.Usage != nil || c.Envelope != "") {
		return errors.New("function_items requires direct framing with exact protocol usage")
	}
	if !c.approvesFirstText(p.Stream) {
		return errors.New("first_text_on requires matching streaming approval")
	}
	if p.Stream != nil && (p.Stream.Interruptions != nil || p.Stream.SingleText != nil) && (c.Envelope != "" || c.Usage != nil) {
		return errors.New("interruptions and single_text require direct framing and exact protocol usage")
	}
	if p.Usage.Unit == "call" {
		if c.Envelope != "" || c.Decline != nil || c.MeterTest == nil || c.Usage != nil {
			return errors.New("call requires a meter_test without envelope, decline or usage override")
		}
	}
	return c.validateInvoice(p)
}

func (c Connector) checkCapabilities(p Protocol) error {
	if !c.acceptsReturnedMessage(p.Request) {
		return errors.New("returned messages require matching approval and direct transport")
	}
	if !c.acceptsLookup(p.Request) {
		return errors.New("lookup requires matching command and context approval without renames")
	}
	if !c.acceptsContinuation(p.Request) {
		return errors.New("continuation requires matching direct, isolated text transport")
	}
	if c.ResponseReference != (p.Response.ReferencePrefix != "") {
		return errors.New("response references require explicit matching approval")
	}
	if c.PublicSummary != (p.Response.summaryGate() != nil) || c.PublicSummary && (c.Usage != nil || c.Envelope != "") {
		return errors.New("public summary requires exact connector approval without envelope or meter overrides")
	}
	if !c.approves(p.Request.OptionConstraints) || c.FunctionMode != nil && !c.Tools {
		return errors.New("connector must approve matching option constraints and any required function grant")
	}
	return c.checkToolGrants(p)
}

func (c Connector) checkToolGrants(p Protocol) error {
	if c.ResultPart != "" && (!c.CallHistory || c.ResultPart != p.Request.resultPart()) {
		return errors.New("result_part requires the matching text kind and call history grant")
	}
	if !c.paired(p.Request) {
		return errors.New("a joint function profile requires paired tools and call_history permissions")
	}
	if c.CallHistory && !p.Request.HasCallHistory() {
		return errors.New("call history requires an input contract")
	}
	if c.Streaming && p.Stream == nil || c.Tools && p.Request.Tools == "" {
		return errors.New("unsupported connector capability")
	}
	if c.Streaming && c.Tools && p.Stream.Tools == nil && p.Stream.Functions == nil {
		return errors.New("missing stream tool fragment contract")
	}
	return nil
}
