// Package protocol implements a closed vocabulary for JSON operations and
// finite SSE streams. It has no network access or settlement authority.
package protocol

import (
	"errors"
	"fmt"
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
	Path     string       `json:"path"`
	Auth     Header       `json:"auth"`
	Request  RequestSpec  `json:"request"`
	Response ResponseSpec `json:"response"`
	Stream   *StreamSpec  `json:"stream,omitempty"`
	Usage    UsageSpec    `json:"usage"`
}

type RequestSpec struct {
	Model        string            `json:"model"`
	Content      string            `json:"content"`
	ContentType  string            `json:"content_type"`
	Limit        string            `json:"limit"`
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
	Model   string   `json:"model"`
	Result  string   `json:"result"`
	Finish  string   `json:"finish"`
	Success []string `json:"success"`
}

type StreamSpec struct {
	Marker string    `json:"marker,omitempty"`
	Chunk  string    `json:"chunk,omitempty"`
	Tools  *ToolSpec `json:"tools,omitempty"`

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
	Path          string `json:"path"`
	Alternate     string `json:"alternate,omitempty"`
	Unit          string `json:"unit"`
	Mode          string `json:"mode"`
	EventID       string `json:"event_id,omitempty"`
	Input         string `json:"input"`
	Cached        string `json:"cached,omitempty"`
	CacheIncluded bool   `json:"cache_included"`
	Output        string `json:"output"`
	Total         string `json:"total,omitempty"`
}

type Connector struct {
	Path      string   `json:"path"`
	Auth      *Header  `json:"auth,omitempty"`
	Envelope  string   `json:"envelope,omitempty"`
	Decline   *Refusal `json:"decline,omitempty"`
	Tools     bool     `json:"tools"`
	Streaming bool     `json:"streaming"`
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

func pathOK(s string) bool {
	return len(s) <= 256 && pathPattern.MatchString(s) && !strings.HasPrefix(s, "/_legato") && s != "/livez" && s != "/readyz"
}

func selector(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) > 8 {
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
		(strings.EqualFold(h.Name, "Authorization") || strings.HasPrefix(strings.ToLower(h.Name), "x-api-")) &&
		(h.Prefix == "" || h.Prefix == "Bearer ")
}

func (p Protocol) Validate() error {
	if !pathOK(p.Path) || !p.Auth.valid() {
		return errors.New("invalid ingress path or credential header")
	}
	if err := p.Request.validate(); err != nil {
		return err
	}
	r := p.Response
	if !fieldPattern.MatchString(r.Model) || !unique([]string{r.Result, r.Finish, r.Model}, selector) ||
		len(r.Success) < 1 || len(r.Success) > 8 || !unique(r.Success, contract.ID) {
		return errors.New("invalid response model, result or completion condition")
	}
	if (p.Stream != nil) != (p.Request.Stream != "") {
		return errors.New("streaming requires an input flag and an event contract")
	}
	if p.Stream != nil {
		if err := p.Stream.validate(); err != nil {
			return err
		}
	}
	return p.Usage.validate()
}

func (r RequestSpec) validate() error {
	if r.ContentType != "array" && r.ContentType != "text" {
		return errors.New("content_type must be array or text")
	}
	if r.DefaultLimit < 1 || r.DefaultLimit > meter.MaxCount {
		return errors.New("invalid default_limit")
	}
	fields := []string{r.Model, r.Content, r.Limit}
	if r.Stream != "" {
		fields = append(fields, r.Stream)
	}
	if r.Tools != "" {
		fields = append(fields, r.Tools)
	}
	if r.StreamFlag != nil {
		if r.Stream == "" || !fieldPattern.MatchString(r.StreamFlag.Key) {
			return errors.New("invalid stream_flag")
		}
		fields = append(fields, r.StreamFlag.Field)
	}
	if len(r.Options) > 16 {
		return errors.New("too many optional fields")
	}
	for name, kind := range r.Options {
		switch kind {
		case "text", "boolean", "number", "probability":
		default:
			return fmt.Errorf("field %s: unsupported option type", name)
		}
		fields = append(fields, name)
	}
	if !unique(fields, fieldPattern.MatchString) {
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

func (u UsageSpec) validate() error {
	if u.Unit != "tokens" || (u.Mode != "cumulative" && u.Mode != "delta") {
		return errors.New("unsupported usage unit or mode")
	}
	if u.Mode == "delta" && !selector(u.EventID) || u.Mode == "cumulative" && u.EventID != "" {
		return errors.New("only delta events require an event_id selector")
	}
	if !selector(u.Path) || u.Alternate != "" && (!selector(u.Alternate) || u.Alternate == u.Path) {
		return errors.New("invalid usage location")
	}
	return u.validateQuantities()
}

func (u UsageSpec) validateQuantities() error {
	fields := []string{u.Input, u.Output}
	if u.Cached != "" {
		fields = append(fields, u.Cached)
	}
	if u.Total != "" {
		fields = append(fields, u.Total)
	}
	if !unique(fields, selector) || u.CacheIncluded && u.Cached == "" {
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
	if !pathOK(c.Path) || c.Auth != nil && !c.Auth.valid() {
		return errors.New("invalid connector path or credential header")
	}
	if c.Envelope != "" && !fieldPattern.MatchString(c.Envelope) {
		return errors.New("invalid connector envelope")
	}
	if c.Streaming && p.Stream == nil || c.Tools && p.Request.Tools == "" {
		return errors.New("unsupported connector capability")
	}
	if c.Streaming && c.Tools && p.Stream.Tools == nil {
		return errors.New("missing stream tool fragment contract")
	}
	if c.Decline != nil && !c.Decline.valid() {
		return errors.New("a decline requires an error status and exact rejection code")
	}
	return nil
}
