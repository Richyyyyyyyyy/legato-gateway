package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

const maxCalls = 32

type call struct {
	id   string
	args bytes.Buffer
}

type calls struct {
	started bool
	items   [maxCalls]*call
	size    int
}

func (c *calls) append(spec ToolSpec, items jsontext.Value) error {
	if items.Kind() != '[' {
		return ErrInvalid
	}
	d := jsontext.NewDecoder(bytes.NewReader(items))
	if _, err := d.ReadToken(); err != nil {
		return ErrInvalid
	}
	if d.PeekKind() == ']' {
		return ErrInvalid
	}
	c.started = true
	for n := 0; d.PeekKind() != ']'; n++ {
		if n >= maxCalls {
			return contract.ErrLimit
		}
		raw, err := d.ReadValue()
		if err != nil {
			return ErrInvalid
		}
		o, err := parseObject(raw)
		if err != nil {
			return err
		}
		if !o.oneResult(spec.Index, spec.ID, spec.Fragment) {
			return ErrInvalid
		}
		if err = c.fragment(spec, o); err != nil {
			return err
		}
	}
	return nil
}

func (c *calls) fragment(spec ToolSpec, o object) error {
	var index int64
	if !quantity(o.get(spec.Index), &index) || index >= maxCalls {
		return ErrInvalid
	}
	entry := c.resolve(index, o.get(spec.ID))
	if entry == nil {
		return ErrInvalid
	}
	if raw := o.get(spec.Fragment); raw != nil {
		var fragment string
		if raw.Kind() != '"' || json.Unmarshal(raw, &fragment) != nil {
			return ErrInvalid
		}
		c.size += len(fragment)
		if c.size > MaxFrame {
			return contract.ErrLimit
		}
		entry.args.WriteString(fragment)
	}
	return nil
}

// Only a genuinely omitted ID can inherit the first fragment's identity.
func (c *calls) resolve(index int64, raw jsontext.Value) *call {
	entry := c.items[index]
	if raw == nil {
		return entry
	}
	id := stringValue(raw)
	if id == "" || len(id) > 128 {
		return nil
	}
	if entry != nil {
		if entry.id != id {
			return nil
		}
		return entry
	}
	for _, other := range c.items {
		if other != nil && other.id == id {
			return nil
		}
	}
	c.items[index] = &call{id: id}
	return c.items[index]
}

func (c *calls) complete() bool {
	gap := false
	for _, entry := range c.items {
		if entry == nil {
			gap = true
			continue
		}
		if gap {
			return false
		}
		if _, err := parseObject(entry.args.Bytes()); err != nil {
			return false
		}
	}
	return true
}
