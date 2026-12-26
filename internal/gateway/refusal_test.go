package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDelegatedStatusDoesNotAuthorizeReplay(t *testing.T) {
	for _, tc := range []struct {
		upstream int
		delays   []string
		want     int
		delay    string
	}{
		{400, nil, 400, ""}, {401, nil, 502, ""}, {307, nil, 502, ""}, {429, []string{"2"}, 429, "2"}, {429, []string{"12", "13"}, 429, ""},
		{503, []string{"3601"}, 503, ""}, {503, []string{"-1"}, 503, ""}, {503, []string{"10"}, 503, "10"},
	} {
		w := httptest.NewRecorder()
		c := call{w: w, delegated: true}
		c.upstreamFailure(&http.Response{StatusCode: tc.upstream, Header: http.Header{"Retry-After": tc.delays, "X-Internal": {"private"}}}, "upstream_unconfirmed")
		if w.Code != tc.want || w.Header().Get("Retry-After") != tc.delay || w.Header().Get("X-Internal") != "" {
			t.Fatal(w)
		}
	}
}
