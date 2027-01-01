package gateway_test

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func imageListingConfig(t *testing.T) site.Config {
	t.Helper()
	c := queryConfig(t, "png.json")
	c.AccountContract = account.ImageVersion
	c.ValidUntil = time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	for i, m := range c.Models {
		*m.Retail.Image = 0
		c.Models[i].ImageLabel = []site.OptionalID{"generate", "edit"}[i]
	}
	k := &c.Keys[0]
	k.ID, k.Secret, k.Credits, k.MaxCharge = "one", "", 0, 0
	return c
}

func TestImageListingNeedsExplicitScope(t *testing.T) {
	for _, change := range []func(*site.Config){
		func(c *site.Config) { c.Models[1].ImageLabel = "GENERATE" },
		func(c *site.Config) { c.Models[0].PublicName = "" },
		func(c *site.Config) { c.Models[0].ImageLabel = "invalid label" },
		func(c *site.Config) { c.ValidUntil = time.Time{} },
	} {
		c := imageListingConfig(t)
		change(&c)
		rejectImageListing(t, c)
	}
	c := queryConfig(t, "png.json")
	c.ValidUntil = time.Now().Add(time.Hour)
	c.Models[0].ImageLabel = "generate"
	rejectImageListing(t, c)
	for _, value := range []string{`""`, "null", "false"} {
		var m site.Model
		if json.Unmarshal([]byte(`{"image_label":`+value+"}"), &m) == nil {
			t.Fatal("invalid label accepted")
		}
	}
}

func rejectImageListing(t *testing.T, c site.Config) {
	t.Helper()
	if rt, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil {
		rt.Close()
		t.Fatal("invalid image listing")
	}
}

func TestImageListingRejectsUnrelatedUnits(t *testing.T) {
	c := discoveryConfig(t)
	c.AccountContract = account.Version
	c.ValidUntil = time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	for i := range c.Keys {
		c.Keys[i].Secret = ""
	}
	rt := testdb.Compile(t, c)
	if m, err := rt.MeterFor(c.Models[0].ID); err != nil || m.Image != nil {
		t.Fatal("changed an unlisted meter", err)
	}
	c.Models[0].ImageLabel = "pictures"
	rejectImageListing(t, c)
}

func TestImageListingKeepsSecretsOutOfScope(t *testing.T) {
	c, dir := directImage(t, 1)
	c.Models[0].ImageLabel = "edit"
	read := func(seed string) (site.ImageListing, string) {
		t.Helper()
		rt, err := site.Compile(c, dir, func(string) string { return strings.Repeat(seed, 40) })
		if err != nil {
			t.Fatal(err)
		}
		defer rt.Close()
		m, err := rt.MeterFor(c.Models[0].ID)
		if err != nil || m.Image == nil || m.Unit != "image" || m.CacheWrites != "not_applicable" {
			t.Fatal("missing offline listing", err)
		}
		saved := *m.Image
		m.Image.Width = 1
		again, err := rt.MeterFor(c.Models[0].ID)
		if err != nil || again.Image == nil || *again.Image != saved {
			t.Fatal("mutable report")
		}
		return saved, rt.Fingerprint
	}
	first, v1 := read("a")
	next, v2 := read("b")
	if first != next || v1 == v2 || len(first.Scope) != 64 || !first.SourceRequired {
		t.Fatal("scope and credential binding are not independent")
	}
	c.Targets[0].Native = "new-native"
	changed, _ := read("b")
	if changed.Scope == first.Scope {
		t.Fatal("new target reused scope")
	}
}

func newImageCatalog(t *testing.T) *rig {
	t.Helper()
	db, _ := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}}
	fixtureEdit(t, r, accountFixture)
	fixtureEdit(t, r, imageAccounts)
	c := imageListingConfig(t)
	narrow, other := c.Keys[0], c.Keys[0]
	narrow.ID, narrow.Targets = "limited", site.TargetGrant{"local-change"}
	other.ID, other.Regions = "elsewhere", []string{"elsewhere"}
	c.Keys = append(c.Keys, narrow, other)
	outside := c.Targets[0]
	outside.ID, outside.Region, outside.Domain = "outside", "elsewhere", "second"
	c.Targets = append(c.Targets, outside)
	r.replaceCatalog(t, c, 0)
	return r
}

