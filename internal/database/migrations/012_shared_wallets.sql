-- A Key that ever existed without a shared wallet cannot be reassigned
-- by removing it for a release. No credits or reservations move here.
CREATE TABLE key_wallets (
  key_id text PRIMARY KEY,
  shared_wallet text REFERENCES wallets(id)
);
CREATE INDEX wallet_members ON key_wallets(shared_wallet,key_id)
  WHERE shared_wallet IS NOT NULL;

INSERT INTO key_wallets(key_id)
  SELECT id FROM wallets
  UNION SELECT jsonb_object_keys(bindings) FROM releases WHERE revision=generation;
