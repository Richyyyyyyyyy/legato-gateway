package protocol

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

const groupTurn = `{"speaker":"agent","line":null,"calls":[{"ref":"a","kind":"invoke","method":{"name":"lookup","args":"{\"key\":\"one\"}"}}]}`
const groupResult = `{"speaker":"reply","to":"a","line":"yes"}`

func groupedSpec(t *testing.T) RequestSpec {
	t.Helper()
	s := sample().Protocol.Request
	s.ContentType = "array"
	err := contract.Decode([]byte(`{
  "actor":"speaker","text":"line","roles":["human","agent"],
  "grouped_history":{"speaker":"agent","calls":"calls","id":"ref",
    "tag":{"field":"kind","value":"invoke"},"method":"method",
    "name":"name","arguments":"args","result":"reply","result_id":"to",
    "functions":{"lookup":["key"]}}
}`), &s.Items)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.validate(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGroupedHistoryNeedsItsOwnGrant(t *testing.T) {
	s := groupedSpec(t)
	plain, err := s.Parse(transcript(contextItem))
	if err != nil || plain.CallHistory || plain.Tools {
		t.Fatal("ordinary message required history", err)
	}
	c := Connector{Path: "/peer", CallHistory: true, Rename: map[string]string{"text": "records"}}
	for _, text := range []string{"", `"line":null,`, `"line":"",`, `"line":"checking",`} {
		first := strings.Replace(groupTurn, `"line":null,`, text, 1)
		body := strings.Join([]string{contextItem, first, groupResult, contextItem}, ",")
		in, err := s.Parse(transcript(body))
		if err != nil || !in.CallHistory || in.Tools {
			t.Fatal("invalid history facts", err)
		}
		if _, err = s.Build(in, "first"); err == nil {
			t.Fatal("history accepted without a grant")
		}
		wire, err := c.Build(s, in, "first")
		if err != nil || !bytes.Contains(wire, []byte(`"records":[`+body+`]`)) {
			t.Fatal("changed grouped calls", err)
		}
	}
}

func TestGroupedHistoryRejectsOpenOrAmbiguousTurns(t *testing.T) {
	s := groupedSpec(t)
	second := strings.Replace(groupTurn, `"a"`, `"b"`, 1)
	reply := strings.Replace(groupResult, `"a"`, `"b"`, 1)
	for n, items := range [][]string{
		{groupTurn}, {groupResult}, {groupTurn, reply}, {groupTurn, contextItem, groupResult},
		{groupTurn, second, groupResult, reply}, {groupTurn, groupResult, groupTurn, groupResult},
		{groupTurn, groupResult, groupResult}, {groupTurn, strings.Replace(groupResult, "reply", "human", 1)},
		{groupTurn, strings.Replace(groupResult, `"yes"`, `"  "`, 1)},
		{groupTurn, strings.Replace(groupResult, `"yes"`, `[{"file":"x"}]`, 1)},
		{groupTurn, strings.Replace(groupResult, `"to":`, `"TO":"a","to":`, 1)},
		{`{"speaker":"agent","calls":[]}`}, {`{"speaker":"reply","line":"yes"}`},
	} {
		if _, err := s.Parse(transcript(items...)); err == nil {
			t.Errorf("accepted transcript %d", n)
		}
	}
	for _, pair := range [][2]string{
		{"agent", "human"}, {"null", "[]"}, {`"line":null`, `"extra":null`},
		{`"a"`, `"a b"`}, {"invoke", "other"}, {"lookup", "other"},
		{`\"one\"`, `0`}, {`\"one\"`, `\"one\",\"key\":\"two\"`},
		{`"ref":`, `"extra":null,"ref":`}, {`"name":`, `"extra":null,"name":`},
	} {
		if _, err := s.Parse(transcript(strings.Replace(groupTurn, pair[0], pair[1], 1), groupResult)); err == nil {
			t.Error("accepted", pair)
		}
	}
}

func TestGroupedHistorySharesLimitsAcrossTurns(t *testing.T) {
	s := groupedSpec(t)
	var turns []string
	for n := range maxCalls + 1 {
		id := fmt.Sprintf(`"%d"`, n)
		turns = append(turns, strings.Replace(groupTurn, `"a"`, id, 1), strings.Replace(groupResult, `"a"`, id, 1))
	}
	if _, err := s.Parse(transcript(turns[:2*maxCalls]...)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Parse(transcript(turns...)); err == nil {
		t.Fatal("too many calls")
	}
	large := strings.Repeat("x", MaxFrame-2*len(`{"key":"one"}`)-len("yes"))
	turns[1] = strings.Replace(turns[1], "yes", large, 1)
	if _, err := s.Parse(transcript(turns[:4]...)); err != nil {
		t.Fatal(err)
	}
	turns[3] = strings.Replace(turns[3], "yes", "more", 1)
	if _, err := s.Parse(transcript(turns[:4]...)); err == nil {
		t.Fatal("combined history too large")
	}
}

func TestGroupedHistoryRejectsAmbiguousDeclarations(t *testing.T) {
	for n, change := range []func(*RequestSpec){
		func(s *RequestSpec) { s.Items.Grouped.Speaker = "other" },
		func(s *RequestSpec) { s.Items.Grouped.Result = "Human" },
		func(s *RequestSpec) { s.Items.Grouped.Calls = "Line" },
		func(s *RequestSpec) { s.Items.Grouped.Method = "Kind" },
		func(s *RequestSpec) { s.Items.Grouped.Name = "ARGS" },
		func(s *RequestSpec) { s.Items.Grouped.Tag.Value = "" },
		func(s *RequestSpec) { s.Items.Grouped.Functions = nil },
		func(s *RequestSpec) { s.Items.Tag = &ItemTag{Field: "kind", Value: "note"} },
		func(s *RequestSpec) { s.Items.History = historySpec(t).Items.History },
		func(s *RequestSpec) { s.Tools = "actions" },
	} {
		s := groupedSpec(t)
		change(&s)
		if s.validate() == nil {
			t.Errorf("accepted declaration %d", n)
		}
	}
}
