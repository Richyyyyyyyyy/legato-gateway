package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"strings"
	"testing"
)

func imageFixture(t *testing.T, edit bool) (Protocol, Connector, string) {
	t.Helper()
	v := ImageProfile{Width: 8, Height: 5, Size: "canvas", Created: "stamp"}
	if edit {
		v.Source = "original"
	}
	p := Protocol{Path: "/example/render", Auth: Header{"Authorization", "Bearer "},
		Request:  RequestSpec{Image: &v, Model: "name", Content: "description", ContentType: "single_png", Limit: "objects", DefaultLimit: 1},
		Response: ResponseSpec{Model: "engine", Result: "items"}, Usage: UsageSpec{Path: "encoded", Mode: "measured", Unit: "image"}}
	data := base64.StdEncoding.EncodeToString(samplePNG(t, 8, 5))
	v2 := v
	c := Connector{Path: "/other/draw", Image: &v2, MeterTest: &MeterTest{
		Observation: []byte(`{"encoded":"` + data + `"}`),
		Expected:    &meter.Units{Image: meter.Image{Count: 1, Width: 8, Height: 5}},
	}}
	return p, c, data
}

func TestImagePair(t *testing.T) {
	for _, edit := range []bool{false, true} {
		p, c, _ := imageFixture(t, edit)
		if err := p.Validate(); err != nil {
			t.Fatal(err)
		}
		if err := c.Validate(p); err != nil {
			t.Fatal(err)
		}
	}
	for i, mutate := range []func(*Protocol, *Connector){
		func(p *Protocol, c *Connector) { p.Request.Image.Width = 0 },
		func(p *Protocol, c *Connector) { p.Request.Image.Height = 2049 },
		func(p *Protocol, c *Connector) { p.Request.Image.Created = p.Response.Result },
		func(p *Protocol, c *Connector) { p.Request.Model = "description" },
		func(p *Protocol, c *Connector) { p.Request.Image.Source = "DESCRIPTION" },
		func(p *Protocol, c *Connector) { p.Request.Stream = "stream" },
		func(p *Protocol, c *Connector) { p.Usage.Unit = "call" },
		func(p *Protocol, c *Connector) { c.Image = nil },
		func(p *Protocol, c *Connector) { c.Image.Width++ },
		func(p *Protocol, c *Connector) { c.Image.Source = "other" },
		func(p *Protocol, c *Connector) { c.MeterTest.Expected.Image.Height = 4 },
		func(p *Protocol, c *Connector) { c.MeterTest.Observation = []byte(`{"encoded":"missing"}`) },
		func(p *Protocol, c *Connector) { c.Auth = &Header{"Authorization", "Bearer "} },
		func(p *Protocol, c *Connector) { c.Streaming = true },
		func(p *Protocol, c *Connector) { c.MeterTest = nil },
	} {
		p, c, _ := imageFixture(t, false)
		mutate(&p, &c)
		if p.Validate() == nil && c.Validate(p) == nil {
			t.Fatalf("approved invalid profile %d", i)
		}
	}
}

const imageBody = `{"name":"public","description":"树","canvas":"8x5"`

func TestImageRequest(t *testing.T) {
	p, c, _ := imageFixture(t, false)
	for _, suffix := range []string{"", `,"objects":1`} {
		raw := []byte(imageBody + suffix + "}")
		in, err := p.Request.Parse(raw)
		if err != nil || in.ContentBytes != 3 || in.Limit != 1 || in.Model != "public" {
			t.Fatal("bounded text", err)
		}
		clear(raw)
		got, err := c.Build(p.Request, in, "native")
		if err != nil || !bytes.Contains(got, []byte(`"name":"native"`)) {
			t.Fatal("model mapping", err)
		}
		in.Limit++
		if _, err = c.Build(p.Request, in, "native"); err == nil {
			t.Fatal("changed output count")
		}
	}
	for _, extra := range []string{`,"objects":2`, `,"objects":null`, `,"objects":"1"`, `,"objects":1.0`, `,"description":"extra"`,
		`,"original":"fake"`, `,"stream":false`, `,"tools":[]`} {
		if _, err := p.Request.Parse([]byte(imageBody + extra + "}")); err == nil {
			t.Fatal("unexpected field", extra)
		}
	}
	for _, bad := range []string{strings.Replace(imageBody, "树", " ", 1), strings.Replace(imageBody, "8x5", "auto", 1), strings.Replace(imageBody, "8x5", "5x8", 1)} {
		if _, err := p.Request.Parse([]byte(bad + "}")); err == nil {
			t.Fatal("bad input")
		}
	}
}

