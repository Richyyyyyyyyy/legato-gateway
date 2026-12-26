-- Only opaque scope digests are kept. A cancel can precede admission.
CREATE TABLE delegation_cancellations (
  scope text PRIMARY KEY,
  key_id text NOT NULL,
  requested_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- The external authority confirms its own delivery and financial decision.
-- These rows cannot write wallets or change the local delivery evidence.
CREATE TABLE delegation_receipts (
  request_id text PRIMARY KEY REFERENCES requests(id),
  key_id text NOT NULL,
  receipt_id text NOT NULL,
  delivery text NOT NULL CHECK (delivery IN ('written','interrupted','unknown')),
  settlement text NOT NULL CHECK (settlement IN ('captured','waived','unknown')),
  recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  CHECK (settlement <> 'captured' OR delivery='written'),
  UNIQUE(key_id,receipt_id)
);
