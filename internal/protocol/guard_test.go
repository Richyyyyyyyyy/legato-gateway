package protocol

import (
	"strings"
	"testing"
)

func TestGuardStopsDisallowedNamedProgressBeforeWriting(t *testing.T) {
	x := sample()
	x.Protocol.Stream = &StreamSpec{EventField: "kind", Events: []string{"part"}, Terminal: "last", Envelope: "final"}
	x.Protocol.Response.Guards = []Guard{
		{Path: "item.kind", Values: []string{"text"}},
		{Path: "final.outputs.*.kind", Values: []string{"text"}},
		{Path: "final.outputs.*.parts.*.kind", Values: []string{"word"}},
		{Path: "extra", Absent: true},
	}
	if err := x.Protocol.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{
		`"item":{"kind":"action"}`,
		`"item":{}`,
		`"final":{"outputs":[{"kind":"text"},{"kind":"action"}]}`,
		`"final":{"outputs":[{"kind":"text","parts":[{"kind":"action"}]}]}`,
		`"extra":{"kind":"private"}`,
	} {
		frame := "data: {\"kind\":\"part\"," + field + "}\n\n"
		_, err := x.Stream(strings.NewReader(frame), func([]byte) error { t.Fatal("unapproved progress exposed"); return nil })
		if err == nil {
			t.Fatal(field)
		}
	}
}

func TestGuardEnforcesAllSelectorLevels(t *testing.T) {
	x := sample()
	x.Protocol.Response.Result = "outer.0.items.0.answer"
	x.Protocol.Response.Finish = "outer.0.items.0.end"
	x.Protocol.Stream.Chunk = "outer.0.items.0.part"
	nested := `{"outer":[{"items":[{"part":{},"end":null},{"part":{},"end":"ok"}]}]}`
	_, err := x.Stream(strings.NewReader("data: "+nested+"\n\n"), func([]byte) error { t.Fatal("nested second choice"); return nil })
	if err == nil {
		t.Fatal("unverified completion")
	}
	x.Protocol.Stream = &StreamSpec{EventField: "kind", Events: []string{"progress"}, Terminal: "last", Envelope: "final"}
	_, err = x.Stream(strings.NewReader(`data: {"kind":"progress","final":`+nested+"}\n\n"), func([]byte) error { t.Fatal("progress contained second result"); return nil })
	if err == nil {
		t.Fatal("unverified completion")
	}
}
