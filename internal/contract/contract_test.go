package contract

import "testing"

func TestStrictInput(t *testing.T) {
	var data struct {
		Name string `json:"name"`
	}
	for _, input := range []string{`{"name":"a","name":"b"}`, `{"name":"a","na\u006de":"b"}`, `{"Name":"x"}`, `{"name":"x","extra":0}`, `{}{}`, `{"name":"\ud800"}`} {
		if Decode([]byte(input), &data) == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
