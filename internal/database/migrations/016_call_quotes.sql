-- A reader predating call quotes would interpret one call as zero tokens.
-- Fence old binaries via migration history and pin the quote discriminator
-- checked by previously started reconcilers. Built-in wallets have no quote.
ALTER TABLE requests ADD CONSTRAINT account_quote_unit CHECK (
 account_quote IS NULL OR CASE WHEN facts->>'unit'='call'
 THEN account_quote @> '{"authority":"postgres-v1-call","unit":"call"}'::jsonb
 ELSE account_quote @> '{"authority":"postgres-v1"}'::jsonb AND NOT (account_quote ? 'unit')
 END
);

-- Removing a route cannot discard the original settlement obligation.
CREATE INDEX open_call_quotes ON requests(id)
 WHERE settlement='open' AND account_quote->>'unit'='call';
