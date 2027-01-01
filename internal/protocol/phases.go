package protocol

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// A phased stream has one root, indexed plain text blocks, a withheld
// completion update and a separate terminal marker.
type PhaseSpec struct {
	Start  string `json:"start"`
	Delta  string `json:"delta"`
	Finish string `json:"finish"`
}

type BlockSpec struct {
	Open      string `json:"open"`
	Part      string `json:"part"`
	Close     string `json:"close"`
	Index     string `json:"index"`
	Text      string `json:"text"`
	OpenGuard Guard  `json:"open_guard"`
	PartGuard Guard  `json:"part_guard"`
}

func pair(path string) bool {
	root, leaf, ok := strings.Cut(path, ".")
	return ok && fieldPattern.MatchString(root) && fieldPattern.MatchString(leaf)
}

func leafOf(path string) string {
	_, leaf, _ := strings.Cut(path, ".")
	return leaf
}

func rootOf(path string) string {
	root, _, _ := strings.Cut(path, ".")
	return root
}

func (p Protocol) validatePhases() error {
	s := p.Stream
	f, b := s.Phases, s.Blocks
	if f == nil && b == nil {
		return nil
	}
	if f == nil || b == nil || s.Marker != "" || p.Request.Tools != "" || !p.Usage.phased() {
		return errors.New("phases require named text blocks and a single cumulative usage field without totals")
	}
	names := []string{f.Start, b.Open, b.Part, b.Close, f.Delta}
	if !unique(names, func(n string) bool { return slices.Contains(s.Events, n) }) {
		return errors.New("each stream phase must name a distinct declared event")
	}
	if err := b.validate(f.Finish); err != nil {
		return err
	}
	fields := []string{s.EventField, s.Envelope, b.Index, p.Usage.Path, rootOf(b.OpenGuard.Path), rootOf(b.Text)}
	if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) ||
		!disjoint([]string{s.EventField, s.Envelope, b.Index, p.Usage.Path, rootOf(b.OpenGuard.Path), rootOf(f.Finish)}) {
		return errors.New("overlapping phase fields")
	}
	return nil
}

func (u UsageSpec) phased() bool {
	return u.Mode == "cumulative" && fieldPattern.MatchString(u.Path) && u.Alternate == "" && u.Total == ""
}

func (b BlockSpec) validate(finish string) error {
	if err := validateGuards([]Guard{b.OpenGuard, b.PartGuard}); err != nil {
		return err
	}
	if b.OpenGuard.Absent || b.PartGuard.Absent || !pair(b.OpenGuard.Path) || !pair(b.PartGuard.Path) ||
		!pair(b.Text) || rootOf(b.Text) != rootOf(b.PartGuard.Path) || !pair(finish) ||
		!disjoint([]string{b.Text, b.PartGuard.Path, finish}) {
		return errors.New("blocks require typed opening and text objects and a distinct completion selector")
	}
	if strings.EqualFold(leafOf(b.OpenGuard.Path), leafOf(b.Text)) {
		return errors.New("opening format and block text must use separate fields")
	}
	return nil
}

// Buffered and streamed block results share the same text contract.
func (b BlockSpec) validResult(result jsontext.Value) bool {
	_, kind, _ := strings.Cut(b.OpenGuard.Path, ".")
	_, text, _ := strings.Cut(b.Text, ".")
	return validObjects(result, 1024, func(item object) bool {
		return len(item) == 2 && b.OpenGuard.allows(item[kind]) && stringValue(item[text]) != ""
	})
}

type blockState struct {
	started bool
	open    bool
	text    bool
	next    int64
	initial meter.Evidence
}

func (s *streamState) phasedEvent(name string, o object) (bool, error) {
	kind := stringValue(o[s.spec.EventField])
	if kind == "" || name != "" && name != kind {
		return false, ErrInvalid
	}
	if kind == s.spec.Terminal {
		if !s.finished || len(o) != 1 {
			return false, ErrIncomplete
		}
		return true, nil
	}
	if s.finished || !slices.Contains(s.spec.Events, kind) {
		return false, ErrInvalid
	}
	return false, s.advancePhase(kind, o)
}

