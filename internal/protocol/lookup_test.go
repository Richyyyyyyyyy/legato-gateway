package protocol

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func lookupSpec() Protocol {
	p := recordProtocol()
	p.Request.ContentType, p.Request.Limit = "lookup", ""
	p.Request.Lookup = &LookupCommand{ID: "client", Items: "queries", Text: "phrase", Number: "days", Maximum: 90}
	p.Response.RecordFields = nil
	p.Response.Lookup = &LookupReferences{Items: "links", Tag: ItemTag{Field: "kind", Value: "page"}, ID: "number", Locator: "where", Title: "label"}
	return p
}

func TestLookupRequiresMatchingContracts(t *testing.T) {
	p := lookupSpec()
	c := Connector{Path: "/local", Lookup: true, MeterTest: &MeterTest{Observation: []byte(`{"cost":{"n":1}}`), Expected: &meter.Units{Calls: 1}}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	for n, edit := range []func(*Protocol){
		func(p *Protocol) { p.Request.Lookup = nil },
		func(p *Protocol) { p.Response.Lookup = nil },
		func(p *Protocol) { p.Request.Limit = "cap" },
		func(p *Protocol) { p.Request.LimitAlias = "alternate" },
		func(p *Protocol) { p.Request.DefaultLimit = MaxRecords + 1 },
		func(p *Protocol) { p.Request.Lookup.ID = "M" },
		func(p *Protocol) { p.Request.Lookup.Items = "nested.key" },
		func(p *Protocol) { p.Request.Lookup.Number = "PHRASE" },
		func(p *Protocol) { p.Request.Lookup.Maximum = 0 },
		func(p *Protocol) { p.Request.Options = map[string]string{"option": "text"} },
		func(p *Protocol) { p.Request.Tools = "actions" },
		func(p *Protocol) { p.Request.Stream = "events" },
		func(p *Protocol) { p.Response.RecordFields = []string{"name"} },
		func(p *Protocol) { p.Response.Lookup.Tag.Value = "" },
		func(p *Protocol) { p.Response.Lookup.Title = "Where" },
		func(p *Protocol) { p.Response.Lookup.Items = "COST" },
		func(p *Protocol) { p.Response.Lookup.Items = "ITEMS" },
		func(p *Protocol) { p.Response.Success = []string{"done", "more"} },
		func(p *Protocol) { p.Usage = sample().Protocol.Usage },
	} {
		bad := lookupSpec()
		edit(&bad)
		if bad.Validate() == nil {
			t.Errorf("invalid profile %d", n)
		}
	}
	for n, edit := range []func(*Connector){
		func(c *Connector) { c.Lookup = false },
		func(c *Connector) { c.Rename = map[string]string{"text": "other"} },
		func(c *Connector) { c.Envelope = "data" },
		func(c *Connector) { c.MeterTest = nil },
		func(c *Connector) { c.Decline = &Refusal{Status: 429, Field: "busy", Equals: "yes"} },
	} {
		bad := c
		edit(&bad)
		if bad.Validate(p) == nil {
			t.Errorf("invalid connector %d", n)
		}
	}
	if c.Validate(recordProtocol()) == nil {
		t.Fatal("lookup auto-enabled on records")
	}
}

const command = `{"m":"sample","client":"turn","text":{"queries":[{"phrase":"elm","days":90}]}}`

func TestLookupPreservesCommand(t *testing.T) {
	s := lookupSpec().Request
	in, err := s.Parse([]byte(command))
	if err != nil || in.ContentBytes != 3 || in.Limit != 1 || in.Tools || in.Streaming {
		t.Fatal("wrong grant facts", err)
	}
	if _, err = s.Build(in, "native"); err == nil {
		t.Fatal("missing connector approval")
	}
	c := Connector{Lookup: true}
	wire, err := c.Build(s, in, "native")
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range [][2]string{{"turn", "other"}, {"elm", "oak"}, {"90", "1"}} {
		if c.check(s, []byte(strings.Replace(string(wire), edit[0], edit[1], 1)), in, "native") == nil {
			t.Fatal("accepted changed wire data", edit)
		}
	}
	for _, edit := range [][2]string{
		{`"turn"`, `null`}, {`"turn"`, `" "`}, {`"client"`, `"extra"`},
		{`"text":`, `"other":{},"text":`}, {`"queries":`, `"hidden":true,"queries":`},
		{`"phrase":`, `"phrase":"other","phrase":`}, {`"phrase":`, `"other":null,"phrase":`},
		{`"elm"`, `"  "`}, {`"elm"`, `null`}, {`"elm"`, `{}`},
		{`"days":90`, `"days":null`}, {`"days":90`, `"days":1.0`}, {`"days":90`, `"days":1e1`},
		{`"days":90`, `"days":0`}, {`"days":90`, `"days":91`}, {`"days":90`, `"days":"2"`},
		{`{"phrase":"elm","days":90}`, ``}, {`[{`, `[{"phrase":"one"},{`},
	} {
		if _, err := s.Parse([]byte(strings.Replace(command, edit[0], edit[1], 1))); err == nil {
			t.Errorf("accepted %v", edit)
		}
	}
}
func TestLookupQueryByteLimit(t *testing.T) {
	s := lookupSpec().Request
	c := Connector{Lookup: true}
	for _, n := range []int{MaxQueryBytes, MaxQueryBytes + 1} {
		raw := fmt.Sprintf(`{"m":"sample","text":{"queries":[{"phrase":"%s"}]}}`, strings.Repeat("x", n))
		in, err := s.Parse([]byte(raw))
		if (err == nil) != (n == MaxQueryBytes) {
			t.Fatal("byte boundary", n)
		}
		if err == nil {
			if _, err = c.Build(s, in, "native"); err != nil {
				t.Fatal("minimal request", err)
			}
		}
	}
}

func TestLookupRequiresOneCompleteInvoice(t *testing.T) {
	p := lookupSpec()
	in, err := p.Request.Parse([]byte(command))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(Connector{Lookup: true}, in, "peer")
	const body = `{"m":"peer","state":"done","items":"answer","cost":{"n":1}`
	const ref = `{"kind":"page","number":"one","where":"location"}`
	const full = body + `,"links":[` + ref + `]}`
	for _, raw := range []string{body + "}", body + `,"links":[]}`, full, strings.Replace(full, `"kind"`, `"label":"a","kind"`, 1)} {
		got, err := x.Response([]byte(raw))
		if err != nil || got.Evidence.State != meter.Verified || !got.Evidence.Units.SingleCall() {
			t.Fatal("lost invoice", err)
		}
	}
	if _, err := p.Exchange(Connector{}, in, "peer").Response([]byte(full)); err == nil {
		t.Fatal("unapproved response")
	}
	for _, edit := range [][2]string{
		{`,"cost":{"n":1}`, ``}, {`{"n":1}`, `null`}, {`{"n":1}`, `{"n":2}`}, {`{"n":1}`, `{"n":1,"actual":2}`}, {`{"n":1}`, `{"n":"1"}`},
		{`"peer"`, `"other"`}, {`"done"`, `"partial"`}, {`"answer"`, `" "`}, {`"answer"`, `null`},
		{`"links":`, `"extra":false,"links":`}, {`[` + ref + `]`, `null`}, {`"kind":`, `"label":"","kind":`},
		{`"kind":`, `"extra":null,"kind":`}, {`"page"`, `"media"`}, {`"one"`, `null`}, {`"location"`, `""`},
		{ref, ref + "," + strings.Replace(ref, "one", "two", 1)},
	} {
		if _, err := x.Response([]byte(strings.Replace(full, edit[0], edit[1], 1))); err == nil {
			t.Errorf("accepted %v", edit)
		}
	}
	x.recordLimit = 2
	if _, err = x.Response([]byte(strings.Replace(full, ref, ref+","+ref, 1))); err == nil {
		t.Fatal("repeated reference")
	}
	for _, field := range []struct {
		name  string
		limit int
	}{{"answer", 64 << 10}, {"location", 2048}, {"caption", 1024}} {
		titled := strings.Replace(full, `"kind":`, `"label":"caption","kind":`, 1)
		for _, n := range []int{field.limit, field.limit + 1} {
			_, err = x.Response([]byte(strings.Replace(titled, field.name, strings.Repeat("x", n), 1)))
			if (err == nil) != (n == field.limit) {
				t.Error("wrong bound", field.name, n)
			}
		}
	}
}
