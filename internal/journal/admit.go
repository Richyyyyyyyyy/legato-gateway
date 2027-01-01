// Package journal owns logical requests, their attempts and delivery evidence.
// State transitions and the corresponding ledger commands share a transaction.
// No method in this package performs an upstream call.
package journal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"strconv"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrConflict = errors.New("idempotency conflict")
	ErrReplay   = errors.New("request already admitted")
	ErrCapacity = errors.New("capacity exhausted")
	ErrNoRoute  = errors.New("no eligible target")
	ErrLost     = errors.New("request transition no longer valid")
)

type Store struct {
	DB      *database.Pools
	Runtime *site.Runtime
}

type Intent struct {
	DispatchGeneration int64
	RefusalReceipt     string
	TrialGeneration    int64
	Deadline           time.Time
	Subject            string
	Key                site.Key
	Route              site.Ingress
	Input              protocol.Input
	Idempotency        string
	Session            string
	Digest             string
}

// Ticket stays inside the coordinator. An attempt number alone never grants
// permission to send. Transition preconditions are checked in PostgreSQL.
type Ticket struct {
	// Snapshot the approved dimensions, independently of the reply.
	imageWidth, imageHeight int64
	parent                  *continuation
	Refusal                 string `json:"-"`
	grant                   *grantBinding
	grantUntil              time.Time
	session                 string
	Request                 string
	Attempt                 string
	Version                 int
	Target                  string
	Deadline                time.Time
	Model                   site.Model
	Limit                   int64
}

