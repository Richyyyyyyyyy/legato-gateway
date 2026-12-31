package protocol

import (
	"regexp"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// ActionEvents pins a single literal format selector at both boundaries.
// RetainCached permits reuse only after this stream explicitly reported it.
type ActionEvents struct {
	Query        string `json:"query"`
	RetainCached optIn  `json:"retain_cached,omitzero"`
}

var actionQuery = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,15}=[a-z][a-z0-9_-]{0,15}$`)

func (e ActionEvents) valid() bool { return actionQuery.MatchString(e.Query) }

func (s RequestSpec) ActionQuery() string {
	if s.Action == nil || s.Action.Events == nil {
		return ""
	}
	return s.Action.Events.Query
}

func (c Connector) acceptsActionEvents(a *FixedAction) bool {
	if a.Events == nil {
		return !c.Streaming && c.ActionEvents == nil
	}
	return c.Streaming && c.ActionEvents != nil && *c.ActionEvents == *a.Events && c.ActionEvents.valid()
}

type actionProgress struct {
	size           int
	text, measured bool
	cached         int64
}

// Every data event contains one candidate. A successful last event can
// omit its text only after the stream has already supplied some.
func (p *actionProgress) consume(s *streamState, f *frame) (bool, error) {
	o, err := scanObject(f.data, false)
	r, u := s.Protocol.Response, s.Protocol.Usage
	if err != nil || f.name != "" || !s.model(o, true) {
		return false, ErrInvalid
	}
	var done bool
	if !validObjects(o[r.Result], 1, func(item object) bool {
		done = item[r.Finish] != nil
		if done && stringValue(item[r.Finish]) != r.Success[0] {
			return false
		}
		return p.message(item, s.Protocol.Request.Action, done)
	}) {
		return false, ErrInvalid
	}
	if _, exists := o[u.Path]; exists {
		if len(o) != 3 || !p.observe(s, o, done) {
			return false, ErrInvalid
		}
	} else if done || len(o) != 2 {
		return false, ErrInvalid
	}
	f.data, err = encode(o)
	return done, err
}

func (p *actionProgress) message(item object, a *FixedAction, done bool) bool {
	required := 1
	if done {
		if len(item) == 1 {
			return p.text
		}
		required++
	}
	if len(item) != required {
		return false
	}
	msg, err := scanObject(item[a.Answer], false)
	if err != nil || len(msg) != 2 || stringValue(msg[a.Actor]) != a.Responder {
		return false
	}
	return validObjects(msg[a.Parts], 1, func(part object) bool {
		text := stringValue(part[a.Text])
		p.size += len(text)
		p.text = p.text || strings.TrimSpace(text) != ""
		return len(part) == 1 && len(text) > 0 && p.size <= 64<<10 && (!done || p.text)
	})
}

func (p *actionProgress) observe(s *streamState, o object, done bool) bool {
	u := s.Protocol.Usage
	counts, err := scanObject(o[u.Path], false)
	if err != nil {
		return false
	}
	if _, reported := counts[u.Cached]; !reported {
		if !p.measured || !bool(s.Protocol.Request.Action.Events.RetainCached) || counts.set(u.Cached, p.cached) != nil {
			return false
		}
		if done && o.set(u.Path, counts) != nil {
			return false
		}
	}
	raw, ok := u.actionCounts(counts)
	if !ok {
		return false
	}
	s.counter.Observe(raw, "")
	if s.counter.Evidence().State != meter.Verified {
		return false
	}
	p.measured, p.cached = true, raw.Cached
	s.finalUsage = done
	if !done {
		delete(o, u.Path)
	}
	return true
}
