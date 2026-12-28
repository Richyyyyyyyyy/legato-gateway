-- Persist route ownership across removals and later approvals. Earlier
-- releases stored only fingerprints, so they cannot supply a backfill.
CREATE TABLE ingress_paths (
  path text PRIMARY KEY,
  canonical_path text NOT NULL,
  protocol text NOT NULL
);
