package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

// A call lives on one handler goroutine. The only transition back to send
// requires a new durable ticket, never an HTTP transport retry.
type call struct {
	store     journal.Store
	grants    *grantWaiters
	ctx       context.Context
	w         http.ResponseWriter
	ticket    journal.Ticket
	input     protocol.Input
	route     protocol.Protocol
	delegated bool
	started   bool
}

func (c *call) run() {
	for {
		next := c.attempt()
		if next == nil {
			return
		}
		c.ticket = *next
	}
}

func (c *call) attempt() *journal.Ticket {
	dest := c.store.Runtime.Targets[c.ticket.Target]
	body, err := dest.Spec.Build(c.route.Request, c.input, dest.Native)
	if err == nil {
		var issued journal.Ticket
		issued, err = c.store.Permit(c.ctx, c.ticket, contract.Digest(body))
		if err == nil {
			c.ticket = issued
		}
	}
	if err != nil {
		ctx, cancel := c.finish()
		defer cancel()
		c.note("cancel", c.store.Cancel(ctx, c.ticket))
		respondError(c.w, err)
		return nil
	}
	if !c.confirmDispatch() {
		return nil
	}
	if c.delegated {
		allowed, checkErr := c.store.RecheckDispatch(c.ctx, c.ticket)
		if checkErr != nil {
			c.unknown("send_interrupted", 0, false)
			return nil
		}
		if !allowed {
			failure(c.w, http.StatusServiceUnavailable, "dispatch_withheld")
			return nil
		}
	}
	if !c.authorized() {
		c.unknown("authorization_ended", 0, false)
		return nil
	}
	response, err := dest.Sender.Send(c.ctx, body, c.input.Streaming, c.ticket.OutboundSession(),
		c.ticket.Attempt, c.ticket.WriteDeadline(c.store.Runtime.ApprovalExpiry()))
	if err != nil {
		c.unknown("transport", 0, false)
		return nil
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return c.refusal(response)
	}
	x := c.route.Exchange(dest.Spec, c.input, dest.Native)
	result, err := c.read(x, response)
	if err != nil {
		c.readFailure(err, response.StatusCode)
		return nil
	}
	c.complete(result)
	return nil
}

func (c *call) readFailure(err error, status int) {
	var stop *protocol.Interruption
	if errors.As(err, &stop) {
		if c.ticket.WithinQuote(stop.Units) {
			c.unknown(stop.Error(), status, false)
			return
		}
		err = protocol.ErrInvalid
	}
	if errors.Is(err, protocol.ErrInvalid) || errors.Is(err, protocol.ErrIncomplete) || errors.Is(err, contract.ErrLimit) {
		c.unknown("invalid_upstream_response", status, true)
		return
	}
	c.unknown("interrupted", status, false)
}

// The original ingress rechecks the frozen intent after local capacity and
// procurement waits. No database transaction spans the network exchange.
func (c *call) confirmDispatch() bool {
	challenge, required := c.ticket.DispatchChallenge()
	if !required {
		return true
	}
	if approved, ok := c.grants.await(c.ctx, c.w, challenge); ok {
		c.ticket = approved
		return true
	}
	ctx, cancel := c.finish()
	defer cancel()
	c.note("dispatch_withheld", c.store.WithholdDispatch(ctx, challenge))
	failure(c.w, http.StatusServiceUnavailable, "dispatch_withheld")
	return false
}

func (c *call) authorized() bool {
	return c.ctx.Err() == nil && c.ticket.WithinGrant() && c.store.Runtime.WithinWindow()
}

func (c *call) requestTrial(status int, body []byte) {
	if c.started || !c.authorized() {
		return
	}
	if challenge, ok := c.store.TrialChallenge(c.ticket, status, body); ok {
		if approved, ok := c.grants.await(c.ctx, c.w, challenge); ok {
			c.ticket = approved
		}
	}
}