// OutboundSession is an opaque, target-scoped hint. A request without a
// personal affinity grant cannot be correlated with a different request.
func (t Ticket) OutboundSession() string {
	scope := t.session
	if scope == "" {
		scope = t.Request
	}
	return fingerprint("outbound", t.Target, scope)
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func fingerprint(parts ...string) string {
	b, _ := json.Marshal(parts)
	return contract.Digest(b)
}

func (i Intent) identity(siteID string) (scope, meaning string) {
	identity := i.Idempotency
	if identity == "" {
		identity = newID()
	}
	if i.Key.Mode == site.Delegated {
		scope = (Delegation{Key: i.Key, ID: identity}).scope(siteID)
	} else {
		scope = fingerprint("standalone", siteID, i.Key.ID, i.Route.Path, identity)
	}
	meaning = fingerprint(i.Key.ID, i.Route.Path, i.Input.Model, i.Session, i.Digest)
	if q := i.Route.Request.ActionQuery(); q != "" {
		meaning = fingerprint(meaning, "fixed_event_query", q)
	}
	if i.Subject != "" {
		meaning = fingerprint(meaning, i.Subject, i.Deadline.UTC().Format(time.RFC3339))
	}
	if i.TrialGeneration != 0 {
		meaning = fingerprint(meaning, "trial", strconv.FormatInt(i.TrialGeneration, 10))
	}
	if i.DispatchGeneration != 0 {
		meaning = fingerprint(meaning, "dispatch", strconv.FormatInt(i.DispatchGeneration, 10))
	}
	if i.RefusalReceipt != "" {
		meaning = fingerprint(meaning, "refusal", i.RefusalReceipt)
	}
	return scope, meaning
}

func (i Intent) validReceiptBinding() bool {
	if i.Key.RequireDispatchGrant && i.DispatchGeneration == 0 {
		return false
	}
	if i.DispatchGeneration != 0 && (i.DispatchGeneration < 0 || i.RefusalReceipt == "") {
		return false
	}
	if i.RefusalReceipt != "" && (i.Key.Mode != site.Delegated || !i.Key.StrictDelegation || i.TrialGeneration != 0 || i.Subject == "" || i.Deadline.IsZero()) {
		return false
	}
	return true
}

func (i Intent) validAuthority() bool {
	if i.Route.Request.Continuation != nil && (i.Key.Mode != site.Standalone || i.Session != "" || i.Idempotency == "") {
		return false
	}
	if !i.validReceiptBinding() {
		return false
	}
	if i.Key.Mode == site.Delegated && (i.Idempotency == "" || i.Session != "") {
		return false
	}
	if i.TrialGeneration != 0 && (i.TrialGeneration < 0 || !i.Key.TrialSuccessor || !i.Key.StrictDelegation || i.Key.Mode != site.Delegated) {
		return false
	}
	return true
}

func (i Intent) bindGrant(d policy.Decision) *grantBinding {
	generation := i.DispatchGeneration
	if generation == 0 {
		if i.TrialGeneration == 0 || d.OnDecline == "" {
			return nil
		}
		generation = i.TrialGeneration
	}
	return &grantBinding{key: i.Key.ID, ingress: i.Key.Ingress, delegation: i.Idempotency, generation: generation, dispatch: i.DispatchGeneration != 0}
}

// Resolve the authenticated ID against this replica's approved snapshot.
// Never take a wallet, a charge ceiling or a concurrency limit from a copy
// that may have been prepared against a different binding.
func (s Store) approvedIntent(i Intent) (Intent, bool) {
	k, ok := s.Runtime.Approval(i.Key)
	if !ok || k.Mode != i.Key.Mode || k.Wallet != i.Key.Wallet || k.Concurrency != i.Key.Concurrency || k.MaxCharge != i.Key.MaxCharge || k.Ingress != i.Key.Ingress {
		return Intent{}, false
	}
	i.Key = k
	return i, i.validAuthority()
}

// Direct and form-enabled image purchases need a stable operation ID.
// Keep the exact approved dimensions independent of the peer response.
func (t *Ticket) bindImage(spec protocol.Connector, operation string) error {
	if spec.Image == nil {
		return nil
	}
	if (spec.Auth != nil || bool(spec.Image.Multipart)) && !contract.ID(operation) {
		return site.ErrDenied
	}
	t.imageWidth, t.imageHeight = spec.Image.Width, spec.Image.Height
	return nil
}

func (s Store) Admit(ctx context.Context, i Intent) (Ticket, error) {
	var ticket Ticket
	i, ok := s.approvedIntent(i)
	if !ok {
		return ticket, site.ErrDenied
	}
	m, bound, err := s.Runtime.Quote(i.Key, i.Route, i.Input)
	if err != nil {
		return ticket, err
	}
	scope, meaning := i.identity(s.Runtime.Site)
	err = s.Runtime.WithGrant(ctx, s.DB.Admission, i.Key.Template(), func(tx pgx.Tx, head site.Release) error {
		existing, err := i.bindScope(ctx, tx, scope, meaning, m.ID)
		if err != nil {
			ticket.Request = existing
			return err
		}
		selection, err := s.choose(ctx, tx, i, m, head)
		if err != nil {
			return s.fenceRefusal(ctx, tx, i, head, &ticket, err)
		}
		d, facts, session := selection.decision, selection.facts, selection.affinity
		if err = s.admissionCapacity(ctx, tx, i.Key); err != nil {
			return err
		}
		ticket = Ticket{session: session.hash, Request: newID(), Attempt: newID(), Version: 1, Target: d.First, Model: m, Limit: i.Input.Limit}
		if err = ticket.bindImage(s.Runtime.Targets[d.First].Spec, i.Idempotency); err != nil {
			return err
		}
		ticket.grant = i.bindGrant(d)
		ticket.parent = selection.parent
		// Keep each statement's snapshot and order. All writes are provisional
		// until the final workload check and transaction commit succeed.
		var batch pgx.Batch
		var expires time.Time
		batch.Queue(`INSERT INTO requests
    (id,scope,meaning,key_id,mode,model,revision,generation,facts,decision,session_hash,session_version,
     current_id,state,retail_max,retail_rates,deadline,expires_at,due_at,public_model)
    VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,'planned',$14,$15,
     least(now()+$16::interval,$18::timestamptz),now()+$17::interval,
     least(now()+$16::interval,$18::timestamptz)+interval '5 seconds',nullif($19::text,$6))
    RETURNING deadline,expires_at`, ticket.Request, scope, meaning, i.Key.ID, i.Key.Mode, m.ID, head.Revision, head.Generation,
			facts, d, session.hash, session.version, ticket.Attempt, bound, m.Retail,
			s.Runtime.Timeout, s.Runtime.Hold, i.authorizedUntil(), i.Input.Model).
			QueryRow(func(row pgx.Row) error { return row.Scan(&ticket.Deadline, &expires) })
		if err = s.queueAttempt(&batch, ticket, facts, 1); err != nil {
			return err
		}
		if i.Key.Mode == site.Standalone {
			// Reservation depends on the database expiry and must still precede
			// the shared workload row. Delegations never enter this branch.
			if err = tx.SendBatch(ctx, &batch).Close(); err != nil {
				return err
			}
			batch = pgx.Batch{}
			if err = i.reserve(ctx, tx, &batch, s.Runtime.Site, ticket, bound, expires); err != nil {
				return err
			}
		}
		batch.Queue("UPDATE workload SET pending=pending+1 WHERE singleton AND pending<$1", s.Runtime.Pending).
			Exec(expectOne(ErrCapacity))
		return tx.SendBatch(ctx, &batch).Close()
	})
	if ticket.Refusal != "" {
		if err != nil {
			return Ticket{}, err
		}
		return ticket, ErrNoRoute
	}
	return ticket, err
}

// Both authorities use the same deadline and admission transaction. The
// local wallet path never runs for a caller resolved by the account service.
func (i Intent) reserve(ctx context.Context, tx pgx.Tx, b *pgx.Batch, siteID string, t Ticket, bound int64, expires time.Time) error {
	g, managed := i.Key.Account()
	if !managed {
		return ledger.Reserve(ctx, tx, i.Key.WalletID(), t.Request, bound, expires)
	}
	r := account.Reservation{Site: siteID, Grant: g, Request: t.Request, Model: t.Model.ID,
		Call: t.Model.Retail.Call != nil, Expires: expires}
	if t.Model.Retail.Image != nil {
		v := i.Route.Request.Image
		if v == nil || t.imageWidth != v.Width || t.imageHeight != v.Height || t.Limit != 1 {
			return account.ErrContract
		}
		r.Width, r.Height = t.imageWidth, t.imageHeight
	} else if !r.Call {
		r.Input, r.Output, r.CacheWrite = t.Model.MaxInput, t.Limit, t.Model.Retail.CacheWrite != nil
	}
	quote, err := account.Reserve(ctx, tx, r)
	if err != nil {
		return err
	}
	b.Queue(`UPDATE requests SET account_quote=$2,retail_max=$3 WHERE id=$1 AND state='planned'`,
		t.Request, quote, quote.Ceiling).Exec(expectOne(ErrLost))
	return nil
}

type selection struct {
	parent   *continuation
	affinity session
	facts    policy.Facts
	decision policy.Decision
}

func (s Store) choose(ctx context.Context, tx pgx.Tx, i Intent, m site.Model, head site.Release) (selection, error) {
	a, err := affinity(ctx, tx, i, head)
	if err != nil {
		return selection{}, err
	}
	blocked, err := s.Runtime.Suspended(ctx, tx, head.Generation)
	if err != nil {
		return selection{}, err
	}
	facts, err := s.Runtime.RunFacts(ctx, tx, i.Key, m, i.Input, a.target, blocked)
	if err != nil {
		return selection{}, err
	}
	parent, err := s.pinContinuation(ctx, tx, head, i, m, &facts)
	if err != nil {
		return selection{}, err
	}
	plan, err := s.Runtime.ResolvePolicy(ctx, tx, head.Generation, head.Bindings[i.Key.Template()])
	if err != nil {
		return selection{}, err
	}
	facts.TrialGeneration = i.TrialGeneration
	d, err := plan.Decide(facts)
	if err != nil {
		return selection{}, err
	}
	if d.First == "" {
		return selection{}, ErrNoRoute
	}
	return selection{parent: parent, affinity: a, facts: facts, decision: d}, nil
}

func (i Intent) authorizedUntil() *time.Time {
	if i.Deadline.IsZero() {
		return nil
	}
	return &i.Deadline
}

// Batch the trip, keeping the lock and reads in separate statements. Under
// READ COMMITTED each read must see commits made while waiting for the lock.
func (i Intent) bindScope(ctx context.Context, tx pgx.Tx, scope, meaning, model string) (string, error) {
	var batch pgx.Batch
	batch.Queue(lockScopeSQL, scope)
	var canceled, found bool
	if i.Key.Mode == site.Delegated {
		batch.Queue("SELECT EXISTS(SELECT 1 FROM delegation_cancellations WHERE scope=$1)", scope).
			QueryRow(func(row pgx.Row) error { return row.Scan(&canceled) })
	}
	var id, previous, boundModel string
	batch.Queue("SELECT id,meaning,model FROM requests WHERE scope=$1", scope).QueryRow(func(row pgx.Row) error {
		err := row.Scan(&id, &previous, &boundModel)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err
	})
	// Any replay, cancellation or later admission error rolls back this binding.
	reserved := i.RefusalReceipt == ""
	if !reserved {
		batch.Queue(bindReceiptSQL, scope, i.Key.ID, i.RefusalReceipt).Exec(func(tag pgconn.CommandTag) error {
			reserved = tag.RowsAffected() == 1
			return nil
		})
	}
	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return "", err
	}
	if canceled {
		return "", ErrCanceled
	}
	if !found && !reserved {
		return "", ErrConflict
	}
	if !found {
		return "", nil
	}
	// A later release may bind the same public name to another catalog ID.
	if previous != meaning || boundModel != model {
		return "", ErrConflict
	}
	return id, ErrReplay
}

func expectOne(missed error) func(pgconn.CommandTag) error {
	return func(tag pgconn.CommandTag) error {
		if tag.RowsAffected() != 1 {
			return missed
		}
		return nil
	}
}

func (s Store) queueAttempt(batch *pgx.Batch, t Ticket, f policy.Facts, n int) error {
	for _, c := range f.Candidates {
		if c.ID == t.Target && c.Excluded == "" {
			batch.Queue(`INSERT INTO attempts (id,request_id,number,target,state,max_cost,rates)
    VALUES ($1,$2,$3,$4,'planned',$5,$6)`, t.Attempt, t.Request, n, t.Target, c.Cost, s.Runtime.Targets[t.Target].Cost).Exec(expectOne(ErrLost))
			return nil
		}
	}
	return ErrNoRoute
}
