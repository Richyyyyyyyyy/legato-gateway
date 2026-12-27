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

// Bound nesting and fan-out before allocating maps. jsontext rejects duplicate
// names (including escaped aliases), invalid UTF-8 and incomplete documents.
func parseObject(raw []byte) (object, error) {
	if jsontext.Value(raw).Kind() != '{' {
		return nil, ErrInvalid
	}
	d := jsontext.NewDecoder(bytes.NewBuffer(raw))
	for n := 0; ; n++ {
		if n >= 131072 || d.StackDepth() > 64 {
			return nil, ErrInvalid
		}
		if _, err := d.ReadToken(); err != nil {
			return nil, ErrInvalid
		}
		if d.StackDepth() == 0 {
			break
		}
	}
	var o object
	if err := json.Unmarshal(raw, &o); err != nil {
		return nil, ErrInvalid
	}
	return o, nil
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
