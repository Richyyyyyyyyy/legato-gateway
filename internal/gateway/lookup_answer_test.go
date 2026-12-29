package gateway_test

import (
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
)

func TestLookupAnswerRepublish(t *testing.T) {
	r, hits := queryRig(t, "context-query.json", commandBody, commandReply)
	previous := r.config
	projected := queryConfig(t, "answer.json")
	projected.Targets[0].Endpoint.Origin = previous.Targets[0].Endpoint.Origin
	var receipts []journal.Receipt
	for revision := int64(1); revision <= 4; revision++ {
		answer := revision%2 == 0
		if revision > 1 {
			cfg := previous
			if answer {
				cfg = projected
			}
			r.replaceCatalog(t, cfg, revision-1)
		}
		id := fmt.Sprintf("query-%d", revision)
		request := namedRequest(commandPath, commandBody)
		request.Header.Set("Idempotency-Key", id)
		w := r.run(t, request, 200)
		if strings.Contains(w.Body.String(), `"usage"`) == answer || !strings.Contains(w.Body.String(), `"output":"oak"`) {
			t.Fatal("wrong answer shape at revision", revision)
		}
		if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
			t.Fatal("reconcile", err)
		}
		rec := r.receipt(t, w)
		if rec.Revision != revision || rec.Generation != revision || len(rec.Attempts) != 1 || rec.Settlement != "captured" || rec.Posted == nil || *rec.Posted != 7 {
			t.Fatal("wrong receipt at revision", revision)
		}
		checkProcurement(t, rec)
		receipts = append(receipts, rec)
		checkQueryReceipts(t, r, receipts)
		if int64(hits.Load()) != revision {
			t.Fatal("repeated purchase")
		}
		t.Logf("revision %d projected=%t receipts=%d purchases=%d", revision, answer, len(receipts), hits.Load())
	}
}

func checkQueryReceipts(t *testing.T, r *rig, receipts []journal.Receipt) {
	t.Helper()
	for _, prior := range receipts {
		retry := namedRequest("/catalog-query", commandBody)
		retry.Header.Set("Idempotency-Key", fmt.Sprintf("query-%d", prior.Revision))
		if r.run(t, retry, 409).Header().Get(gateway.HeaderID) != prior.Request {
			t.Fatal("lost original receipt", prior.Revision)
		}
		readback, err := r.store.Trace(t.Context(), prior.Request)
		if err != nil || !reflect.DeepEqual(prior, readback) {
			t.Fatal("changed receipt", prior.Revision, err)
		}
	}
}

func TestLookupAnswerAndReceipt(t *testing.T) {
	r, hits := queryRig(t, "answer.json", commandBody, commandReply)
	w := &lookupWitness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r}
	r.handler.ServeHTTP(w, namedRequest(commandPath, commandBody))
	const want = `{"output":"oak","results":[{"type":"text_result","ref_id":"ref1","url":"https://example.invalid/oak"}]}`
	if !w.checked || w.Code != 200 || w.Body.String() != want {
		t.Fatal("wrong public answer")
	}
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal("reconcile", err)
	}
	rec := r.receipt(t, w.ResponseRecorder)
	if rec.Settlement != "captured" || rec.Posted == nil || *rec.Posted != 7 || len(rec.Attempts) != 1 {
		t.Fatal("wrong customer charge")
	}
	checkCallPreview(t, r, rec)
	if r.run(t, namedRequest("/catalog-query", commandBody), 409).Header().Get(gateway.HeaderID) != rec.Request || hits.Load() != 1 {
		t.Fatal("lost receipt or repeated purchase")
	}
}

func TestLookupAnswerFailedWrite(t *testing.T) {
	r, hits := queryRig(t, "answer.json", commandBody, commandReply)
	w := &lookupWitness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, fail: true}
	r.handler.ServeHTTP(w, namedRequest(commandPath, commandBody))
	rec := r.receipt(t, w.ResponseRecorder)
	if !w.checked || hits.Load() != 1 || rec.Delivery != "interrupted" || rec.Posted != nil || len(rec.Attempts) != 1 {
		t.Fatal("unexpected interrupted delivery")
	}
	checkProcurement(t, rec)
}

func TestLookupAnswerRefusesUnverifiedReplies(t *testing.T) {
	for name, edit := range map[string][2]string{
		"missing":         {`,"usage":{"requests":1}`, ""},
		"multiple":        {`"requests":1`, `"requests":2`},
		"incomplete":      {`"complete"`, `"incomplete"`},
		"unexpected":      {`"status":`, `"private":"opaque","status":`},
		"extra usage":     {`"requests":1`, `"requests":1,"private":"opaque"`},
		"extra reference": {`"type":`, `"private":"opaque","type":`},
	} {
		t.Run(name, func(t *testing.T) {
			reply := strings.Replace(commandReply, edit[0], edit[1], 1)
			r, hits := queryRig(t, "answer.json", commandBody, reply)
			w := r.run(t, namedRequest(commandPath, commandBody), 502)
			if strings.Contains(w.Body.String(), "opaque") || strings.Contains(w.Body.String(), "oak") {
				t.Fatal("leaked reply")
			}
			r.run(t, namedRequest("/catalog-query", commandBody), 409)
			checkNoCapture(t, r, w, hits.Load(), "none")
		})
	}
}
