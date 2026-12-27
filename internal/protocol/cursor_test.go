package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"
)

func TestPathCursorOffsetsAndLifetime(t *testing.T) {
	var c pathCursor
	// Include escapes, leading/trailing space, nested arrays and distinct large input.
	for _, text := range []string{"x", "é中文", strings.Repeat("w", 256<<10)} {
		doc := jsontext.Value(` {"skip":[0,1,{}], "items" : [ { "empty":null, "body" : {"te\u0078t":"` + text + `"}, "finish": "stop" } ] } `)
		before := bytes.Clone(doc)
		if _, err := parseObject(doc); err != nil {
			t.Fatal(err)
		}
		body, off := c.locate(doc, "items.0.body.text")
		want := []byte(`"` + text + `"`)
		if !bytes.Equal(body, want) || off != bytes.Index(doc, want) || cap(body) != len(body) {
			t.Fatal("bad location")
		}
		for i := range 3 {
			var v jsontext.Value
			bad := jsontext.Value(`{"a":[invalid]}`)
			if v, _ = c.locate(bad, "a.0"); v != nil {
				t.Fatal("accepted broken array")
			}
			v, _ = c.locate(jsontext.Value(fmt.Sprintf(`{"a":{"b": %d}}`, i)), "a.b")
			if string(v) != fmt.Sprint(i) {
				t.Fatal("bad recovery")
			}
			v, _ = c.locate(doc, "items.0.finish")
			if string(v) != `"stop"` {
				t.Fatal("finish changed")
			}
		}
		if !bytes.Equal(body, want) || !bytes.Equal(doc, before) {
			t.Fatal("earlier value or input changed after Reset")
		}
		present, _ := c.locate(doc, "items.0.empty")
		missing, _ := c.locate(doc, "items.0.unset")
		if string(present) != "null" || missing != nil {
			t.Fatal("missing vs null")
		}
	}
}

func TestPathCursorFlatAndNested(t *testing.T) {
	o, err := parseObject([]byte(`{"m":"model","v":[{"key":"nested"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var c pathCursor
	for _, tc := range []struct{ path, want string }{
		{"m", `"model"`}, {"v.0.key", `"nested"`},
		{"v.0.other", ""}, {"v.0.key.a", ""}, {"v.1", ""}, {"m.0", ""},
	} {
		for _, got := range []jsontext.Value{o.getWith(tc.path, &c), o.get(tc.path)} {
			if string(got) != tc.want || (tc.want == "" && got != nil) {
				t.Fatalf("path %q: got %s, want %s", tc.path, got, tc.want)
			}
		}
	}
}
