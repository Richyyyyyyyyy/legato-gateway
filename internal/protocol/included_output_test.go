package protocol

import (
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"strings"
	"testing"
)

func TestIncludedOutputHasNoIndependentCharge(t *testing.T) {
	p := functionProtocol(t)
	p.Usage.IncludedOutput = "parts.inner"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	x := functionExchange(t, p, clockTool, true)
	for _, n := range []string{"", "0", "2", "4", "5", "-1", "1.2", "null"} {
		response := string(functionResponse(clockResult))
		if n != "" {
			response = strings.Replace(response, `"out":4`, `"out":4,"parts":{"inner":`+n+"}", 1)
		}
		r, err := x.Response([]byte(response))
		if err != nil {
			t.Fatal(n, err)
		}
		switch n {
		case "", "0", "2", "4":
			if r.Evidence.State != meter.Verified || r.Evidence.Units.Output != 4 || !strings.Contains(string(r.Final(r.Evidence)), `"out":4`) {
				t.Fatal(n, r.Evidence)
			}
		default:
			if r.Evidence.State != meter.Conflict || strings.Contains(string(r.Final(r.Evidence)), `"out":`) {
				t.Fatal("ambiguous output invoice", n, r.Evidence)
			}
		}
	}
}

func TestIncludedOutputRejectsShadowAndUndeclaredFields(t *testing.T) {
	p := functionProtocol(t)
	p.Usage.IncludedOutput = "parts.inner"
	x := functionExchange(t, p, clockTool, true)
	for _, extra := range []string{`"Parts":{"inner":1}`, `"parts":{"inner":1,"Inner":1}`, `"parts":{"other":2}`, `"parts":true`} {
		response := strings.Replace(string(functionResponse(clockResult)), `"out":4`, `"out":4,`+extra, 1)
		if _, err := x.Response([]byte(response)); err == nil {
			t.Fatal("accepted detail", extra)
		}
	}
	for _, field := range []string{"out", "Out", "details.read", "out.inner", "parts.0.inner"} {
		p.Usage.IncludedOutput = field
		if p.Validate() == nil {
			t.Fatal("overlapping output selector", field)
		}
	}
	other := catalogProtocol(t)
	other.Usage.IncludedOutput = "parts.inner"
	if other.Validate() == nil {
		t.Fatal("unsupported profile")
	}
}

func TestIncludedOutputAppliesToFinalStreamUsage(t *testing.T) {
	p := streamingFunctions(t)
	p.Usage.IncludedOutput = "parts.inner"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	x := functionExchange(t, p, findTool+","+clockTool, true)
	for _, n := range []string{"3", "5"} {
		wire := strings.Replace(functionWire(parallelEvents()...), `"out":4`, `"out":4,"parts":{"inner":`+n+"}", 1)
		r, err := collectFunctionStream(t, x, wire)
		if err != nil {
			t.Fatal(err)
		}
		if n == "3" && (r.Evidence.State != meter.Verified || r.Evidence.Units.Output != 4) {
			t.Fatal("subset counted twice")
		}
		if n == "5" && r.Evidence.State != meter.Conflict {
			t.Fatal("unsupported subset")
		}
	}
}

func TestIncludedOutputRequiresConsistentParentNames(t *testing.T) {
	for _, pair := range []struct {
		cache, detail string
		ok            bool
	}{
		{"details.read", "Details.inner", false},
		{"meta.details.read", "meta.Details.inner", false},
		{"meta.details.read", "Meta.details.inner", false},
		{"meta.details.read", "meta.details.inner", true},
		{"meta.details.read", "other.Details.inner", true},
	} {
		p := functionProtocol(t)
		p.Usage.Cached, p.Usage.IncludedOutput = pair.cache, pair.detail
		if (p.Validate() == nil) != pair.ok {
			t.Errorf("incompatible parent names %q %q", pair.cache, pair.detail)
		}
	}
	p := functionProtocol(t)
	p.Usage.IncludedOutput = "details.inner"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	x := functionExchange(t, p, clockTool, true)
	for _, response := range []string{string(functionResponse(clockResult)), strings.Replace(string(functionResponse(clockResult)), `"read":2`, `"read":2,"inner":4`, 1)} {
		result, err := x.Response([]byte(response))
		if err != nil || result.Evidence.State != meter.Verified || result.Evidence.Units.Output != 4 {
			t.Fatal("counter changed", err)
		}
	}
}
