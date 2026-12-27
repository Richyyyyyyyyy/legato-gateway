package journal

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Termination identifies independent evidence reviewed by an operator.
// It asserts upstream work has ended, never that it was free or delivered.
type Termination struct {
	Attempt   string    `json:"attempt"`
	Target    string    `json:"target"`
	Pool      string    `json:"capacity_pool"`
	Reference string    `json:"reference"`
	Observed  time.Time `json:"observed_at"`
	Digest    string    `json:"evidence_sha256"`
}

type Slot struct {
	Attempt   string     `json:"attempt"`
	Target    string     `json:"target"`
	Pool      string     `json:"capacity_pool"`
	State     string     `json:"state"`
	Held      bool       `json:"pool_slot_held"`
	Reference *string    `json:"termination_ref"`
	Recorded  *time.Time `json:"termination_at"`
	Observed  *time.Time `json:"observed_at"`
	Digest    *string    `json:"evidence_sha256"`
	Actor     *string    `json:"recorded_by"`
}

var ErrTermination = errors.New("expected the original attempt, target, capacity pool, observation time and unique termination evidence")

func (s Store) Slot(ctx context.Context, id string) (Slot, error) {
	var slot Slot
	err := s.DB.Admission.QueryRow(ctx, `SELECT a.id,a.target,coalesce(a.capacity_pool,''),a.state,
	  s.capacity_pool IS NOT NULL,a.termination_ref,a.termination_at,a.termination_observed,a.termination_digest,a.termination_actor::text
	  FROM attempts a LEFT JOIN occupied_slots s USING(id) WHERE a.id=$1`, id).
		Scan(&slot.Attempt, &slot.Target, &slot.Pool, &slot.State, &slot.Held, &slot.Reference, &slot.Recorded, &slot.Observed, &slot.Digest, &slot.Actor)
	return slot, err
}

func (t Termination) valid() bool {
	_, err := hex.DecodeString(t.Digest)
	return contract.ID(t.Attempt) && contract.ID(t.Target) && (t.Pool == "" || contract.ID(t.Pool)) && contract.ID(t.Reference) &&
		!t.Observed.IsZero() && len(t.Digest) == 64 && err == nil && strings.ToLower(t.Digest) == t.Digest
}

// RecordTermination can resolve only a lost outcome, never a live send.
// The original attempt, procurement receipt and retail outcome stay final.
func (s Store) RecordTermination(ctx context.Context, t Termination) error {
	if !t.valid() {
		return ErrTermination
	}
	err := database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		var prior *string
		var matches bool
		err := tx.QueryRow(ctx, `SELECT termination_ref,
		 COALESCE(termination_observed=$4 AND termination_digest=$5,false)
		  FROM attempts WHERE id=$1 AND target=$2 AND coalesce(capacity_pool,'')=$3
		    AND state='unknown' AND $4::timestamptz BETWEEN sent_at AND clock_timestamp()
		  FOR UPDATE`, t.Attempt, t.Target, t.Pool, t.Observed, t.Digest).Scan(&prior, &matches)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTermination
		}
		if err != nil {
			return err
		}
		if prior != nil {
			if *prior != t.Reference || !matches {
				return ErrConflict
			}
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE attempts SET termination_ref=$2,termination_at=clock_timestamp(),
          termination_observed=$3,termination_digest=$4,termination_actor=session_user WHERE id=$1`, t.Attempt, t.Reference, t.Observed, t.Digest)
		return err
	})
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" && (conflict.ConstraintName == "unique_termination" || conflict.ConstraintName == "unique_termination_digest") {
		return ErrConflict
	}
	return err
}
