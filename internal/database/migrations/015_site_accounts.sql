-- One database, one retail authority. Do not reinterpret an established
-- test wallet as currency or a missing deployment as an empty account.
CREATE TABLE account_contract (
  singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
  authority text NOT NULL CHECK (authority IN ('builtin','postgres-v1'))
);
INSERT INTO account_contract(authority)
  SELECT 'builtin' WHERE EXISTS(SELECT 1 FROM releases);

ALTER TABLE requests ADD COLUMN account_quote jsonb,
  ADD CHECK (account_quote IS NULL OR (mode='standalone' AND jsonb_typeof(account_quote)='object'));
