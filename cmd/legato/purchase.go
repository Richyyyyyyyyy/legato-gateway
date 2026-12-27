package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/jackc/pgx/v5"
)

func uniqueValue(dest *string) func(string) error {
	return func(s string) error {
		if *dest != "" || s == "" {
			return errors.New("expected exactly one nonempty value")
		}
		*dest = s
		return nil
	}
}

func purchaseArg(args []string) (string, error) {
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	name, usage := "attempt", "issued attempt identifier"
	if args[0] == "record-statement" {
		name, usage = "file", "reviewed supplier statement"
	}
	var value string
	fs.Func(name, usage, uniqueValue(&value))
	if err := fs.Parse(args[1:]); err != nil {
		return "", err
	}
	if value == "" || fs.NArg() != 0 {
		return "", errors.New("expected a single argument, see legato help")
	}
	return value, nil
}

func purchase(ctx context.Context, args []string) error {
	value, err := purchaseArg(args)
	if err != nil {
		return err
	}
	write := args[0] == "record-statement"
	var statement ledger.Statement
	if write {
		raw, err := contract.File(value, 8192)
		if err != nil {
			return err
		}
		if contract.Decode(raw, &statement) != nil {
			return ledger.ErrStatement
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := database.Open(ctx, os.Getenv("LEGATO_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	var record ledger.Obligation
	if write {
		if err = db.VerifySchema(ctx); err != nil {
			return err
		}
		record, err = (journal.Store{DB: db}).RecordStatement(ctx, statement)
	} else {
		err = pgx.BeginTxFunc(ctx, db.Admission, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			var e error
			record, e = ledger.ReadObligation(ctx, tx, value)
			return e
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("no obligation for this attempt")
	}
	if err != nil {
		return err
	}
	if record.Stopped {
		fmt.Fprintln(os.Stderr, "WARNING: supplier variance has stopped new purchasing in this pool")
	}
	return output(record)
}
