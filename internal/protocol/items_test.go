package protocol

import (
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