func (c *call) refusal(res *http.Response) *journal.Ticket {
	if media(res.Header, "application/json") {
		b, err := contract.Read(res.Body, 64<<10)
		if err == nil {
			c.requestTrial(res.StatusCode, b)
			ctx, cancel := c.finish()
			defer cancel()
			next, err := c.store.Decline(ctx, c.ticket, res.StatusCode, b, c.ctx.Err() == nil)
			if err == nil {
				if next == nil {
					c.upstreamFailure(res, "upstream_declined")
				}
				return next
			}
			if !errors.Is(err, journal.ErrUnverified) {
				c.note("decline", err)
				failure(c.w, 503, "record_unavailable")
				return nil
			}
		}
	}
	ctx, cancel := c.finish()
	defer cancel()
	c.note("unknown", c.store.Unknown(ctx, c.ticket, "unverified_response", res.StatusCode, false))
	c.upstreamFailure(res, "upstream_unconfirmed")
	return nil
}

func (c *call) read(x protocol.Exchange, res *http.Response) (protocol.Result, error) {
	if c.input.Streaming {
		if !media(res.Header, "text/event-stream") {
			return protocol.Result{}, protocol.ErrInvalid
		}
		return x.Stream(res.Body, c.emit)
	}
	if !media(res.Header, "application/json") {
		return protocol.Result{}, protocol.ErrInvalid
	}
	raw, err := contract.Read(res.Body, protocol.MaxResponse)
	if err != nil {
		return protocol.Result{}, err
	}
	return x.Response(raw)
}

func (c *call) emit(frame []byte) error {
	if !c.started {
		if err := c.store.StartOutput(c.ctx, c.ticket); err != nil {
			return err
		}
	}
	return c.write(frame)
}

// complete is the only success exit, including for a one-frame stream.
func (c *call) complete(result protocol.Result) {
	ctx, cancel := c.finish()
	e, err := c.store.CompleteResult(ctx, c.ticket, http.StatusOK, result)
	cancel()
	if err != nil {
		c.note("terminal", err)
		c.interrupt("record_unavailable")
		return
	}
	written := false
	if c.delegated && e.State != meter.Verified {
		c.interrupt("unverified_usage")
	} else if c.ctx.Err() != nil {
		c.interrupt("delivery_timeout")
	} else if final := result.Final(e); final == nil {
		c.interrupt("unverified_usage")
	} else {
		written = c.write(final) == nil
		if !written && !c.started {
			failure(c.w, http.StatusServiceUnavailable, "delivery_failed")
		}
	}
	ctx, cancel = c.finish()
	defer cancel()
	c.note("delivery", c.store.Delivered(ctx, c.ticket, written))
}

func (c *call) write(b []byte) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	ctrl := http.NewResponseController(c.w)
	deadline := time.Now().Add(10 * time.Second)
	if c.ticket.Deadline.Before(deadline) {
		deadline = c.ticket.Deadline
	}
	if err := ctrl.SetWriteDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if !c.started {
		c.started = true
		if c.input.Streaming {
			c.w.Header().Set("Content-Type", "text/event-stream")
			c.w.Header().Set("X-Accel-Buffering", "no")
		} else {
			c.w.Header().Set("Content-Type", "application/json")
			c.w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		}
		c.w.WriteHeader(http.StatusOK)
	}
	n, err := c.w.Write(b)
	if err != nil {
		return err
	}
	if n != len(b) {
		return io.ErrShortWrite
	}
	return ctrl.Flush()
}

func (c *call) unknown(reason string, status int, suspend bool) {
	ctx, cancel := c.finish()
	defer cancel()
	c.note("unknown", c.store.Unknown(ctx, c.ticket, reason, status, suspend))
	c.interrupt("upstream_unconfirmed")
}

func (c *call) interrupt(code string) {
	if c.started {
		if c.input.Streaming && c.ctx.Err() == nil {
			_ = c.write([]byte("event: error\ndata: {\"error\":{\"code\":\"stream_interrupted\"}}\n\n"))
		}
		return
	}
	failure(c.w, 502, code)
}

func (c *call) finish() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(c.ctx), 5*time.Second)
}

func (c *call) note(stage string, err error) {
	if err != nil {
		slog.Error("execution record pending recovery", "request_id", c.ticket.Request, "stage", stage)
	}
}
