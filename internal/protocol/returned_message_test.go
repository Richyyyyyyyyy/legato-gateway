package protocol

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
)

func messageProtocol(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p := roundTripProtocol(t)
	p.Request.Items.Parts = &TextParts{Kind: "kind", Text: "value", ByRole: map[string]string{"bot": "print", "user": "prompt"}}
	p.Request.Items.History.Returned.Message = &ReturnedMessage{Speaker: "bot", PartList: "notes", TextList: "scores", Storage: "keep", NullCopy: "copy"}
	p.Request.FixedFlags = map[string]*bool{"keep": new(false)}
	c := Connector{Path: "/reply", ReturnedMessage: true, CallHistory: true, Tools: true, OptionConstraints: p.Request.OptionConstraints}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func messageRequest(items, defs string) []byte {
	return bytes.Replace(returnedRequest(items, defs), []byte(`"m":"test"`), []byte(`"m":"test","keep":false`), 1)
}

func TestReturnedMessageGrant(t *testing.T) {
	p, c := messageProtocol(t)
	in, err := p.Request.Parse(messageRequest(printResult, ""))
	if err != nil || in.returnedMessages != 1 || in.Tools || in.CallHistory || in.HasParent() {
		t.Fatal("history changed permissions", err)
	}
	if _, err = c.Build(p.Request, in, "native"); err != nil {
		t.Fatal(err)
	}
	old := roundTripProtocol(t)
	if c.Validate(old) == nil {
		t.Fatal("connector opted into missing shape")
	}
	missing := c
	missing.ReturnedMessage = false
	if missing.Validate(p) == nil || missing.AcceptsToolInput(in) {
		t.Fatal("missing connector approval")
	}
	if _, err := missing.Build(p.Request, in, "native"); err == nil {
		t.Fatal("unapproved build")
	}
	for _, edit := range []func(*Protocol){
		func(p *Protocol) { p.Request.FixedFlags["keep"] = new(true) },
		func(p *Protocol) { p.Request.Items.returnedMessage().NullCopy = "VALUE" },
		func(p *Protocol) { p.Request.Items.returnedMessage().Speaker = "user" },
		func(p *Protocol) { p.Request.Items.returnedMessage().TextList = "other" },
		func(p *Protocol) { p.Request.Items.Parts.ByRole["bot"] = "prompt" },
		func(p *Protocol) { p.Response.ReferencePrefix = "reply_" },
		func(p *Protocol) { p.Request.Items.Parts = nil },
	} {
		bad, _ := messageProtocol(t)
		edit(&bad)
		if bad.Validate() == nil {
			t.Fatal("ambiguous grant")
		}
	}
}

func TestReturnedMessageHistory(t *testing.T) {
	p, c := messageProtocol(t)
	full := strings.Replace(printResult, `"notes":[]`, `"notes":[],"scores":[],"copy":null`, 1)
	in, err := p.Request.Parse(messageRequest(full, ""))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := c.Build(p.Request, in, "native")
	if err != nil || bytes.Contains(wire, []byte("copy")) || !bytes.Contains(wire, []byte(`"scores":[]`)) {
		t.Fatal("unexpected projection", err)
	}
	if c.check(p.Request, bytes.Replace(wire, []byte("done"), []byte("lost"), 1), in, "native") == nil {
		t.Fatal("accepted changed text")
	}
	x := p.Exchange(c, in, "native")
	for _, bad := range []string{printResult, clockResult} {
		if _, err = x.Response(functionResponse(bad)); err == nil {
			t.Fatal("reused ID or granted a function")
		}
	}
	in, err = p.Request.Parse(messageRequest(full, clockTool))
	if err != nil {
		t.Fatal(err)
	}
	x = p.Exchange(c, in, "native")
	if _, err = x.Response(functionResponse(clockResult)); err != nil {
		t.Fatal(err)
	}
	if _, err = x.Response(functionResponse(strings.Replace(clockResult, "second", "one", 1))); err == nil {
		t.Fatal("reused message ID as call ID")
	}
	p.Request.Items.History.Returned.Message = nil
	if _, err = p.Request.Parse(messageRequest(printResult, "")); err == nil {
		t.Fatal("accepted without approval")
	}
}

func TestReturnedMessageRejectsExtras(t *testing.T) {
	p, _ := messageProtocol(t)
	for _, pair := range [][2]string{
		{`"ok"`, `"partial"`}, {`"bot"`, `"user"`}, {`"one"`, `""`}, {`"print"`, `"file"`},
		{`"done"`, `"  "`}, {`"done"`, `null`}, {`"notes":[]`, `"notes":[{}]`},
		{`"notes":[]`, `"scores":[]`}, {`"notes":[]`, `"notes":[],"scores":[1]`},
		{`"notes":[]`, `"notes":[],"copy":{}`}, {`"notes":[]`, `"notes":[],"extra":null`},
		{`"rid":`, `"phase":"extra","rid":`}, {`"rid":`, `"rid":"two","rid":`},
	} {
		if _, err := p.Request.Parse(messageRequest(strings.Replace(printResult, pair[0], pair[1], 1), "")); err == nil {
			t.Errorf("accepted %v", pair)
		}
	}
	for _, items := range []string{
		printResult + "," + strings.Replace(printResult, "one", "three", 1),
		printResult + "," + findResult + "," + findAnswer, findResult + "," + findAnswer + "," + printResult,
		clockResult + "," + printResult,
	} {
		if _, err := p.Request.Parse(messageRequest(items, "")); err == nil {
			t.Fatal("accepted duplicate, collision or pending call")
		}
	}
	for _, raw := range [][]byte{returnedRequest(printResult, ""), bytes.Replace(messageRequest(printResult, ""), []byte("false"), []byte("true"), 1)} {
		if _, err := p.Request.Parse(raw); err == nil {
			t.Fatal("missing explicit storage opt-out")
		}
	}
	for _, extra := range []string{"", "x"} {
		value := strings.Repeat("山", 21845) + "a" + extra
		_, err := p.Request.Parse(messageRequest(strings.Replace(printResult, "done", value, 1), ""))
		if (err == nil) != (extra == "") {
			t.Error("decoded byte limit")
		}
	}
}

func TestReturnedMessageSharesTranscript(t *testing.T) {
	p, c := messageProtocol(t)
	p.Request.Items.History.Returned.Decoded = "decoded"
	message := strings.Replace(printResult, "one", "text1", 1)
	message = strings.Replace(message, `"notes":[]`, `"notes":[],"copy":null`, 1)
	call := strings.TrimSuffix(findResult, "}") + `,"decoded":{"term":"lake","place":"here"}}`
	raw := messageRequest(message+","+call+","+findAnswer, clockTool)
	original := bytes.Clone(raw)
	in, err := p.Request.Parse(raw)
	if err != nil || !in.CallHistory || in.returnedMessages != 1 || !in.Tools {
		t.Fatal("lost capability", err)
	}
	for _, model := range []string{"first", "second"} {
		b, err := c.Build(p.Request, in, model)
		if err != nil || bytes.Contains(b, []byte("decoded")) || bytes.Contains(b, []byte("copy")) || !bytes.Contains(b, []byte("text1")) || !bytes.Contains(b, []byte("found")) {
			t.Fatal("bad projection", err)
		}
	}
	if !bytes.Equal(raw, original) {
		t.Fatal("mutated original history")
	}
	const part = `{"kind":"prompt","value":"a"}`
	for _, n := range []int{1023, 1024} {
		other := `{"actor":"user","parts":[` + strings.Repeat(part+",", n-1) + part + "]}"
		for _, items := range []string{message + "," + other, other + "," + message} {
			if _, err := p.Request.Parse(messageRequest(items, "")); (err == nil) != (n == 1023) {
				t.Fatal("wrong shared part limit", n)
			}
		}
	}
}

func answers(n int, text string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = strings.NewReplacer(`"one"`, fmt.Sprintf(`"msg-%d"`, i), `"done"`, `"`+text+`"`).Replace(printResult)
	}
	return strings.Join(parts, ",")
}

