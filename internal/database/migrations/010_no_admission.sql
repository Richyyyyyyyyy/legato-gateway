-- An opted-in ingress reserves its receipt before dispatch. Clients without
-- that header keep the original first-confirmation behavior. Both use the
-- same per-service namespace, including receipts from before this migration.
CREATE TABLE delegation_receipt_bindings (
    scope text PRIMARY KEY,
    key_id text NOT NULL,
    receipt_id text NOT NULL,
    UNIQUE (key_id, receipt_id)
);

INSERT INTO delegation_receipt_bindings(scope, key_id, receipt_id)
    SELECT r.scope, d.key_id, d.receipt_id
    FROM delegation_receipts d JOIN requests r ON r.id = d.request_id;

-- A refusal requires both a receipt binding and the permanent cancellation
-- fence used by admission. No artificial request or attempt is created.
CREATE TABLE delegation_refusals (
    scope text PRIMARY KEY REFERENCES delegation_cancellations(scope)
        REFERENCES delegation_receipt_bindings(scope),
    generation bigint NOT NULL,
    meaning text NOT NULL,
    proof_digest text NOT NULL UNIQUE,
    recorded_at timestamptz
);
