-- Conformance fixture only. All credentials are synthesized by the test.
CREATE SCHEMA legato_account_v1;
CREATE TABLE legato_account_v1.people (
  id text PRIMARY KEY, digest bytea UNIQUE, template text, models text[],
  stamp text, allowed boolean NOT NULL DEFAULT true
);
CREATE TABLE legato_account_v1.test_holds (
  id text PRIMARY KEY, principal text, stamp text, ceiling bigint, expires timestamptz,
  permits integer NOT NULL DEFAULT 0, fail_close boolean NOT NULL DEFAULT false,
  final_amount bigint, capture boolean
);
CREATE FUNCTION legato_account_v1.identify(text,bytea)
RETURNS TABLE(id text, template text,models text[],stamp text) LANGUAGE sql AS $$
  SELECT p.id,p.template,p.models,p.stamp FROM legato_account_v1.people p
  WHERE $1='lab' AND digest=$2 AND p.allowed
$$;
CREATE FUNCTION legato_account_v1.reserve(text,text,text,text,text,text,bigint,bigint,boolean,timestamptz)
RETURNS TABLE(maximum bigint,currency text,epoch bigint,revision bigint) LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS(SELECT 1 FROM legato_account_v1.people p WHERE p.id=$2 AND p.template=$3 AND
    p.stamp=$4 AND $5=ANY(p.models) AND p.allowed FOR SHARE) THEN
    RAISE EXCEPTION 'scope changed' USING ERRCODE='P5104';
  END IF;
  IF $1<>'lab' OR $7<>6 OR $8<>4 OR $9 THEN RAISE EXCEPTION 'wrong units'; END IF;
  INSERT INTO legato_account_v1.test_holds VALUES($6,$2,$4,100,$10);
  RETURN QUERY SELECT 100::bigint,'USD'::text,4::bigint,7::bigint;
END $$;
CREATE FUNCTION legato_account_v1.permit(text) RETURNS timestamptz LANGUAGE plpgsql AS $$
DECLARE
  expiry timestamptz;
BEGIN
  PERFORM 1 FROM legato_account_v1.people p JOIN legato_account_v1.test_holds h
    ON p.id=h.principal AND p.stamp=h.stamp
    WHERE h.id=$1 AND p.allowed FOR SHARE OF p;
  IF NOT FOUND THEN RAISE EXCEPTION 'revoked' USING ERRCODE='P5104'; END IF;
  UPDATE legato_account_v1.test_holds SET permits=permits+1
    WHERE id=$1 AND final_amount IS NULL RETURNING expires INTO expiry;
  RETURN expiry;
END $$;
CREATE FUNCTION legato_account_v1.settle(text,boolean,bigint,bigint,bigint,bigint)
RETURNS TABLE(captured boolean,amount bigint) LANGUAGE plpgsql AS $$
BEGIN
  UPDATE legato_account_v1.test_holds SET
    final_amount=CASE WHEN $2 AND expires>clock_timestamp() THEN 2*$3+$4+$5+3*$6 ELSE 0 END,
    capture=$2 AND expires>clock_timestamp()
   WHERE id=$1 AND NOT fail_close AND final_amount IS NULL AND (NOT $2 OR permits>0)
   RETURNING capture,final_amount INTO STRICT captured,amount;
  RETURN NEXT;
END $$;
