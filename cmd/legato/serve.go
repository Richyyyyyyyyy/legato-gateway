package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

func serve(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	path := fs.String("config", "", "local site file (default empty catalog)")
	addr := fs.String("listen", "127.0.0.1:8080", "HTTP listen address")
	approved := fs.Bool("approved-only", false, "require an applied release and verify migrations without applying them")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected serve arguments")
	}
	rt, err := site.Load(*path)
	if err != nil {
		return err
	}
	defer rt.Close()
	db, err := database.Open(ctx, os.Getenv("LEGATO_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	var head site.Release
	if *approved {
		if err = db.VerifySchema(ctx); err != nil {
			return err
		}
		head, err = rt.Head(ctx, db)
	} else {
		if err = db.Migrate(ctx); err != nil {
			return err
		}
		head, err = rt.Bootstrap(ctx, db)
	}
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	h := gateway.New(journal.Store{DB: db, Runtime: rt})
	server := &http.Server{
		Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: rt.Timeout + 30*time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	slog.Info("gateway listening", "address", listener.Addr().String(), "version", version, "revision", head.Revision, "models", len(rt.Models))
	recoveryCtx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.Recover(recoveryCtx) }()
	defer func() { stop(); <-done }()
	return listen(ctx, server, listener)
}

func listen(ctx context.Context, server *http.Server, listener net.Listener) error {
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := server.Shutdown(drain); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}
