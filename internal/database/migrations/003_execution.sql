CREATE TABLE requests (
  id text PRIMARY KEY,
  scope text NOT NULL UNIQUE,
  meaning text NOT NULL,
  key_id text NOT NULL,
  mode text NOT NULL CHECK (mode IN ('standalone','delegated')),
  model text NOT NULL,
  revision bigint NOT NULL REFERENCES releases(revision),
  generation bigint NOT NULL,
  facts jsonb NOT NULL,
  decision jsonb NOT NULL,
  session_hash text NOT NULL,
  session_version bigint NOT NULL DEFAULT 0,
  current_id text NOT NULL,
  version integer NOT NULL DEFAULT 1 CHECK (version > 0),
  state text NOT NULL CHECK (state IN ('planned','sent','declined','succeeded','unknown','canceled')),
  output_started boolean NOT NULL DEFAULT false,
  delivery text NOT NULL DEFAULT 'none'
    CHECK (delivery IN ('none','pending','written','interrupted','unknown')),
  settlement text NOT NULL DEFAULT 'open'
    CHECK (settlement IN ('open','captured','released','delegated')),
  retail_max bigint NOT NULL CHECK (retail_max >= 0),
  retail_rates jsonb NOT NULL,
  charge bigint CHECK (charge BETWEEN 0 AND retail_max),
  posted bigint CHECK (posted BETWEEN 0 AND retail_max),
  deadline timestamptz NOT NULL,
  expires_at timestamptz NOT NULL CHECK (expires_at > deadline),
  due_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  CHECK ((settlement = 'open') = (due_at IS NOT NULL)),
  CHECK (mode <> 'delegated' OR (posted IS NULL AND charge IS NULL AND retail_max = 0)),
  CHECK (delivery NOT IN ('pending','written') OR state = 'succeeded'),
  CHECK (settlement <> 'captured' OR (state = 'succeeded' AND delivery = 'written' AND charge = posted AND posted IS NOT NULL))
);
CREATE INDEX work_due ON requests(due_at) WHERE due_at IS NOT NULL;
CREATE INDEX key_inflight ON requests(key_id) WHERE state IN ('planned','sent') OR delivery = 'pending';

CREATE TABLE attempts (
  id text PRIMARY KEY,
  request_id text NOT NULL REFERENCES requests(id),
  number smallint NOT NULL CHECK (number IN (1,2)),
  target text NOT NULL,
  state text NOT NULL CHECK (state IN ('planned','sent','declined','succeeded','unknown','canceled')),
  max_cost bigint NOT NULL CHECK (max_cost >= 0),
  rates jsonb NOT NULL,
  reason text NOT NULL DEFAULT '',
  status integer,
  evidence jsonb,
  body_digest text,
  sent_at timestamptz,
  finished_at timestamptz,
  UNIQUE(request_id,number),
  UNIQUE(request_id,id),
  CHECK ((state IN ('planned','sent')) = (finished_at IS NULL)),
  CHECK ((state IN ('planned','canceled')) = (sent_at IS NULL))
);
CREATE UNIQUE INDEX one_active_attempt ON attempts(request_id) WHERE state IN ('planned','sent');
CREATE INDEX target_inflight ON attempts(target) WHERE state = 'sent';
ALTER TABLE requests ADD CONSTRAINT current_attempt
  FOREIGN KEY (id,current_id) REFERENCES attempts(request_id,id) DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE sessions (
  hash text PRIMARY KEY,
  target text NOT NULL,
  version bigint NOT NULL,
  expires_at timestamptz NOT NULL
);
CREATE INDEX session_expiry ON sessions(expires_at);

-- A bounded outstanding-work count, including receipts awaiting review.
CREATE TABLE workload (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  pending integer NOT NULL CHECK (pending >= 0)
);
INSERT INTO workload(pending) VALUES (0);
