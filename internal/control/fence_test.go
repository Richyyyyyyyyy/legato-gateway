package control

import (
	"encoding/json/v2"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestPublicationRechecksAccessAfterBlockedWrite(t *testing.T) {
	for _, tc := range []struct{ path, env, body string }{
		{"bindings", ownerEnv, bindBody("act", "1", "one", "once")},
		{"publish", adminEnv, asWrite("act", bindingProposal(1, pairScope, "once"))},
		{"approve", adminEnv, approveBody("act", 1)},
		{"rollback", adminEnv, asWrite("act", rollbackProposal(2, 2))},
	} {
		t.Run(tc.path, func(t *testing.T) {
			r := setupSite(t, grouped(t))
			if tc.path == "rollback" {
				_, err := r.Runtime.Bind(t.Context(), r.DB, 1, "one", "once")
				check(t, err)
			}
			before, err := r.Runtime.Head(t.Context(), r.DB)
			check(t, err)
			raw, err := os.ReadFile(r.path)
			check(t, err)
			r.blockPublication(t, tc.env, tc.path, tc.body, func() {
				check(t, os.WriteFile(r.path, []byte("{}"), 0600))
			})
			r.verifyUnpublished(t, before)
			check(t, os.WriteFile(r.path, raw, 0600))
			r.call(t, tc.env, tc.path, tc.body, 200)
			r.call(t, tc.env, tc.path, tc.body, 200)
			after, err := r.Runtime.Head(t.Context(), r.DB)
			check(t, err)
			if after.Revision != before.Revision+1 {
				t.Fatalf("restored access committed revision %d", after.Revision)
			}
		})
	}
}

func TestPublicationWaitPastTokenExpiry(t *testing.T) {
	r := setup(t)
	before, err := r.Runtime.Head(t.Context(), r.DB)
	check(t, err)
	deadline := time.Now().Add(2 * time.Second)
	r.Handler.(*handler).grants[1].Expires = deadline
	r.blockPublication(t, ownerEnv, "bindings", bindBody("act", "1", "one", "once"), func() {
		time.Sleep(time.Until(deadline))
	})
	r.verifyUnpublished(t, before)
}

func (r rig) blockPublication(t *testing.T, env, path, body string, revoke func()) {
	t.Helper()
	ctx := t.Context()
	lock, err := r.DB.Finish.Begin(ctx)
	check(t, err)
	defer func() { _ = lock.Rollback(ctx) }()
	_, err = lock.Exec(ctx, "LOCK TABLE releases IN SHARE MODE")
	check(t, err)
	done := make(chan int, 1)
	go func() { done <- r.response(request(env, path, body)).Code }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting bool
		check(t, lock.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks
  WHERE database=(SELECT oid FROM pg_database WHERE datname=current_database())
    AND relation='releases'::regclass AND mode='RowExclusiveLock' AND NOT granted)`).Scan(&waiting))
		if waiting {
			break
		}
		select {
		case code := <-done:
			t.Fatalf("write returned %d before reaching lock", code)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("publication did not reach release insert")
		}
		time.Sleep(10 * time.Millisecond)
	}
	revoke()
	check(t, lock.Rollback(ctx))
	if code := <-done; code != 401 {
		t.Fatalf("revoked grant returned %d", code)
	}
}

func (r rig) verifyUnpublished(t *testing.T, before site.Release) {
	t.Helper()
	ctx := t.Context()
	head, err := r.Runtime.Head(ctx, r.DB)
	check(t, err)
	var n int
	check(t, r.DB.Finish.QueryRow(ctx, `SELECT (SELECT count(*) FROM control_operations)
    + (SELECT count(*) FROM approved_policies)
    + (SELECT count(*) FROM scope_publications WHERE revision>$1)
    + (SELECT count(*) FROM releases WHERE revision>$1)`, before.Revision).Scan(&n))
	ticket := r.admit(t, "one", "fresh")
	trace, err := r.Trace(ctx, ticket.Request)
	check(t, err)
	if head.Revision != before.Revision || n != 0 || trace.Decision.Policy != before.Bindings["one"] {
		t.Fatal("revocation left an operation, approval or changed admission")
	}
}

func TestProxyIdentityCannotAuthenticateControl(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Targets[0].Endpoint.Origin = "https://example.invalid"
	cfg.Targets[0].Endpoint.LocalIP = ""
	cfg.Targets[0].ProxyEnv = "LEGATO_PROXY_TEST"
	encoded := strings.Replace(testdb.Secret(adminEnv), "-", "%2D", 1)
	for _, credentials := range []string{"operator:" + encoded, encoded + ":password", "other:password"} {
		rt, err := site.Compile(cfg, testdb.Examples, func(name string) string {
			if name == "LEGATO_PROXY_TEST" {
				return "socks5://" + credentials + "@127.0.0.1:1080"
			}
			return testdb.Secret(name)
		})
		check(t, err)
		a := accessFile()
		err = a.validate(rt, testdb.Secret)
		rt.Close()
		if (err != nil) != strings.Contains(credentials, encoded) {
			t.Fatal("incorrect proxy identity isolation")
		}
	}
}

func TestUnsignedSeedContract(t *testing.T) {
	raw, err := os.ReadFile("../../docs/control.openapi.json")
	check(t, err)
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Pattern string `json:"pattern"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	check(t, json.Unmarshal(raw, &spec))
	pattern := regexp.MustCompile(spec.Components.Schemas["Facts"].Properties["seed"].Pattern)
	for _, seed := range []uint64{1, math.MaxInt64, 10000000000000000000, math.MaxUint64} {
		b, err := json.Marshal(policy.Facts{Seed: seed}, quantities)
		check(t, err)
		var f struct {
			Seed string `json:"seed"`
		}
		check(t, json.Unmarshal(b, &f))
		if !pattern.MatchString(f.Seed) || f.Seed != strconv.FormatUint(seed, 10) {
			t.Fatal("invalid seed contract", f.Seed)
		}
	}
	for _, invalid := range []string{"0", "01", "-1", "100000000000000000000"} {
		if pattern.MatchString(invalid) {
			t.Fatal("accepted invalid seed", invalid)
		}
	}
}

func TestCallQuantityWire(t *testing.T) {
	raw, err := json.Marshal(meter.Units{Calls: 1}, quantities)
	if err != nil || string(raw) != `{"calls":"1"}` {
		t.Fatal(string(raw), err)
	}
}
