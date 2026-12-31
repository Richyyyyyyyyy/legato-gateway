package fixture

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestActionPeerStream(t *testing.T) {
	for _, mode := range []string{"finish", "interrupt"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(new(ActionPeer))
			defer srv.Close()
			client := srv.Client()
			client.Timeout = 4 * time.Second

			actionSignal(t, srv, mode, 409)
			const turn = `{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"maxOutputTokens":4}}`
			req, err := http.NewRequestWithContext(t.Context(), "POST", srv.URL+streamActionPath, strings.NewReader(turn))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "text/event-stream")
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Body.Close() }()
			if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
				t.Fatal("missing event headers")
			}
			rd := bufio.NewReader(res.Body)
			head, err := rd.ReadString('\n')
			if err != nil || head+"\n" != firstActionEvent {
				t.Fatal("first event not visible before release")
			}
			line, err := rd.ReadString('\n')
			if err != nil || line != "\n" {
				t.Fatal("missing delimiter")
			}
			actionSignal(t, srv, mode, 204)
			tail, err := io.ReadAll(rd)
			if err != nil || mode == "finish" && string(tail) != lastActionEvent || mode == "interrupt" && len(tail) != 0 {
				t.Fatal("unexpected terminal")
			}
			actionSignal(t, srv, mode, 409)
			checkActionReceipts(t, srv)
		})
	}
}

func checkActionReceipts(t *testing.T, srv *httptest.Server) {
	t.Helper()
	resp, err := srv.Client().Get(srv.URL + "/receipts")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil || string(data) != `{"received":1,"accepted":1}` {
		t.Fatal("unexpected simulator counts")
	}
}

func actionSignal(t *testing.T, srv *httptest.Server, mode string, want int) {
	t.Helper()
	res, err := srv.Client().Post(srv.URL+"/fixture/"+mode, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != want {
		t.Fatalf("unexpected control status %d", res.StatusCode)
	}
}
