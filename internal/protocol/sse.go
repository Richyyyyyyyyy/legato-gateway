package protocol

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"slices"
	"unicode/utf8"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

var ErrIncomplete = errors.New("stream ended without terminal evidence")

type frame struct {
	early    []byte
	name     string
	data     []byte
	observed bool
}

func (f frame) appendTo(dst []byte) ([]byte, int) {
	dst = slices.Grow(dst, len(f.name)+len(f.data)+len("event: \ndata: \n\n"))
	if f.name != "" {
		dst = append(dst, "event: "...)
		dst = append(dst, f.name...)
		dst = append(dst, '\n')
	}
	dst = append(dst, "data: "...)
	start := len(dst)
	dst = append(dst, f.data...)
	return append(dst, '\n', '\n'), start
}

func (r *Result) hold(f frame, u UsageSpec) error {
	var start int
	r.final, start = f.appendTo(r.final)
	if len(r.final) > 2*MaxFrame {
		return contract.ErrLimit
	}
	if f.observed {
		r.track(u, start, len(f.data))
	}
	return nil
}

// Cumulative progress has no independent meaning as an invoice. Delta
// events and phased openings carry information the client needs to keep.
func (f frame) progress(u UsageSpec) []byte {
	if f.observed && u.Mode == "cumulative" {
		paths := usagePaths{u.Path, u.Alternate}
		f.data = withoutUsage(f.data, paths.locations(nil, f.data, 0))
	}
	wire, _ := f.appendTo(nil)
	return wire
}

// readFrame joins physical lines before JSON decoding, so UTF-8 and event
// boundaries need not align with reads from the network.
func readFrame(r *bufio.Scanner) (frame, error) {
	var f frame
	size := 0
	for r.Scan() {
		line := r.Bytes()
		size += len(line) + 1
		if size > MaxFrame {
			return f, contract.ErrLimit
		}
		if len(line) == 0 {
			return f, nil
		}
		if !utf8.Valid(line) || bytes.IndexByte(line, '\r') >= 0 {
			return f, ErrInvalid
		}
		if line[0] == ':' {
			continue
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(field) {
		case "event":
			if f.name != "" || !contract.ID(string(value)) {
				return f, ErrInvalid
			}
			f.name = string(value)
		case "data":
			if f.data != nil {
				f.data = append(f.data, '\n')
			}
			f.data = append(f.data, value...)
		default:
			return f, ErrInvalid
		}
	}
	if err := r.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return f, contract.ErrLimit
		}
		return f, err
	}
	return f, ErrIncomplete
}

type streamState struct {
	action      *actionProgress
	prefix      *summaryStream
	invocations *invocationStream
	single      singleTextState
	order       textOrderState
	phase       blockState
	Exchange
	spec       StreamSpec
	counter    *meter.Counter
	tools      calls
	finished   bool
	finalUsage bool
}

// Stream emits only irreversible content. The caller must commit the returned
// result before calling Final, which includes any early success indicator.
func (x Exchange) Stream(src io.Reader, emit func([]byte) error) (Result, error) {
	s := streamState{Exchange: x, counter: x.source().counter()}
	var result Result
	if x.actionEvents && x.Protocol.Request.ActionQuery() != "" {
		s.action = new(actionProgress)
		result.requireVerified = true
	} else if x.Protocol.Stream != nil {
		s.spec = *x.Protocol.Stream
		if !s.bindInvoice(&result) {
			return Result{}, ErrInvalid
		}
	} else {
		return Result{}, ErrInvalid
	}
	r := bufio.NewScanner(io.LimitReader(src, MaxStream))
	r.Buffer(make([]byte, 8192), MaxFrame+1)
	for range MaxFrames {
		f, err := readFrame(r)
		if err != nil {
			return Result{}, err
		}
		if len(f.data) == 0 && f.name == "" {
			continue
		}
		terminal, err := s.consume(&f)
		if err != nil {
			return Result{}, err
		}
		if err = s.deliver(f, terminal, &result, emit); err != nil {
			return Result{}, err
		}
		if terminal {
			if !s.tools.complete() {
				return Result{}, ErrIncomplete
			}
			result.Evidence = s.evidence()
			if s.Protocol.Response.ReferencePrefix != "" {
				result.reference = referenceDigest(s.order.response)
			}
			return result, nil
		}
	}
	return Result{}, contract.ErrLimit
}

// Bind on the stream's private copy. Buffered responses keep the original
// counter selectors, even on a connector that serves both formats.
func (s *streamState) bindInvoice(result *Result) bool {
	result.requireVerified = s.Protocol.Usage.requiresInvoice()
	if result.requireVerified && !s.writeApproved {
		return false
	}
	if f := s.spec.invoice(); f != nil {
		if !s.invoiceApproved {
			return false
		}
		s.Protocol.Usage.IncludedOutput = f.IncludedOutput
		result.requireVerified = true
	}
	if s.spec.metadata() != nil {
		if !s.metadataApproved {
			return false
		}
		result.requireVerified = true
	}
	return true
}

func (s *streamState) deliver(f frame, terminal bool, result *Result, emit func([]byte) error) error {
	if !terminal && !s.finished && s.invocations == nil && s.prefix == nil {
		return emit(f.progress(s.Protocol.Usage))
	}
	if err := result.hold(f, s.Protocol.Usage); err != nil {
		return err
	}
	if f.early != nil {
		return emit(f.early)
	}
	return nil
}

