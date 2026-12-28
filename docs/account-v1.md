# Site account contract v1

[Architecture](architecture.md) · [Operator guide](operations.md) · [Conformance example](../internal/account/account_test.go)

This interface is for a separately reviewed local account authority in the **same PostgreSQL database** as the gateway. This page defines the adapter contract. Only an explicitly configured site can activate it. Do not install any code from a protocol archive. The sample is synthetic, with no customer data or external payment service.

The database administrator installs and pins the implementation, dependencies and role permissions before deployment. Use a schema that serving roles cannot change. The host calls four fixed, schema-qualified functions. A model route, policy, connector or client cannot specify a function, SQL statement or destination. SQL routines are trusted database code. A signature check is not a sandbox or proof of business correctness.

The four SQL signatures and return formats below are public extension interfaces for the [plugin exception](../PLUGIN-EXCEPTION.md). The internal Go adapter is not a plugin API.

## Enable on an isolated site

1. Choose a fresh database, apply all approved account migrations and give the serving role the necessary routine and underlying permissions. The server checks schema usage and fixed routine signatures on publication and readiness. That check does not prove the role can execute every internal operation.
2. Set `"account_contract": "postgres-v1"` on the local site. Use standalone entries in `keys` as grant templates. Omit static `secret_env`, `wallet`, `opening_credits` and `max_charge`. Omit `wallets`. Set the test retail rates on each model to zero, including a separate zero write rate when required. Do not zero out the procurement prices. The authority is the only retail price source for this site.
3. Issue independent high-entropy caller secrets with the `lgk_` prefix, at least 32 and at most 256 URL-safe characters in all. Never reuse a model or control secret. The operator owns the credential store and binds an opaque principal to one immutable payer. Intersect the approved template with current account grants. Invalid and empty intersections cannot call a model.
4. Compare the new scope in an isolated trial. The first publication permanently selects the database's account contract. An existing database of static or delegated credentials cannot become a managed one. Migration 015 records its original authority. Never point an older writer at the migrated database or copy a test balance into an account.

The template determines policy and static restrictions. Personal sessions, per-Key concurrency, idempotency and receipt ownership use the credential ID, even when two callers share a template. Replacing the grant cannot transfer the earlier credential ID to a different payer. The ordinary control service can manage administrator templates. It cannot mint personal grants from those templates, and its Key views do not include account-funded activity. Use the account operator's own history or authorized CLI traces for that activity. Do not use these template views for commercial reconciliation.

Managed status responses include `account_quote` with the currency, eight-place scale, epoch, price revision and ceiling. Interpret `posted` in those units. Reconciliation is independent of model delivery. An unavailable authority leaves a pending receipt and postpones its next check so other ready work can proceed. There is no test-wallet fallback. Sustained outages still require operator intervention.

## Values and operations

All strings marked ID follow the site identifier rules. The site is taken from the approved resource file. The credential ID is stable across secret rotation. The template ID selects an approved upper bound on models, targets, regions and policies. The authority may narrow a model grant. It may never widen the template. A stamp is an opaque version ID covering all mutable authorization facts.

| Routine in `legato_account_v1` | Parameters in order | Result columns in order |
| --- | --- | --- |
| `identify` | site text, SHA-256 of the high-entropy caller secret as bytea | credential ID text, template ID text, allowed model IDs text[], stamp text |
| `reserve` | site, credential ID, template ID, stamp, model ID and request ID as text, maximum input and output as bigint, separate cache write boolean, hold expiry timestamptz | maximum bigint, currency text, currency epoch bigint, rate revision bigint |
| `permit` | request ID text | one timestamptz, the latest permitted dispatch time |
| `settle` | request ID text, eligible boolean, ordinary input, cached input, separately written cache and output as bigint | captured boolean, posted amount bigint |

A successful call returns exactly one row. No row from `identify` means no grant. Multiple rows are invalid. Neither plaintext credentials nor prompt text enter this contract. An unknown authority or failed lookup cannot fall back to a different identity source.

Amounts are integers in units of 10⁻⁸ of the stated three-letter uppercase currency. The maximum per logical request is 9,000,000,000,000,000 of these units. The epoch is nonnegative and the price revision is positive. A hold belongs to the original payer and price revision until one terminal decision. A released hold posts zero. A zero price and a release are distinct outcomes. Overspending, a capture without eligibility or a nonzero release must abort the transaction.

## Required transaction behavior

1. The model endpoint resolves the caller before the journal starts admission. Treat this lookup as provisional. After the journal serializes and checks idempotency, recheck the stamp and reserve exactly once in the admission transaction. Refuse missing prices and unsupported counter shapes. No transaction may span the upstream request.
2. For each permitted attempt, lock and recheck the original authority after contention. Return a deadline. The host enforces it alongside the request and approval clocks, rechecks after commit and carries it through the final network write. Only the request deadline governs a response already in progress. The account function alone cannot issue or recover a send permit.
3. Preserve terminal evidence before writing the final bytes. Only the journal can declare a verified, delivered result eligible. For a release, supply four zero counters. On settlement the authority must recheck the hold expiry under lock, apply the original pricing, post balanced movements, release the remainder and persist an idempotent receipt in the same transaction. Never send a new model request on recovery.

Use SQLSTATE `P5101` or `P5102` for unavailable credit or quota, `P5103` for capacity, `P5104` for denied authority and `P5105` for an unavailable approved price. Other errors fail closed without forwarding database detail. A production implementation needs independent tests for alternate identities, concurrent limits, price changes, revocation and recovery.
