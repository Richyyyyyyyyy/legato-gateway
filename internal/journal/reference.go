package journal

import (
	"context"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

// Observations remain separate from delivery, settlement and purchasing.
// Count competing observations before applying ownership filters. A reused
// ID must not select a winner, even if the other delivery failed.
const confirmedReference = `SELECT r.model,coalesce(r.public_model,r.model),a.target,a.evidence,o.cost,ref.output_limit,a.id,a.sent_at,a.finished_at
 FROM requests r
 JOIN releases h ON h.revision=r.revision AND h.generation=r.generation
 JOIN attempts a ON (a.request_id,a.id)=(r.id,r.current_id)
 JOIN response_references ref ON ref.attempt_id=a.id
 JOIN procurement_receipts o ON o.attempt_id=a.id
 WHERE r.key_id=$2 AND r.model=ANY($3) AND r.mode='standalone'
   AND h.site=$4 AND r.generation=$5 AND h.fingerprint=$6
   AND r.state='succeeded' AND r.output_started AND r.delivery='written'
   AND r.settlement='captured' AND r.charge=r.posted AND r.posted IS NOT NULL
   AND (r.account_quote IS NOT NULL)=$7
   AND a.state='succeeded' AND a.number=r.version AND a.status=200
   AND a.body_digest IS NOT NULL AND a.sent_at IS NOT NULL AND a.finished_at IS NOT NULL
   AND a.target=CASE a.number WHEN 1 THEN r.decision->>'first' ELSE r.decision->>'on_decline' END
   AND (a.number=1 OR EXISTS (SELECT FROM attempts prev WHERE prev.request_id=r.id
      AND prev.number=1 AND prev.state='declined' AND prev.target=r.decision->>'first'))
   AND NOT EXISTS (SELECT FROM attempts other WHERE other.request_id=r.id AND other.number>a.number)
   AND a.evidence->>'state'='verified'
   AND jsonb_typeof(a.evidence#>'{units,input}')='number'
   AND jsonb_typeof(a.evidence#>'{units,cached}')='number'
   AND jsonb_typeof(a.evidence#>'{units,output}')='number'
   AND o.cost IS NOT NULL
   AND NOT EXISTS (SELECT FROM response_references conflict
     WHERE conflict.digest=ref.digest AND conflict.attempt_id<>ref.attempt_id)`

type referenceOrigin struct {
	model           site.Model
	target, attempt string
	sent, finished  time.Time
}

// The lookup key is either a local receipt ID or an already validated
// digest. Both lookups require the same complete proof.
func (s Store) readReference(ctx context.Context, tx pgx.Tx, head site.Release, key site.Key, id string, digest [32]byte) (referenceOrigin, error) {
	var origin referenceOrigin
	if key.Mode != site.Standalone {
		return origin, pgx.ErrNoRows
	}
	query := confirmedReference + " AND r.id=$1"
	var selector any = id
	if id == "" {
		if digest == ([32]byte{}) {
			return origin, pgx.ErrNoRows
		}
		query = confirmedReference + " AND ref.digest=$1"
		selector = digest[:]
	}
	var model, public string
	var evidence meter.Evidence
	var cost, limit int64
	err := tx.QueryRow(ctx, query, selector, key.ID, key.Models, head.Site, head.Generation, head.Fingerprint, s.Runtime.Managed).
		Scan(&model, &public, &origin.target, &evidence, &cost, &limit, &origin.attempt, &origin.sent, &origin.finished)
	if err != nil {
		return referenceOrigin{}, err
	}
	m, ok := s.Runtime.Models[model]
	if !ok || m.Name() != public || !s.matchesPurchase(m, origin.target, cost, limit, evidence) {
		return referenceOrigin{}, pgx.ErrNoRows
	}
	origin.model = m
	return origin, nil
}

// CheckReference runs inside the current publication fence, after the
// caller has been identified. Success is an observation, never a permit.
func (s Store) CheckReference(ctx context.Context, tx pgx.Tx, head site.Release, key site.Key, id string) error {
	origin, err := s.readReference(ctx, tx, head, key, id, [32]byte{})
	if err != nil {
		return err
	}
	blocked, err := s.Runtime.Suspended(ctx, tx, head.Generation)
	if err != nil {
		return err
	}
	facts, err := s.Runtime.Facts(key, origin.model, protocol.Input{}, "", blocked)
	if err != nil {
		return err
	}
	if !s.Runtime.WithinWindow() {
		return site.ErrStale
	}
	for _, candidate := range facts.Candidates {
		if candidate.ID == origin.target && candidate.Excluded == "" {
			return nil
		}
	}
	return pgx.ErrNoRows
}

func (s Store) matchesPurchase(m site.Model, target string, cost, limit int64, e meter.Evidence) bool {
	d, ok := s.Runtime.Targets[target]
	if !ok || d.Model != m.ID || !d.Spec.ResponseReference || e.State != meter.Verified {
		return false
	}
	expected, err := d.Cost.Cost(e.Units)
	// The generation binds the model input ceiling. Each request can
	// narrow its output limit independently, including at a zero price.
	quote := Ticket{Model: m, Limit: limit}
	return err == nil && expected == cost && limit > 0 && limit <= m.MaxOutput && quote.WithinQuote(e.Units)
}