func TestInlineInputRequiresValidImage(t *testing.T) {
	p, c, data := imageFixture(t, true)
	for _, value := range []string{"", "https://example.invalid/asset", "data:image/png;base64,AAAA", "data:image/jpeg;base64," + data} {
		if _, err := p.Request.Parse([]byte(imageBody + `,"original":"` + value + `"}`)); err == nil {
			t.Fatal("unapproved input source")
		}
	}
	raw := []byte(imageBody + `,"original":"data:image/png;base64,` + data + `"}`)
	in, err := p.Request.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Build(p.Request, in, "native")
	if err != nil || !bytes.Contains(got, []byte(data)) {
		t.Fatal("source changed")
	}
}

func TestImageRequiresMeasuredOutput(t *testing.T) {
	p, c, data := imageFixture(t, false)
	in, err := p.Request.Parse([]byte(imageBody + "}"))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(c, in, "native")
	raw := fmt.Sprintf(`{"stamp":1777000000,"items":[{"encoded":"%s"}],"engine":"native","canvas":"8x5"}`, data)
	result, err := x.Response([]byte(raw))
	if err != nil || result.Evidence.State != meter.Verified || result.Evidence.Units != *c.MeterTest.Expected {
		t.Fatal(result.Evidence, err)
	}
	if b := result.Final(result.Evidence); !bytes.Contains(b, []byte(`"engine":"public"`)) || !bytes.Contains(b, []byte(data)) {
		t.Fatal("reply mapping")
	}
	diff := result.Evidence
	diff.Units.Image.Width++
	if result.Final(diff) != nil || result.Final(meter.Evidence{State: meter.Missing}) != nil {
		t.Fatal("released without committed evidence")
	}
	wrong := base64.StdEncoding.EncodeToString(samplePNG(t, 5, 8))
	for _, pair := range [][2]string{
		{data, wrong}, {data, "not-data"}, {"native", "other"}, {"8x5", "5x8"}, {"1777000000", "-1"},
		{`"items":[`, `"items":[{},`}, {`"encoded":`, `"extra":1,"encoded":`}, {`"stamp":`, `"usage":{},"stamp":`},
	} {
		if _, err = x.Response([]byte(strings.Replace(raw, pair[0], pair[1], 1))); err == nil {
			t.Fatal("unsupported output")
		}
	}
	if _, err = x.Response([]byte(`{"stamp":1777000000,"items":[]}`)); err == nil {
		t.Fatal("empty result")
	}
	c.Image = nil
	if _, err = p.Exchange(c, in, "native").Response([]byte(raw)); err == nil {
		t.Fatal("no approval")
	}
	if err = json.Unmarshal(result.Final(result.Evidence), new(map[string]any)); err != nil {
		t.Fatal(err)
	}
}

func TestMissingImageMeterInputs(t *testing.T) {
	for _, unit := range []string{
		`null`, `{}`, `{"count":1}`, `{"count":0,"width":8,"height":5}`,
		`{"count":1,"width":0,"height":5}`, `{"count":1,"width":8,"height":5,"other":1}`,
	} {
		var probe MeterTest
		if json.Unmarshal([]byte(`{"observation":{},"expected":{"image":`+unit+`}}`), &probe) == nil {
			t.Fatal("invalid image sample", unit)
		}
	}
	var probe MeterTest
	if json.Unmarshal([]byte(`{"observation":{},"expected":{"image":{"count":1,"width":8,"height":5},"calls":1}}`), &probe) == nil {
		t.Fatal("mixed invoice")
	}
}
