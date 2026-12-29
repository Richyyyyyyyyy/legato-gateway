package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
)

type object map[string]jsontext.Value

var ErrInvalid = errors.New("invalid protocol data")

// parseObject keeps raw values after the caller reuses the input buffer.
func parseObject(raw []byte) (object, error) {
	return scanObject(raw, true)
}

// Bound the provisional index independently of the document token
// limit. Unusually wide objects fall back to the original bounded decode.
const indexedMembers = 64

// jsontext owns all syntax checks, including UTF-8 and escaped duplicate
// names. Record the outer member boundaries during the existing limit
// walk instead of decoding the complete document again.
func scanObject(raw []byte, retain bool) (object, error) {
	if jsontext.Value(raw).Kind() != '{' {
		return nil, ErrInvalid
	}
	d := jsontext.NewDecoder(bytes.NewBuffer(raw))
	out := make(object)
	var name string
	var start int64
	for range 131072 {
		token, err := d.ReadToken()
		if err != nil || d.StackDepth() > 64 {
			return nil, ErrInvalid
		}
		switch d.StackDepth() {
		case 0:
			if len(bytes.TrimLeft(raw[d.InputOffset():], " \t\r\n")) != 0 {
				return nil, ErrInvalid
			}
			return finishObject(raw, out, retain)
		case 1:
			// The decoder counts both keys and values. Nested values return
			// here exactly once, on their closing delimiter.
			_, count := d.StackIndex(1)
			if count > 2*indexedMembers {
				out = nil
				continue
			}
			if count == 0 {
				continue
			}
			if count%2 == 1 {
				name, start = token.String(), d.InputOffset()
				continue
			}
			// Between an already validated key and its value only the separator
			// and JSON whitespace are possible. InputOffset excludes trailing space.
			end := d.InputOffset()
			out[name] = bytes.TrimLeft(raw[start:end:end], " :\t\r\n")
		}
	}
	return nil, ErrInvalid
}

func finishObject(raw []byte, out object, retain bool) (object, error) {
	if out == nil {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, ErrInvalid
		}
	} else if retain {
		for key, v := range out {
			out[key] = v.Clone()
		}
	}
	return out, nil
}

// A client may match a declared wire name case-insensitively. Reject
// shadows, even when the exact key is also present in the same object.
func (o object) exactField(name string) (jsontext.Value, bool) {
	for field := range o {
		if field != name && strings.EqualFold(field, name) {
			return nil, false
		}
	}
	return o[name], true
}

// Selectors can address object fields and the first item of an array only.
// Input has already passed strict parsing. A missing field stays distinct from null.
func (o object) get(path string) jsontext.Value {
	return o.getWith(path, nil)
}

func (o object) getWith(path string, c *pathCursor) jsontext.Value {
	head, tail, more := strings.Cut(path, ".")
	v := o[head]
	if !more {
		return v
	}
	if c == nil {
		c = new(pathCursor)
	}
	v, _ = c.locate(v, tail)
	return v
}

// locate returns the selected value and its byte offset within a validated
// document. A decoder may buffer input, so offsets use its logical position.
func locate(v jsontext.Value, path string) (jsontext.Value, int) {
	var c pathCursor
	return c.locate(v, path)
}

// A cursor is local to a single lookup or frame. Nothing is pooled across
// messages. Each Reset starts a fresh strict decode.
type pathCursor struct {
	buf bytes.Buffer
	dec jsontext.Decoder
}

func (c *pathCursor) locate(v jsontext.Value, path string) (jsontext.Value, int) {
	offset := 0
	for part := range strings.SplitSeq(path, ".") {
		if len(v) == 0 {
			return nil, 0
		}
		c.buf = *bytes.NewBuffer(v)
		d := &c.dec
		d.Reset(&c.buf)
		t, err := d.ReadToken()
		if err != nil {
			return nil, 0
		}
		if t.Kind() == '{' {
			if part == "0" || !seekField(d, part) {
				return nil, 0
			}
		} else if t.Kind() != '[' || part != "0" {
			return nil, 0
		}
		partValue, err := d.ReadValue()
		if err != nil {
			return nil, 0
		}
		// ReadValue is borrowed until the next decoder operation. Return a
		// capped subslice of the original validated bytes, never decoder memory.
		end := int(d.InputOffset())
		start := end - len(partValue)
		if start < 0 || end > len(v) {
			return nil, 0
		}
		offset += start
		v = v[start:end:end]
	}
	return v, offset
}

func seekField(d *jsontext.Decoder, field string) bool {
	for d.PeekKind() == '"' {
		k, err := d.ReadToken()
		if err != nil {
			return false
		}
		if k.String() == field {
			return true
		}
		if d.SkipValue() != nil {
			return false
		}
	}
	return false
}

func stringValue(v jsontext.Value) string {
	var s string
	if v.Kind() != '"' || json.Unmarshal(v, &s) != nil {
		return ""
	}
	return s
}

func (o object) unwrap(field string) (object, error) {
	if field == "" {
		return o, nil
	}
	raw, exact := o.exactField(field)
	if !exact {
		return nil, ErrInvalid
	}
	return parseObject(raw)
}

func (o object) set(field string, v any) error {
	raw, err := json.Marshal(v)
	if err == nil {
		o[field] = raw
	}
	return err
}

func encode(o object) ([]byte, error) {
	return json.Marshal(o, json.Deterministic(true))
}
