-- Add only the two optional routines. The original permit must find both
-- kinds of reservation in the same synthetic test table.
ALTER TABLE legato_account_v1.test_holds ADD COLUMN calls bigint;

CREATE FUNCTION legato_account_v1.reserve_call(text,text,text,text,text,text,timestamptz)
RETURNS TABLE(ceiling_atoms bigint,currency text,epoch bigint,revision bigint) LANGUAGE plpgsql AS $$
BEGIN
 IF $1<>'lab' OR $5<>'lookup' OR NOT EXISTS (
    SELECT FROM legato_account_v1.people p WHERE p.id=$2 AND p.template=$3 AND p.stamp=$4
    AND $5=ANY(p.models) AND p.allowed FOR SHARE)
 THEN RAISE EXCEPTION 'invalid scope' USING ERRCODE='P5104'; END IF;
 INSERT INTO legato_account_v1.test_holds(id,principal,stamp,ceiling,expires)
 VALUES($6,$2,$4,37,$7);
 RETURN QUERY SELECT 37::bigint,'USD'::text,4::bigint,8::bigint;
END $$;

CREATE FUNCTION legato_account_v1.settle_call(text,boolean,bigint)
RETURNS TABLE(captured boolean,posted_atoms bigint) LANGUAGE plpgsql AS $$
BEGIN
 SELECT $2 AND expires>clock_timestamp() INTO STRICT captured
 FROM legato_account_v1.test_holds WHERE id=$1 AND final_amount IS NULL
   AND NOT fail_close AND ceiling=37 AND $3=$2::int AND (NOT $2 OR permits=1) FOR UPDATE;
 UPDATE legato_account_v1.test_holds SET final_amount=CASE WHEN captured THEN ceiling ELSE 0 END,
   capture=captured,calls=$3 WHERE id=$1 RETURNING final_amount INTO STRICT posted_atoms;
 RETURN NEXT;
END $$;
