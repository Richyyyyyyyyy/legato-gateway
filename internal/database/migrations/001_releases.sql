-- A policy rebind advances the revision but keeps the same grant generation.
-- Replacing local resources advances both. Only digests and logical IDs live here.
CREATE TABLE releases (
  revision bigint PRIMARY KEY,
  site text NOT NULL,
  generation bigint NOT NULL CHECK (generation > 0 AND generation <= revision),
  fingerprint text NOT NULL,
  bindings jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE active_release (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  revision bigint NOT NULL REFERENCES releases(revision)
);

CREATE TABLE artifacts (
  kind text NOT NULL,
  name text NOT NULL,
  version text NOT NULL,
  digest text NOT NULL,
  PRIMARY KEY (kind, name, version)
);

CREATE TABLE suspended_targets (
  generation bigint NOT NULL,
  target text NOT NULL,
  reason text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (generation, target)
);
