-- A send permit fixes the capacity owner. A lost response is not evidence
-- that the upstream has stopped, even after the customer hold expires.
ALTER TABLE attempts
  ADD COLUMN capacity_pool text,
  ADD COLUMN termination_ref text,
  ADD COLUMN termination_observed timestamptz,
  ADD COLUMN termination_digest text,
  ADD COLUMN termination_actor name,
  ADD COLUMN termination_at timestamptz,
  ADD CHECK (num_nonnulls(termination_ref, termination_observed, termination_digest,
                         termination_actor, termination_at) IN (0,5)),
  ADD CHECK (termination_observed BETWEEN sent_at AND termination_at),
  ADD CHECK (termination_ref IS NULL OR state = 'unknown'),
  ADD CHECK (capacity_pool IS NULL OR sent_at IS NOT NULL);

CREATE UNIQUE INDEX unique_termination ON attempts(termination_ref)
  WHERE termination_ref IS NOT NULL;
CREATE UNIQUE INDEX unique_termination_digest ON attempts(termination_digest)
  WHERE termination_digest IS NOT NULL;
CREATE INDEX outstanding_capacity ON attempts(capacity_pool,target)
  WHERE state IN ('sent','unknown') AND termination_ref IS NULL;

CREATE VIEW occupied_slots AS
  SELECT id,target,capacity_pool,state FROM attempts
  WHERE state IN ('sent','unknown') AND termination_ref IS NULL;
