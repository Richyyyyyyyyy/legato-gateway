package engineering_test

import (
	"encoding/json/v2"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// A new runtime dependency gets reviewed here. A new provider should not.
const module = "github.com/Richyyyyyyyyy/legato-gateway"

var imports = map[string]string{
	"cmd/legato":        "bundle contract control database gateway journal ledger policy site",
	"internal/account":  "contract meter",
	"internal/contract": "",
	"internal/control":  "contract database journal ledger policy site",
	"internal/database": "",
	"internal/meter":    "",
	"internal/policy":   "contract",
	"internal/ledger":   "",
	"internal/protocol": "contract meter",
	"internal/bundle":   "contract protocol",
	"internal/egress":   "protocol",
	"internal/site":     "account bundle contract database egress ledger meter policy protocol",
	"internal/journal":  "account contract database ledger meter policy protocol site",
	"internal/gateway":  "account contract journal ledger meter protocol site",
}

func permitted(owner, dep string) bool {
	names, ok := imports[owner]
	if !ok {
		return false
	}
	if strings.HasPrefix(dep, module+"/") {
		for _, name := range strings.Fields(names) {
			if dep == module+"/internal/"+name {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(dep, "github.com/jackc/pgx/v5") {
		return slices.Contains([]string{"cmd/legato", "internal/account", "internal/control", "internal/database", "internal/ledger", "internal/site", "internal/journal", "internal/gateway"}, owner)
	}
	if !strings.Contains(strings.Split(dep, "/")[0], ".") {
		if owner == "internal/policy" || owner == "internal/meter" || owner == "internal/protocol" {
			return dep != "os" && dep != "os/exec" && dep != "net" && !strings.HasPrefix(dep, "net/")
		}
		return true
	}
	return false
}

func TestBinaryDependencies(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-f", `{{if .Module}}{{.Module.Path}} {{.ImportPath}} {{join .Imports " "}}{{end}}`, "../cmd/legato")
	b, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	modules := []string{module, "github.com/jackc/pgpassfile", "github.com/jackc/pgservicefile", "github.com/jackc/pgx/v5", "github.com/jackc/puddle/v2", "golang.org/x/sync", "golang.org/x/text"}
	for line := range strings.Lines(string(b)) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if !slices.Contains(modules, fields[0]) {
			t.Errorf("unexpected runtime module %s", fields[0])
		}
		if fields[0] != module {
			continue
		}
		owner := strings.TrimPrefix(fields[1], module+"/")
		for _, dep := range fields[2:] {
			if !permitted(owner, dep) {
				t.Errorf("%s may not depend on %s", owner, dep)
			}
		}
	}
	for _, bad := range []string{"example.org/supplier/sdk", module + "/engineering/fixture", "net/http", module + "/internal/ledger"} {
		if permitted("internal/policy", bad) {
			t.Error("broken dependency check", bad)
		}
	}
}

var native = regexp.MustCompile(`(?i)/v1/(chat/completions|responses|messages|models)|prompt_tokens|completion_tokens|\[DONE\]|response\.completed|tool_calls`)
var writes = regexp.MustCompile(`(?i)\b(?:insert\s+into|delete\s+from|update)\s+([a-z_]+)\b`)

func TestHostOwnership(t *testing.T) {
	owners := map[string]string{
		"control": "control_operations control_drafts",
		"site":    "account_contract releases active_release artifacts ingress_paths suspended_targets approved_policies scope_publications",
		"ledger":  "wallets reservations entries obligations procurement",
		"journal": "requests attempts sessions response_references workload delegation_cancellations delegation_receipts delegation_receipt_bindings delegation_refusals",
	}
	for _, root := range []string{"../internal", "../cmd/legato"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdb" {
				return fs.SkipDir
			}
			if strings.HasSuffix(path, "_test.go") || !slices.Contains([]string{".go", ".sql"}, filepath.Ext(path)) {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if m := native.Find(b); m != nil {
				t.Errorf("native protocol token %q in %s", m, path)
			}
			owner := filepath.Base(filepath.Dir(path))
			if owner == "migrations" {
				return nil
			}
			for _, m := range writes.FindAllStringSubmatch(string(b), -1) {
				table := strings.ToLower(m[1])
				for module, tables := range owners {
					if module != owner && slices.Contains(strings.Fields(tables), table) {
						t.Errorf("%s writes %s owned by %s", path, table, module)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

}

func TestPublishedPackagesAreReproducible(t *testing.T) {
	for _, pair := range [][2]string{
		{"chat", "alpha"}, {"chat", "beta"}, {"chat", "local-chat"}, {"responses", "local-responses"},
		{"discovery/chat", "discovery/local-chat"}, {"discovery/responses", "discovery/local-responses"},
		{"early/chat", "early/local-chat"},
		{"grouped/chat", "grouped/local-chat"},
		{"turns/chat", "turns/local-chat"},
		{"limits/chat", "limits/local-chat"},
		{"final-invoice/chat", "final-invoice/local-chat"},
		{"single/chat", "single/local-chat"},
		{"ordered/responses", "ordered/local-responses"},
		{"functions/responses", "functions/local-responses"},
		{"returned/responses", "returned/local-responses"},
		{"event-fields/responses", "event-fields/local-responses"},
		{"zero-write/responses", "zero-write/local-responses"},
		{"automatic/responses", "automatic/local-responses"},
		{"tool-results/responses", "tool-results/local-responses"},
		{"tool-results/chat", "tool-results/local-chat"},
		{"action/text", "action/local"},
		{"png/draw", "png/local-draw"}, {"png/change", "png/local-change"},
		{"png-form/change", "png-form/local-change"},
		{"action-stream/text", "action-stream/local"},
		{"annotated/responses", "annotated/local-responses"},
		{"references/responses", "references/local-responses"},
		{"continuation/responses", "continuation/local-responses"},
		{"interruptions/responses", "interruptions/local-responses"},
		{"summary/responses", "summary/local-responses"}, {"options/responses", "options/local-responses"},
		{"lookup/query", "lookup/local-query"},
		{"context-query/query", "context-query/local-query"},
		{"answer/query", "answer/local-query"},
		{"records", "local-records"}, {"messages", "local-messages"}, {"history/responses", "history/local-responses"},
		{"write-detail/messages", "write-detail/local-messages"},
		{"multiturn/chat", "multiturn/local-chat"}, {"multiturn/responses", "multiturn/local-responses"},
	} {
		var p bundle.Protocol
		var c bundle.Connector
		load := func(name string, out any) {
			b, err := os.ReadFile("../examples/packages/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(b, out, json.RejectUnknownMembers(true)); err != nil {
				t.Fatal(err)
			}
		}
		load(pair[0], &p)
		load(pair[1], &c)
		got, err := bundle.Pack(p, c)
		if err != nil {
			t.Fatal(err)
		}
		file := "../examples/packages/" + pair[1] + ".legato"
		want, err := os.ReadFile(file)
		if err != nil || string(want) != string(got) {
			t.Fatal("repack", file, err)
		}
		if _, err = bundle.Verify(got, contract.Digest(want)); err != nil {
			t.Fatal(err)
		}
	}
}
