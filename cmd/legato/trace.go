package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

func inspect(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	id := fs.String("id", "", "request id")
	path := fs.String("config", "", "site file")
	policy := fs.String("policy", "", "policy to preview")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *id == "" {
		return errors.New("expected -id REQUEST_ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := database.Open(ctx, os.Getenv("LEGATO_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	receipt, err := (journal.Store{DB: db}).Trace(ctx, *id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("request not found")
	}
	if err != nil {
		return err
	}
	if args[0] == "trace" {
		return output(receipt)
	}
	if *path == "" || *policy == "" {
		return errors.New("replay requires -config FILE -policy ID")
	}
	rt, err := site.Load(*path)
	if err != nil {
		return err
	}
	defer rt.Close()
	plan, ok := rt.Policies[*policy]
	if !ok {
		// Online definitions belong to the receipt's resource generation.
		opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
		err = pgx.BeginTxFunc(ctx, db.Admission, opts, func(tx pgx.Tx) error {
			var e error
			plan, e = rt.ResolvePolicy(ctx, tx, receipt.Generation, *policy)
			return e
		})
		if errors.Is(err, site.ErrDenied) {
			return errors.New("unknown policy for the recorded generation")
		}
		if err != nil {
			return err
		}
	}
	prediction, err := plan.Decide(receipt.Facts)
	if err != nil {
		return err
	}
	return output(map[string]any{"request_id": receipt.Request, "revision": receipt.Revision,
		"observed": receipt.Decision, "prediction": prediction, "attempts_observed": len(receipt.Attempts)})
}
