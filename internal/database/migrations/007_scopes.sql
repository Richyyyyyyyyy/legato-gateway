-- Immutable releases retain both explicit overrides and materialized bindings.
-- Legacy releases only recorded effective values. Preserve a manual selection
-- even if the last bind selected the original policy again.
ALTER TABLE releases ADD COLUMN scopes jsonb NOT NULL DEFAULT '{}';
WITH touched AS (
  SELECT DISTINCT entry.key
  FROM active_release a JOIN releases h USING (revision)
  JOIN releases initial ON initial.revision=h.generation
  JOIN releases old ON old.generation=h.generation
  CROSS JOIN LATERAL jsonb_each_text(old.bindings) entry
  WHERE entry.value IS DISTINCT FROM initial.bindings->>entry.key
)
UPDATE releases r SET scopes=jsonb_build_object('keys',
  (SELECT jsonb_object_agg(key, r.bindings->>key) FROM touched))
WHERE revision=(SELECT revision FROM active_release) AND EXISTS(SELECT 1 FROM touched);

CREATE TABLE approved_policies (
  generation bigint NOT NULL REFERENCES releases(revision),
  id text NOT NULL,
  revision bigint NOT NULL UNIQUE REFERENCES releases(revision) DEFERRABLE INITIALLY DEFERRED,
  name text NOT NULL,
  document jsonb NOT NULL,
  PRIMARY KEY (generation,id)
);

CREATE TABLE scope_publications (
  revision bigint PRIMARY KEY REFERENCES releases(revision) DEFERRABLE INITIALLY DEFERRED,
  generation bigint NOT NULL REFERENCES releases(revision),
  scope jsonb NOT NULL,
  policy text NOT NULL,
  actor text NOT NULL,
  reason text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  changed integer NOT NULL CHECK (changed>=0),
  rollback_revision bigint REFERENCES scope_publications(revision)
);

ALTER TABLE control_operations DROP CONSTRAINT control_operations_kind_check;
ALTER TABLE control_operations ADD CHECK (kind IN ('draft','bind','approve','publish','rollback'));
