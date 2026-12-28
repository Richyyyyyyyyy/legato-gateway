package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"strings"
)

func (c Connector) approvesFirstText(spec *StreamSpec) bool {
	if spec == nil || spec.SingleText == nil {
		return c.FirstTextOn == ""
	}
	return c.FirstTextOn == spec.SingleText.FirstTextOn && (c.FirstTextOn == "" || c.Streaming)
}

func (t SingleText) bare(o object) bool {
	for _, field := range t.Metadata {
		if hasValue(o[field]) {
			return false
		}
	}
	return true
}

func (t SingleText) roleOnly(o, d object) bool {
	return t.FirstTextOn != "" && t.bare(o) && d[t.Role] != nil && stringValue(d[t.Text]) == ""
}

func (f *frame) encode(o object) error {
	var err error
	f.data, err = encode(o)
	return err
}

func (s *streamState) encodeFrame(o object, f *frame, priorRole bool) error {
	t := s.spec.SingleText
	if !priorRole || !s.finished || f.observed || !t.bare(o) ||
		s.firstTextOn != t.FirstTextOn || stringValue(o.get(s.Protocol.Response.Finish)) != t.FirstTextOn {
		return f.encode(o)
	}
	return s.splitFirstText(o, f)
}

// The prior role frame was emitted successfully. Validate both projections
// before using either. The real finish stays in the original terminal path.
func (s *streamState) splitFirstText(o object, f *frame) error {
	group, delta, _ := strings.Cut(s.spec.Chunk, ".0.")
	_, finish, _ := strings.Cut(s.Protocol.Response.Finish, ".0.")
	var choices [1]object
	if json.Unmarshal(o[group], &choices) != nil {
		return ErrInvalid
	}
	early, tail := maps.Clone(o), maps.Clone(o)
	flag := choices[0][finish]
	choices[0][finish] = jsontext.Value("null")
	if early.set(group, choices) != nil {
		return ErrInvalid
	}
	choices[0][finish] = flag
	choices[0][delta] = jsontext.Value("{}")
	if tail.set(group, choices) != nil {
		return ErrInvalid
	}
	if !s.Protocol.accepts(early) || !s.Protocol.accepts(tail) {
		return f.encode(o)
	}
	head, err := encode(early)
	if err != nil {
		return err
	}
	if err = f.encode(tail); err != nil {
		return err
	}
	prefix, _ := frame{data: head}.appendTo(nil)
	if len(prefix) > MaxFrame || len(f.data) > MaxFrame {
		return f.encode(o)
	}
	f.early = prefix
	return nil
}
