package gateway

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

func TestStrictAuthorityDoesNotDowngrade(t *testing.T) {
	var k site.Key
	if contract.Decode([]byte(`{"mode":"delegated","strict_delegation":null}`), &k) == nil {
		t.Fatal("null disables proof")
	}
	k = site.Key{Mode: site.Delegated, StrictDelegation: true}
	h := http.Header{}
	h.Set("Legato-Delegation-Id", strings.Repeat("a", 32))
	if parseAuthority(h, &journal.Intent{Key: k}) == nil {
		t.Fatal("no proof")
	}
	h.Set("Legato-Deadline", strconv.FormatInt(time.Now().Unix()+60, 10))
	if parseAuthority(h, &journal.Intent{Key: k}) == nil {
		t.Fatal("missing subject")
	}
	h.Set("Legato-Subject", strings.Repeat("b", 64))
	if err := parseAuthority(h, &journal.Intent{Key: k}); err != nil {
		t.Fatal(err)
	}
}
