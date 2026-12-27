package protocol

import (
	"bytes"
	"strings"
	"testing"
)

func TestArrayContentAdmitsOnlyDeclaredText(t *testing.T) {
	spec := sample().Protocol.Request
	spec.ContentType = "array"
	if spec.validate() == nil {
		t.Fatal("unconstrained array")
	}
	spec.Items = &TextItems{Actor: "speaker", Text: "line", Roles: []string{"a", "b"}}
	if err := spec.validate(); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		`[]`, `[null]`, `[1]`,
		`[{"speaker":"a","line":null}]`,
		`[{"speaker":"other","line":"ok"}]`,
		`[{"speaker":"a","line":"ok","other":"unapproved"}]`,
		`[{"speaker":"a","line":[{"type":"file"}]}]`,
		`[` + strings.Repeat(`{"speaker":"a","line":"x"},`, 1024) + `{"speaker":"a","line":"x"}]`,
	} {
		if _, err := spec.Parse([]byte(`{"m":"x","text":` + data + `}`)); err == nil {
			t.Error("unexpected content accepted")
		}
	}
	if _, err := spec.Parse([]byte(`{"m":"x","text":[{"speaker":"a","line":"test"},{"speaker":"b","line":"reply"}]}`)); err != nil {
		t.Fatal(err)
	}
}

// Reusing the same parsed input must preserve the original authorized arrays.
func TestBuildReusesAuthorizedArrays(t *testing.T) {
	spec := toolSample().Protocol.Request
	spec.ContentType = "array"
	spec.Items = &TextItems{Actor: "speaker", Text: "line", Roles: []string{"a", "b"}}
	lines := `[{"speaker":"a","line":"` + strings.Repeat("x", 8192) + `"},{"speaker":"b","line":"reply"}]`
	tools := `[{"name":"first"},{"name":"second"}]`
	raw := []byte(`{"m":"x","text":` + lines + `,"functions":` + tools + `}`)
	in, err := spec.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	clear(raw)
	for _, target := range []string{"first", "second"} {
		body, err := spec.Build(in, target)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(body, []byte(lines)) || !bytes.Contains(body, []byte(tools)) {
			t.Fatal("array content changed when building", target)
		}
	}
}
