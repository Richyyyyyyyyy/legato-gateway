-- A reference is observed on one validated terminal response. Delivery
-- and settlement remain separate facts on the original request.
CREATE TABLE response_references (
  attempt_id text PRIMARY KEY REFERENCES attempts(id),
  output_limit bigint NOT NULL CHECK (output_limit BETWEEN 1 AND 100000000),
  digest bytea NOT NULL CHECK (octet_length(digest) = 32)
);
-- Preserve collisions. A second occurrence invalidates a lookup for
-- either receipt without canceling or transferring a completed purchase.
CREATE INDEX response_reference_lookup ON response_references(digest, attempt_id);
