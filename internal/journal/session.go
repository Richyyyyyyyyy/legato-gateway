package journal

import (
	"context"
	"errors"
	"strconv"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

type session struct {
	hash    string
	version int64
	target  string
}

func affinity(ctx context.Context, tx pgx.Tx, i Intent, h site.Release) (session, error) {
	var a session
	if i.Session == "" || i.Key.Mode == site.Delegated {
		return a, nil
	}
	a.hash = fingerprint(h.Site, i.Key.ID, i.Route.Digest, i.Input.Model, strconv.FormatInt(h.Generation, 10), i.Session)
	err := tx.QueryRow(ctx, `SELECT version,CASE WHEN expires_at>now() THEN target ELSE '' END
  FROM sessions WHERE hash=$1`, a.hash).Scan(&a.version, &a.target)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, nil
	}
	return a, err
}

func bindSession(ctx context.Context, tx pgx.Tx, id string) error {
	// Never replace a newer concurrent success. An expired row that has been
	// pruned may only be initialized by a request that observed no previous row.
	_, err := tx.Exec(ctx, `INSERT INTO sessions(hash,target,version,expires_at)
  SELECT r.session_hash,a.target,r.session_version+1,now()+interval '1 hour'
  FROM requests r JOIN attempts a ON a.id=r.current_id
  WHERE r.id=$1 AND r.session_hash<>'' AND r.delivery='written'
   AND (r.session_version=0 OR EXISTS (SELECT 1 FROM sessions WHERE hash=r.session_hash))
  ON CONFLICT(hash) DO UPDATE SET target=excluded.target,version=excluded.version,expires_at=excluded.expires_at
   WHERE sessions.version=excluded.version-1`, id)
	return err
}
