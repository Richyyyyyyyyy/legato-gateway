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
	shared := fs.String("wallet", "", "shared wallet id")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || fs.NFlag() != 1 {
		return errors.New("expected exactly one of -key ID or -wallet ID")
	}
	id := *key
	if *shared != "" {
		if !contract.ID(*shared) {
			return errors.New("invalid shared wallet ID")
		}
		id = ledger.SharedWalletID(*shared)
	} else if !contract.ID(id) {
		return errors.New("invalid Key ID")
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
			return ledger.Export(ctx, tx, id, os.Stdout)
		}
		b, err := ledger.ReadBalance(ctx, tx, id)
		if err != nil {
			return err
		}
		return output(b)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("standalone wallet not found")
	}
	return err
}
