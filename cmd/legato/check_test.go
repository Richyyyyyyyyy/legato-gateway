package main

import (
	"crypto/rand"
	"strings"
	"testing"
)

func TestMeterModelArgument(t *testing.T) {
	t.Setenv("LEGATO_KEY_LOCAL", rand.Text()+rand.Text())
	const path = "../../examples/transcript.json"
	for _, args := range [][]string{
		{"check", "-config", path},
		{"check", "-meter-model", "text", "-config", path},
	} {
		if err := run(t.Context(), args); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"check", "-meter-model=", "-config", path},
		{"check", "-meter-model", "text", "-meter-model=text", "-config", path},
		{"check", "-config", path, "-config", path, "-meter-model", "text"},
		{"check", "-meter-model", "text"},
		{"check", "-meter-model", "text", "-config", path, "other"},
		{"check", "-meter-model", "text", "-config", path, "-key", "developer"},
		{"check", "-meter-model", "grove", "-config", path},
	} {
		if err := run(t.Context(), args); err == nil {
			t.Fatal("ambiguous report", args)
		}
	}
	for _, action := range []string{"apply", "bind", "head"} {
		if err := run(t.Context(), []string{action, "-meter-model=text"}); err == nil || !strings.Contains(err.Error(), "meter-model") {
			t.Fatal("accepted a check flag", action)
		}
	}
}
