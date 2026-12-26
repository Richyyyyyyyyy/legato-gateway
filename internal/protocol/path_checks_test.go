package protocol

import (
	"strings"
	"testing"
)

func TestSharedGuardVisitsAreChargedPerPath(t *testing.T) {
	p := sample().Protocol
	p.Response.Guards = []Guard{
		{Path: "rows.*.kind", Values: []string{"word"}},
		{Path: "rows.*.legacy", Absent: true},
		{Path: "extra.legacy", Absent: true},
	}
	// Two paths each visit the array and its 1,023 elements.
	rows := strings.Repeat(`{"kind":"word"},`, 1022) + `{"kind":"word"}`
	for _, extra := range []string{"", `,"extra":{}`} {
		o, err := parseObject([]byte(`{"rows":[` + rows + `]` + extra + `}`))
		if err != nil || p.accepts(o) != (extra == "") {
			t.Fatal("guard budget", extra, err)
		}
	}
}

func TestSharedGuardChecksAllSiblings(t *testing.T) {
	p := sample().Protocol
	p.Response.Guards = []Guard{
		{Path: "rows.*.kind", Values: []string{"word"}},
		{Path: "mode", Values: []string{"text"}},
		{Path: "rows.*.more.*.value", Values: []string{"x"}},
		{Path: "rows.*.legacy", Absent: true},
	}
	for _, tc := range []struct {
		raw string
		ok  bool
	}{
		{`{}`, true},
		{`{"rows":[]}`, true},
		{`{"rows":[{"kind":"word","legacy":null},{"k\u0069nd":"word","more":[{"value":"x"}]}]}`, true},
		{`{"rows":[{"kind":"word"},{}]}`, false},
		{`{"rows":[{"kind":"word","more":null}]}`, false},
		{`{"rows":[{"kind":"word","more":[{"value":"x"},{}]}]}`, false},
		{`{"rows":[{"kind":"word","\u212aind":"word"}]}`, false},
		{`{"rows":[{"LEGACY":null,"kind":"word"}]}`, false},
		{`{"rows":[{"kind":"word","more":[{"value":"x","Value":"x"}]}]}`, false},
		{`{"rows":{"*":{"kind":"word"}}}`, false},
	} {
		o, err := parseObject([]byte(tc.raw))
		if err != nil || p.accepts(o) != tc.ok {
			t.Errorf("%s: expected %t, parse error %v", tc.raw, tc.ok, err)
		}
	}
}

func TestSharedSelectorChecksAllBranches(t *testing.T) {
	for _, tc := range []struct {
		raw string
		ok  bool
	}{
		{`{"rows":[{"parts":[{"name":"a"}],"status":"ok"}]}`, true},
		{`{"rows":[{"parts":[]}]}`, true},
		{`{"rows":[{"parts":[{},{}]}]}`, false},
		{`{"rows":[{"parts":{"0":{}}}]}`, false},
		{`{"rows":[{"parts":[{"name":"a","Name":"a"}]}]}`, false},
		{`{"rows":[{"parts":[{}],"status":"ok","\u017ftatus":"ok"}]}`, false},
		{`{"rows":[{},{}]}`, false},
	} {
		o, err := parseObject([]byte(tc.raw))
		if err != nil || o.oneResult("rows.0.parts.0", "rows.0.status", "rows.0.parts.0.name") != tc.ok {
			t.Errorf("%s: expected %t, parse error %v", tc.raw, tc.ok, err)
		}
	}
}

func TestGuardedTextRejectsNestedCallsBeforeDelivery(t *testing.T) {
	x := guardedExchange(t)
	for _, key := range []string{"calls", "Calls"} {
		reply := `{"m":"native","rows":[{"answer":{"` + key + `":[{"name":"a","args":"{}"}]},"status":"invoked"}]}`
		if _, err := x.Response([]byte(reply)); err == nil {
			t.Fatal("unexpected JSON call", key)
		}
		chunk := `{"rows":[{"piece":{"` + key + `":[{"i":0,"name":"a","args":"{}"}]}}]}`
		_, err := x.Stream(strings.NewReader("data: "+chunk+"\n\n"), func([]byte) error { t.Fatal("unexpected call emitted", key); return nil })
		if err == nil {
			t.Fatal("unexpected streamed call", key)
		}
	}
}
