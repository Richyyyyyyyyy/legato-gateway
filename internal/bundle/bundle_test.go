package bundle

import (
	"bytes"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func testPair() (Protocol, Connector) {
	p := Protocol{Identity{"fixture", "1.0.0", "lab", "MIT"}, protocol.Protocol{
		Path: "/text", Auth: protocol.Header{Name: "Authorization", Prefix: "Bearer "},
		Request:  protocol.RequestSpec{Model: "m", Content: "input", ContentType: "text", Limit: "max", DefaultLimit: 10},
		Response: protocol.ResponseSpec{Model: "m", Result: "value", Finish: "end", Success: []string{"ok"}},
		Usage:    protocol.UsageSpec{Path: "u", Unit: "tokens", Input: "a", Output: "b", Mode: "cumulative"},
	}}
	return p, Connector{Identity{"peer", "1.2.0", "lab", "MIT"}, protocol.Connector{Path: "/run"}}
}

func TestApprovalCoversContent(t *testing.T) {
	p, c := testPair()
	raw, err := Pack(p, c)
	if err != nil {
		t.Fatal(err)
	}
	pin := contract.Digest(raw)
	if _, err := Verify(raw, pin); err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(raw, []byte("/run"), []byte("/other"), 1)
	for _, sum := range []string{pin, contract.Digest(changed)} {
		if _, err = Verify(changed, sum); err == nil {
			t.Fatal("modified section passed")
		}
	}
	for _, path := range []string{"//other", "/cmd?arg=1", "/../secret", "/x%2Fy", "/x#z", "/_legato/admin", "/livez"} {
		c.Spec.Path = path
		if _, err = Pack(p, c); err == nil {
			t.Fatal("unsafe path", path)
		}
	}
}

func TestPackRequiresExactOptionApproval(t *testing.T) {
	p, c := testPair()
	p.Spec.Request.EnumObjects = map[string]map[string][]string{"mode": {"depth": {"low", "high"}}}
	p.Spec.Request.FixedFlags = map[string]*bool{"persist": new(bool)}
	if _, err := Pack(p, c); err == nil {
		t.Fatal("implicit approval")
	}
	c.Spec.EnumObjects = map[string]map[string][]string{"mode": {"depth": {"low", "high"}}}
	c.Spec.FixedFlags = map[string]*bool{"persist": new(bool)}
	raw, err := Pack(p, c)
	if err != nil || bytes.Count(raw, []byte(`"persist":false`)) != 2 {
		t.Fatal(err)
	}
	if _, err = Verify(raw, contract.Digest(raw)); err != nil {
		t.Fatal(err)
	}
	*c.Spec.FixedFlags["persist"] = true
	if _, err = Pack(p, c); err == nil {
		t.Fatal("changed flag")
	}
	*c.Spec.FixedFlags["persist"] = false
	for _, values := range [][]string{{"high"}, {"low", "high", "auto"}, {"high", "low"}} {
		c.Spec.EnumObjects["mode"]["depth"] = values
		if _, err = Pack(p, c); err == nil {
			t.Fatal("different permitted values", values)
		}
	}
}
