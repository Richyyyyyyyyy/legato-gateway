package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// An omitted limit keeps the original one-message contract and digest.
// An explicit zero or null cannot grant a larger history.
type messageLimit uint8

const maxReturnedMessages = 32

func (n *messageLimit) UnmarshalJSON(b []byte) error {
	var count uint8
	if json.Unmarshal(b, &count) != nil || count < 1 || count > maxReturnedMessages {
		return errors.New("returned message limit must be an integer from 1 to 32")
	}
	*n = messageLimit(count)
	return nil
}

func (n messageLimit) bound() int { return max(1, int(n)) }

// ReturnedMessage permits a completed answer as caller-supplied history.
// Its ID cannot select a target, retrieve stored state or authorize a call.
type ReturnedMessage struct {
	MaxMessages messageLimit `json:"max_messages,omitzero"`
	Speaker     string       `json:"speaker"`
	PartList    string       `json:"part_list"`
	TextList    string       `json:"text_list"`
	NullCopy    string       `json:"null_copy,omitempty"`
	Storage     string       `json:"storage"`
}

func (i *TextItems) returnedMessage() *ReturnedMessage {
	if i == nil || i.History == nil || i.History.Returned == nil {
		return nil
	}
	return i.History.Returned.Message
}

func (c Connector) acceptsReturnedMessage(r RequestSpec) bool {
	m := r.Items.returnedMessage()
	if m == nil {
		return !bool(c.ReturnedMessage) && c.ReturnedLimit == 0
	}
	return bool(c.ReturnedMessage) && c.ReturnedLimit == m.MaxMessages &&
		m.MaxMessages <= maxReturnedMessages && c.SessionHeader == "" && len(c.Rename) == 0
}

func (m ReturnedMessage) valid(p Protocol) bool {
	i, f := p.Request.Items, p.Response.Functions
	flag := p.Request.FixedFlags[m.Storage]
	if flag == nil || *flag || p.Request.Continuation != nil || p.Response.ReferencePrefix != "" || f == nil || i.Parts == nil {
		return false
	}
	if m.MaxMessages > maxReturnedMessages || !m.validCopy(i.Parts) {
		return false
	}
	return i.Parts.Kind == i.Tag.Field && f.Speaker == (ItemTag{Field: i.Actor, Value: m.Speaker}) &&
		f.Answer.Parts == i.Text && f.Answer.Part == i.Parts.ByRole[m.Speaker] &&
		f.Text == i.Parts.Text && f.PartList == m.PartList && f.TextList == m.TextList
}

func (m ReturnedMessage) validCopy(parts *TextParts) bool {
	return m.NullCopy == "" || fieldPattern.MatchString(m.NullCopy) &&
		disjoint([]string{parts.Kind, parts.Text, m.PartList, m.TextList, m.NullCopy})
}

func (i *TextItems) acceptMessage(item object, history *historyState, in *Input, remaining *int) bool {
	if len(item) != 5 || i.returnedMessage() == nil {
		return i.validMessage(item, remaining)
	}
	r := i.History.Returned
	m := r.Message
	id := stringValue(item[r.ID])
	if in.returnedMessages >= m.MaxMessages.bound() || *remaining == 0 || in.body[m.Storage].Kind() != 'f' ||
		!contract.ID(id) || history.reserved[id] || !r.Status.matches(item) || !i.Tag.matches(item) || stringValue(item[i.Actor]) != m.Speaker {
		return false
	}
	shape := answerPart{ItemTag{i.Parts.Kind, i.Parts.ByRole[m.Speaker]}, i.Parts.Text, m.PartList, m.TextList}
	if !validObjects(item[i.Text], 1, func(part object) bool {
		return m.acceptPart(part, history, shape)
	}) {
		return false
	}
	if history.reserved == nil {
		history.reserved = map[string]bool{}
	}
	history.reserved[id] = true
	in.returnedMessages++
	(*remaining)--
	return true
}

func (m ReturnedMessage) acceptPart(part object, history *historyState, shape answerPart) bool {
	if !m.acceptCopy(part, history) {
		return false
	}
	size := shape.textBytes(part)
	if size == 0 || history.messageBytes+size > MaxFrame {
		return false
	}
	history.messageBytes += size
	return true
}

func (m ReturnedMessage) acceptCopy(part object, history *historyState) bool {
	value, present := part[m.NullCopy]
	if !present {
		return true
	}
	if m.NullCopy == "" || value.Kind() != 'n' {
		return false
	}
	delete(part, m.NullCopy)
	history.project = true
	return true
}

// Remove only the explicitly declared empty client copy. The original
// body remains the source of the operation digest.
func (m ReturnedMessage) removeCopy(item object, field string) error {
	if m.NullCopy == "" {
		return nil
	}
	var parts []object
	if err := json.Unmarshal(item[field], &parts); err != nil || len(parts) != 1 {
		return ErrInvalid
	}
	if value, ok := parts[0][m.NullCopy]; ok {
		if value.Kind() != 'n' {
			return ErrInvalid
		}
		delete(parts[0], m.NullCopy)
		return item.set(field, parts)
	}
	return nil
}

// Outbound fields use the connector's spelling. The approved inbound
// view keeps the original names. checkMapping guarantees unique destinations.
func (c Connector) sameHistory(content string, in, wire Input) bool {
	if in.returnedMessages == 0 && wire.returnedMessages == 0 && in.resultPart == "" && wire.resultPart == "" {
		return true
	}
	got := wire.body[content]
	want := in.projected
	if want == nil {
		for from, to := range c.Rename {
			if to == content {
				content = from
				break
			}
		}
		want = in.body[content]
	}
	if len(want) == 0 || len(got) == 0 {
		return false
	}
	if bytes.Equal(want, got) {
		return true
	}
	a, b := want.Clone(), got.Clone()
	return a.Format(jsontext.ReorderRawObjects(true)) == nil && b.Format(jsontext.ReorderRawObjects(true)) == nil && bytes.Equal(a, b)
}
