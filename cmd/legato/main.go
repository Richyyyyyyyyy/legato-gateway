// Command legato is the gateway and its offline operator console.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

var version = "dev"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "legato:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("see legato help")
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	case "version":
		fmt.Println(version)
		return nil
	case "keygen":
		var secret [32]byte
		rand.Read(secret[:])
		fmt.Println(base64.RawURLEncoding.EncodeToString(secret[:]))
		return nil
	case "preview":
		return preview(args[1:])
	case "pack":
		return pack(args[1:])
	case "serve":
		return serve(ctx, args[1:])
	case "control":
		return serveControl(ctx, args[1:])
	case "slot", "record-termination":
		return slot(ctx, args)
	case "obligation", "record-statement":
		return purchase(ctx, args)
	case "balance", "export":
		return wallet(ctx, args)
	case "trace", "replay":
		return inspect(ctx, args)
	case "check", "apply", "bind", "head":
		return operate(ctx, args)
	default:
		return errors.New("unknown command, see legato help")
	}
}

const usage = `Legato Gateway

  serve [-config FILE] [-listen IP:PORT]     run the API and receipt worker
  control -config FILE -access FILE [-listen IP:PORT]
                                              run the management API
  balance (-key ID | -wallet ID)             inspect a standalone wallet
  export (-key ID | -wallet ID)              stream its journal to stdout as CSV
  slot -attempt ATTEMPT_ID                    inspect upstream capacity and termination
  record-termination -file FILE -evidence FILE  record one reviewed end of work
  obligation -attempt ATTEMPT_ID              inspect a purchasing commitment
  record-statement -file FILE                 book one verified final supplier amount
  trace -id REQUEST_ID                      read an operator receipt
  replay -id REQUEST_ID -config FILE -policy ID
  preview -file SCENARIO                     simulate a policy without credentials
  keygen                                      print a new model API key
  pack -protocol FILE -connector FILE -out FILE
  check -config FILE                         compile a local site without network access
  check -config FILE -meter-model ID         report one installed measurement contract
  apply -config FILE -expect REV             explicitly approve a site, initially 0
  head -config FILE                          inspect current bindings
  bind -config FILE -expect REV -key ID -policy ID
  version

Database commands read LEGATO_DATABASE_URL. Model and upstream credentials
are resolved from the environment names in the local site file.
`

func operate(ctx context.Context, args []string) error {
	action := args[0]
	fs := flag.NewFlagSet(action, flag.ContinueOnError)
	var path, model string
	if action == "check" {
		fs.Func("config", "site file", uniqueValue(&path))
		fs.Func("meter-model", "internal model ID", uniqueValue(&model))
	} else {
		fs.StringVar(&path, "config", "", "site file")
	}
	expect := fs.Int64("expect", -1, "required base revision")
	key := fs.String("key", "", "key id")
	policy := fs.String("policy", "", "approved policy id")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || path == "" {
		return errors.New("expected -config FILE")
	}
	if model != "" && fs.NFlag() != 2 {
		return errors.New("expected only -config and -meter-model")
	}
	rt, err := site.Load(path)
	if err != nil {
		return err
	}
	defer rt.Close()
	if model != "" {
		report, err := rt.MeterFor(model)
		if err != nil {
			return err
		}
		return output(report)
	}
	if action == "check" {
		return output(map[string]any{"site": rt.Site, "routes": len(rt.Routes), "targets": len(rt.Targets), "models": len(rt.Models), "keys": len(rt.Keys), "fingerprint": rt.Fingerprint})
	}
	return updateRelease(ctx, rt, action, *expect, *key, *policy)
}

func updateRelease(ctx context.Context, rt *site.Runtime, action string, expect int64, key, policy string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	db, err := database.Open(ctx, os.Getenv("LEGATO_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	var release site.Release
	switch action {
	case "head":
		release, err = rt.Head(ctx, db)
	case "apply":
		if expect < 0 {
			return errors.New("apply requires -expect REV")
		}
		if err = db.Migrate(ctx); err != nil {
			return err
		}
		release, err = rt.Apply(ctx, db, expect)
	case "bind":
		if expect < 1 || key == "" || policy == "" {
			return errors.New("bind requires -expect REV -key ID -policy ID")
		}
		if err = db.VerifySchema(ctx); err != nil {
			return err
		}
		release, err = rt.Bind(ctx, db, expect, key, policy)
	}
	if err != nil {
		return err
	}
	return output(release)
}

func output(v any) error {
	b, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return err
	}
	_, err = fmt.Println(string(b))
	return err
}
