-- One cumulative purchasing pool per database. A calendar boundary never
-- resets outstanding exposure. An explicit approval can change the limits,
-- but cannot change the unit of existing commitments or refill used permits.
ALTER TABLE procurement
  ADD COLUMN pool text NOT NULL DEFAULT 'default',
  ADD COLUMN currency text NOT NULL DEFAULT 'TEST',
  ADD COLUMN unit_scale smallint NOT NULL DEFAULT 0 CHECK (unit_scale BETWEEN 0 AND 12),
  ADD COLUMN attempt_limit bigint NOT NULL DEFAULT 0 CHECK (attempt_limit >= 0),
  ADD COLUMN permits bigint NOT NULL DEFAULT 0 CHECK (permits >= 0),
  ADD CONSTRAINT procurement_count CHECK (attempt_limit = 0 OR permits <= attempt_limit);
UPDATE procurement SET permits=(SELECT count(*) FROM obligations);

-- Older releases did not retain the historical ceiling. Preserve that
-- distinction instead of projecting today's approval onto legacy permits.
ALTER TABLE obligations
  ADD COLUMN pool text NOT NULL DEFAULT 'default',
  ADD COLUMN currency text NOT NULL DEFAULT 'TEST',
  ADD COLUMN unit_scale smallint NOT NULL DEFAULT 0,
  ADD COLUMN approved_ceiling bigint CHECK (approved_ceiling >= maximum),
  ADD COLUMN approved_attempt_limit bigint CHECK (approved_attempt_limit >= 0),
  ADD COLUMN period_start date GENERATED ALWAYS AS
    (date_trunc('month', created_at AT TIME ZONE 'UTC')::date) STORED,
  ADD CONSTRAINT obligation_limits CHECK ((approved_ceiling IS NULL) = (approved_attempt_limit IS NULL));
ALTER TABLE obligations
  ALTER COLUMN pool DROP DEFAULT,
  ALTER COLUMN currency DROP DEFAULT,
  ALTER COLUMN unit_scale DROP DEFAULT;
