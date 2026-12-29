package protocol

import "encoding/json/jsontext"

func (s *streamState) validDelta(d object, first, last bool) bool {
	g := s.Protocol.Request.groupedTools()
	if g == nil || d[g.Calls] == nil && s.invocations == nil {
		return s.textDelta(d, first, last)
	}
	if !s.AllowTools || s.single.hasText || !g.callDelta(s.spec.SingleText, d, first) {
		return false
	}
	if d[g.Calls] == nil {
		return last
	}
	// From the first call onward, deliver retains the entire tail including
	// the finish, invoice and marker until the normal terminal commit.
	if s.invocations == nil {
		s.invocations = &invocationStream{reserved: map[string]bool{}}
	}
	return s.groupedFragments(g, d[g.Calls])
}

func (g *GroupedHistory) callDelta(t *SingleText, d object, first bool) bool {
	for key, v := range d {
		switch key {
		case t.Role:
			if !first || stringValue(v) != t.Speaker {
				return false
			}
		case t.Text:
			if hasValue(v) && (v.Kind() != '"' || stringValue(v) != "") {
				return false
			}
		case g.Calls:
		default:
			return false
		}
	}
	return true
}

func (s *streamState) groupedFragments(g *GroupedHistory, raw jsontext.Value) bool {
	index := s.spec.Tools.Index
	list := s.invocations
	var used [maxCalls]bool
	return validObjects(raw, maxCalls, func(item object) bool {
		var n int64
		if !quantity(item[index], &n) || item[index][0] == '-' || n > int64(len(list.calls)) || n >= maxCalls || used[n] {
			return false
		}
		used[n] = true
		delete(item, index)
		if n == int64(len(list.calls)) {
			return s.openGroupedCall(g, item)
		}
		method, err := scanObject(item[g.Method], false)
		if err != nil || len(item) != 1 || len(method) != 1 {
			return false
		}
		fragment := stringValue(method[g.Arguments])
		return fragment != "" && list.addFragment(list.calls[n], fragment)
	})
}

func (s *streamState) openGroupedCall(g *GroupedHistory, item object) bool {
	id, name, args, ok := g.call(item)
	list := s.invocations
	if !ok || !s.approvedCall(id, name) || list.reserved[id] {
		return false
	}
	list.reserved[id] = true
	call := &invocation{callID: id, name: name}
	list.calls = append(list.calls, call)
	return list.addFragment(call, args)
}

func (list *invocationStream) addFragment(call *invocation, fragment string) bool {
	list.bytes += len(fragment)
	if list.bytes > MaxFrame {
		return false
	}
	call.args.WriteString(fragment)
	return true
}

func (s *streamState) checkGroupedFinish(finish jsontext.Value, mark string) error {
	if !hasValue(finish) {
		return nil
	}
	if (stringValue(finish) == mark) != (s.invocations != nil) {
		return ErrInvalid
	}
	if s.invocations != nil {
		for _, call := range s.invocations.calls {
			if !matchesArguments(s.Protocol.Request.Catalog.Functions, call.name, call.args.String()) {
				return ErrInvalid
			}
		}
	}
	return nil
}
