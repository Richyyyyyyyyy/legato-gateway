# Operating a single site

[Quick start](quickstart.md) · [Package and policy reference](packages.md) · [Verification](verification.md)

Run one PostgreSQL database per site. All replicas share the same writer, approved local files and secret values. Keep the database and API listener on trusted networks. Use a TLS terminator and admission limits before exposing an HTTP listener. This version has no hosted control plane, remote administrator login, customer payment system or paid delegation adapter.

## Start and inspect

`legato serve -config site.json` listens on `127.0.0.1:8080` by default. `-listen` overrides that address. The container command binds `:8080` so choose the host port mapping explicitly. An empty start with no `-config` exposes health checks, claims no inference route and contacts no upstream. Use `legato apply` with the current revision to approve a populated site, then restart with the populated file.

`LEGATO_DATABASE_URL` is a PostgreSQL DSN. Protect it as a credential. Keep pgx in its default query mode. The `exec` and `simple_protocol` overrides are unsupported for the JSONB evidence path. For a network connection use a trusted CA and `sslmode=verify-full`. On a new database, normal startup applies versioned migrations, takes an advisory lock and bootstraps the first approved resource set. Later startups never replace the active configuration. The server exits on a mismatched fingerprint. Use `-approved-only` on serving replicas after a separate operator has migrated and published the site. The role needs read access to `legato.migrations`. The `serve -approved-only`, `control`, `bind`, `slot`, `record-termination` and `record-statement` commands check the migration names and digests without applying changes. A missing, older, edited or newer migration history stops these writers. This startup check cannot fence a running process or verify the contents of every table. Drain older writers before any upgrade. The host reserves a separate pool for delivery records and recovery. Budget up to 16 database connections per process plus operational headroom.

The admission pool has a limit of 12 connections and the completion pool has a limit of 4. The optional pgx setting `pool_min_idle_conns` applies to both. A value of `4` asks each pool to keep four idle connections when capacity permits. This can reduce first-burst connection setup at the cost of earlier database allocation. It does not raise the limits or guarantee four ready connections at startup. Measure cold starts, idle connections and sustained load separately before changing the default of zero.

