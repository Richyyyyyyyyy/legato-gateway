-- Keep the 015 authority and all existing quotes. A reader that knows
-- only 016 must stop before it can interpret an image as free tokens.
ALTER TABLE requests DROP CONSTRAINT account_quote_unit,
 ADD CONSTRAINT account_quote_unit CHECK (
 account_quote IS NULL OR CASE facts->>'unit'
 WHEN 'image' THEN (
  account_quote @> '{"authority":"postgres-v1-image","unit":"image"}'::jsonb
  AND jsonb_typeof(account_quote->'width')='string'
  AND jsonb_typeof(account_quote->'height')='string'
  AND account_quote->>'width' ~ '^[1-9][0-9]{0,3}$'
  AND account_quote->>'height' ~ '^[1-9][0-9]{0,3}$'
  AND (account_quote->>'width')::integer <= 2048
  AND (account_quote->>'height')::integer <= 2048
  AND account_quote->>'ceiling'=retail_max::text
 ) IS TRUE
 WHEN 'call' THEN account_quote @> '{"authority":"postgres-v1-call","unit":"call"}'::jsonb
   AND NOT (account_quote ?| ARRAY['width','height'])
 ELSE account_quote @> '{"authority":"postgres-v1"}'::jsonb
   AND NOT (account_quote ?| ARRAY['unit','width','height'])
 END
);

-- The initial hold attaches the quote to a planned request exactly once.
CREATE FUNCTION keep_account_quote() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'account quote already fixed';
END $$;
CREATE TRIGGER keep_account_quote BEFORE UPDATE OF account_quote ON requests
 FOR EACH ROW WHEN (OLD.account_quote IS NOT NULL AND NEW.account_quote IS DISTINCT FROM OLD.account_quote)
 EXECUTE FUNCTION keep_account_quote();

CREATE INDEX open_image_quotes ON requests(id)
 WHERE settlement='open' AND account_quote->>'unit'='image';

-- Keep connector suspension mapping complete. These targets have no
-- discovery label and cannot appear in account_catalog_v1.
ALTER TABLE catalog_targets DROP CONSTRAINT catalog_targets_unit_check,
 ADD CONSTRAINT catalog_targets_unit_check CHECK (
  unit IN ('tokens','call') OR (unit='image' AND label='' AND NOT cache_write)
 );