func TestReturnedMessageLimitEncoding(t *testing.T) {
	for _, bad := range []string{"null", "0", "-1", "1.0", "33", `"2"`, "true"} {
		var m ReturnedMessage
		var c Connector
		if json.Unmarshal([]byte(`{"max_messages":`+bad+"}"), &m) == nil ||
			json.Unmarshal([]byte(`{"max_returned_messages":`+bad+"}"), &c) == nil {
			t.Errorf("accepted limit %s", bad)
		}
	}
}

func TestReturnedMessageLimitApproval(t *testing.T) {
	p, c := messageProtocol(t)
	if _, err := p.Request.Parse(messageRequest(answers(2, "ok"), "")); err == nil {
		t.Fatal("default expanded")
	}
	c.ReturnedLimit = 2
	if c.Validate(p) == nil || c.Validate(roundTripProtocol(t)) == nil {
		t.Fatal("unmatched connector limit")
	}
	p.Request.Items.History.Returned.Message.MaxMessages = 2
	if p.Validate() != nil || c.Validate(p) != nil {
		t.Fatal("matched limits refused")
	}
	in, err := p.Request.Parse(messageRequest(answers(2, "ok"), ""))
	if err != nil || in.returnedMessages != 2 || !c.AcceptsToolInput(in) {
		t.Fatal("missing bounded history", err)
	}
	for _, n := range []messageLimit{0, 1, 3} {
		c.ReturnedLimit = n
		if n < 2 && c.AcceptsToolInput(in) {
			t.Fatal("narrower connector granted multiple messages")
		}
		if c.Validate(p) == nil {
			t.Fatal("mismatched limit")
		}
		if _, err = c.Build(p.Request, in, "native"); err == nil {
			t.Fatal("unapproved transport")
		}
	}
	p.Request.Items.History.Returned.Message.MaxMessages = 33
	if p.Validate() == nil {
		t.Fatal("invalid host limit")
	}
}

func TestReturnedMessageCountAndBytes(t *testing.T) {
	p, c := messageProtocol(t)
	p.Request.Items.History.Returned.Message.MaxMessages = 32
	c.ReturnedLimit = 32
	exact := answers(8, strings.Repeat("山", 21845)+"x")
	short := answers(32, "text")
	for _, items := range []string{short, exact, short + "," + findResult + "," + findAnswer} {
		in, err := p.Request.Parse(messageRequest(items, ""))
		if err != nil {
			t.Fatal("boundary rejected", err)
		}
		if _, err = c.Build(p.Request, in, "native"); err != nil {
			t.Fatal(err)
		}
	}
	for _, items := range []string{
		short + "," + printResult, exact + "," + strings.Replace(printResult, "done", "x", 1),
		strings.Replace(short, "msg-31", "msg-0", 1),
		strings.Replace(short, "msg-31", "first", 1) + "," + findResult + "," + findAnswer,
		findResult + "," + findAnswer + "," + strings.Replace(short, "msg-31", "one", 1),
		strings.Replace(short, `"value":"text"`, `"value":"text","copy":false`, 1),
	} {
		if _, err := p.Request.Parse(messageRequest(items, "")); err == nil {
			t.Fatal("accepted excess, collision or malformed copy")
		}
	}
}
