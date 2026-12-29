package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestOuterValuesMatchIndependentDecoder(t *testing.T) {
	for _, src := range []string{
		`{}`, " \r\n {\t \"\":true,\n\"a\":null } \t",
		`{"text":"unicode 水","nested":{"x":"a : b"},"delta":[1,[{},false],2],"count":1.2300e-3}`,
		`{"na\u006de" :  "\u6c34\n\t" , "empty":[] , "o"  : { }, "b":-0.00}`,
		`{"same":1,"Same":2,"x:y":[true, { "v" : [[],{}]}]," :\t\n":"\":}"}`,
		`{"m":"sample","messages":[{"role":"user","content":"` + strings.Repeat("☁", 8192) + `"}]}`,
	} {
		var expected object
		if err := json.Unmarshal([]byte(src), &expected); err != nil {
			t.Fatal("invalid fixture", err)
		}
		raw := []byte(src)
		got, err := parseObject(raw)
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatal("raw value changed", err)
		}
		borrowed, err := scanObject(raw, false)
		if err != nil || !reflect.DeepEqual(borrowed, expected) || !bytes.Equal(raw, []byte(src)) {
			t.Fatal("borrowed view differs", err)
		}
		for _, field := range borrowed {
			if cap(field) != len(field) {
				t.Fatal("field can extend into a sibling")
			}
		}
		clear(raw)
		if !reflect.DeepEqual(got, expected) {
			t.Fatal("parsed input aliases caller buffer")
		}
	}
}

func TestWideObjectsRetainAllFields(t *testing.T) {
	for _, n := range []int{indexedMembers - 1, indexedMembers, indexedMembers + 1, 1024} {
		var doc strings.Builder
		doc.WriteByte('{')
		for i := range n {
			if i != 0 {
				doc.WriteByte(',')
			}
			fmt.Fprintf(&doc, `"key%d":{"item":[%d]}`, i, i)
		}
		doc.WriteByte('}')
		raw := []byte(doc.String())
		var want object
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		got, err := parseObject(raw)
		clear(raw)
		if err != nil || !reflect.DeepEqual(want, got) {
			t.Fatal(n, err)
		}
		dup := strings.TrimSuffix(doc.String(), "}") + `,"key0":1}`
		if _, err = parseObject([]byte(dup)); err == nil {
			t.Fatal("duplicate beyond index")
		}
	}
}

func TestOuterScanKeepsExactDocumentLimits(t *testing.T) {
	for _, src := range []string{
		"", `null`, `[]`, `{"a":1}{}`, `{"a":0} x`, `{"x":[{},]}`,
		"{\"a\":0}\v", "{\"s\":\"\xff\"}", `{"x":1,"\u0078":2}`, `{"y":[{"k":1,"k":null}]}`,
	} {
		if _, err := parseObject([]byte(src)); err == nil {
			t.Fatal("unexpected JSON accepted")
		}
	}
	for _, depth := range []int{63, 64} {
		raw := `{"nested":` + strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth) + "}"
		if _, err := parseObject([]byte(raw)); (err == nil) != (depth == 63) {
			t.Fatal("depth limit", depth, err)
		}
	}
	for _, n := range []int{131067, 131068} {
		// Object open, key, array open, n elements, array close, object close.
		raw := `{"x":[` + strings.Repeat("1,", n-1) + "1]}"
		if _, err := parseObject([]byte(raw)); (err == nil) != (n == 131067) {
			t.Fatal("token limit", n, err)
		}
	}
}

func TestMessageProjectionSurvivesCallerReformatting(t *testing.T) {
	s := RequestSpec{Model: "model", Content: "messages", ContentType: "array", Limit: "limit", DefaultLimit: 8,
		Items: &TextItems{Actor: "role", Text: "content", Roles: []string{"user"}}}
	raw := jsontext.Value(`{ "model":"sample","messages":[{"role":"user","content":"hello, ☁"}],"limit":8 }`)
	in, err := s.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err = raw.Format(jsontext.ReorderRawObjects(true)); err != nil {
		t.Fatal(err)
	}
	clear(raw)
	for _, to := range []string{"first", "second"} {
		body, err := s.Build(in, to)
		if err != nil || !bytes.Contains(body, []byte("hello, ☁")) {
			t.Fatal("lost content", err)
		}
	}
}
