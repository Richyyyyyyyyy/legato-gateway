package protocol

import (
	"bytes"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"strings"
	"testing"
)

const detailBill = `"new":2,"read":1,"write":3,"out":1,"split":{"short":3,"other":0}`
const detailBegin = `{"kind":"begin","data":{"m":"native","answer":[],"status":null,"bill":{` + detailBill + `}}}`
const detailDone = `{"kind":"done","change":{"status":"ok"},"bill":{"out":2}}`

func splitApproval(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p := phased(t).Protocol
	p.Usage.SeparateCacheWrite = true
	p.Usage.WriteDetail = &WriteDetail{"split", "short", "other"}
	c := Connector{Path: "/peer", Streaming: true, WriteDetail: &WriteDetail{"split", "short", "other"},
		MeterTest: &MeterTest{Observation: []byte(`{"bill":{` + detailBill + `}}`), Expected: &meter.Units{Input: 2, Cached: 1, CacheWrite: 3, Output: 1}}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func TestWriteDetailApproval(t *testing.T) {
	p, c := splitApproval(t)
	for _, bad := range []WriteDetail{{}, {"out", "one", "two"}, {"New", "one", "two"}, {"split", "A", "a"}, {"split", "bad.name", "other"}} {
		q := p
		q.Usage.WriteDetail = &bad
		if q.Validate() == nil {
			t.Fatal(bad)
		}
	}
	for _, change := range []func(*Connector){
		func(v *Connector) { v.WriteDetail = nil }, func(v *Connector) { v.WriteDetail = &WriteDetail{"split", "other", "short"} },
		func(v *Connector) { v.MeterTest = nil }, func(v *Connector) { v.Streaming = false }, func(v *Connector) { v.Envelope = "extra" },
		func(v *Connector) { v.Usage = &p.Usage },
	} {
		v := c
		change(&v)
		if v.Validate(p) == nil {
			t.Fatal("unpaired approval")
		}
	}
	p.Usage.WriteDetail = nil
	if c.Validate(p) == nil {
		t.Fatal("old protocol widened")
	}
	c.WriteDetail = nil
	if c.Validate(p) == nil {
		t.Fatal("old profile accepted nested invoice")
	}
}

func detailedResult(s string) []byte {
	return []byte(`{"m":"native","status":"ok","answer":[{"format":"plain","word":"hello"}],"bill":{` + s + `}}`)
}

func TestWriteDetailRequiresBothComponents(t *testing.T) {
	p, c := splitApproval(t)
	x := p.Exchange(c, Input{Model: "test"}, "native")
	b := detailedResult(detailBill)
	r, e := x.Response(b)
	if e != nil || r.Evidence.State != meter.Verified || r.Evidence.Units != *c.MeterTest.Expected || r.Final(r.Evidence) == nil || r.Final(meter.Evidence{State: meter.Conflict}) != nil {
		t.Fatal(e, r.Evidence)
	}
	for _, bad := range []string{
		`"other":0`, `"short":3`, `"short":null,"other":0`, `"short":3,"other":null`, `"short":3,"other":1`,
		`"short":2,"other":1`, `"short":2,"other":0`, `"short":3,"other":0,"extra":0`, `"Short":3,"other":0`,
		`"short":3,"other":0,"other":0`, `"short":"3","other":0`, `"short":3,"other":-1`,
	} {
		v := strings.Replace(detailBill, `"short":3,"other":0`, bad, 1)
		got, err := x.Response(detailedResult(v))
		if err == nil && got.Final(got.Evidence) != nil {
			t.Fatal("invalid detail escaped", bad)
		}
	}
	c.WriteDetail = nil
	if _, e = p.Exchange(c, Input{Model: "test"}, "native").Response(b); e == nil {
		t.Fatal("unapproved reply")
	}
}

func TestWriteDetailPhaseSeal(t *testing.T) {
	p, c := splitApproval(t)
	x := p.Exchange(c, Input{Model: "test"}, "native")
	for _, last := range []string{detailDone, strings.Replace(detailDone, `"out":2`, detailBill, 1)} {
		r, live, err := playPhases(x, detailBegin, openBlock, word, closeBlock, last, phaseEnd)
		if err != nil || !strings.Contains(live, `"split":`) || strings.Contains(live, "done") || r.Evidence.Units.CacheWrite != 3 || !bytes.Contains(r.Final(r.Evidence), []byte(phaseEnd)) || r.Final(meter.Evidence{}) != nil {
			t.Fatal(err, live, r.Evidence)
		}
	}
	for _, bad := range []string{`"out":2,"write":2`, `"out":2,"split":{"short":3,"other":0}`, `"out":2,"write":3,"split":{"short":3}`, `"out":2,"write":3,"split":{"short":0,"other":3}`, `"write":3`} {
		last := strings.Replace(detailDone, `"out":2`, bad, 1)
		r, live, e := playPhases(x, detailBegin, openBlock, word, closeBlock, last, phaseEnd)
		if strings.Contains(live, "done") || e == nil && r.Final(r.Evidence) != nil {
			t.Fatal("invalid terminal", bad)
		}
	}
}
