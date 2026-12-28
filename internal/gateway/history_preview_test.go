package gateway_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/control"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

type historyPreview struct {
	Facts struct {
		Tools      bool `json:"tools"`
		Candidates []struct {
			ID       string `json:"id"`
			Excluded string `json:"excluded"`
			Cost     int64  `json:"cost,string"`
		} `json:"candidates"`
	} `json:"facts"`
	Current  policy.Decision `json:"current"`
	Decision policy.Decision `json:"decision"`
}

func TestHistoryPreviewAdmissionAndReplay(t *testing.T) {
	history := historyRig(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, historyReply)
	})
	legacy := setup(t)
	for _, tc := range []struct {
		name    string
		r       *rig
		request *http.Request
		tools   bool
		first   string
	}{
		{"history", history, historyRequest("completed", historyItems, false), true, "b"},
		{"plain", history, historyRequest("plain", `"hello"`, false), false, "a"},
		{"definitions", legacy, req(t.Context(), "", "ONE", "live", "normal", false, true), true, "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			preview := previewControl(t, tc.r)
			synthetic := preview(fmt.Sprintf(`"key":"one","model":"sample","limit":"4","tools":%t,"stream":false`, tc.tools))
			row := tc.r.receipt(t, tc.r.run(t, tc.request, 200))
			replay := preview(fmt.Sprintf(`"request_id":%q`, row.Request))
			if !reflect.DeepEqual(synthetic, replay) || !reflect.DeepEqual(synthetic.Decision, row.Decision) ||
				!reflect.DeepEqual(synthetic.Current, row.Decision) || row.Decision.First != tc.first {
				t.Fatalf("preview: %+v, live: %+v, replay: %+v", synthetic, row.Decision, replay)
			}
			f := synthetic.Facts
			if f.Tools != tc.tools || f.Tools != row.Facts.Tools || len(f.Candidates) != len(row.Facts.Candidates) {
				t.Fatal(f)
			}
			for i, want := range row.Facts.Candidates {
				got := f.Candidates[i]
				if got.ID != want.ID || got.Excluded != want.Excluded || got.Cost != want.Cost {
					t.Fatal(got, want)
				}
			}
		})
	}
}

func previewControl(t *testing.T, r *rig) func(string) historyPreview {
	t.Helper()
	const origin = "http://admin.localhost:9080"
	access := fmt.Sprintf(`{"site":"lab","generation":"1","grants":[{"origin":%q,"subject":"reviewer",
	"audience":"admin","secret_env":"LEGATO_CONTROL_REVIEW","expires_at":%q,"permissions":["read"]}]}`,
		origin, time.Now().UTC().Add(time.Hour).Format(time.RFC3339))
	file := filepath.Join(t.TempDir(), "access.json")
	if err := os.WriteFile(file, []byte(access), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := control.New(t.Context(), r.store.DB, r.store.Runtime, file, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := json.Marshal(r.store.Runtime.Policies["session"].Document())
	if err != nil {
		t.Fatal(err)
	}
	return func(fields string) historyPreview {
		t.Helper()
		q := httptest.NewRequest("POST", origin+"/control/v1/preview", strings.NewReader("{"+fields+`,"policy":`+string(doc)+"}"))
		q.Header.Set("Origin", origin)
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_CONTROL_REVIEW"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		var got historyPreview
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatal(w.Code, w.Body)
		}
		return got
	}
}
