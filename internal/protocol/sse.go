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
	name string
	data []byte
}

func (f frame) bytes() []byte {
	var b bytes.Buffer
	if f.name != "" {
		b.WriteString("event: ")
		b.WriteString(f.name)
		b.WriteByte('\n')
	}
	b.WriteString("data: ")
	b.Write(f.data)
	b.WriteString("\n\n")
	return b.Bytes()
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
	phase blockState
	Exchange
	spec       StreamSpec
	counter    *meter.Counter
	tools      calls
	finished   bool
	finalUsage bool
	tail       bytes.Buffer
}

// Stream emits only irreversible content. The caller must commit the returned
// result before writing Final, which includes any early success indicator.
func (x Exchange) Stream(src io.Reader, emit func([]byte) error) (Result, error) {
	if x.Protocol.Stream == nil {
		return Result{}, ErrInvalid
	}
	s := streamState{Exchange: x, spec: *x.Protocol.Stream, counter: x.source().counter()}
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
		if terminal || s.finished {
			if s.tail.Len()+len(f.data) > MaxFrame*2 {
				return Result{}, contract.ErrLimit
			}
			s.tail.Write(f.bytes())
		} else if err = emit(f.bytes()); err != nil {
			return Result{}, err
		}
		if terminal {
			if !s.tools.complete() {
				return Result{}, ErrIncomplete
			}
			return Result{s.tail.Bytes(), s.evidence()}, nil
		}
	}
	return Result{}, contract.ErrLimit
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
	o, err = o.unwrap(s.Envelope)
	if err != nil {
		return false, err
	}
	if !s.Protocol.accepts(o) {
		return false, ErrInvalid
	}
	var terminal bool
	if s.spec.Phases != nil {
		terminal, err = s.phasedEvent(f.name, o)
	} else {
		terminal, err = s.observeEvent(f, o)
	}
	if err != nil {
		return false, err
	}
	f.data, err = encode(o)
	return terminal, err
}

func (s *streamState) observeEvent(f *frame, o object) (bool, error) {
	observed := s.observe(o, s.counter)
	var terminal bool
	var err error
	if s.spec.Marker != "" {
		if !o.oneResult(s.spec.Chunk, s.Protocol.Response.Finish) {
			return false, ErrInvalid
		}
		err = s.chunk(f.name, o, observed)
	} else {
		terminal, err = s.event(f, o)
	}
	if err != nil {
		return false, err
	}
	if observed && (terminal || s.finished) {
		s.finalUsage = true
	}
	return terminal, nil
}

func (s *streamState) chunk(name string, o object, observed bool) error {
	if name != "" || !s.model(o, false) {
		return ErrInvalid
	}
	finish := o.get(s.Protocol.Response.Finish)
	chunk := o.get(s.spec.Chunk)
	if chunk == nil {
		if !observed || finish != nil {
			return ErrInvalid
		}
		return nil
	}
	if s.finished || chunk.Kind() != '{' {
		return ErrInvalid
	}
	if t := s.spec.Tools; t != nil {
		if items := o.get(t.Items); items != nil && items.Kind() != 'n' {
			if err := s.tools.append(*t, items); err != nil {
				return err
			}
		}
	}
	if finish != nil && finish.Kind() != 'n' {
		if !slices.Contains(s.Protocol.Response.Success, stringValue(finish)) {
			return ErrInvalid
		}
		s.finished = true
	}
	return nil
}

func (s *streamState) event(f *frame, o object) (bool, error) {
	kind := stringValue(o[s.spec.EventField])
	if kind == "" || f.name != "" && f.name != kind {
		return false, ErrInvalid
	}
	terminal := kind == s.spec.Terminal
	if !terminal && !slices.Contains(s.spec.Events, kind) {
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
			if !s.complete(nested) {
				return false, ErrIncomplete
			}
		} else if !s.model(nested, false) || slices.Contains(s.Protocol.Response.Success, stringValue(nested.get(s.Protocol.Response.Finish))) {
			return false, ErrInvalid
		}
		if err = o.set(s.spec.Envelope, nested); err != nil {
			return false, err
		}
	}
	return terminal, nil
}
