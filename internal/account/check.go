package account

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Verify is an installation check. It cannot certify the behavior of a
// database extension. The deployer must approve its implementation and roles.
func Verify(ctx context.Context, tx pgx.Tx, calls bool) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT NOT EXISTS (
  SELECT 1 FROM unnest(ARRAY[
   'legato_account_v1.identify(text,bytea)',
   'legato_account_v1.reserve(text,text,text,text,text,text,bigint,bigint,boolean,timestamptz)',
   'legato_account_v1.permit(text)',
   'legato_account_v1.settle(text,boolean,bigint,bigint,bigint,bigint)'
  ]) f(name)
  WHERE has_function_privilege(to_regprocedure(f.name),'EXECUTE') IS NOT TRUE
 ) AND has_schema_privilege('legato_account_v1','USAGE')
 AND (NOT $1::boolean OR has_function_privilege(to_regprocedure(
  'legato_account_v1.reserve_call(text,text,text,text,text,text,timestamptz)'),'EXECUTE') IS TRUE)
 AND (NOT ($1 OR EXISTS(SELECT FROM requests WHERE settlement='open' AND account_quote->>'unit'='call'))
  OR has_function_privilege(to_regprocedure(
  'legato_account_v1.settle_call(text,boolean,bigint)'),'EXECUTE') IS TRUE)`, calls).Scan(&ok)
	if err != nil || !ok {
		return ErrContract
	}
	return nil
}
