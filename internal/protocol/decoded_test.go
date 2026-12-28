package protocol

import (
	"bytes"
	"strings"
	"testing"
)

func TestReturnDecodedArgumentsOnlyAsACheckedCopy(t *testing.T) {
	p := roundTripProtocol(t)
	mirror := `,"copy":{"place":"here","term":"l\u0061ke"}`
	record := strings.TrimSuffix(findResult, "}") + mirror + "}"
	raw := returnedRequest(record+","+findAnswer, clockTool)
	original := bytes.Clone(raw)
	if _, err := p.Request.Parse(raw); err == nil {
		t.Fatal("admitted copy without declaration")
	}
	p.Request.Items.History.Returned.Decoded = "copy"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	in, err := p.Request.Parse(raw)
	if err != nil || !in.CallHistory || !in.Tools || in.projected == nil {
		t.Fatal("missing projection", err)
	}
	c := Connector{Tools: true, CallHistory: true, Rename: map[string]string{"text": "turns"}}
	for _, model := range []string{"first", "second"} {
		data, err := c.Build(p.Request, in, model)
		if err != nil || bytes.Contains(data, []byte(`"copy"`)) || !bytes.Contains(data, []byte(`"turns"`)) ||
			!bytes.Contains(data, []byte(`"args":"{\"term\":\"lake\",\"place\":\"here\"}"`)) {
			t.Fatal("changed arguments", err)
		}
	}
	if !bytes.Equal(raw, original) {
		t.Fatal("mutated original")
	}
}

func TestDecodedObjectSizeLimit(t *testing.T) {
	p := roundTripProtocol(t)
	p.Request.Items.History.Returned.Decoded = "copy"
	core := `"term":"lake","place":"here"`
	for _, size := range []int{MaxFrame, MaxFrame + 1} {
		mirrored := "{" + strings.Repeat(" ", size-2-len(core)) + core + "}"
		record := strings.TrimSuffix(findResult, "}") + `,"copy":` + mirrored + "}"
		_, err := p.Request.Parse(returnedRequest(record+","+findAnswer, clockTool))
		if (err == nil) != (size == MaxFrame) {
			t.Fatal(size, err)
		}
	}
}

func TestDecodedArgumentsRequireAnExactCompletedCall(t *testing.T) {
	p := roundTripProtocol(t)
	p.Request.Items.History.Returned.Decoded = "copy"
	prefix := strings.TrimSuffix(findResult, "}")
	for _, v := range []string{`null`, `[]`, `{}`, `{"term":"oak","place":"here"}`,
		`{"term":"lake","Place":"here"}`, `{"term":"lake","place":true}`,
		`{"term":"lake","place":"here","extra":1}`, `{"term":"lake","term":"lake","place":"here"}`} {
		item := prefix + `,"copy":` + v + "}"
		if _, err := p.Request.Parse(returnedRequest(item+","+findAnswer, clockTool)); err == nil {
			t.Fatal("unexpected copy", v)
		}
	}
	short := `{"kind":"invoke","cid":"first","method":"clock","args":"{}","copy":{}}`
	if _, err := p.Request.Parse(returnedRequest(short+","+findAnswer, clockTool)); err == nil {
		t.Fatal("copy on a short item")
	}
	p.Request.Items.History.Returned.Decoded = "Args"
	if p.Validate() == nil {
		t.Fatal("copy aliases the original")
	}
}
