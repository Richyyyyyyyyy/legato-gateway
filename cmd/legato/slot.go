package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"os"
	"regexp"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/jackc/pgx/v5"
)

func slot(ctx context.Context, args []string) error {
	id, record, err := slotArgs(args)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := database.Open(ctx, os.Getenv("LEGATO_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.VerifySchema(ctx); err != nil {
		return err
	}
	s := journal.Store{DB: db}
	if record != nil {
		if err = s.RecordTermination(ctx, *record); err != nil {
			return err
		}
	}
	result, err := s.Slot(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("no such attempt")
	}
	if err != nil {
		return err
	}
	return output(result)
}

func slotArgs(args []string) (string, *journal.Termination, error) {
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	var attempt, file, evidence string
	if args[0] == "slot" {
		fs.Func("attempt", "issued attempt identifier", uniqueValue(&attempt))
	} else {
		fs.Func("file", "operator review record", uniqueValue(&file))
		fs.Func("evidence", "independently verified termination evidence", uniqueValue(&evidence))
	}
	if err := fs.Parse(args[1:]); err != nil {
		return "", nil, err
	}
	if fs.NArg() != 0 {
		return "", nil, errors.New("unexpected positional argument")
	}
	if args[0] == "slot" {
		if !contract.ID(attempt) {
			return "", nil, errors.New("expected -attempt ID")
		}
		return attempt, nil, nil
	}
	if file == "" || evidence == "" {
		return "", nil, errors.New("expected -file FILE -evidence FILE")
	}
	t, err := readTermination(file, evidence)
	if err != nil {
		return "", nil, err
	}
	return t.Attempt, &t, nil
}

// Check the original timestamp before time.Time can truncate excess digits.
// An absent or null pool must not become an explicit unpooled confirmation.
var observationTime = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,6})?(Z|[-+]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func explicitObservation(raw []byte) bool {
	var fields struct {
		Pool     *string `json:"capacity_pool"`
		Observed string  `json:"observed_at"`
	}
	return json.Unmarshal(raw, &fields) == nil && fields.Pool != nil && observationTime.MatchString(fields.Observed)
}

// Match the reviewed attachment locally. It never enters the database or
// output. A matching digest cannot authenticate the issuer of the evidence.
func readTermination(file, evidence string) (journal.Termination, error) {
	var t journal.Termination
	raw, err := contract.File(file, 8192)
	if err != nil {
		return t, err
	}
	if !explicitObservation(raw) || contract.Decode(raw, &t) != nil {
		return t, journal.ErrTermination
	}
	proof, err := contract.File(evidence, 1<<20)
	if err != nil {
		return t, err
	}
	if len(proof) == 0 || t.Digest != contract.Digest(proof) {
		return t, journal.ErrTermination
	}
	return t, nil
}
