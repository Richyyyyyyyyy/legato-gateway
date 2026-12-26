package engineering_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var link = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
var heading = regexp.MustCompile(`(?m)^#+ (.+)$`)

func TestDocumentationLinks(t *testing.T) {
	for _, pattern := range []string{"../*.md", "../docs/*.md", "../docs/releases/*.md"} {
		paths, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			md, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(md), "```")%2 != 0 {
				t.Error("unterminated example", path)
			}
			for _, m := range link.FindAllStringSubmatch(string(md), -1) {
				if strings.HasPrefix(m[1], "https://") {
					continue
				}
				checkLink(t, path, m[1])
			}
		}
	}
}

func checkLink(t *testing.T, source, ref string) {
	t.Helper()
	file, anchor, _ := strings.Cut(ref, "#")
	if file == "" {
		file = filepath.Base(source)
	}
	path := filepath.Join(filepath.Dir(source), file)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("%s: invalid link %s", source, ref)
		return
	}
	if anchor == "" {
		return
	}
	md, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range heading.FindAllStringSubmatch(string(md), -1) {
		if strings.ReplaceAll(strings.ToLower(m[1]), " ", "-") == anchor {
			return
		}
	}
	t.Errorf("%s: missing heading %s", source, ref)
}
