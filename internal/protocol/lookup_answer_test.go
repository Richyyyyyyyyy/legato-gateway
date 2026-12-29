package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestLookupAnswerRequiresExplicitProjection(t *testing.T) {
	for _, flag := range []string{"null", "false", "1", `"true"`} {
		var refs LookupReferences
		if err := json.Unmarshal([]byte(`{"project_answer":`+flag+`}`), &refs); err == nil {
			t.Errorf("accepted %s", flag)
		}
	}
	p := lookupSpec()
	p.Request.DefaultLimit = 2
	in, err := p.Request.Parse([]byte(command))
	if err != nil {
		t.Fatal(err)
	}
	const reply = `{"m":"peer","state":"done","items":"answer","cost":{"n":1}`
	x := p.Exchange(Connector{Lookup: true}, in, "peer")
	old, err := x.Response([]byte(reply + `,"links":[]}`))
	if err != nil || string(old.Final(old.Evidence)) != `{"cost":{"n":1},"items":"answer","links":[],"m":"sample","state":"done"}` {
		t.Fatal("original contract changed")
	}
	p.Response.Lookup.ProjectAnswer = true
	if err = p.Validate(); err != nil {
		t.Fatal(err)
	}
	x = p.Exchange(Connector{Lookup: true}, in, "peer")
	const refs = `[{"kind":"page","number":"n","where":"place"},{"kind":"page","number":"m","label":"B","where":"elsewhere"}]`
	for _, tail := range []string{`}`, `,"links":[]}`, ",\"links\":[ \t\n ]}", `,"links":` + refs + `}`} {
		got, err := x.Response([]byte(reply + tail))
		if err != nil || got.Evidence != old.Evidence {
			t.Fatal("lost invoice", err)
		}
		want := `{"items":"answer"}`
		if strings.Contains(tail, refs) {
			want = `{"items":"answer","links":` + refs + `}`
		}
		if string(got.Final(got.Evidence)) != want {
			t.Error("changed projection", tail)
		}
		for _, e := range []meter.Evidence{{}, {State: meter.Conflict}, {State: meter.Verified}} {
			if got.Final(e) != nil {
				t.Error("released answer without matching evidence")
			}
		}
	}
}

func TestLookupAnswerChecksWholeInput(t *testing.T) {
	p := lookupSpec()
	p.Request.DefaultLimit = 2
	p.Response.Lookup.ProjectAnswer = true
	x := p.Exchange(Connector{Lookup: true}, Input{Limit: 2, Model: "sample"}, "peer")
	const item = `{"kind":"page","number":"n","where":"place"}`
	const full = `{"m":"peer","state":"done","items":"answer","links":[` + item + `],"cost":{"n":1}}`
	for _, edit := range [][2]string{
		{`"peer"`, `"other"`}, {`"done"`, `"invalid"`}, {`"answer"`, `null`},
		{`"links":`, `"unknown":0,"links":`}, {item, item + "," + item}, {`"place"`, `""`},
		{`"kind":`, `"extra":null,"kind":`}, {`"n":1`, `"n":1,"secret":2`},
		{`"n":1`, `"n":2`}, {`"n":1`, `"n":"1"`}, {`"n":1`, `"n":1.0`},
		{`"n":1`, `"n":1,"n":1`}, {`"n":1`, `"unknown":1`}, {`,"cost":{"n":1}`, ""},
	} {
		if _, err := x.Response([]byte(strings.Replace(full, edit[0], edit[1], 1))); err == nil {
			t.Errorf("accepted %q", edit)
		}
	}
}
