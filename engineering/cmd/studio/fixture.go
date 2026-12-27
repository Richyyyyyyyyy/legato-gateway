package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/engineering/fixture"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

func token() string { return rand.Text() + rand.Text() }

// Model keys and peer credentials exist only in this process. No site
// reference is resolved through the environment, including proxy slots.
func seed(ctx context.Context, db *database.Pools) (*site.Runtime, error) {
	raw, err := contract.File("examples/fixture.json", 1<<20)
	var cfg site.Config
	if err != nil || contract.Decode(raw, &cfg) != nil || cfg.Site != "lab" {
		return nil, errors.New("run from the toolkit or checkout root with examples/fixture.json")
	}
	secrets := map[string]string{
		"LEGATO_KEY_ONE": token(), "LEGATO_KEY_TWO": token(), "LEGATO_KEY_BRIDGE": token(),
		"LEGATO_UPSTREAM_ALPHA": token(), "LEGATO_UPSTREAM_BETA": token(),
	}
	peer := &fixture.Peer{Alpha: secrets["LEGATO_UPSTREAM_ALPHA"], Beta: secrets["LEGATO_UPSTREAM_BETA"]}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("cannot bind local fixture")
	}
	defer func() { _ = listener.Close() }()
	server := localServer(peer)
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()

	cfg.Targets = workshopTargets(cfg.Targets, listener.Addr().String())
	cfg.Groups = []site.Group{{ID: "lab-pair", Name: "Lab pair"}}
	for i := range cfg.Keys {
		if cfg.Keys[i].ID == "one" || cfg.Keys[i].ID == "two" {
			cfg.Keys[i].Group = "lab-pair"
		}
	}
	rt, err := site.Compile(cfg, "examples", func(name string) string { return secrets[name] })
	if err != nil {
		return nil, errors.New("check the synthetic fixture and its packages")
	}
	_, err = rt.Apply(ctx, db, 0)
	store := journal.Store{DB: db, Runtime: rt}
	if err != nil || !sampleRequests(ctx, store, secrets["LEGATO_KEY_ONE"]) || peer.Received.Load() != 3 || peer.Accepted.Load() != 2 {
		rt.Close()
		return nil, errors.New("could not initialize synthetic request history")
	}
	return rt, nil
}

func workshopTargets(targets []site.Target, address string) []site.Target {
	for i := range targets {
		t := &targets[i]
		t.Endpoint.Origin = "http://" + address
		t.Endpoint.LocalIP = "127.0.0.1"
		t.ProxyEnv = ""
	}
	// A better-ranked, cheaper destination must still lose on eligibility.
	// Keep this teaching example local to Studio and on the same synthetic peer.
	for _, t := range targets {
		if t.ID == "b" {
			t.ID, t.Region, t.Priority = "c", "outside", 0
			t.Cost = &meter.Rates{Output: 1}
			return append(targets, t)
		}
	}
	return targets
}

// Invoke the host in memory. Only the synthetic peer sees outbound sends.
// No inference route is mounted on the studio listener.
func sampleRequests(ctx context.Context, store journal.Store, key string) bool {
	h := gateway.New(store)
	for _, sample := range []struct {
		mode   string
		status int
	}{{"decline", 200}, {"unknown", 502}} {
		body := fmt.Sprintf(`{"model":"sample","messages":[{"role":"user","content":%q}],"max_tokens":4}`, sample.mode)
		q := httptest.NewRequestWithContext(ctx, "POST", "/v1/chat/completions", strings.NewReader(body))
		q.Header.Set("Authorization", "Bearer "+key)
		q.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		if w.Code != sample.status || w.Header().Get(gateway.HeaderID) == "" {
			return false
		}
	}
	return true
}
