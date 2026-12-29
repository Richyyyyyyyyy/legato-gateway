package protocol

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func queryContext() *LookupContext {
	return &LookupContext{
		Settings: "rules", Choice: ItemTag{"sources", "local"}, Flag: "flag", Enabled: new(false),
		Items: "notes", Tag: ItemTag{"kind", "note"}, Actor: ItemTag{"origin", "reader"}, Parts: "sections",
		Kind: ItemTag{"tag", "plain"}, Text: "body",
	}
}

func TestLookupContextApproval(t *testing.T) {
	p := lookupSpec()
	p.Request.Lookup.Context = queryContext()
	c := Connector{Path: "/local", Lookup: true, LookupContext: queryContext(), MeterTest: &MeterTest{
		Observation: []byte(`{"cost":{"n":1}}`), Expected: &meter.Units{Calls: 1},
	}}
	if p.Validate() != nil || c.Validate(p) != nil {
		t.Fatal("matching declarations rejected")
	}
	for _, edit := range []func(*LookupContext){
		func(d *LookupContext) { d.Items = "M" },
		func(d *LookupContext) { d.Items = "rules" },
		func(d *LookupContext) { d.Flag = "Sources" },
		func(d *LookupContext) { d.Enabled = nil },
		func(d *LookupContext) { d.Choice.Value = "" },
		func(d *LookupContext) { d.Tag.Field = "Origin" },
		func(d *LookupContext) { d.Actor.Value = "two words" },
		func(d *LookupContext) { d.Kind.Field = "body" },
		func(d *LookupContext) { d.Text = "nested.field" },
	} {
		bad := lookupSpec()
		bad.Request.Lookup.Context = queryContext()
		edit(bad.Request.Lookup.Context)
		if bad.Validate() == nil {
			t.Fatal("invalid context accepted")
		}
	}
	if c.Validate(lookupSpec()) == nil || c.acceptsLookup(recordProtocol().Request) {
		t.Fatal("approval leaked to another protocol")
	}
	c.LookupContext.Enabled = new(true)
	if c.Validate(p) == nil {
		t.Fatal("different fixed flag")
	}
	p.Request.Lookup.Context.Enabled = new(true)
	if c.Validate(p) != nil {
		t.Fatal("explicitly matched flag")
	}
	if _, err := p.Request.Parse([]byte(strings.Replace(withNote, "false", "true", 1))); err != nil {
		t.Fatal(err)
	}
	c.LookupContext = nil
	if c.Validate(p) == nil {
		t.Fatal("missing approval")
	}
	if p.Exchange(c, Input{}, "native").lookupAllowed {
		t.Fatal("unapproved context accepted for an answer")
	}
}

const rules = `"rules":{"sources":["local"],"flag":false}`
const part = `{"tag":"plain","body":"山"}`
const note = `{"kind":"note","origin":"reader","sections":[` + part + `]}`

var withNote = `{` + rules + `,"notes":[` + note + `],` + command[1:]

func TestLookupContextIsClosed(t *testing.T) {
	s := lookupSpec().Request
	if _, err := s.Parse([]byte(withNote)); err == nil {
		t.Fatal("bare profile accepted context")
	}
	s.Lookup.Context = queryContext()
	for _, edit := range [][2]string{
		{rules + ",", ""}, {`"notes":[` + note + `],`, ""}, {"false", "true"}, {"false", "null"}, {"false", `"false"`},
		{`"sources"`, `"hidden":true,"sources"`}, {`"flag"`, `"flag":false,"flag"`},
		{`["local"]`, `[]`}, {`["local"]`, `["local","remote"]`}, {`["local"]`, `"local"`}, {"local", "remote"},
		{note, ""}, {note, note + "," + note}, {part, ""}, {part, part + "," + part},
		{`"origin"`, `"extra":null,"origin"`}, {`"kind":"note",`, ""}, {"reader", "writer"}, {"plain", "file"},
		{`"body"`, `"hidden":0,"body"`}, {`"山"`, `" "`}, {`"山"`, `null`}, {`"山"`, `{}`},
		{`"notes"`, `"extra":null,"notes"`},
	} {
		if _, err := s.Parse([]byte(strings.Replace(withNote, edit[0], edit[1], 1))); err == nil {
			t.Errorf("accepted %v", edit)
		}
	}
}

func TestLookupContextRoundTrip(t *testing.T) {
	s := lookupSpec().Request
	s.Lookup.Context = queryContext()
	c := Connector{Lookup: true, LookupContext: queryContext()}
	for _, raw := range []string{command, withNote, strings.Replace(withNote, `"client":"turn",`, "", 1)} {
		in, err := s.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.Build(s, in, "native"); err != nil {
			t.Fatal(err)
		}
	}
	in, err := s.Parse([]byte(withNote))
	if err != nil || in.ContentBytes != 6 {
		t.Fatal("decoded query plus context")
	}
	for _, wire := range []string{command, strings.Replace(withNote, "山", "木", 1)} {
		if c.check(s, []byte(wire), in, "sample") == nil {
			t.Fatal("context changed")
		}
	}
	for _, n := range []int{MaxQueryBytes - 3, MaxQueryBytes - 2} {
		raw := strings.Replace(withNote, "山", strings.Repeat("x", n), 1)
		if _, err = s.Parse([]byte(raw)); (err == nil) != (n == MaxQueryBytes-3) {
			t.Error("combined size", n)
		}
	}
}
