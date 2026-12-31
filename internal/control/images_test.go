package control

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestImageQuantityWire(t *testing.T) {
	units := meter.Units{Image: meter.Image{Count: 1, Width: 1536, Height: 1024}}
	raw, err := json.Marshal(units, quantities)
	if err != nil || string(raw) != `{"image":{"count":"1","width":"1536","height":"1024"}}` {
		t.Fatal("unexpected control quantities", err)
	}
	raw, err = json.Marshal(units)
	if err != nil || string(raw) != `{"image":{"count":1,"width":1536,"height":1024}}` {
		t.Fatal("changed internal evidence", err)
	}
	for _, bad := range []meter.Units{{Image: units.Image, Calls: 1}, {Image: units.Image, Input: 1}, {Image: meter.Image{Count: 1}}} {
		if _, err := json.Marshal(bad, quantities); err == nil {
			t.Fatal("mixed or incomplete measurement")
		}
	}
}

// Only the read boundary is under test. Synthetic observations stand in for
// the journal writer. The fixture has no image route and never sends a PNG.
func TestScopedImageTotals(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	if strings.Contains(r.call(t, ownerEnv, "summary", "", 200), `"images"`) {
		t.Fatal("zero count changed old response")
	}
	pic := meter.Units{Image: meter.Image{Count: 1, Width: 1536, Height: 1024}}
	sample := func(ticket journal.Ticket, state string, units meter.Units) {
		t.Helper()
		raw, err := json.Marshal(meter.Evidence{State: state, Units: units})
		check(t, err)
		_, err = r.DB.Finish.Exec(ctx, "UPDATE attempts SET evidence=$2 WHERE id=$1", ticket.Attempt, raw)
		check(t, err)
	}
	first := r.admit(t, "one", "initial")
	check(t, r.permit(ctx, first, "first"))
	next, err := r.Decline(ctx, first, 429, []byte(`{"error":{"code":"not_started"}}`), true)
	check(t, err)
	if next == nil {
		t.Fatal("expected successor")
	}
	sample(first, meter.Verified, pic)
	sample(*next, meter.Verified, pic)
	sample(r.admit(t, "one", "other-unit"), meter.Verified, meter.Units{Calls: 1})
	sample(r.admit(t, "one", "text"), meter.Verified, meter.Units{Input: 5, Cached: 2, Output: 7})
	sample(r.admit(t, "one", "missing"), meter.Missing, pic)
	sample(r.admit(t, "one", "conflict"), meter.Conflict, pic)
	foreign := r.admit(t, "two", "other-key")
	sample(foreign, meter.Verified, pic)
	stale := r.admit(t, "one", "outside")
	sample(stale, meter.Verified, pic)
	_, err = r.DB.Finish.Exec(ctx, `UPDATE requests SET created_at=now()-CASE WHEN id=$1 THEN interval '90 minutes'
 ELSE interval '25 hours' END WHERE id IN ($1,$2)`, foreign.Request, stale.Request)
	check(t, err)
	for _, tc := range []struct{ role, images, prev string }{{adminEnv, "2", "1"}, {ownerEnv, "1", ""}} {
		assertImageCount(t, r.call(t, tc.role, "summary", "", 200), tc.images, tc.prev)
		raw := r.call(t, tc.role, "requests/"+first.Request, "", 200)
		if !strings.Contains(raw, `"image":{"count":"1","width":"1536","height":"1024"}`) {
			t.Fatal("lost image details")
		}
	}
	r.call(t, ownerEnv, "requests/"+foreign.Request, "", 404)
}

func assertImageCount(t *testing.T, raw, total, previous string) {
	t.Helper()
	var s struct {
		Images string              `json:"images"`
		Calls  string              `json:"calls"`
		Input  string              `json:"input"`
		Cached string              `json:"cached"`
		Output string              `json:"output"`
		Hours  []map[string]string `json:"hours"`
	}
	check(t, json.Unmarshal([]byte(raw), &s))
	if s.Images != total || s.Calls != "1" || s.Input != "5" || s.Cached != "2" || s.Output != "7" {
		t.Fatal("combined unrelated units")
	}
	if len(s.Hours) != 24 || s.Hours[23]["images"] != "1" || s.Hours[22]["images"] != previous {
		t.Fatal("wrong hourly scope")
	}
	for _, h := range s.Hours[:22] {
		if _, ok := h["images"]; ok {
			t.Fatal("unexpected image hour")
		}
	}
}

func TestImageModelInventory(t *testing.T) {
	r := setup(t)
	// Exercise the resource view without installing an image protocol.
	model := r.Runtime.Models["sample"]
	for _, tc := range []struct {
		rates meter.Rates
		unit  string
	}{
		{meter.Rates{}, ""}, {meter.Rates{Call: new(int64)}, "call"}, {meter.Rates{Image: new(int64)}, "image"},
	} {
		model.Retail = &tc.rates
		r.Runtime.Models["sample"] = model
		var result struct {
			Models []map[string]any `json:"models"`
		}
		check(t, json.Unmarshal([]byte(r.call(t, adminEnv, "resources", "", 200)), &result))
		if len(result.Models) != 1 {
			t.Fatal("wrong inventory")
		}
		unit, ok := result.Models[0]["unit"]
		if ok != (tc.unit != "") || ok && unit != tc.unit {
			t.Fatal("wrong unit", unit)
		}
	}
	r.call(t, ownerEnv, "resources", "", 403)
}
