-- A final supplier charge may exceed a permit. Record the full liability
-- before returning a warning. A grant change never clears the stop.
ALTER TABLE procurement DROP CONSTRAINT procurement_check;
ALTER TABLE procurement
  ALTER COLUMN confirmed TYPE numeric(38,0),
  ADD COLUMN stopped_at timestamptz,
  ADD COLUMN stopped_permits bigint,
  ADD COLUMN excess numeric(38,0) NOT NULL DEFAULT 0 CHECK (excess >= 0),
  -- Also reject a previous writer that still increments permits without
  -- knowing about the stop. In-flight settlements can continue.
  ADD CONSTRAINT purchasing_fence CHECK (
    (stopped_at IS NULL AND stopped_permits IS NULL AND pending + confirmed <= ceiling AND excess = 0)
    OR (stopped_at IS NOT NULL AND stopped_permits IS NOT NULL AND stopped_permits = permits)
  );

-- One final statement per attempt. Keep the original metered amount (or
-- absence of evidence) and the time at which it was known independently.
ALTER TABLE obligations DROP CONSTRAINT obligations_check;
ALTER TABLE obligations
  ADD COLUMN prior_cost bigint CHECK (prior_cost BETWEEN 0 AND maximum),
  ADD COLUMN statement_ref text UNIQUE CHECK (statement_ref ~ '^[0-9a-f]{64}$'),
  ADD COLUMN statement_at timestamptz,
  ADD CONSTRAINT supplier_cost CHECK (
    (statement_ref IS NULL AND statement_at IS NULL AND prior_cost IS NULL AND
     (cost IS NULL OR cost BETWEEN 0 AND maximum))
    OR (statement_ref IS NOT NULL AND statement_at IS NOT NULL AND cost IS NOT NULL AND cost >= 0)
  );
