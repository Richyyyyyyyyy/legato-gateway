// Command studio runs a short-lived synthetic policy workshop on loopback.
// It is built independently from the Legato service.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/control"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

func main() {
	if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "Usage: legato-studio (see docs/studio.md)")
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Getenv("LEGATO_LAB_DATABASE_URL"), show)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type session struct {
	admin, user           string
	adminToken, userToken string
	database              string
	expires               time.Time
}

func show(s session) error {
	_, err := fmt.Printf(`Synthetic lab %s | Ctrl+C to stop | Expires %s
Admin http://%s
Admin token %s
User http://%s
User token %s
Keep these tokens private. Paste each token only into its matching page.
`, s.database, s.expires.Local().Format(time.RFC3339), s.admin, s.adminToken, s.user, s.userToken)
	return err
}

func run(parent context.Context, raw string, ready func(session) error) error {
	u, err := labURL(raw)
	if err != nil {
		return err
	}
	if err = clearPGEnv(); err != nil {
		return err
	}
	admin, err := loadClient("admin")
	if err != nil {
		return err
	}
	user, err := loadClient("user")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()
	return withDatabase(ctx, u, func(db *database.Pools, name string) error {
		rt, err := seed(ctx, db)
		if err != nil {
			return err
		}
		defer rt.Close()
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return errors.New("cannot bind local studio")
		}
		defer func() { _ = l.Close() }()
		port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
		expires, _ := ctx.Deadline()
		s := session{admin: "admin.localhost:" + port, user: "user.localhost:" + port, adminToken: token(), userToken: token(), database: name, expires: expires}
		sites := map[string]client{s.admin: admin, s.user: user}
		return s.serve(ctx, db, rt, l, sites, ready)
	})
}

func (s session) serve(ctx context.Context, db *database.Pools, rt *site.Runtime, l net.Listener, sites map[string]client, ready func(session) error) (err error) {
	grants, err := os.CreateTemp("", "legato-studio-*.json")
	if err != nil {
		return errors.New("cannot create temporary grants")
	}
	created, err := grants.Stat()
	if err != nil {
		_ = grants.Close()
		return errors.New("cannot verify temporary grant file")
	}
	defer func() { err = errors.Join(err, removeGrant(grants.Name(), created)) }()
	// control.New checks this file for revocation on every operation.
	// It contains reference names only. Both secrets stay in memory.
	_, err = fmt.Fprintf(grants, `{"site":"lab","generation":"1","grants":[
        {"origin":"http://%s","audience":"admin","subject":"operator","secret_env":"LEGATO_CONTROL_ADMIN","expires_at":"%s","permissions":["read","draft","approve","bind"]},
        {"origin":"http://%s","audience":"user","subject":"owner","secret_env":"LEGATO_CONTROL_USER","expires_at":"%s","permissions":["read","bind"],"keys":{"one":["session","once"]},
         "preset_names":{"session":"优先沿用会话。普通文本明确未受理时可换线一次，工具调用不换线。","once":"按线路优先级选择。只尝试一次，不换线。"}}
    ]}`, s.admin, s.expires.UTC().Format(time.RFC3339Nano), s.user, s.expires.UTC().Format(time.RFC3339Nano))
	if grants.Close() != nil || err != nil {
		return errors.New("cannot save temporary grants")
	}
	secrets := map[string]string{"LEGATO_CONTROL_ADMIN": s.adminToken, "LEGATO_CONTROL_USER": s.userToken}
	api, err := control.New(ctx, db, rt, grants.Name(), func(name string) string { return secrets[name] })
	if err != nil {
		return errors.New("cannot initialize control API")
	}

	worker, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	store := journal.Store{DB: db, Runtime: rt}
	go func() {
		defer close(done)
		store.Run(worker, nil, func(error) {
			if worker.Err() == nil {
				fmt.Fprintln(os.Stderr, "Synthetic settlement pending")
			}
		})
	}()
	defer func() { stop(); <-done }()

	server := localServer(handler(sites, api))
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	result := make(chan error, 1)
	go func() { result <- server.Serve(l) }()
	defer func() { _ = server.Close() }()
	if err := ready(s); err != nil {
		return err
	}
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(drain)
	}
}

func removeGrant(name string, created os.FileInfo) error {
	current, err := os.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !os.SameFile(created, current) || os.Remove(name) != nil {
		return errors.New("temporary grant file changed or could not be removed, check the temporary directory")
	}
	return nil
}

func localServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
		ErrorLog: log.New(io.Discard, "", 0),
	}
}
