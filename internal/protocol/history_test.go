package protocol

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

const queryItem = `{"kind":"ask","ref":"a","operation":"lookup","args":"{\"key\":\"one\"}"}`
const answerItem = `{"kind":"answer","ref":"a","value":"yes"}`
const contextItem = `{"speaker":"human","line":"hello"}`

func historySpec(t *testing.T) RequestSpec {
	t.Helper()
	s := sample().Protocol.Request
	s.ContentType = "text_or_array"
	err := contract.Decode([]byte(`{
  "actor":"speaker","text":"line","roles":["human","agent"],
  "tag":{"field":"kind","value":"turn"},
  "call_history":{"call":"ask","result":"answer","id":"ref","name":"operation",
   "arguments":"args","output":"value","functions":{"lookup":["key"]}}
}`), &s.Items)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.validate(); err != nil {
		t.Fatal(err)
	}
	return s
}

func transcript(items ...string) []byte {
	return []byte(`{"m":"client","text":[` + strings.Join(items, ",") + `]}`)
}

func TestHistoryIsAnExplicitTransportCapability(t *testing.T) {
	s := historySpec(t)
	plain, err := s.Parse(transcript(contextItem))
	if err != nil || plain.Tools || plain.CallHistory {
		t.Fatal("ordinary text reclassified")
	}
	q2 := strings.Replace(queryItem, `"a"`, `"b"`, 1)
	r2 := strings.Replace(answerItem, `"a"`, `"b"`, 1)
	body := strings.Join([]string{contextItem, queryItem, q2, r2, answerItem, contextItem}, ",")
	in, err := s.Parse(transcript(body))
	if err != nil || !in.CallHistory || in.Tools {
		t.Fatal("history became a live definition", err)
	}
	p := sample().Protocol
	p.Request = s
	c := Connector{Path: "/synthetic", CallHistory: true, Rename: map[string]string{"text": "turns"}}
	if err = c.Validate(p); err != nil {
		t.Fatal(err)
	}
	for _, native := range []string{"first", "second"} {
		wire, err := c.Build(s, in, native)
		if err != nil || !bytes.Contains(wire, []byte(`"turns":[`+body+`]`)) {
			t.Fatal("changed history", err)
		}
	}
	if p.Exchange(c, in, "first").AllowTools {
		t.Fatal("history granted tool output")
	}
	if _, err = (Connector{Tools: true}).Build(s, in, "first"); err == nil {
		t.Fatal("unauthorized connector")
	}
	if c.Validate(sample().Protocol) == nil {
		t.Fatal("connector opted into undeclared history")
	}
}

func TestHistoryRequiresClosedRounds(t *testing.T) {
	s := historySpec(t)
	q2 := strings.Replace(queryItem, `"a"`, `"b"`, 1)
	r2 := strings.Replace(answerItem, `"a"`, `"b"`, 1)
	for n, items := range [][]string{
		{queryItem}, {answerItem}, {queryItem, r2}, {queryItem, contextItem, answerItem},
		{queryItem, answerItem, queryItem, answerItem}, {queryItem, answerItem, answerItem},
		{queryItem, q2, r2, strings.Replace(q2, `"b"`, `"c"`, 1), answerItem},
		{strings.Replace(queryItem, "lookup", "other", 1), answerItem},
		{strings.Replace(queryItem, "key", "Key", 1), answerItem},
		{strings.Replace(queryItem, `\"one\"`, `{}`, 1), answerItem},
		{strings.Replace(queryItem, `\"one\"`, `\"one\",\"key\":\"two\"`, 1), answerItem},
		{strings.Replace(queryItem, `"ref"`, `"extra":true,"ref"`, 1), answerItem},
		{queryItem, strings.Replace(answerItem, `"yes"`, `[{"file":"x"}]`, 1)},
		{queryItem, strings.Replace(answerItem, `"yes"`, `null`, 1)},
		{queryItem, answerItem, strings.Replace(contextItem, "human", "system", 1)},
	} {
		if _, err := s.Parse(transcript(items...)); err == nil {
			t.Errorf("accepted invalid transcript %d", n)
		}
	}
}

func TestHistoryUsesRequestWideLimits(t *testing.T) {
	s := historySpec(t)
	var items []string
	for n := range maxCalls + 1 {
		id := fmt.Sprintf("%d", n)
		items = append(items, strings.Replace(queryItem, `"a"`, `"`+id+`"`, 1), strings.Replace(answerItem, `"a"`, `"`+id+`"`, 1))
	}
	if _, err := s.Parse(transcript(items[:2*maxCalls]...)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Parse(transcript(items...)); err == nil {
		t.Fatal("too many calls")
	}
	large := strings.Replace(answerItem, "yes", strings.Repeat("x", MaxFrame/2), 1)
	if _, err := s.Parse(transcript(queryItem, large)); err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(queryItem, `"a"`, `"b"`, 1)
	if _, err := s.Parse(transcript(queryItem, large, next, strings.Replace(large, `"a"`, `"b"`, 1))); err == nil {
		t.Fatal("combined byte limit")
	}
}

func TestRejectAmbiguousHistory(t *testing.T) {
	for _, change := range []func(*RequestSpec){
		func(s *RequestSpec) { s.Items.Tag = nil },
		func(s *RequestSpec) { s.Tools = "actions" },
		func(s *RequestSpec) { s.Items.History.ID = "Kind" },
		func(s *RequestSpec) { s.Items.History.Result = "turn" },
		func(s *RequestSpec) { s.Items.History.Functions = nil },
		func(s *RequestSpec) { s.Items.History.Functions["lookup"] = []string{"key", "KEY"} },
	} {
		s := historySpec(t)
		change(&s)
		if s.validate() == nil {
			t.Fatal("invalid declaration")
		}
	}
}