func (s *streamState) evidence() meter.Evidence {
	e := s.counter.Evidence()
	// A progress sample is not a cumulative invoice. The final observation
	// must accompany the content end or arrive in the approved tail.
	if s.Protocol.Usage.Mode == "cumulative" && !s.finalUsage && e.State == meter.Verified {
		return meter.Evidence{State: meter.Missing}
	}
	return e
}

func (s *streamState) consume(f *frame) (bool, error) {
	if s.action != nil {
		return s.action.consume(s, f)
	}
	if s.spec.Marker != "" && string(f.data) == s.spec.Marker {
		if f.name != "" || !s.finished {
			return false, ErrIncomplete
		}
		return true, nil
	}
	o, err := parseObject(f.data)
	if err != nil {
		return false, err
	}
	o, err = s.payload(o)
	if err != nil {
		return false, err
	}
	if err := s.checkLifecycle(f.name, o); err != nil {
		return false, err
	}
	if !s.Protocol.accepts(o) || !s.validMeterFields(o) || !s.spec.exactEvent(o) {
		return false, ErrInvalid
	}
	priorRole := s.single.roleOnly
	var terminal bool
	if s.spec.Phases != nil {
		terminal, err = s.phasedEvent(f.name, o)
		f.observed = s.finalUsage && !terminal
	} else {
		terminal, err = s.observeEvent(f, o)
	}
	if err != nil {
		return false, err
	}
	return terminal, s.encodeFrame(o, f, priorRole)
}

func (spec StreamSpec) exactEvent(o object) bool {
	if spec.Marker != "" {
		return true
	}
	_, kind := o.exactField(spec.EventField)
	_, envelope := o.exactField(spec.Envelope)
	return kind && envelope
}

func (s *streamState) observeEvent(f *frame, o object) (bool, error) {
	if summary := s.Protocol.Response.PublicSummary; summary != nil && !summary.frame(s.spec, o) {
		return false, ErrInvalid
	}
	f.observed = s.observe(o, s.counter)
	var terminal bool
	var err error
	if s.spec.Marker != "" {
		if !o.oneResult(s.spec.Chunk, s.Protocol.Response.Finish) {
			return false, ErrInvalid
		}
		err = s.chunk(f.name, o, f.observed)
	} else {
		terminal, err = s.event(f, o)
	}
	if err != nil {
		return false, err
	}
	if f.observed && (terminal || s.finished) {
		s.finalUsage = true
	}
	return terminal, nil
}

func (s *streamState) chunk(name string, o object, observed bool) error {
	if name != "" || !s.validChunk(o, observed) || !s.model(o, false) {
		return ErrInvalid
	}
	var cursor pathCursor
	finish := o.getWith(s.Protocol.Response.Finish, &cursor)
	if err := s.checkToolFrame(o, &cursor, finish); err != nil {
		return err
	}
	chunk := o.getWith(s.spec.Chunk, &cursor)
	if chunk == nil {
		if !observed || finish != nil {
			return ErrInvalid
		}
		return nil
	}
	if s.finished || chunk.Kind() != '{' {
		return ErrInvalid
	}
	if finish != nil && finish.Kind() != 'n' {
		if !slices.Contains(s.Protocol.Response.Success, stringValue(finish)) {
			return ErrInvalid
		}
		s.finished = true
	}
	return nil
}

func (s *streamState) terminalStatus(body object) bool {
	status := stringValue(body.get(s.Protocol.Response.Finish))
	i := s.spec.Interruptions
	return slices.Contains(s.Protocol.Response.Success, status) || i != nil &&
		(status == i.Failure.Status || status == i.Cancel.Status || status == i.Partial.Status)
}

// In a named interruption profile the outcome belongs exclusively to the
// response object. A second status at event level is ambiguous, even null.
func (s *streamState) validEventName(o object, name, kind string) bool {
	if kind == "" || name != "" && name != kind {
		return false
	}
	if s.spec.Interruptions == nil {
		return true
	}
	value, exact := o.exactField(s.Protocol.Response.Finish)
	return exact && value == nil
}

func (s *streamState) event(f *frame, o object) (bool, error) {
	kind := stringValue(o[s.spec.EventField])
	if !s.validEventName(o, f.name, kind) {
		return false, ErrInvalid
	}
	terminal := kind == s.spec.Terminal
	if !terminal && !slices.Contains(s.spec.Events, kind) && !s.spec.Functions.includes(kind) && !s.summaryEvent(kind) {
		return false, ErrInvalid
	}
	if o[s.spec.Envelope] != nil || terminal {
		nested, err := o.unwrap(s.spec.Envelope)
		if err != nil {
			return false, ErrInvalid
		}
		if !nested.oneResult(s.Protocol.Response.Result, s.Protocol.Response.Finish) {
			return false, ErrInvalid
		}
		if terminal {
			if !s.completeEnvelope(nested) {
				return false, ErrIncomplete
			}
		} else if !s.model(nested, false) || s.terminalStatus(nested) {
			return false, ErrInvalid
		}
		if err = o.set(s.spec.Envelope, nested); err != nil {
			return false, err
		}
	}
	return terminal, nil
}
