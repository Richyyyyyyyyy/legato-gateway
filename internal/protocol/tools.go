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
	items [maxCalls]*call
	size  int
}

func (c *calls) append(spec ToolSpec, items jsontext.Value) error {
	if items.Kind() != '[' {
		return ErrInvalid
	}
	d := jsontext.NewDecoder(bytes.NewReader(items))
	if _, err := d.ReadToken(); err != nil {
		return ErrInvalid
	}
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
	id := stringValue(o.get(spec.ID))
	entry := c.items[index]
	if entry == nil {
		if id == "" || len(id) > 128 {
			return ErrInvalid
		}
		for _, other := range c.items {
			if other != nil && other.id == id {
				return ErrInvalid
			}
		}
		entry = &call{id: id}
		c.items[index] = entry
	} else if id != "" && entry.id != id {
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
