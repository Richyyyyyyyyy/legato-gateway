package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

func TestSlotOperatorArguments(t *testing.T) {
	for _, args := range [][]string{
		{"slot"}, {"slot", "-attempt", "a", "-attempt", "b"}, {"slot", "-attempt", "a", "extra"},
		{"record-termination", "-file", "a"}, {"record-termination", "-file", "a", "-file", "other", "-evidence", "e"},
		{"record-termination", "-evidence", "e", "-evidence", "duplicate", "-file", "a"},
	} {
		if _, _, err := slotArgs(args); err == nil {
			t.Fatal(args)
		}
	}
	if id, op, err := slotArgs([]string{"slot", "-attempt", "a"}); id != "a" || op != nil || err != nil {
		t.Fatal(id, op, err)
	}
}

func TestTerminationMatchesOneEvidenceFile(t *testing.T) {
	dir := t.TempDir()
	review, proof := filepath.Join(dir, "review.json"), filepath.Join(dir, "evidence")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	raw := "fixture confirms attempt a ended"
	digest := contract.Digest([]byte(raw))
	format := `{"attempt":"a","target":"t","capacity_pool":"unit","reference":"review-1","observed_at":"%s","evidence_sha256":"%s"}`
	args := []string{"record-termination", "-file", review, "-evidence", proof}
	write(proof, raw)
	write(review, fmt.Sprintf(format, "2026-01-01T00:00:00.123456Z", digest))
	id, op, err := slotArgs(args)
	if err != nil || id != "a" || op == nil || op.Digest != digest {
		t.Fatal(id, op, err)
	}
	write(proof, "different")
	if _, _, err = slotArgs(args); err == nil {
		t.Fatal("changed evidence")
	}
	write(proof, raw)
	valid := fmt.Sprintf(format, "2026-01-01T00:00:00Z", digest)
	for label, text := range map[string]string{
		"seven digits":       fmt.Sprintf(format, "2026-01-01T00:00:00.1234567Z", digest),
		"ten digits":         fmt.Sprintf(format, "2026-01-01T00:00:00.1234560001Z", digest),
		"trailing zeroes":    fmt.Sprintf(format, "2026-01-01T00:00:00.123456000Z", digest),
		"null pool":          strings.Replace(valid, `"unit"`, "null", 1),
		"omitted pool":       strings.Replace(valid, `"capacity_pool":"unit",`, "", 1),
		"unrecognized field": strings.Replace(valid, `"attempt"`, `"x":true,"attempt"`, 1),
	} {
		write(review, text)
		if _, _, err = slotArgs(args); err == nil {
			t.Error("accepted", label)
		}
	}
	write(review, strings.Replace(valid, `"unit"`, `""`, 1))
	if _, op, err = slotArgs(args); err != nil || op == nil || op.Pool != "" {
		t.Fatal("explicit unpooled record rejected")
	}
}