func listedScope(t *testing.T, r *rig) string {
	t.Helper()
	var sum string
	for _, m := range r.config.Models {
		info, err := r.store.Runtime.MeterFor(m.ID)
		if err != nil || (m.ImageLabel == "") != (info.Image == nil) {
			t.Fatal("missing or unexpected image listing", m.ID, err)
		}
		if info.Image == nil {
			continue
		}
		if sum != "" && sum != info.Image.Scope {
			t.Fatal("models disagree on scope")
		}
		sum = info.Image.Scope
	}
	return sum
}

func checkListed(t *testing.T, r *rig, revision, generation int64, want string) {
	t.Helper()
	var rows string
	var correct bool
	scope := listedScope(t, r)
	err := r.store.DB.Admission.QueryRow(t.Context(), `SELECT
 coalesce(string_agg(template||'.'||label,',' ORDER BY template,label),''),
 coalesce(bool_and(site='image-trial' AND revision=$1 AND generation=$2 AND scope_sha256=$3
  AND width=1536 AND height=1024 AND source_required=(model='change')
  AND protocol='image.'||model AND public_name='canvas' AND valid_until>statement_timestamp()),true)
 FROM account_image_catalog_v1`, revision, generation, scope).Scan(&rows, &correct)
	if err != nil || !correct || rows != want {
		t.Fatal(rows, "want", want, correct, err)
	}
	assertCatalog(t, r, revision, generation, "")
}

func TestImageListingFollowsCurrentGeneration(t *testing.T) {
	r := newImageCatalog(t)
	const all = "elsewhere.generate,limited.edit,one.edit,one.generate"
	checkListed(t, r, 1, 1, all)
	fixtureEdit(t, r, `INSERT INTO suspended_targets(generation,target,reason) VALUES(1,'outside','synthetic')`)
	checkListed(t, r, 1, 1, "limited.edit,one.edit")
	if _, err := r.store.Runtime.Bind(t.Context(), r.store.DB, 1, "one", r.config.Keys[0].Policy); err != nil {
		t.Fatal(err)
	}
	checkListed(t, r, 2, 1, "limited.edit,one.edit")
	fixtureEdit(t, r, `INSERT INTO suspended_targets(generation,target,reason) VALUES(1,'missing','synthetic')`)
	checkListed(t, r, 2, 1, "")
	r.replaceCatalog(t, r.config, 2)
	checkListed(t, r, 3, 3, all)
	fixtureEdit(t, r, `UPDATE catalog_head SET valid_until=now()`)
	checkListed(t, r, 3, 3, "")
	r.replaceCatalog(t, r.config, 3)
	fixtureEdit(t, r, `UPDATE catalog_head SET fingerprint='different'`)
	checkListed(t, r, 4, 4, "")
	checkDiscoveryIdle(t, r)
}

func TestImageListingRemovalAndRollback(t *testing.T) {
	r := newImageCatalog(t)
	ctx := t.Context()
	rs, err := r.store.DB.Admission.Query(ctx, "SELECT * FROM account_image_catalog_v1 LIMIT 0")
	if err != nil {
		t.Fatal(err)
	}
	var columns []string
	for _, field := range rs.FieldDescriptions() {
		columns = append(columns, field.Name)
	}
	rs.Close()
	const expected = "site revision generation valid_until template model public_name protocol label width height source_required scope_sha256"
	if strings.Join(columns, " ") != expected {
		t.Fatal(columns)
	}
	fixtureEdit(t, r, `CREATE FUNCTION refuse_image_head() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'late failure'; END $$;
 CREATE TRIGGER refuse_image BEFORE INSERT ON releases FOR EACH ROW EXECUTE FUNCTION refuse_image_head()`)
	c := imageListingConfig(t)
	c.Models[0].ImageLabel = ""
	rt := testdb.Compile(t, c)
	if _, err = rt.Apply(ctx, r.store.DB, 1); err == nil || errors.Is(err, site.ErrStale) {
		t.Fatal("wanted late refusal", err)
	}
	checkListed(t, r, 1, 1, "elsewhere.generate,limited.edit,one.edit,one.generate")
	fixtureEdit(t, r, "DROP TRIGGER refuse_image ON releases")
	r.replaceCatalog(t, c, 1)
	checkListed(t, r, 2, 2, "one.edit")
	c.Models[1].ImageLabel = ""
	r.replaceCatalog(t, c, 2)
	checkListed(t, r, 3, 3, "")
	checkDiscoveryIdle(t, r)
}
