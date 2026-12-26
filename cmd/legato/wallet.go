package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/jackc/pgx/v5"
)

func wallet(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	key := fs.String("key", "", "standalone key id")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || !contract.ID(*key) {
		return errors.New("expected -key ID")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	db, err := database.Open(ctx, os.Getenv("LEGATO_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err = pgx.BeginTxFunc(ctx, db.Admission, opts, func(tx pgx.Tx) error {
		if args[0] == "export" {
			return ledger.Export(ctx, tx, *key, os.Stdout)
		}
		b, err := ledger.ReadBalance(ctx, tx, *key)
		if err != nil {
			return err
		}
		return output(b)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("no standalone wallet for that key")
	}
	return err
}
