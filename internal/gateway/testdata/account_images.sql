-- The synthetic fixture exercises SQL argument ordering, identity, exact
-- geometry and closure. The real account implementation owns the ledger.
ALTER TABLE legato_account_v1.test_holds ADD COLUMN width bigint, ADD COLUMN height bigint;
CREATE FUNCTION legato_account_v1.reserve_image(text,text,text,text,text,text,bigint,bigint,timestamptz)
RETURNS TABLE(ceiling_atoms bigint,currency text,epoch bigint,revision bigint) LANGUAGE plpgsql AS $$
BEGIN
 IF $1<>'lab' OR $5<>'draw' OR ($7,$8)<>(1536,1024) OR NOT EXISTS (
   SELECT FROM legato_account_v1.people p WHERE p.id=$2 AND p.template=$3 AND p.stamp=$4
   AND $5=ANY(p.models) AND p.allowed FOR SHARE)
 THEN RAISE EXCEPTION 'invalid scope' USING ERRCODE='P5104'; END IF;
 INSERT INTO legato_account_v1.test_holds(id,principal,stamp,ceiling,width,height,expires)
 VALUES($6,$2,$4,53,$7,$8,$9);
 RETURN QUERY SELECT 53::bigint,'USD'::text,4::bigint,9::bigint;
END $$;

CREATE FUNCTION legato_account_v1.settle_image(text,boolean,bigint,bigint,bigint)
RETURNS TABLE(captured boolean,posted_atoms bigint) LANGUAGE plpgsql AS $$
BEGIN
 UPDATE legato_account_v1.test_holds SET capture=$2,final_amount=CASE WHEN $2 THEN ceiling ELSE 0 END
 WHERE id=$1 AND width IS NOT NULL AND final_amount IS NULL AND NOT fail_close
   AND CASE WHEN $2 THEN permits=1 AND expires>clock_timestamp() AND ($3,$4,$5)=(1,width,height)
     ELSE ($3,$4,$5)=(0,0,0) END
 RETURNING capture,final_amount INTO STRICT captured,posted_atoms;
 RETURN NEXT;
END $$;
