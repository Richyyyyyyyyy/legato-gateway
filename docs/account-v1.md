# Site account contract v1

[Architecture](architecture.md) · [Operator guide](operations.md) · [Conformance example](../internal/account/account_test.go)

This interface is for a separately reviewed local account authority in the **same PostgreSQL database** as the gateway. This page defines the adapter contract. Only an explicitly configured site can activate it. Do not install any code from a protocol archive. The sample is synthetic, with no customer data or external payment service.

The database administrator installs and pins the implementation, dependencies and role permissions before deployment. Use a schema that serving roles cannot change. The host calls four fixed, schema-qualified functions with optional [single-call](#single-call-extension) and [single-image](#single-image-extension) routines. A model route, policy, connector or client cannot specify a function, SQL statement or destination. SQL routines are trusted database code. A signature check is not a sandbox or proof of business correctness.

The SQL signatures, return formats and the SELECT interface of `account_catalog_v1` below are public extension interfaces for the [plugin exception](../PLUGIN-EXCEPTION.md). The Go adapter and the tables backing the view are internal implementation details.

## Enable on an isolated site

1. Choose a fresh database, apply all approved account migrations and give the serving role the necessary routine and underlying permissions. The server checks schema usage and fixed routine signatures on publication and readiness. That check does not prove the role can execute every internal operation.
2. Use `"account_contract": "postgres-v1"` for token and call sites. For a site with image models follow the [single-image extension](#single-image-extension). Use standalone entries in `keys` as grant templates. Omit static `secret_env`, `wallet`, `opening_credits` and `max_charge`. Omit `wallets`. Set the test retail rates on each model to zero, including a separate zero write rate when required. Do not zero out the procurement prices. The authority is the only retail price source for this site.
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
3. Preserve terminal evidence before writing the final bytes. Only the journal can declare a verified, delivered result eligible. For a token release, supply four zero counters. On settlement the authority must recheck the hold expiry under lock, apply the original pricing, post balanced movements, release the remainder and persist an idempotent receipt in the same transaction. Never send a new model request on recovery.

Use SQLSTATE `P5101` or `P5102` for unavailable credit or quota, `P5103` for capacity, `P5104` for denied authority and `P5105` for an unavailable approved price. Other errors fail closed without forwarding database detail. A production implementation needs independent tests for alternate identities, concurrent limits, price changes, revocation and recovery.

## Read-only template catalog

Migration 017 adds the optional reader interface `legato.account_catalog_v1`. A full approval of a managed site publishes the current template bounds in the same transaction as its active generation. Rebinding policy preserves the generation. An old approval has no rows until the operator explicitly reapplies it. Reapproval has [operational effects](operations.md#upgrade-an-existing-site), including resetting overrides and suspensions.

The view has one row for each eligible combination of `site`, `generation`, `template` and internal `model`. It includes the active `revision`, optional `valid_until`, `public_name`, protocol ID `protocol`, public discovery `label`, `unit` (tokens or call) and a `cache_write` flag. Only protocols declaring a nonempty discovery label participate. The same public name may have different contracts and prices across protocols. A remaining target must satisfy the approved template pool and region filters. A suspension excludes its entire connector in that generation, including when the original suspension came from a target outside the template.

Grant a trusted account service schema usage and SELECT on the view only. Never expose the raw view to callers. Restrict each read by current site, template, account identity, credential, model subset, required revision floor and matching price card. Only public names and labels belong in a customer directory. Customer balances, payment status, credentials, supplier details and request bodies are outside this projection.

Treat the result as display evidence at the statement snapshot. It cannot prove that a matching replica is running, check an external restore fence, promise live capacity, cover a specific tool request or authorize a send. The gateway rechecks the release and grant on admission. Missing, expired or inconsistent directory evidence must not fall back to a cached catalog.

## Single-call extension

The [record protocol](packages.md#single-call-records) uses the same `postgres-v1` account site, grant intersection, transaction boundaries, permit deadline and recovery worker. Install the original four functions on every managed site. Sites publishing any call model also require both functions below in `legato_account_v1`. Model grants may include both kinds of model. Keep token and call rate revisions, quantities and receipts unambiguous for every granted model. The site file must explicitly set the test retail rate to `{"call":0}` on a managed call model. Keep procurement priced independently.

| Routine | Parameters in order | Result columns in order |
| --- | --- | --- |
| `reserve_call` | site, credential ID, template ID, stamp, model ID and request ID as text, expiry timestamptz | ceiling atoms bigint, currency text, epoch bigint, revision bigint |
| `settle_call` | request ID text, eligible boolean, calls bigint | captured boolean, posted atoms bigint |

Reserve exactly one approved call. The reservation must share the payer, credential, concurrency, funds, quota, expiry and permit checks of the base contract. An unavailable call rate must deny admission. Bind the unit, version and exact amount to the request ID. The request byte bound and record limit never enter a token pricing formula. A verified, written call supplies `true, 1`. A release supplies `false, 0`. Reject any other pairing or a request of the wrong unit in **both** settlement functions. Recheck under lock before settlement. On capture the posted amount must equal the original one-call ceiling, even if explicitly zero. On release it must be zero. Replays cannot change the prior decision.

Migration 016 checks the two quote shapes against durable request facts. Token quotes retain `authority="postgres-v1"` and omit `unit`. A call quote carries `authority="postgres-v1-call"` and `unit="call"`. This additional quote version lets an older reconciler reject the receipt even if it ignores new JSON members. The installed site authority remains `postgres-v1`. A changed catalog cannot reinterpret an earlier request. Until the last managed call closes, keep `settle_call` and the original hold and rate records available, even after removing all call routes. A missing or malformed settlement result leaves recovery pending. No fallback function or new send is allowed.

Follow the [upgrade procedure](operations.md#upgrade-an-existing-site) before installing this contract. The [mixed-site tests](../internal/gateway/account_calls_test.go) use a [synthetic extension](../internal/gateway/testdata/account_calls.sql). They illustrate dispatch and recovery and do not implement commercial accounting.

## Current image listings

[Migration 020](../internal/database/migrations/020_image_catalog.sql) adds a separate read-only view, `legato.account_image_catalog_v1`. Earlier image approvals remain unlisted. The existing `account_catalog_v1` keeps its columns and continues to return token and call rows only. Neither view creates a model grant or runs a request.

For a `postgres-v1-image` site, set an explicit `public_name` and `image_label` on each model to be listed and a finite `valid_until` on the site. Both names are nonempty operator-selected identifiers. The pair of public name and case-insensitive label must be unambiguous. A generate and an edit model may use the same public name with different labels. The source requirement and dimensions come from the approved image declaration. Labels do not select the operation. The new option does not publish a public HTTP discovery route.

Before a full site approval, grant the designated account reader schema usage and SELECT on the specific account view it needs. Check effective privileges, including inherited roles and privileges applied automatically to new objects. A grant on `account_catalog_v1` alone does not grant access to the image view. Keep `catalog_images`, `eligible_catalog_models` and the other underlying relations private. Resolve broad grants before enabling access. Only targets within the template's model, region and target restrictions can contribute a listing. The same release and connector suspension checks apply to both views.

| Columns | Meaning |
| --- | --- |
| `site`, `revision`, `generation`, `valid_until` | Current approved site, policy revision, full resource generation and deadline |
| `template`, `model`, `public_name`, `protocol`, `label` | Template and internal model identifiers, public model name, protocol and operator-selected label |
| `width`, `height`, `source_required` | Integer output dimensions in pixels, and whether the operation requires an input PNG |
| `scope_sha256` | Digest of the defaulted site declaration, matching the optional [offline report](operations.md#offline-measurement) |

Bind any account approval to the exact listing and its matching independent installation record. A policy edit can change the revision without changing the generation. A new full publication changes the generation even when the declared inputs are identical. Recheck the customer, credential, effective price, scope and current listing at reservation and before sending. Refuse new work if the evidence is absent, stale or ambiguous. A missing listing never cancels a charge already authorized and sent. Settle existing obligations using their original evidence.

## Single-image extension

[Migration 019](../internal/database/migrations/019_image_quotes.sql) preserves the original `postgres-v1` database authority. It does not install account routines or enable any route. On an isolated managed site, set `"account_contract": "postgres-v1-image"` only when explicitly approving one or more fixed single-image models. Use `{"image":0}` for their test retail rates. Review procurement prices separately. Existing token and call models keep their original contracts. Keep the four base routines and any required call routines installed.

This profile uses the same authenticated standalone Key and template intersection. The account implementation must check the credential, current stamp, exact internal model and approved dimensions under its normal grant, price, funds and quota locks. It must refuse unapproved models and subscription or delegated billing. A local connector remains restricted to loopback. A separately approved [direct HTTPS connector](packages.md#direct-https-for-one-png) requires this extension and a stable operation key. Image targets retain suspension tracking but have no discovery label in `account_catalog_v1`. An operator must separately approve the exact model grant.

| Routine in `legato_account_v1` | Parameters in order | Result columns in order |
| --- | --- | --- |
| `reserve_image` | site, credential ID, template ID, stamp, model ID and request ID as text, width bigint, height bigint, expiry timestamptz | ceiling atoms bigint, currency text, epoch bigint, revision bigint |
| `settle_image` | request ID text, eligible boolean, count bigint, width bigint, height bigint | captured boolean, posted atoms bigint |

1. Reserve exactly one output with each edge from 1 through 2048 pixels. Pin the dimensions and single price to the request ID. The quote has `authority` equal to `postgres-v1-image`, `unit` equal to `image` and decimal string fields `width` and `height`. An image cannot use a token or call quote.
2. Reuse `permit(request)`. Recheck the original grant, approved size and expiry before permitting the send. A requested size is not evidence of delivery or measured output.
3. For a verified, written image pass `true, 1` and its matching measured dimensions. Require the original ceiling on capture. For release pass `false, 0, 0, 0` and post zero. All settlement routines must refuse other units and conflicting replays. No result may start another purchase.
4. To withdraw image access, drain these routes and approve the prior site and pins on the upgraded schema. Keep the original reservations, rates and `settle_image` until every managed image receipt closes. Startup and publication still require that routine while an image remains open. [Synthetic tests](../internal/gateway/account_images_test.go) use [local test routines](../internal/gateway/testdata/account_images.sql) and exercise recovery after a configuration rollback.

Follow the [schema upgrade procedure](operations.md#upgrade-an-existing-site) before enabling this extension. Earlier schema readers cannot resume on the upgraded database.
