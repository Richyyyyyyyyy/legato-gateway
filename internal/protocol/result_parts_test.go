package protocol

import (
	"bytes"
	"strings"
	"testing"
)

const resultList = `[{"kind":"prompt","value":"oak"},{"kind":"prompt","value":"elm"}]`

func typedResults(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p, c := messageProtocol(t)
	p.Request.Items.Parts.Result = "prompt"
	c.ResultPart = "prompt"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func answerParts(raw string) []byte {
	return messageRequest(findResult+","+strings.Replace(findAnswer, `"found"`, raw, 1), "")
}

func TestResultPartsAreSeparateFromNewCalls(t *testing.T) {
	p, c := typedResults(t)
	legacy, peer := messageProtocol(t)
	if _, err := legacy.Request.Parse(answerParts(resultList)); err == nil {
		t.Fatal("widened previous input")
	}
	if c.Validate(legacy) == nil {
		t.Fatal("connector widened protocol")
	}
	if err := peer.Validate(p); err != nil {
		t.Fatal("lost string-only target", err)
	}
	in, err := p.Request.Parse(answerParts(resultList))
	if err != nil || in.Tools || !in.CallHistory || !c.AcceptsToolInput(in) || peer.AcceptsToolInput(in) {
		t.Fatal("unexpected grant", err)
	}
	if _, err := peer.Build(p.Request, in, "native"); err == nil {
		t.Fatal("missing grant")
	}
	if _, err := p.Exchange(c, in, "native").Response(functionResponse(clockResult)); err == nil {
		t.Fatal("authorized live tool")
	}
	out, err := c.Build(p.Request, in, "native")
	if err != nil || !bytes.Contains(out, []byte(resultList)) {
		t.Fatal("changed result", err)
	}
	changed := bytes.Replace(out, []byte("oak"), []byte("ash"), 1)
	if c.check(p.Request, changed, in, "native") == nil {
		t.Fatal("changed part passed round trip")
	}
}
func TestResultPartGrantKeepsStringResults(t *testing.T) {
	p, c := typedResults(t)
	_, peer := messageProtocol(t)
	str, err := p.Request.Parse(answerParts(`"found"`))
	if err != nil || !peer.AcceptsToolInput(str) || !c.AcceptsToolInput(str) {
		t.Fatal("lost prior result")
	}
}

func TestResultPartsRefuseExtraContent(t *testing.T) {
	p, c := typedResults(t)
	for _, bad := range []string{
		`null`, `[]`, `{}`, `["text"]`, `[{}]`, `[[{"kind":"prompt","value":"oak"}]]`,
		`[{"kind":"file","value":"oak"}]`, `[{"kind":"prompt","value":" "}]`,
		`[{"kind":"prompt","value":"a","extra":0}]`, `[{"kind":"prompt","value":"a","value":"b"}]`,
		`[{"kind":"prompt","value":"a"},{"kind":"print","value":"b"}]`,
	} {
		if _, err := p.Request.Parse(answerParts(bad)); err == nil {
			t.Fatal("unapproved result", bad)
		}
	}
	for _, bad := range []string{
		strings.Replace(string(answerParts(resultList)), `"cid":"first"`, `"cid":"other"`, 1),
		strings.Replace(string(answerParts(resultList)), `"output":`, `"extra":null,"output":`, 1),
	} {
		if _, err := p.Request.Parse([]byte(bad)); err == nil {
			t.Fatal("invalid group")
		}
	}
	c.CallHistory, c.Tools = false, false
	if c.Validate(p) == nil {
		t.Fatal("array without history approval")
	}
	p.Request.Items.Parts.Result = "other"
	if p.Validate() == nil {
		t.Fatal("undeclared kind")
	}
}

func TestResultPartsShareTheExistingBudgets(t *testing.T) {
	p, _ := typedResults(t)
	const part = `{"kind":"prompt","value":"x"}`
	group := func(n int) []byte {
		a := `[` + strings.Repeat(part+",", n-1) + part + `]`
		return messageRequest(`{"actor":"user","parts":[`+part+`]},`+findResult+","+strings.Replace(findAnswer, `"found"`, a, 1), "")
	}
	if _, err := p.Request.Parse(group(1023)); err != nil {
		t.Fatal("allowed part count", err)
	}
	if _, err := p.Request.Parse(group(1024)); err == nil {
		t.Fatal("reset message budget")
	}
	left := MaxFrame - len(`{"term":"lake","place":"here"}`) - len("elm")
	for _, n := range []int{left, left + 1} {
		text := strings.Repeat("界", n/3) + strings.Repeat("x", n%3)
		_, err := p.Request.Parse(answerParts(strings.Replace(resultList, "oak", text, 1)))
		if (err == nil) != (n == left) {
			t.Fatal("wrong decoded history budget", n, err)
		}
	}
}

func TestResultPartsFollowContentRename(t *testing.T) {
	p, c := typedResults(t)
	// Returned assistant message projection has separate transport rules.
	// This request contains only paired function history.
	p.Request.Items.History.Returned.Message = nil
	c.ReturnedMessage = false
	c.Rename = map[string]string{p.Request.Content: "dialog", p.Request.Model: "peer_model"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	in, err := p.Request.Parse(answerParts(resultList))
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Build(p.Request, in, "native")
	if err != nil {
		t.Fatal("approved content mapping", err)
	}
	body, err := parseObject(out)
	if err != nil || body[p.Request.Content] != nil || !bytes.Contains(body["dialog"], []byte(resultList)) {
		t.Fatal("lost or reordered history")
	}
	changed := bytes.Replace(out, []byte("oak"), []byte("ash"), 1)
	if c.check(c.wireSpec(p.Request, object{}), changed, in, "native") == nil {
		t.Fatal("changed result passed a mapped round trip")
	}
}
