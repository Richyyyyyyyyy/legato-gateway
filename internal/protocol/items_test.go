package protocol

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

func TestArrayContentAdmitsOnlyDeclaredText(t *testing.T) {
	spec := sample().Protocol.Request
	spec.ContentType = "array"
	if spec.validate() == nil {
		t.Fatal("unconstrained array")
	}
	spec.Items = &TextItems{Actor: "speaker", Text: "line", Roles: []string{"a", "b"}}
	if err := spec.validate(); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		`[]`, `[null]`, `[1]`,
		`[{"speaker":"a","line":null}]`,
		`[{"speaker":"other","line":"ok"}]`,
		`[{"speaker":"a","line":"ok","other":"unapproved"}]`,
		`[{"speaker":"a","line":[{"type":"file"}]}]`,
		`[` + strings.Repeat(`{"speaker":"a","line":"x"},`, 1024) + `{"speaker":"a","line":"x"}]`,
	} {
		if _, err := spec.Parse([]byte(`{"m":"x","text":` + data + `}`)); err == nil {
			t.Error("unexpected content accepted")
		}
	}
	if _, err := spec.Parse([]byte(`{"m":"x","text":[{"speaker":"a","line":"test"},{"speaker":"b","line":"reply"}]}`)); err != nil {
		t.Fatal(err)
	}
}

// Reusing the same parsed input must preserve the original authorized arrays.
func TestBuildReusesAuthorizedArrays(t *testing.T) {
	spec := toolSample().Protocol.Request
	spec.ContentType = "array"
	spec.Items = &TextItems{Actor: "speaker", Text: "line", Roles: []string{"a", "b"}}
	lines := `[{"speaker":"a","line":"` + strings.Repeat("x", 8192) + `"},{"speaker":"b","line":"reply"}]`
	tools := `[{"name":"first"},{"name":"second"}]`
	raw := []byte(`{"m":"x","text":` + lines + `,"functions":` + tools + `}`)
	in, err := spec.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	clear(raw)
	for _, target := range []string{"first", "second"} {
		body, err := spec.Build(in, target)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(body, []byte(lines)) || !bytes.Contains(body, []byte(tools)) {
			t.Fatal("array content changed when building", target)
		}
	}
}

func turnSpec(t *testing.T) RequestSpec {
	t.Helper()
	spec := sample().Protocol.Request
	spec.ContentType = "text_or_array"
	if err := contract.Decode([]byte(`{
		"actor":"speaker","text":"line","roles":["a","b","c"],
		"tag":{"field":"form","value":"turn"},
		"parts":{"kind":"format","text":"word","by_role":{"a":"ask","b":"say"}}
	}`), &spec.Items); err != nil {
		t.Fatal(err)
	}
	if err := spec.validate(); err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestTextOrArrayPreservesRoleBoundParts(t *testing.T) {
	spec := turnSpec(t)
	const turns = `[{"speaker":"a","form":"turn","line":[{"format":"ask","word":"one"},{"format":"ask","word":"two"}]},{"speaker":"b","line":[{"format":"say","word":"three"}]},{"speaker":"c","line":"four"}]`
	for _, content := range []string{`"plain"`, turns} {
		in, err := spec.Parse([]byte(`{"m":"x","text":` + content + `}`))
		if err != nil {
			t.Fatal(err)
		}
		c := Connector{Rename: map[string]string{"text": "turns"}}
		for _, target := range []string{"first", "second"} {
			out, err := c.Build(spec, in, target)
			if err != nil || !bytes.Contains(out, []byte(`"turns":`+content)) || in.Tools {
				t.Fatal(target, string(out), err)
			}
		}
	}
}

func TestTextItemDeclarations(t *testing.T) {
	for name, change := range map[string]func(*RequestSpec){
		"missing items":     func(s *RequestSpec) { s.Items = nil },
		"unreachable items": func(s *RequestSpec) { s.ContentType = "text" },
		"overlapping item":  func(s *RequestSpec) { s.Items.Tag.Field = "Line" },
		"invalid tag":       func(s *RequestSpec) { s.Items.Tag.Value = "*" },
		"overlapping part":  func(s *RequestSpec) { s.Items.Parts.Kind = "Word" },
		"nested selector":   func(s *RequestSpec) { s.Items.Parts.Text = "payload.value" },
		"no role grants":    func(s *RequestSpec) { s.Items.Parts.ByRole = nil },
		"unknown role":      func(s *RequestSpec) { s.Items.Parts.ByRole["d"] = "say" },
		"empty kind":        func(s *RequestSpec) { s.Items.Parts.ByRole["a"] = "" },
	} {
		s := turnSpec(t)
		change(&s)
		if s.validate() == nil {
			t.Error("accepted", name)
		}
	}
}

func TestTextPartsAreClosedAndBoundedAcrossTurns(t *testing.T) {
	const part = `{"format":"ask","word":"x"}`
	turn := func(n int) string {
		return `{"speaker":"a","line":[` + strings.Repeat(part+",", n-1) + part + `]}`
	}
	spec := turnSpec(t)
	parse := func(input string) error {
		_, err := spec.Parse([]byte(`{"m":"x","text":` + input + `}`))
		return err
	}
	if err := parse("[" + turn(512) + "," + turn(512) + "]"); err != nil {
		t.Fatal(err)
	}
	for n, input := range []string{
		`"   "`, `[]`, `null`, "[" + turn(512) + "," + turn(513) + "]",
		`[{"speaker":"a","line":[]}]`,
		`[{"speaker":"c","line":[` + part + `]}]`,
		`[{"speaker":"a","Line":[` + part + `]}]`,
		`[{"speaker":"a","line":"x","Form":"turn"}]`,
		`[{"speaker":"a","line":"x","form":null}]`,
		`[{"speaker":"a","line":[` + part + `,{"format":"ask","word":""}]}]`,
		`[{"speaker":"a","line":[{"format":"ask","word":null}]}]`,
		`[{"speaker":"a","line":[{"format":"ask","word":[` + part + `]}]}]`,
		`[{"speaker":"a","line":[{"format":"ask","word":"x","file":"y"}]}]`,
	} {
		if parse(input) == nil {
			t.Errorf("accepted invalid case %d", n)
		}
	}
}
