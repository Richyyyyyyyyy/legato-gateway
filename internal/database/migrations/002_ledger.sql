-- All values are integer test credits. Retail and procurement are independent.
CREATE TABLE wallets (
  id text PRIMARY KEY,
  opening bigint NOT NULL CHECK (opening >= 0),
  available bigint NOT NULL CHECK (available >= 0),
  held bigint NOT NULL DEFAULT 0 CHECK (held >= 0),
  spent bigint NOT NULL DEFAULT 0 CHECK (spent >= 0),
  CHECK (available + held + spent = opening)
);

CREATE TABLE reservations (
  request_id text PRIMARY KEY,
  wallet text NOT NULL REFERENCES wallets(id),
  amount bigint NOT NULL CHECK (amount >= 0),
  expires_at timestamptz NOT NULL,
  captured bigint CHECK (captured BETWEEN 0 AND amount),
  closed_at timestamptz,
  CHECK ((captured IS NULL) = (closed_at IS NULL))
);

CREATE TABLE entries (
  request_id text NOT NULL REFERENCES reservations(request_id),
  event text NOT NULL CHECK (event IN ('reserve','close')),
  available bigint NOT NULL,
  held bigint NOT NULL,
  spent bigint NOT NULL CHECK (spent >= 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (request_id, event),
  CHECK (available + held + spent = 0)
);

CREATE TABLE procurement (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  ceiling bigint NOT NULL CHECK (ceiling >= 0),
  pending bigint NOT NULL DEFAULT 0 CHECK (pending >= 0),
  confirmed bigint NOT NULL DEFAULT 0 CHECK (confirmed >= 0),
  CHECK (pending + confirmed <= ceiling)
);

CREATE TABLE obligations (
  attempt_id text PRIMARY KEY,
  maximum bigint NOT NULL CHECK (maximum >= 0),
  cost bigint CHECK (cost BETWEEN 0 AND maximum),
  created_at timestamptz NOT NULL DEFAULT now(),
  closed_at timestamptz,
  CHECK ((cost IS NULL) = (closed_at IS NULL))
);

-- Read-only integration surface for the operator's execution trace.
CREATE VIEW procurement_receipts AS SELECT attempt_id, cost FROM obligations;
