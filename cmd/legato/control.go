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

	"github.com/Richyyyyyyyyy/legato-gateway/internal/control"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

func serveControl(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("control", flag.ContinueOnError)
	path := fs.String("config", "", "approved site file")
	access := fs.String("access", "", "local management grant file")
	addr := fs.String("listen", "127.0.0.1:9080", "loopback HTTP listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" || *access == "" {
		return errors.New("control requires -config FILE and -access FILE")
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("control requires a loopback IP and port")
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
	if err = db.VerifySchema(ctx); err != nil {
		return err
	}
	h, err := control.New(ctx, db, rt, *access, os.Getenv)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	slog.Info("control listening", "address", listener.Addr().String(), "version", version)
	return listen(ctx, server, listener)
}