func (s *streamState) advancePhase(kind string, o object) error {
	f, b := s.spec.Phases, s.spec.Blocks
	if !s.phase.started {
		if kind != f.Start || len(o) != 2 {
			return ErrInvalid
		}
		return s.startPhase(o)
	}
	switch kind {
	case f.Start:
		return ErrInvalid
	case f.Delta:
		if s.phase.open || s.phase.next == 0 {
			return ErrIncomplete
		}
		return s.finishPhase(o)
	case b.Open, b.Part, b.Close:
		return s.textBlock(o, kind)
	default:
		// A declared heartbeat contains only the discriminator.
		if len(o) != 1 {
			return ErrInvalid
		}
		return nil
	}
}

func (s *streamState) startPhase(o object) error {
	root, err := o.unwrap(s.spec.Envelope)
	if err != nil || !s.validMeterFields(root) || !s.model(root, true) {
		return ErrInvalid
	}
	r := s.Protocol.Response
	if !root.oneResult(r.Result, r.Finish) {
		return ErrInvalid
	}
	if v := root.get(r.Finish); v != nil && v.Kind() != 'n' {
		return ErrInvalid
	}
	list := root.get(r.Result)
	if list.Kind() != '[' || len(strings.TrimSpace(string(list[1:len(list)-1]))) != 0 {
		return ErrInvalid
	}
	s.phase.started = true
	if err = s.openInvoice(root); err != nil {
		return err
	}
	if s.Protocol.Usage.WriteDetail != nil && s.phase.initial.State != meter.Verified {
		return ErrInvalid
	}
	return o.set(s.spec.Envelope, root)
}

func (s *streamState) textBlock(o object, kind string) error {
	b := s.spec.Blocks
	var index int64
	if !quantity(o[b.Index], &index) || index != s.phase.next {
		return ErrInvalid
	}
	if kind == b.Close {
		if !s.phase.open || !s.phase.text || len(o) != 2 {
			return ErrIncomplete
		}
		s.phase.next++
		s.phase.open = false
		return nil
	}
	if len(o) != 3 || (kind == b.Open) == s.phase.open {
		return ErrInvalid
	}
	return s.blockPayload(o, kind)
}

func (s *streamState) blockPayload(o object, kind string) error {
	b := s.spec.Blocks
	guard := b.PartGuard
	if kind == b.Open {
		guard = b.OpenGuard
	}
	field, discriminator, _ := strings.Cut(guard.Path, ".")
	block, err := o.unwrap(field)
	if err != nil || !guard.allows(block[discriminator]) {
		return ErrInvalid
	}
	_, textKey, _ := strings.Cut(b.Text, ".")
	if kind == b.Open {
		s.phase.open = true
		s.phase.text = false
	}
	// No undeclared action or payload may hide next to a valid text tag.
	delete(block, discriminator)
	v := block[textKey]
	if kind == b.Open && len(block) == 0 {
		return nil
	}
	if len(block) != 1 || v.Kind() != '"' {
		return ErrInvalid
	}
	s.phase.text = s.phase.text || stringValue(v) != ""
	return nil
}

func (s *streamState) finishPhase(o object) error {
	root, leaf, _ := strings.Cut(s.spec.Phases.Finish, ".")
	delta, err := o.unwrap(root)
	if err != nil || !slices.Contains(s.Protocol.Response.Success, stringValue(delta[leaf])) {
		return ErrInvalid
	}
	for k, v := range delta {
		if k != leaf && v.Kind() != 'n' {
			return ErrInvalid
		}
	}
	if len(o) != 2 && (len(o) != 3 || o[s.Protocol.Usage.Path] == nil) {
		return ErrInvalid
	}
	s.finished = true
	return s.closeInvoice(o)
}
