-- Management writes and their replies are committed with the guarded change.
-- The operation ID is private to one management identity across generations.
CREATE TABLE control_operations (
  site text NOT NULL,
  audience text NOT NULL CHECK (audience IN ('admin','user')),
  subject text NOT NULL,
  operation_id text NOT NULL,
  generation bigint NOT NULL CHECK (generation > 0),
  revision bigint NOT NULL REFERENCES releases(revision) DEFERRABLE INITIALLY DEFERRED,
  kind text NOT NULL CHECK (kind IN ('bind','draft')),
  digest text NOT NULL,
  result jsonb NOT NULL,
  key_id text,
  previous_policy text,
  reason text,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (site, audience, subject, operation_id),
  CHECK (kind <> 'bind' OR (key_id IS NOT NULL AND previous_policy IS NOT NULL AND reason IS NOT NULL))
);
CREATE UNIQUE INDEX control_binding_revision ON control_operations(site, revision) WHERE kind='bind';

CREATE TABLE control_drafts (
  site text NOT NULL,
  generation bigint NOT NULL CHECK (generation > 0),
  id text NOT NULL,
  version bigint NOT NULL CHECK (version > 0),
  base_revision bigint NOT NULL REFERENCES releases(revision),
  policy jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (site, generation, id)
);

-- Time and ID form the immutable continuation position for a request page.
CREATE INDEX request_timeline ON requests(generation, created_at DESC, id DESC);
CREATE INDEX key_timeline ON requests(generation, key_id, created_at DESC, id DESC);
