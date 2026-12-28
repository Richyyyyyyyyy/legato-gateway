package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

const demoCatalog = `{
 "tag":{"field":"kind","value":"procedure"},"name":"method","description":"help",
 "schema":"shape","strict":"closed","members":"keys","required":"needed","extra":"more",
 "object":"record","text":"word","functions":{"find":["term","place"],"clock":[]}
}`

const findTool = `{"kind":"procedure","method":"find","help":"Find something","closed":true,
 "shape":{"kind":"record","keys":{"term":{"kind":"word"},"place":{"kind":"word","help":"Example"}},
 "needed":["place","term"],"more":false}}`
const clockTool = `{"kind":"procedure","method":"clock","closed":true,"shape":{"kind":"record","keys":{},"needed":[],"more":false}}`

func catalogProtocol(t *testing.T) Protocol {
	t.Helper()
	p := toolSample().Protocol
	raw, err := json.Marshal(p.Request)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw[:len(raw)-1], []byte(`,"function_catalog":`+demoCatalog+"}")...)
	var s RequestSpec
	if err = json.Unmarshal(raw, &s, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	p.Request = s
	if err = p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

func inputWith(definitions string) []byte {
	return []byte(`{"m":"test","text":"question","functions":[` + definitions + `]}`)
}

func TestFunctionCatalogRequiresUnambiguousFields(t *testing.T) {
	for _, edit := range []func(*RequestSpec){
		func(s *RequestSpec) { s.Tools = "" },
		func(s *RequestSpec) { s.Catalog.Description = "Kind" },
		func(s *RequestSpec) { s.Catalog.Extra = s.Catalog.Required },
		func(s *RequestSpec) { s.Catalog.Object = s.Catalog.Text },
		func(s *RequestSpec) { s.Catalog.Functions = nil },
		func(s *RequestSpec) { s.Catalog.Functions["clock"] = nil },
		func(s *RequestSpec) { s.Catalog.Functions["clock"] = []string{"slot", "Slot"} },
	} {
		p := catalogProtocol(t)
		edit(&p.Request)
		if p.Validate() == nil {
			t.Fatal("ambiguous catalog")
		}
	}
}
func TestFunctionCatalogLimits(t *testing.T) {
	p := catalogProtocol(t)
	for _, size := range []int{4094, 4095} {
		body := inputWith(strings.Replace(findTool, "Find something", strings.Repeat("a", size), 1))
		if _, err := p.Request.Parse(body); (err == nil) != (size == 4094) {
			t.Fatal("description", size, err)
		}
	}
	for _, size := range []int{MaxFrame, MaxFrame + 1} {
		body := inputWith(clockTool + strings.Repeat(" ", size-2-len(clockTool)))
		if _, err := p.Request.Parse(body); (err == nil) != (size == MaxFrame) {
			t.Fatal("definition list", size, err)
		}
	}
	args := strings.Fields("a b c d e f g h i j k l m n o p")
	p.Request.Catalog.Functions["find"] = args
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Request.Catalog.Functions["find"] = append(args, "q")
	if p.Validate() == nil {
		t.Fatal("too many fields")
	}
}

func TestFunctionCatalogRestrictsLiveDefinitions(t *testing.T) {
	p := catalogProtocol(t)
	for _, items := range []string{findTool, clockTool, findTool + "," + clockTool} {
		input, err := p.Request.Parse(inputWith(items))
		if err != nil || !input.Tools {
			t.Fatal("expected permitted definitions", err)
		}
		c := Connector{Tools: true, Rename: map[string]string{"functions": "renamed"}}
		body, err := c.Build(p.Request, input, "native")
		if err != nil || !strings.Contains(string(body), `"renamed"`) {
			t.Fatal("lost definitions", err)
		}
	}
	for _, items := range []string{"", "{}", findTool + "," + findTool,
		strings.Replace(findTool, "find", "other", 1),
		strings.Replace(findTool, `"closed":true`, `"closed":false`, 1),
		strings.Replace(findTool, `"word"`, `"record"`, 1),
		strings.Replace(findTool, `"more":false`, `"more":true`, 1),
		strings.Replace(findTool, `"place","term"`, `"term","term"`, 1),
		strings.Replace(findTool, `"place","term"`, `"term"`, 1),
		strings.Replace(findTool, `"help":"Example"`, `"link":"external"`, 1),
		strings.Replace(findTool, `"keys"`, `"KEYS"`, 1),
		strings.Replace(findTool, `"method"`, `"Method":"clock","method"`, 1),
		strings.Replace(clockTool, `"needed":[]`, `"needed":null`, 1),
	} {
		if _, err := p.Request.Parse(inputWith(items)); err == nil {
			t.Fatal("unexpected definition", items)
		}
	}
	if in, err := p.Request.Parse([]byte(`{"m":"test","text":"no call"}`)); err != nil || in.Tools {
		t.Fatal("definition became mandatory")
	}
	if _, err := toolSample().Protocol.Request.Parse(inputWith(`{"custom":true}`)); err != nil {
		t.Fatal("old profile changed", err)
	}
}
