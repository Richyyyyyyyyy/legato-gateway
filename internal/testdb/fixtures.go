package testdb

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

const Examples = "../../examples"

func Config(t testing.TB) site.Config {
	t.Helper()
	file, err := os.ReadFile(filepath.Join(Examples, "fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg site.Config
	if err := contract.Decode(file, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func Secret(name string) string { return "synthetic-" + strings.Repeat("a", 32) + name }

func Compile(t testing.TB, c site.Config) *site.Runtime {
	t.Helper()
	r, err := site.Compile(c, Examples, Secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}