| Command or endpoint | Access and behavior |
| --- | --- |
| `legato version` and `legato keygen` | No database access. The second command prints a fresh secret. Store it in an operator-managed secret store. |
| `legato pack`, `legato preview` | Offline, no credential lookup. See the [package guide](packages.md). |
| `legato check -config FILE` | Compile pinned local archives, bindings and policies. Resolve local credential references. No connection to a database or upstream. |
| `legato check -config FILE -meter-model ID` | Report the compiled unit, bounds and cache write contract for one internal model. See [offline measurement](#offline-measurement). |
| `legato head -config FILE` | Print the approved site, revision, resource generation, fingerprint and policy bindings. |
| `legato trace -id ID` | Read the logical request, candidate exclusions, selected rule, attempts, evidence, delivery and settlement. |
| `legato replay -id ID -config FILE -policy POLICY` | Apply another compiled policy to the original frozen decision inputs. It reports a prediction and never invokes a model. |
| `legato balance -key ID`, `legato export -key ID` | Read a dedicated test wallet or stream its movements as CSV. Use `-wallet ID` instead of `-key ID` for an explicitly shared wallet. Both views use a read-only snapshot. |
| `GET /livez` | HTTP process is responsive. |
| `GET /readyz` | Database is reachable and the local release is current. Readiness does not certify model availability or spendable budget. |
| `GET /_legato/models` | With a bearer key, list its configured public model grants. |
| `GET /_legato/requests/ID` | With the same bearer key, return the caller's receipt. Another key sees HTTP 404. No prompts, answers, costs of procurement or other keys' history are returned. |

The CLI is an operator tool. Grant access through the OS and database, never via a model key. Keep administrative database credentials out of clients and examples. `trace`, `balance` and `export` can run against a read-only restored database.

## Offline measurement

After setting the synthetic Key from the [quickstart](quickstart.md), run `legato check -config examples/transcript.json -meter-model text`. Use one `-config` argument. Select the internal model ID, even when the public name is different. Plain `check` keeps its original six fields. The optional form returns only the following facts about the compiled site.

```json
{"site":"client-text","model":"text","protocol":"text.responses","max_input":7,"max_output":4,"targets":1,"unit":"tokens","cache_writes":"unspecified"}
```

The input and output limits keep their [protocol units](packages.md). The target count covers all configured targets for that model, before any Key, regional or policy exclusions. Aliases do not add targets.

| `cache_writes` | Interpretation |
| --- | --- |
| `unspecified` | No guarantee of an explicit zero. This includes older guards that accept an absent counter. |
| `explicit_zero` | The [paired declarations](packages.md#require-explicit-zero-cache-writes) require an explicit zero on the final invoice. |
| `separate` | Cache writes have their own exclusive counter and price dimension. |
| `not_applicable` | The unit is `call` or `image`. |

For a managed image model that explicitly sets `image_label`, the report also contains an `image` object. It gives `public_name`, `label`, numeric `width` and `height`, boolean `source_required` and `scope_sha256`. Other models keep their original report shape. See [current image listings](account-v1.md#current-image-listings).

The scope digest uses the deterministic JSON encoding of the decoded site configuration after applying defaults. It includes archive pins and deployment declarations, including environment variable names. It excludes resolved secret values and their digests. Rotating a credential value can change the release fingerprint without changing this declaration digest. Keep both checks separate. The digest is not a signature, a hash of the original file bytes or proof of the actual supplier identity.

The report reads no live state. Keep the reviewed site and archive digests with the report. Verify the active release, target ownership and the peer's actual counting rules independently before assigning a tariff.

## Account authority

The default installation uses test credits. With the optional [local account contract](account-v1.md), the gateway resolves the caller before admission. A reservation commits with the request, a permission check with its attempt permit and the final account movement with settlement. No transaction stays open across a model call. Do not enable it on an existing static site. It requires an independently installed account implementation and a new isolated site. Credentials from this authority cannot be presented as delegated service identities or management tokens.

## Shared upstream capacity

Use `capacity_pools` when multiple targets consume one upstream concurrency allowance. For example, add the following property to a site and set `"capacity_pool": "paired"` on both targets. Keep each target's own `concurrency`.

```json
{
  "capacity_pools": [{"id": "paired", "concurrency": 1}]
}
```

Set the same stable pool ID on every target using the allowance, including replacements, aliases and distinct protocols. Targets do not inherit membership from a connector, region, URL, proxy or failure domain. Verify the assignment and exclude concurrent use outside this database before relying on the limit.

A pool constrains dispatch after selection. A full pool blocks a new permit without buying another attempt. It does not grant a fallback or change ranking inputs. Lowering a limit blocks further claims until enough work has ended. It does not interrupt already authorized work.

- A permit stores its original pool. A completed upstream response or a verified refusal releases the slot. Pending delivery can still occupy a customer slot.
- A lost outcome stays in the pool, even after customer funds are released, supplier cost is recorded or the original target is retired. Do not change IDs to make capacity appear free. Reassigning an outstanding target between pools or removing its pool fails publication.
- Unpooled targets retain their existing in-flight limit. Adding a pool to a previously unpooled target also requires its previous sends to be resolved. Review unknown outcomes before migrating.

### Resolving a lost outcome

Use `legato trace` to find the original attempt. Run `legato slot -attempt ID` against the correct site. This operator view returns the saved target, capacity pool and whether this attempt still occupies a **shared** slot. An empty pool means it was unpooled. A false `pool_slot_held` alone cannot prove upstream termination.

1. Stop any process that could still exercise the old permit. Independently verify that the specific upstream operation has ended or could never have started. A timeout, local disconnect, empty response, canceled process, cost adjustment or a quiet dashboard is insufficient. If evidence is inconclusive, leave the record alone.
2. Retain the reviewed, single-attempt evidence outside the repository. Use a separate reference and a nonempty evidence file of at most 1 MiB for each attempt. Keep credentials and user content out of both files. Record the actual reviewer and source of evidence in the operator audit system.
3. Prepare a JSON review file of at most 8 KiB. Replace all example fields with the original IDs, a unique review reference, the confirmed observation time and the lowercase SHA-256 of the evidence file. Use `""` for an originally unpooled attempt. The time must be in RFC 3339 at microsecond precision or coarser, no earlier than the recorded permit and no later than the database check.

```json
{
  "attempt": "example-attempt",
  "target": "example-target",
  "capacity_pool": "paired",
  "reference": "example-confirmation-17",
  "observed_at": "2026-01-10T14:25:30Z",
  "evidence_sha256": "REPLACE_WITH_64_LOWERCASE_HEX_DIGITS"
}
```

Run `legato record-termination -file review.json -evidence confirmation.bin` using an authorized database login. The command checks the attachment digest locally. It cannot authenticate the issuer or assess the evidence. Only a sent attempt in the `unknown` state can be updated. The record includes the database login role and database time. A shared database login does not identify a human reviewer.

Read the slot again if the command loses its reply. Repeating the identical confirmation is safe. Reusing its reference or evidence for a different attempt fails. This action ends the capacity hold only. It does not change the request outcome, issue a new permit, replay a model, settle the supplier cost or debit the caller.

## Shared test wallets

Use an explicit wallet when multiple standalone Keys spend the same test credits. For example, on a fresh site add this property to the site object.

```json
{
  "wallets": [{"id": "team", "opening_credits": 100, "concurrency": 2}]
}
```

On each participating standalone Key, replace `opening_credits` with `"wallet": "team"`. Keep the per-Key `max_charge`, model list, concurrency and other grants. The two slots apply across member Keys and replicas. A logical request occupies a slot while planned, sent or awaiting the downstream write. Removing a Key cannot release its in-flight work. A second approved attempt keeps the original reservation.

Wallet membership is permanent for a Key ID. Removing and later restoring a member cannot move it to another wallet, make it a dedicated Key or turn it into a delegation. Use fresh Key IDs for new members. Publishing a site never transfers existing credits. Changing the opening amount fails. Keep a stable wallet ID even if its membership becomes empty.

An operator can inspect the aggregate with `legato balance -wallet team` and `legato export -wallet team`. Key views omit the aggregate. Membership gives no access to another Key's receipts, sessions or policies. A policy group alone does not share funds. These are nonnegative integer test credits with no currency conversion, deposit or debt import.

## Standalone route aliases

A site may approve another exact POST path for an installed protocol. For example, the [alias site](../examples/route-alias.json) accepts both `/v1/chat/completions` and `/chat/completions` using one connector. The following field goes in the site document.

```json
{
  "route_aliases": [
    {"path": "/chat/completions", "protocol": "text.chat"}
  ]
}
```

Use the installed protocol name. An alias cannot point to a second alias or a connector. Paths follow the [fixed path rules](packages.md#common-fields). The control namespace is also reserved. A new alias cannot collide with an existing path, even by case alone. The gateway matches paths exactly. It does not add prefixes, strip slashes, redirect or accept encoded variants. Check any reverse proxy for rewrites before approval.

Both spellings use the same credential header, standalone Key grants, model names, session identity, upstream targets and idempotency scope. Submit the same `Idempotency-Key` and body through either spelling to identify the original request. Another body conflicts. Requests without an idempotency key remain separate. Delegated Keys and dispatch challenges must use the primary path.

Run `legato check` to validate the file. A [full site approval](#publish-and-roll-back) checks historical ownership and records each path with its protocol name and canonical path. Removing an alias in another approval closes that entrance. Restoring it with the same binding preserves earlier receipts. Neither a removed alias nor a retired primary path can be reassigned to a different binding. See the [upgrade requirements](#upgrade-an-existing-site) for pre-existing sites.

## Model names

A standalone site can expose the same name on two protocols. For example, edit a copy of [the local site](../examples/local.json) and set `"public_name": "small"` on both model entries. Keep `chat` and `text` as the internal IDs referenced by the targets and Key. A request for `small` on the Chat route selects `chat`. The same name on the Responses route selects `text`. Granting `chat` alone never grants `text`.

- The name defaults to the internal ID. An explicit name replaces the default. Names follow the ID syntax, are case sensitive and must be unique within each protocol. Delegated Keys require the original ID as the public name.
- Clients and owners see public names. `GET /_legato/models` lists each granted name once. A name does not imply that every route is available. Control administrators select internal IDs for previews and see those IDs on operator receipts. Native names remain target properties.
- Historical client status keeps the name used at admission. Access still requires the original Key and internal model grant. Rebinding a name to another internal ID cannot redirect a replay. Reusing the same idempotency key on that route returns a conflict without another send.

## Check recovery after a restart

A replica starts checking due receipts without waiting for traffic. From v0.3.3, each full batch of 64 successful claims schedules another pass immediately. An empty check or a failed transaction schedules a check in one second. A new notification can wake the worker earlier. Each receipt still commits separately.

Watch the number and age of due receipts alongside completion latency. A faster worker may consume more database capacity while catching up. A claim can also move an unresolved receipt to a future deadline. Check [the recovery exercise](verification.md#standalone-recovery-and-request-work) before interpreting a quiet queue. A released customer hold does not resolve an outstanding procurement obligation.

## Client model discovery

The [example site](../examples/discovery.json) opts into [protocol discovery](packages.md#model-discovery). Use the approved model credential in the same header as inference. No request body or query string is accepted. With the example Key `one`, `GET /v1/models` returns one public name with two protocols.

```json
{"data":[{"id":"grove","object":"model","protocols":["chat-completions","responses"]}],"object":"list"}
```

With Key `two`, `GET /v1/models/grove` returns only the authorized protocol.

```json
{"id":"grove","object":"model","protocols":["responses"]}
```

With the same Key `two`, send the [completed history example](packages.md#completed-function-history) to `POST /v1/responses` using `grove` as the model. The peer must accept that history and return only text.

Choose the inference path for the selected protocol. Sending an internal ID or upstream name does not bypass the public name check. Missing and unauthorized details both return 404. A valid caller with no matching routes receives an empty list.

Discovery is for standalone callers. It checks the active release and resolves either the static Key or the intersection of the [current account grant](account-v1.md) and its template. Within that grant, each listed protocol needs an authorized target in a permitted region whose connector is not suspended. Names and optional protocol labels follow grant order. The existing `GET /_legato/models` continues to list granted names without these target filters.

A listing does not test a provider, guarantee stream or tool support, check available funds or reserve capacity. An absent or stale release or an unavailable account contract stops the read. No model request or retail charge is created.

## Upgrade response guards

**Upgrade the program before enabling Beta 1.1.2.** This connector adds [closed envelope validation](packages.md#closed-connector-envelopes). Earlier binaries reject the new archive. First upgrade every program that loads the site, including administration and validation tools, against the current approved pins. Verify the old site's fingerprint and readiness with the new program. Then follow the archive approval steps below. A peer that returns outer metadata needs a separately reviewed contract. Do not disable validation to work around conflicting billing evidence.

The [response guard updates](packages.md#conflicting-completion-evidence) change the pinned archives in `examples/fixture.json`, `local.json`, `route-alias.json`, `discovery.json` and `messages.json`. The path names, protocol identities and endpoints stay the same. Each updated file has a new configuration fingerprint. An old site with its original archives and pins keeps its earlier behavior, including the risk of charging a reply that also reports an error.

1. Retain the approved site file and matching archive bytes from its release. Read `legato head -config CURRENT` with that complete set. Drain active requests and retain outstanding settlement ownership.
2. Stage the new site and all its pinned archives together in a separate directory on each replica. For custom sites, review the guarded paths, increment each affected protocol and connector version, repack, replace the pins and renew any required signatures. Never replace the contents of an approved name and version.
3. Run `legato check -config NEXT` and test representative success, error, null and interrupted streams in isolation. Review suspensions and overrides. Apply `legato apply -config NEXT -expect REV` using the observed revision. A full approval resets bindings and opens suspended targets. Restart matching replicas and verify readiness.
4. If rollback is necessary, isolate affected routes and approve the retained complete set as another revision. Keep original receipts and idempotency keys. Reverting the packages also removes their new guards.

## Upgrade an existing site

**Migration 020 is a schema upgrade for every site.** Review the migration owner's global and schema-specific default privileges, role memberships and any broad read roles before upgrading. Default SELECT privileges can apply to new tables and views, including internal catalog objects. Check [the effective grants](account-v1.md#current-image-listings) after migrating and before approving any image listings.

Stop all writers and recovery workers, drain traffic, prevent automatic restarts and test restoration of an independent backup. Upgrade every reader. The v0.19.0 `apply`, `bind` and `serve` commands reject the upgraded migration history. An older diagnostic such as `head` or `trace` can still succeed with compatible data. Never use that success as evidence that a writer or recovery worker may start. No prior approval is automatically given a new image listing. A configuration rollback retains the upgraded reader and database, plus settlement support for all pending work. Reverting to schema 019 needs isolated restoration and reconciliation of every later obligation.

**Moving from v0.18.0 to v0.19.0 keeps schema 019.** Upgrade all readers before approving the [form pair](packages.md#one-png-as-a-form) or the [automatic mode pair](packages.md#one-optional-function-mode). Ensure clients supply a stable operation key before enabling the edit form. For rollback, stop sending forms and the optional mode, drain requests and approve the earlier pairs in a new revision. Keep all pending receipts. If an old client cannot repeat a request using its original identity, inspect the original receipt before taking further action.

**Moving from v0.17.0 to v0.18.0 keeps schema 019.** Upgrade readers first. Older readers reject connectors with [image credentials](packages.md#direct-https-for-one-png) and the new [tool result declarations](packages.md#text-arrays-in-tool-results). Both require explicit approval. For rollback, stop sending arrays, drain requests, and approve the earlier package pins in a new revision. Retain the upgraded reader and image settlement support until all earlier obligations are closed.

**Moving from v0.16.0 to v0.17.0 keeps schema 019.** Update all readers before approving the [explicit zero pair](packages.md#require-explicit-zero-cache-writes). Earlier readers reject the new declarations. For a configuration rollback, drain requests and approve the earlier compatible pair in a new revision. Keep prior receipts. Check outstanding customer holds and supplier obligations separately.

**Migration 019 changes the shared schema even for sites without images.** Before any command that applies migrations, drain requests, stop all writers and recovery workers, prevent automatic restarts and verify a restorable backup. Review outstanding reservations. Upgrade all binaries together. A v0.15.0 writer rejects the new migration history. The migration preserves the old token and call quotes. The [single-image extension](account-v1.md#single-image-extension) requires separate operator approval and account routines.

For a configuration rollback keep the upgraded binary and database. Reapprove the prior configuration as a new revision. Keep the original image settlement routine until every pending image obligation closes. To return to a schema 018 binary, restore a separate verified 018 backup offline and reconcile all later writes and liabilities first. Never delete migration records or downgrade the live schema in place.

**Before enabling a [fixed text action stream](packages.md#fixed-text-action-streams)**, upgrade every reader. Inspect the exact paths, public format query, terminal event and cache evidence. Review [direct HTTPS approvals](packages.md#direct-https-actions) separately. Repeat an operation with its original key, body and query. A newly approved query on the same path changes the intent and cannot reopen the same key. To withdraw the stream, drain it and [approve the prior site and pins](#publish-and-roll-back) in a new revision. Keep the original IDs and pending purchases. An incompatible retry may fail route validation before the receipt lookup.

**Moving from v0.14.0 to v0.15.0 keeps schema 018.** The [streamed action](quickstart.md#check-a-streamed-action) uses a separate archive. Existing actions keep their input and response contracts. Upgrade every reader before publishing the new pair. Confirm that the first approved success marker ends the invoice and that any omitted cached count can be carried forward from a prior explicit measurement in the same stream. A peer that can revise charges after this marker needs another contract.

The optional [ordered event fields](packages.md#optional-fields-in-ordered-events) require their own matching packages and an explicit cached count on completion. The HTTP layer also sends [retry advice](#failure-handling) for standalone requests. Keep the original idempotency key even when clients honor the advice.

Register the exact query on both sides. Check the public path, ordinary aliases and upstream path before enabling traffic. A changed query can make an earlier operation conflict or fail input checks. Keep its original receipt ID. To roll back, drain streams, stop new clients and [approve the earlier site and pins](#publish-and-roll-back) with the newer reader. Never resubmit an interrupted purchase to finish a partial answer.

**Moving from v0.13.0 to v0.14.0 keeps schema 018.** Upgrade all readers before approving the [fixed text action](packages.md#fixed-text-action-on-loopback). Its canonical route includes the literal model and action. Review path ownership and any aliases together. The included connector only contacts loopback. [Direct HTTPS](packages.md#direct-https-actions) needs a separately pinned connector and operator approval. The v0.14.0 action has no stored reference, alternate attempt after an uncertain send, or streaming mode.

For rollback, drain requests and stop clients using the action. Use the newer reader to [approve the former site and packages](#publish-and-roll-back) in a new revision before starting the older reader. Recheck manually assigned policies and suspended targets. Preserve all receipts. A route removed during rollback may return 404 before looking up a repeated operation. Reconcile by request ID.

**Moving from v0.12.0 to v0.13.0 keeps schema 018.** Existing sites retain their approved packages. The v0.12.0 reader cannot load the [returned message declarations](packages.md#return-completed-text-messages). Before enabling them, review the destination for the whole transcript, the model's maximum billable input and the client's history limits. Upgrade all package readers and approve the protocol and connector together. Returning an item with `store: false` grants no permission to use [stored state](#retained-context-on-https). Keep its approval and retention checks separate.

For rollback, drain requests and return clients to the earlier input contract. Use the newer reader to [approve the earlier site and archive pins](#publish-and-roll-back) in a new revision. A full approval resets manual bindings and reopens suspended targets. Review both before resuming service. Keep original receipts and procurement records. A request that no longer passes input validation may fail before the idempotency lookup. Check its receipt by request ID before deciding what to do next.

**Moving from v0.11.0 to v0.12.0 keeps schema 018.** The v0.11.0 reader cannot load the new lookup declarations. Existing sites keep their approved packages. Before enabling [single-command lookups](packages.md#single-command-text-lookups), confirm the peer reports exactly one call on every successful answer. A peer that returns only text and references cannot supply that evidence. Review the destination for any optional context, the [call prices](#configure-the-site) and which reply shape each client accepts. Upgrade every archive reader before approving the new protocol and connector together. For rollback, drain requests and [approve the earlier site and pins](#publish-and-roll-back) in a new revision. Keep the original receipts and outstanding procurement obligations.

**Do not downgrade schema 018 in place.** Standard v0.10.0 uses schema 017 and cannot serve the new continuation packages. Switching to earlier pins on a compatible binary withdraws the feature. A return to a 017 binary requires a separate verified 017 restore and independent reconciliation of every later request, payment, liability and reference. Keep it offline until a single writer has been approved. Never delete migration records or discard new writes to force compatibility.

**Migration 018 adds [response reference checks](#response-reference-checks).** This schema change follows v0.10.0. Verify a restorable backup and stop old writers before migration. Upgrade the gateway and inspection tools together. The table starts empty. Existing packages retain their behavior and capture no references. To withdraw this feature, drain requests and approve the prior pins as a new revision on the upgraded schema. A v0.10.0 schema check rejects migration 018. Keep all older writers stopped. Preserve the complete receipt and reference history across restores.

For v0.10.0, the [Chat example](../examples/chat-turns.json) requires new package readers and explicit approval. There is no gateway migration from v0.9.0. Keep the current site file and pinned archives, verify a restorable backup and drain requests before switching writers. Test the peer's nested definitions, closed response fields and output limit spelling. The [example](packages.md#alternate-output-limit-spelling) accepts two input spellings and sends one. Changing the spelling during a retry changes the request digest. To roll back, drain again and approve the retained configuration as a new revision with the newer reader. Preserve prior receipts and any reader needed to inspect them. Clients must stop sending fields the previous package rejects.

For v0.9.0, retain the previous archives and site configuration. The [annotated profile](packages.md#summaries-and-function-calls) requires every serving and inspection binary to understand the new fields. Upgrading from v0.8.1 adds no gateway schema migration. The profile takes effect only after explicit approval. If you revert, first drain requests and reapprove compatible pins under a new revision using the newer reader. Check historical inspection needs before removing that reader.

**Migration 017 adds a read-only [account catalog](account-v1.md#read-only-template-catalog).** Back up the database and stop previous writers before upgrading. Existing approved routes keep their original identity. The catalog remains empty for earlier approvals until an operator reviews and explicitly applies a managed site. Policy-only changes do not populate it.

**Migration 016 protects call settlement.** Drain requests, stop all previous writers including recovery workers and prevent automatic restarts before applying it. Verify a restorable backup first. Older versions can misinterpret a call as zero tokens if given a quote with only an added counter. The migration and dedicated quote version protect new receipts. Startup checks cannot stop an existing process. Retain the new schema and binary when rolling back to a token-only site file. Reapprove the previous catalog as a new revision. Verify that pending calls settle against their original rate before removing the optional [account routines](account-v1.md#single-call-extension). Token-only deployments with no outstanding managed calls retain their original prices and four-function contract.

**Upgrading from v0.4.0.** Migrations 014 and 015 must both succeed before approval. Migration 015 pins a database with existing releases to the built-in authority, including sites that only used delegation. Earlier requests have no account quote. A fresh deployment may select the [local account contract](account-v1.md) only on its first approval. Moving a paying account to another database needs a separate reconciliation and writer handoff. Never use a schema downgrade to change authorities.

**Migration 014 records ingress paths.** Before upgrading, inventory current and retired public routes from approved site files and package archives. Earlier database fingerprints cannot reconstruct those bindings. After migration, apply the reviewed current site before enabling aliases or replacing routes. A restart or policy edit alone does not record the existing paths. Keep older retired paths out of new assignments unless their original bindings can be verified. If the history is unavailable, avoid reusing earlier paths. Include `ingress_paths` in backups and restores.

**Upgrading from v0.3.3.** Migration 011 adds an optional public name to the request history. Earlier rows keep the original ID. Migration 012 records past Keys as having no shared wallet, preserving their previous reservations and balances. Migration 013 tracks shared upstream capacity on new permits. Existing sends keep their original unpooled status. Before migration, back up the database and stop all older writers. In the upgrade rehearsal, v0.3.3 refused to start `serve -approved-only`, `bind` and `apply` against the upgraded database. Startup checks cannot stop a running writer. Some earlier versions can skip these checks. Do not point it at the upgraded database or remove migration records. Test restoration separately and account for all later writes before considering a return to the old database.

The procedure below covers schema changes from v0.2.1 through migration 020. Versions v0.3.1 through v0.3.3 use the same schema as v0.3.0. For v0.3.2 and later also review [connector suspension](#connector-suspension) before resuming service. For installations predating v0.2.1, first review the [tool protocol changes](packages.md#tool-output-authorization) and retain the current revision using the matching CLI.

1. Stop new admissions at the original ingress. Keep status, cancellation and receipt delivery available while in-flight work drains. Reconcile outstanding items or record their owners for follow-up. Stop all previous gateway, control and recovery writers. Disable automatic restart of old binaries.
2. Keep a verified offline backup of the database, reviewed files and revision watermark. Rehearse the upgrade on a separate restore. Retain the original package versions and credentials under their existing access controls. A resource approval starts a new grant generation.
3. Run `legato check -config CURRENT` and `legato head -config CURRENT` with the currently approved file. To upgrade the schema without changing that approval, start one isolated `legato serve -config CURRENT -listen 127.0.0.1:0` with the new binary and migration privileges. Wait for readiness, then stop that instance. Normal startup migrates the database and retains an existing matching release. Migrations 008–010 retain existing obligations in the original test pool, add supplier statements and reserve historical ingress receipt numbers.
4. To record the existing paths, first reapprove the reviewed current file using `legato apply -config CURRENT -expect REV` with the observed revision. Check the restored bindings and suspensions before serving. For later changes, check the replacement file and apply it against the new observed revision. **A full apply resets scope overrides and per-key bindings to the file defaults and permits reviewed targets again.** Review suspended targets first. The migration commits separately from publication. If publication fails, inspect the current schema and revision before retrying the administrative operation.
5. Confirm the active revision, bindings, obligations, unresolved attempts and receipt assignments. Start matching replicas with `-approved-only` and check `/readyz`. Run an isolated request before accepting new traffic. A legacy pool cannot be relabelled with another currency or reset by a new month.
6. A policy rollback creates a new revision. A binary rollback needs a compatible schema and reconciled records. Never delete a migration or a cancellation fence. If a restore is necessary, keep it offline until every later permit, liability and receipt is accounted for. An older approved-only binary can skip migration checks.

## Configure the site

Use [the synthetic example](../examples/fixture.json) or [the local inference example](../examples/local.json) as a starting point. Keep the actual site file outside the repository. JSON names are case-sensitive. Unknown fields and duplicate members are rejected.

| Site field | Contract |
| --- | --- |
| `format`, `site` | `legato/v1` and the durable identity of this site. Never repurpose key, target or site IDs for a different owner. |
| `account_contract` | Omit for built-in credentials and test wallets. Select the [account implementation](account-v1.md) only on a fresh managed site. Use `postgres-v1` for tokens and calls or `postgres-v1-image` when explicitly enabling the single-image extension on that authority. |
| `archives` | Up to 64 archive paths below the directory of the site document, with mandatory SHA-256 pins. For `config/site.json` place a pin such as `packages/demo.legato` under `config/packages/`. The trusted local directory must not contain untrusted symlinks. Path checks reject lexical escapes. See offline approval below. |
| `route_aliases` | Up to 64 optional [standalone entry paths](#standalone-route-aliases). Each requires a distinct `path` and an installed `protocol` name. |
| `models` | Up to 256 internal IDs, each with an installed protocol, `max_input`, `max_output` and fixed retail rates. An optional `public_name` selects the [caller-facing name](#model-names) for that protocol. |
| `targets` | Up to 256 concrete deployments. Each binds a model, connector, native model value, region, failure domain, priority, concurrency, endpoint and procurement rates. |
| `capacity_pools` | Up to 256 optional [shared upstream limits](#shared-upstream-capacity). Each target can reference one `capacity_pool`. |
| `policies` | Up to 128 validated [policy documents](packages.md#compose-a-policy). |
| `groups` | Optional approved Key groups. A Key can reference one `group`. See [scope precedence and upgrade steps](control.md#optional-administrator-scopes). |
| `wallets` | Up to 4,096 explicit [shared test wallets](#shared-test-wallets), each with its own opening amount and concurrency. |
| `keys` | Up to 4,096 stable caller IDs. Static Keys need a distinct secret reference, mode, model and region grants, concurrency and an initial policy. Account templates omit secrets and test credit settings. |
| `procurement_limit` | Site-wide cumulative limit in procurement units, default zero. Confirmed costs, unknown obligations and issued permits survive reapproval. |
| `timeout_seconds` | 1 to 600, default 120. Covers execution across attempts. The transport also limits header wait to 60 seconds and each downstream write to 10 seconds. |
| `hold_seconds` | Default 600. Must exceed the request timeout by at least 5 seconds, at most 86,400. An unresolved standalone hold is released at expiry. |
| `pending_limit` | Maximum open receipts, including unresolved holds. Default 1,024, range 1 to 100,000. New admissions stop at the limit. Recovery retains its own database pool. |
| `valid_until` | Optional RFC 3339 UTC timestamp. Expired grants stop new admissions and sends. Renew by approving a new file. Keep clocks synchronized. |

### Cumulative procurement terms

Omit `procurement_terms` to keep the default test-credit pool without a separate attempt cap. For a bounded approval, include both `valid_until` and the complete terms. This example permits at most six sends across all keys and replicas, with up to 0.50 USD of total commitments. It does not grant a connection or authorize spending by itself.

```json
{
  "valid_until": "2030-01-01T00:00:00Z",
  "procurement_limit": 50000000,
  "procurement_terms": {
    "pool": "sample-pool",
    "currency": "USD",
    "scale": 8,
    "attempt_limit": "6"
  }
}
```

Choose a pool name of up to 48 lowercase letters, digits or hyphens, starting with a letter. A three-letter uppercase currency label uses 1 to 12 decimal places. `TEST` has scale zero. Define every target cost, refusal fee and policy premium in the same integer unit. At scale 8, one unit is 0.00000001 of the currency. No exchange rates or currency conversions are applied. Built-in retail wallets still use test credits. An account authority quotes its own retail currency and revision. The attempt limit is a positive decimal string. Even a zero-cost permit counts.

Use one database per purchasing pool. Approve a new ceiling or cumulative permit count with `apply`. The grant cannot change the pool, currency or scale, remove an existing count limit, or reduce a limit below outstanding use. An obligation retains its admission limits and UTC booking month. The month is for attribution only. A new month does not replenish the budget or clear pending costs.

Stop and drain older writers before migrating. Existing installations stay on `default` with `TEST` units, all prior obligations count, and the unrecorded historical limits stay unknown. For rollback restore the previous program with a matched, reconciled backup offline. Never resume spending from a stale snapshot.

### Identities and secrets

All uses of one credential reference must resolve to the same value during site compilation. If a rotation changes a shared value between lookups, compilation fails without publishing a new configuration. Finish the rotation, check the complete configuration again and approve the new values as a new resource generation. A stable environment variable name does not preserve an approval or prove that a replacement credential owns earlier responses.

- A standalone Key has a dedicated test wallet by default. `opening_credits` initializes it once. Omit the field when referencing a shared wallet. `max_charge` limits each logical request. Both amounts default to zero. The simulator uses 100 credits. The local-model example uses explicit zero rates.
- A delegated key authenticates a registered test service. For new integrations, set `strict_delegation`, enumerate `targets` and use the [complete delegation contract](delegation.md). It requires `ingress`, a durable `Legato-Delegation-Id` on every request and no wallet. Service keys cannot supply a personal session or customer idempotency key. Only one send per delegation is allowed. A receipt marked `delegated` says nothing about downstream customer billing.
- Set `secret_env` to a variable named `LEGATO_KEY_` plus capital letters, digits or underscores. Use `legato keygen`. A secret must contain 32 to 256 URL-safe characters. Reference outbound credentials only through `credential_env` names starting with `LEGATO_UPSTREAM_`. Change a key's value under the same ID to rotate that credential. A replacement owner requires a new ID.
- Concurrency limits apply per key and per target across replicas and range from 1 to 1,024. Each process also rejects work above 64 simultaneous HTTP handlers. There is no unbounded waiting queue.

### Egress and cost

For requests with a separate write deadline, a direct target pinned by `local_ip` or `approved_ips` can retain one idle HTTP/1 connection. This applies to both local HTTP and verified TLS. Each sender keeps its own slot, separate from connections without a write deadline. Use a peer that accepts independent requests on one connection. A request needs its own committed permit even on an existing socket. A failed exchange is never retried by this connection manager. A fresh grant cannot extend a previous upload.

The idle timeout is at most 60 seconds and is capped by the verified certificate chain's expiry for TLS. Connections in use are never shared between concurrent requests. Proxy traffic and unpinned HTTPS with a write deadline continue to use single-use connections. To flush the retained slot, drain the instance and close its senders. No persistent connection state is stored in the database.

A public origin is an exact HTTPS scheme, host and optional port. No credentials, paths, trailing slash or query are accepted. Local HTTP requires a `local_ip` pin to one loopback or private address. When an origin uses a name and a local pin, Legato dials that address and keeps the original name for Host and TLS verification. No process proxy variables or redirects are used. To require an operator-managed relay, set the target's `proxy_env` to a `LEGATO_PROXY_` variable. Its value is a `socks5://` URL with a numeric host and an explicit port. Specify an authenticated URL for a public proxy. If credentials are configured the only permitted method is username/password. Unauthenticated connections require a private or loopback relay. Keep this hop on a trusted or separately protected network because SOCKS credentials are not encrypted by the protocol. See [RFC 1929](https://www.rfc-editor.org/rfc/rfc1929#section-3). Only omitting `proxy_env` allows direct egress. Explicit null, blank and unresolved references are rejected. Only public HTTPS destinations are eligible. The gateway validates DNS answers before handing the proxy a numeric public address. TLS still checks the approved origin. Missing configuration and connection failures never fall back to direct egress. Enforce network restrictions at the deployment boundary as well.

Two optional fields in a target's `endpoint` narrow this approval. Omitting both preserves existing endpoint fingerprints.

- `approved_ips` is a nonempty array of distinct numeric public IP strings. Omit `local_ip` when using it. A numeric origin must be listed. For a hostname the gateway keeps the original Host and TLS name. Direct connections check each resolved socket address before connecting. A relay connection requires every current DNS answer to be approved before the gateway sends a numeric destination to the relay. The list never substitutes for DNS.
- `proxy_address` requires `proxy_env`. Supply only a numeric address and port, such as `127.0.0.1:1080` or `[::1]:1080`. Both must match the resolved SOCKS binding. Keep any credentials in that binding.

Explicit null and empty values are rejected. Before approval, check that neither the destinations nor the relay lead back to ingress or other forbidden routes. Address checks cannot verify a relay's onward routing. To change or remove a restriction, [approve a new site revision](#publish-and-roll-back). Existing receipts keep their original meaning.

For protocols declaring [separate cache writes](packages.md#separate-cache-writes), both `models[].retail` and `targets[].cost` must also declare `cache_write`. Zero explicitly prices a free write. Omit that rate on other protocols. The input ceiling covers ordinary input, cache reads and cache writes together. Each quote reserves the ceiling at its highest input rate plus the output limit at its output rate. For example, the [synthetic site](../examples/messages.json) reserves 38 retail units and 28 procurement units at six input and four output tokens. To disable the feature, drain the affected routes and approve the previous package pins and prices together in a new revision. Earlier receipts retain their original counts and charges.

For [single-call records](packages.md#single-call-records) and [single-command lookups](packages.md#single-command-text-lookups) give both the model and its targets an explicit standalone price, for example `"retail":{"call":7}` and `"cost":{"call":3}`. Each is an integer from 0 to 1,000,000. Never mix call and token rates. The hold and procurement commitment are each for one call regardless of the result limit. One independently metered call confirms procurement. Retail capture additionally requires written delivery and an unexpired hold. A write interruption can leave a confirmed supplier cost without a customer charge. Delegated grants cannot use these models. A managed site requires the [single-call extension](account-v1.md#single-call-extension). The test wallet CSV continues to list credit movements only.

Token rates require explicit nonnegative integer `input`, `cached` and `output` credits per unit. They are bounded to 1,000,000 per unit and model counts to 100,000,000. The operator declares the maximum billable input. This is a contractual ceiling for a test quote. It does not tokenize or truncate prompts. Configure the upstream to enforce compatible limits. On overrun or conflicting usage Legato suspends the connector and blocks automatic retail capture.

### Connector suspension

An opt-in [unsuccessful event contract](packages.md#recognized-unsuccessful-events) can distinguish a verified report of failure, cancellation or partial output from protocol drift. These events leave the connector available. Earlier content may have been visible. Never reissue the original intent to resolve an uncertain outcome. The retail hold expires without capture. The original permit keeps its maximum supplier commitment pending, including when the event reports usage. A terminal report alone proves neither zero cost nor a billable supplier charge. Use an independently reviewed [supplier statement](procurement.md) to reconcile that attempt. A supplier correction cannot alter delivery or customer settlement.

All targets referencing the same connector name share its response and usage contract, even across models, regions, credentials and failure domains. If a successful response violates that contract, Legato records the source target. Current previews, resource status, admission and the final permit check treat all deployments of that connector as suspended. A different connector can continue serving the same ingress protocol. A transport interruption alone does not establish contract drift. A suspension and a local permit on the same connector are ordered by their commits. A suspension does not undo an earlier permit or recall a sent request.

Existing suspension records have this wider effect on upgrade. Stop old writers and drain before switching binaries. A policy edit cannot clear a suspension. Check the failed response contract, test all affected deployments with synthetic responses, then explicitly approve a new resource generation. An old binary enforces only the original target suspension. Before downgrading, remove every affected deployment from service or leave admissions stopped until the contract is verified. Historical decisions and procurement evidence remain unchanged.

For tokens the retail reservation equals the model's input ceiling times its higher input rate plus the requested output limit times its output rate. Each attempt claims the analogous procurement amount or its approved decline fee, whichever is larger. Trusted usage settles the operator commitment independently of client delivery. Missing usage and unknown execution retain unconfirmed procurement risk. An operator can inspect these records in `trace`. An operator may [record a verified final supplier statement](procurement.md) after an attempt ends. A variance can stop purchasing. It cannot change retail settlement.

### Offline approval

Every lock has `file` and `sha256`. For publisher authentication, set both `publisher_key` (32-byte Ed25519 public key in hexadecimal) and `signature` (64-byte Ed25519 signature over the exact archive file, in hexadecimal). Supply the trusted public key independently. A local digest pin alone only establishes that the reviewed bytes match. Trust, rates and retry approvals stay local.

Review terminations, metering units, refusal evidence, permission changes, mappings, endpoint paths and contract ceilings before changing the pins. Rebuild the affected fixtures and compare decisions, delivery outcomes and both sets of charges. Remove a revoked artifact from the trusted site and keep its digest out of future approved sets. Rotate the publisher key and signature in a new lock when needed. No cloud registry, automatic update channel or online revocation service participates.

## Publish and roll back

Bootstrap a new site with `legato apply -config site.json -expect 0`. For subsequent changes read `legato head -config site.json` against the current file, stage the replacement files on all replicas and supply that revision to `apply`. One writer wins. A stale revision cannot overwrite another publication. A full apply starts a new resource generation, resets individual bindings to the file's defaults and permits reviewed targets again. It also fences old unclaimed sends. Drain before changing resources. Restart with the matching approved file. A mismatched replica fails readiness and refuses admission.

For a policy-only change, use `legato bind -config site.json -expect REV -key ID -policy POLICY`. This publishes one binding atomically without a restart. Existing requests and compatible session affinity keep their original generation. Bind the earlier policy again against the latest revision to undo the change. Reverting resources requires a new explicit approval of trusted files. Neither form of rollback reopens an old request or refunds credits.

Store the latest trusted revision separately from the database. Set `LEGATO_MIN_REVISION` to that positive integer before starting replicas or approving changes after a restore. A database below this floor cannot issue new grants or increment itself back into use. The default unset floor offers no protection against a stale backup. Advance the external record after each approval, especially a revocation. A lost or untrusted watermark requires offline review. The operator controls this input. It is not a distributed consensus service.

## Response reference checks

After an [opted-in response](packages.md#response-reference-evidence), keep the local `X-Legato-Request-Id` separate from the upstream response ID. A standalone caller can use its current Bearer credential for `GET /_legato/requests/{request_id}/reference`. Use only the local request ID in the path. Supply no query or body. The check creates no model request, reservation or affinity update.

An empty HTTP 204 means the gateway observed a unique response reference for that receipt, recorded a successful write, verified usage and procurement cost, and captured the customer settlement. The current credential must still own the request and have access to the model and original target in the same resource generation. A different owner, pending settlement, failed write, suspended connector, changed generation, missing observation or duplicate digest produces HTTP 404. Bad credentials return 401. Operational failures can return 503. Inspect the original receipt before drawing conclusions about settlement.

The [journal](../internal/journal/reference.go) stores a domain-separated SHA-256 digest, physical attempt ID and approved output limit in the terminal transaction. Readback checks the combined ordinary input, cache reads and separate writes against the model input ceiling. Output must fit the original request limit even when the price is zero. Only completed protocol responses produce observations. A reference can be recorded even if a later write fails. Any second occurrence in the same database makes the digest ambiguous across all owners and generations. Retain those observations alongside the requests. Use high-entropy response IDs and protect backups and database access. The check exposes neither digest nor target.

This result describes local evidence at lookup time. It cannot prove client consumption or confirm that a peer retained context. It grants no permission to continue or retry. Existing packages, delegated callers and receipts predating migration 018 have no positive lookup. The [tests](../internal/gateway/reference_test.go) use synthetic principals and a local peer.

## Retained context on HTTPS

For a [reviewed HTTPS connector](packages.md#reviewed-https-continuation), use a direct HTTPS origin with explicit [approved public addresses](#egress-and-cost) and no local or proxy setting. Bind a dedicated 32–256 character URL-safe high-entropy upstream credential, a capacity pool, a finite site deadline and bounded non-test procurement terms. The total budget must cover at least one maximum model quote. Existing capacity, price, remaining budget and user authorization checks still run per request. Include all previously stored context in the maximum chargeable input. If that ceiling cannot be established, leave the capability disabled.

Obtain the state owner's independent approval of the exact account, endpoint, limits, retention and scope. Keep that evidence private and attach `state_scope` only to the approved target. Supply `namespace` for the reviewed owner of the retained state, `review` for the independent decision, `retention_seconds` as a positive integer and `approval_sha256` as the digest below. Use distinct IDs per target for both namespace and review. Never share the resolved credential with a second target, proxy or caller. The gateway can compare these assignments only in the current site's bindings. It cannot prove isolation outside this site or verify the provider's account ownership.

The review digest is the lowercase SHA-256 of a compact UTF-8 JSON array of **strings**, without a final newline. Use the following fields in order.

1. `state-scope/v1`, site ID, target ID, namespace, review ID, exact HTTPS origin.
2. The compact JSON encoding of the ordered `approved_ips` array as one string, the archive's `connector_sha256`, credential environment name and lowercase SHA-256 of the credential bytes.
3. Internal model ID, effective public model name, native name, decimal model input and output ceilings, decimal retention seconds and the site's `valid_until` in UTC RFC3339Nano.

Use the [encoding example](../internal/site/state_scope_test.go) to check the representation against the [site verifier](../internal/site/state_scope.go). Never log the preimage or generate an approval from an unreviewed installation. The digest binds a decision to inputs. A trusted operator still owns review and publication. Changing a credential under the same name requires a fresh scope approval and full resource publication. The new generation cannot continue earlier responses.

For a previous attempt the retention clock starts conservatively at its recorded send permit. The protocol clock starts at completion. The earlier deadline caps the next write together with site and account deadlines. A slow response can exhaust the retention period before a follow-up arrives. A failed check never moves the private ID to a replacement target. To withdraw access, drain requests and approve a configuration without the reviewed target and connector. Follow the supplier's separate erasure procedure for any retained context.

## Failure handling

Supply a unique `Idempotency-Key` for each standalone intent. Use the identifier syntax in the [package reference](packages.md#common-fields). A request without this header is always new. The scope is site, key and canonical protocol path, including its [approved aliases](#standalone-route-aliases). The body, session and operation are fixed. JSON key order and insignificant whitespace are ignored. A repeated request returns HTTP 409 with `X-Legato-Request-Id` and `Location`. A changed intent returns HTTP 409 without disclosing the prior ID. The gateway does not return cached model answers.

Once a standalone request is admitted, the HTTP response includes `X-Should-Retry: false`. Replays and idempotency conflicts carry the same hint. A client that honors it will stop automatic status-based retries, including after an unconfirmed upstream result. This advisory header does not change the server's eligibility checks for a verified refusal. Some clients ignore it and a dropped connection may deliver no headers. Assign a stable key before the first send. If the outcome is unknown, retain the original operation and check its receipt. Disable automatic retries when the client cannot preserve that identity.

A standalone `Legato-Session` is a soft, one-hour affinity hint. It is isolated by site, key, model, protocol digest and resource generation. A successful write updates it conditionally. There is no private continuation migration. No retry is allowed after output begins or when the effect of a send is unknown.

The [local continuation profile](packages.md#native-text-continuation-on-loopback) rejects that hint and requires an idempotency key. It restricts the existing selection to the previously confirmed target. A saved decision can show other candidates excluded as `reference_owner`. A reference check alone grants no permission. Even an earlier 204 can be followed by denial at admission or permit time. Do not drop the previous ID or automatically retry as a new operation.

| Observation | Action |
| --- | --- |
| HTTP 400, 401, 403, 404 or 413 | Check route, one credential header, field names, capability grants and body limits. |
| HTTP 402 | Review the approved retail ceiling and the available funds or test credits at the configured authority. |
| HTTP 409 | Read the supplied receipt location when present. Do not switch to a fresh key to bypass uncertainty. |
| HTTP 429 or 503 | Check active capacity, outstanding receipts, approved revision, target suspensions and operator budget. |
| HTTP 502, interrupted stream or missing terminal | Read the request ID. Stop the client from automatically replaying an uncertain call. A partial stream may end with an error event. |
| `pending` delivery | No charge is authorized until delivery evidence is recorded. A lost writer is marked unknown during recovery. |
| `unknown`, `interrupted` or unverified usage | Check the operator's attempt evidence. Unresolved retail holds expire. Unconfirmed procurement obligations remain outstanding. |
| Target suspended | Check [all deployments of its connector](#connector-suspension) before approving a replacement generation. Automatic retry cannot repair semantic drift. |

A successful write records the local writer's result. It cannot prove the client consumed the data. Proxies should disable automatic POST retries and response buffering. A client retry must preserve the same idempotency key.

## Backup and exit

Preserve database records, reviewed package bytes, configuration, credential references and the independent trusted watermark. Keep actual secrets in a separate protected system. The following example uses standard PostgreSQL client environment variables and a newly created target database. Choose a unique restore name.

```sh
pg_dump --format=custom --schema=legato --no-owner --no-acl --file=legato.dump
createdb legato_restore
pg_restore --dbname=legato_restore --single-transaction --exit-on-error --no-owner --no-acl legato.dump
psql -d postgres -c 'ALTER DATABASE legato_restore SET default_transaction_read_only=on'
```

Point `LEGATO_DATABASE_URL` at the read-only copy. Compare scoped `balance` and `export` results, pending requests, active revision, aggregate commitments and sample `trace` results. A dump contains operational metadata. Protect it as sensitive data. Do not serve from a restored copy until reconciling its watermark, outstanding obligations, external effects and the old writer. No automatic failover or cross-region guarantee is provided.

The host persists request digests, opaque references, decisions and receipts. It does not persist raw inference bodies or answers. Session hints expire. Request, financial and publication history is retained until an operator defines and implements an appropriate retention and dispute policy. Do not enable real customer funds with this release.
