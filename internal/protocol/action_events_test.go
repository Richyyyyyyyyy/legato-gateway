package protocol

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func eventTestPair() (Protocol, Connector) {
	p, c := fixedTestPair()
	p.Request.Action.Events = &ActionEvents{Query: "format=events", RetainCached: true}
	c.ActionEvents = &ActionEvents{Query: "format=events", RetainCached: true}
	c.Streaming = true
	return p, c
}

func TestFixedActionEventApproval(t *testing.T) {
	p, c := eventTestPair()
	if p.Validate() != nil || c.Validate(p) != nil {
		t.Fatal("paired event declarations refused")
	}
	for _, s := range []string{"", "format", "=events", "format=", "format=f&format=g", "Format=events", "fmt=x+y", "q=%61", "format=events?extra", "a=b=c", "a=b#part", "a=/", "a=b\n"} {
		x, y := eventTestPair()
		x.Request.Action.Events.Query = s
		y.ActionEvents.Query = s
		if x.Validate() == nil || y.Validate(x) == nil {
			t.Fatal("unexpected query approval", s)
		}
	}
	for i, change := range []func(*Connector){
		func(c *Connector) { c.ActionEvents = nil },
		func(c *Connector) { c.ActionEvents.Query = "format=other" },
		func(c *Connector) { c.ActionEvents.RetainCached = false },
		func(c *Connector) { c.Streaming = false },
	} {
		_, bad := eventTestPair()
		change(&bad)
		if bad.Validate(p) == nil {
			t.Fatal("incompatible stream approval", i)
		}
	}
	old, _ := fixedTestPair()
	if c.Validate(old) == nil || c.Validate(lookupSpec()) == nil {
		t.Fatal("expanded unrelated package")
	}
	in, err := p.Request.Parse([]byte(actionText))
	if err != nil || !in.Streaming {
		t.Fatal("path did not select stream")
	}
	if _, err = c.Build(p.Request, in, "counter"); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Exchange(c, in, "counter").Response([]byte(actionDone)); err == nil {
		t.Fatal("downgraded to JSON")
	}
	in.Streaming = false
	if _, err = c.Build(p.Request, in, "counter"); err == nil {
		t.Fatal("lost input stream flag")
	}
}

func eventFrame(data string) string { return "data: " + data + "\n\n" }

func TestFixedActionEventCounts(t *testing.T) {
	p, c := eventTestPair()
	in, err := p.Request.Parse([]byte(actionText))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(c, in, "counter")
	head := eventFrame(strings.Replace(actionDone, `"end":"done",`, "", 1))
	end := eventFrame(`{"engine":"counter","choices":[{"end":"done"}],"used":{"sent":5,"received":2,"total":7}}`)
	stream := strings.NewReader(": heartbeat\n\n" + head + head + end)
	var early strings.Builder
	res, err := x.Stream(stream, func(b []byte) error { early.Write(b); return nil })
	expected := meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 3, Cached: 2, Output: 2}}
	if err != nil || res.Evidence != expected || strings.Contains(early.String(), "used") || strings.Count(early.String(), "oak") != 2 {
		t.Fatal("bad progress", err)
	}
	last := string(res.Final(expected))
	if !strings.Contains(last, `"saved":2`) || !strings.Contains(last, "forest.v1") || res.Final(meter.Evidence{State: meter.Conflict}) != nil {
		t.Fatal("wrong terminal")
	}
	p.Request.Action.Events.RetainCached = false
	c.ActionEvents.RetainCached = false
	in, err = p.Request.Parse([]byte(actionText))
	if err != nil {
		t.Fatal(err)
	}
	x = p.Exchange(c, in, "counter")
	if _, err = x.Stream(strings.NewReader(head+end), func([]byte) error { return nil }); err == nil {
		t.Fatal("undeclared cache reuse")
	}
}

func TestFixedActionEventRejections(t *testing.T) {
	p, c := eventTestPair()
	in, err := p.Request.Parse([]byte(actionText))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(c, in, "counter")
	head := eventFrame(strings.Replace(actionDone, `"end":"done",`, "", 1))
	end := eventFrame(actionDone)
	noCache := strings.Replace(end, `"saved":2,`, "", 1)
	for i, wire := range []string{
		head, head + "data: [DONE]\n\n", "event: custom\n" + head + end, strings.TrimSuffix(end, "\n"),
		noCache, strings.Replace(head, `"saved":2,`, "", 1) + noCache,
		head + strings.Replace(end, `"saved":2`, `"saved":null`, 1),
		head + strings.Replace(end, `"total":7`, `"total":8`, 1),
		head + strings.Replace(end, `"total":7`, `"total":7,"other":0`, 1),
		head + strings.Replace(end, `"saved":2`, `"saved":1`, 1),
		head + strings.Replace(end, `"received":2,"total":7`, `"received":1,"total":6`, 1),
		head + strings.Replace(end, `"done"`, `"blocked"`, 1),
		head + strings.Replace(end, `"counter"`, `"other"`, 1),
		head + strings.Replace(end, `"word"`, `"call":{},"word"`, 1),
		head + strings.Replace(end, `"word"`, `"word":"lost","word"`, 1),
		head + strings.Replace(end, "oak", strings.Repeat("x", 65534), 1),
		head + eventFrame(`{"engine":"counter","choices":[{"end":"done"}]}`),
	} {
		if _, err = x.Stream(strings.NewReader(wire), func([]byte) error { return nil }); err == nil {
			t.Fatal("bad stream accepted", i)
		}
	}
}
