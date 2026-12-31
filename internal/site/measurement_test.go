package site_test

import (
	"crypto/rand"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestMeterForCompiledSite(t *testing.T) {
	t.Setenv("LEGATO_KEY_LOCAL", rand.Text()+rand.Text())
	for _, tc := range []struct{ fixture, model, unit, writes string }{
		{"transcript", "text", "tokens", "unspecified"},
		{"messages", "sample", "tokens", "separate"},
		{"records", "sample", "call", "not_applicable"},
		{"png", "draw", "image", "not_applicable"},
		{"png", "change", "image", "not_applicable"},
	} {
		t.Run(tc.fixture+"-"+tc.model, func(t *testing.T) {
			rt, err := site.Load(filepath.Join(testdb.Examples, tc.fixture+".json"))
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			m, err := rt.MeterFor(tc.model)
			if err != nil || m.Model != tc.model || m.Unit != tc.unit || m.CacheWrites != tc.writes || m.Targets != 1 {
				t.Fatal(m, err)
			}
			if _, err = rt.MeterFor("grove"); err == nil {
				t.Fatal("public or unknown name accepted")
			}
		})
	}
}

func TestExplicitWriteReport(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(testdb.Examples, "transcript.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c site.Config
	if err = json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	const name = "packages/zero-write/local-responses.legato"
	data, err = os.ReadFile(filepath.Join(testdb.Examples, name))
	if err != nil {
		t.Fatal(err)
	}
	c.Archives = []site.Lock{{File: name, Digest: contract.Digest(data)}}
	rt, err := site.Compile(c, testdb.Examples, func(string) string { return rand.Text() + rand.Text() })
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	got, err := rt.MeterFor("text")
	want := site.Measurement{Site: "client-text", Model: "text", Protocol: "text.responses", MaxInput: 7, MaxOutput: 4, Targets: 1, Unit: "tokens", CacheWrites: "explicit_zero"}
	if err != nil || got != want {
		t.Fatal(got, err)
	}
}
