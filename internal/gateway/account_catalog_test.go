package gateway_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func catalogRig(t *testing.T) *rig {
	t.Helper()
	c := discoveryConfig(t)
	c.AccountContract = account.Version
	for i := range c.Keys {
		c.Keys[i].Secret = ""
	}
	pool := c.Keys[0]
	pool.ID, pool.Targets = "pool", site.TargetGrant{"local-text"}
	region := c.Keys[0]
	region.ID, region.Regions = "isolated", []string{"excluded"}
	c.Keys = append(c.Keys, pool, region)
	other := c.Targets[0]
	other.ID, other.Region, other.Domain = "sibling", "excluded", "other"
	c.Targets = append(c.Targets, other)
	db, _ := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}}
	fixtureEdit(t, r, accountFixture)
	r.replaceCatalog(t, c, 0)
	return r
}

func assertCatalog(t *testing.T, r *rig, revision, generation int64, want string) {
	t.Helper()
	var actual string
	var correct bool
	err := r.store.DB.Admission.QueryRow(t.Context(), `SELECT
  coalesce(string_agg(template||'.'||model||'.'||label,',' ORDER BY template,model),''),
  coalesce(bool_and(site='lab' AND revision=$1 AND generation=$2 AND public_name='grove'
   AND unit='tokens' AND NOT cache_write AND protocol IN('text.chat','text.responses')),true)
  FROM account_catalog_v1`, revision, generation).Scan(&actual, &correct)
	if err != nil || !correct || actual != want {
		t.Fatalf("catalog %q, expected %q, %v", actual, want, err)
	}
}

const visiblePairs = "isolated.chat.chat-completions,one.chat.chat-completions,one.text.responses,pool.text.responses,two.text.responses"

func TestCatalogTracksGenerationAndConnector(t *testing.T) {
	r := catalogRig(t)
	ctx := t.Context()
	assertCatalog(t, r, 1, 1, visiblePairs)
	// A suspended deployment outside the first template still blocks
	// every deployment sharing its connector.
	fixtureEdit(t, r, `INSERT INTO suspended_targets(generation,target,reason) VALUES (1,'sibling','synthetic')`)
	const left = "one.text.responses,pool.text.responses,two.text.responses"
	assertCatalog(t, r, 1, 1, left)
	if _, err := r.store.Runtime.Bind(ctx, r.store.DB, 1, "one", "default"); err != nil {
		t.Fatal(err)
	}
	assertCatalog(t, r, 2, 1, left)
	fixtureEdit(t, r, `INSERT INTO suspended_targets(generation,target,reason) VALUES (1,'missing','synthetic')`)
	assertCatalog(t, r, 2, 1, "")
	r.replaceCatalog(t, r.config, 2)
	assertCatalog(t, r, 3, 3, visiblePairs)
	checkDiscoveryIdle(t, r)
}

func TestCatalogRequiresExplicitApproval(t *testing.T) {
	r := catalogRig(t)
	ctx := t.Context()
	// Simulate an approval predating the projection. Bootstrap and
	// policy-only edits cannot reconstruct publication evidence.
	fixtureEdit(t, r, "DELETE FROM catalog_head")
	if _, err := r.store.Runtime.Bootstrap(ctx, r.store.DB); err != nil {
		t.Fatal(err)
	}
	assertCatalog(t, r, 1, 1, "")
	c := r.config
	c.ValidUntil = time.Now().Add(time.Hour)
	r.replaceCatalog(t, c, 1)
	assertCatalog(t, r, 2, 2, visiblePairs)
	fixtureEdit(t, r, "UPDATE catalog_head SET valid_until=now()")
	assertCatalog(t, r, 2, 2, "")
	fixtureEdit(t, r, "UPDATE catalog_head SET valid_until=NULL,fingerprint='changed'")
	assertCatalog(t, r, 2, 2, "")
}

func TestCatalogRollbackAndSurface(t *testing.T) {
	r := catalogRig(t)
	fixtureEdit(t, r, `CREATE FUNCTION fail_approval() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'reject publication'; END $$;
 CREATE TRIGGER reject_approval BEFORE INSERT ON releases FOR EACH ROW EXECUTE FUNCTION fail_approval()`)
	c := r.config
	c.Keys = c.Keys[:1]
	rt := testdb.Compile(t, c)
	if _, err := rt.Apply(t.Context(), r.store.DB, 1); err == nil || errors.Is(err, site.ErrStale) {
		t.Fatal("missing late approval failure", err)
	}
	assertCatalog(t, r, 1, 1, visiblePairs)
	rows, err := r.store.DB.Admission.Query(t.Context(), "SELECT * FROM account_catalog_v1 LIMIT 0")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for _, d := range rows.FieldDescriptions() {
		names = append(names, d.Name)
	}
	const columns = "site revision generation valid_until template model public_name protocol label unit cache_write"
	if strings.Join(names, " ") != columns {
		t.Fatal(names)
	}
}

func TestCatalogCannotPublishUnlistedOrTestModels(t *testing.T) {
	assertCatalog(t, accountSite(t), 1, 1, "")
	assertCatalog(t, setupConfig(t, discoveryConfig(t)), 1, 1, "")
}
