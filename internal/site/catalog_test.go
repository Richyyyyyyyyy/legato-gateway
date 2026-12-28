package site

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
)

func TestCatalogBoundsRepeatedGrantsBeforeExpandingTargets(t *testing.T) {
	k := Key{Models: make([]string, 100000), Regions: []string{"local"}}
	for i := range k.Models {
		k.Models[i] = "m"
	}
	r := Runtime{Targets: map[string]Deployment{}, Models: map[string]Model{"m": {ID: "m", Protocol: "text"}}}
	for i := range policy.MaxCandidates {
		id := fmt.Sprintf("t-%03d", i)
		r.Targets[id] = Deployment{Target: Target{ID: id, Model: "m", Region: "local"}}
	}
	got := r.catalogTargets(k, map[string]string{"text": "query"})
	if len(got) != policy.MaxCandidates || !slices.IsSorted(got) || len(slices.Compact(got)) != policy.MaxCandidates {
		t.Fatal("duplicate or missing target")
	}
	if len(k.Models) != 100000 || k.Models[len(k.Models)-1] != "m" {
		t.Fatal("changed approval")
	}
}
