package protocol

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

const approvedOptions = `"enum_objects":{"mode":{"depth":["short","long"],"format":["brief"]}},"fixed_flags":{"keep":false,"audit":true}`

func optionPair(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p := sample().Protocol
	if err := contract.Decode([]byte(`{"model":"m","content":"text","content_type":"text","limit":"limit","default_limit":8,"stream":"live",`+approvedOptions+`}`), &p.Request); err != nil {
		t.Fatal(err)
	}
	var c Connector
	if err := contract.Decode([]byte(`{"path":"/ask",`+approvedOptions+`}`), &c); err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func TestConstrainedOptions(t *testing.T) {
	p, c := optionPair(t)
	c.Rename = map[string]string{"mode": "selection", "keep": "remember"}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"m":"client","text":"hi","mode":{"depth":"short", "format":"brief"},"keep":false}`)
	input, err := p.Request.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	clear(raw)
	for _, target := range []string{"a", "b"} {
		out, err := c.Build(p.Request, input, target)
		if err != nil || !bytes.Contains(out, []byte(`"remember":false`)) || !bytes.Contains(out, []byte(`"selection":`)) {
			t.Fatal(string(out), err)
		}
		wire := c.wireSpec(p.Request, object{})
		for _, change := range [][2]string{
			{`"short"`, `"long"`}, {`"short"`, `"invalid"`}, {`"remember":false,`, ""}, {`"remember":false`, `"remember":true`}, {`"remember":false`, `"remember":false,"audit":true`},
		} {
			changed := bytes.Replace(out, []byte(change[0]), []byte(change[1]), 1)
			if c.check(wire, changed, input, target) == nil {
				t.Fatal("allowed changed option", change)
			}
		}
	}
	if _, err := (Connector{}).Build(p.Request, input, "native"); err == nil {
		t.Fatal("missing connector approval")
	}
}

func TestBoundedOptionValues(t *testing.T) {
	p, _ := optionPair(t)
	parse := func(extra string) error {
		_, err := p.Request.Parse([]byte(`{"m":"client","text":"hi"` + extra + `}`))
		return err
	}
	for _, ok := range []string{"", `,"keep":false,"audit":true`, `,"mode":{"format":"brief"}`} {
		if err := parse(ok); err != nil {
			t.Fatal(ok, err)
		}
	}
	for _, extra := range []string{
		`"keep":true`, `"audit":false`, `"keep":0`, `"keep":"false"`, `"keep":null`, `"Keep":false`,
		`"mode":null`, `"mode":{}`, `"mode":[]`, `"mode":{"depth":"LONG"}`, `"mode":{"other":"short"}`,
		`"mode":{"Depth":"long"}`, `"mode":{"depth":"long","d\u0065pth":"short"}`,
		`"mode":{"depth":{}}`, `"mode":{"depth":["short"]}`, `"mode":{"depth":null}`,
		`"mode":{"depth":"short","format":true}`,
	} {
		if parse(","+extra) == nil {
			t.Fatal("accepted", extra)
		}
	}
	object := `{"depth":"long"}`
	for _, n := range []int{4096, 4097} {
		raw := strings.Replace(object, "{", "{"+strings.Repeat(" ", n-len(object)), 1)
		if ok := parse(`,"mode":`+raw) == nil; ok != (n == 4096) {
			t.Fatal(n)
		}
	}
}

func TestConstrainedOptionDeclarations(t *testing.T) {
	for _, change := range []func(*RequestSpec){
		func(s *RequestSpec) { s.FixedFlags["keep"] = nil },
		func(s *RequestSpec) { s.FixedFlags["M"] = new(bool) },
		func(s *RequestSpec) { s.Options = map[string]string{"MODE": "text"} },
		func(s *RequestSpec) { s.EnumObjects["mode"] = nil },
		func(s *RequestSpec) { s.EnumObjects["mode"]["Depth"] = []string{"low"} },
		func(s *RequestSpec) { s.EnumObjects["mode"]["depth"] = []string{"low", "low"} },
		func(s *RequestSpec) { s.EnumObjects["mode"]["depth"] = []string{"*"} },
		func(s *RequestSpec) { s.EnumObjects["mode"]["depth"] = nil },
		func(s *RequestSpec) {
			for i := range 9 {
				s.EnumObjects["mode"][fmt.Sprintf("f%d", i)] = []string{"ok"}
			}
		},
		func(s *RequestSpec) {
			for i := range 17 {
				s.EnumObjects["mode"]["depth"] = append(s.EnumObjects["mode"]["depth"], fmt.Sprint(i))
			}
		},
		func(s *RequestSpec) {
			for i := range 14 {
				s.FixedFlags[fmt.Sprintf("f%d", i)] = new(bool)
			}
		},
	} {
		p, _ := optionPair(t)
		change(&p.Request)
		if p.Validate() == nil {
			t.Fatal("accepted invalid constraint")
		}
	}
}
