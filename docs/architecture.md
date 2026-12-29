# Legato Gateway architecture

[Project overview](../README.md) · [Acceptance plan](roadmap.md)

This document separates the implemented single-site request path from proposed extensions. See the [verification record](verification.md) for the tested scope.

## Module map

| Owner | Responsibility | Compatibility check |
| --- | --- | --- |
| [Contract](../internal/contract) and [bundle](../internal/bundle) | Strict input, identifiers, section and file digests | Repack the synthetic sources and compare bytes |
| [Protocol](../internal/protocol) | Request mapping, finite events and evidence extraction | Run both JSON and SSE fixtures, including malformed and interrupted input |
| [Policy](../internal/policy) | Pure compilation and deterministic selection on frozen facts | Preview, live admission and replay must agree on the same facts |
| [Site](../internal/site) | Local resources, key grants, hard filters, approval generation, scope resolution and per-key bindings | Test conflicting publications, expiry and shared protocol ownership |
| [Egress](../internal/egress) | Destination checks, credential injection and one non-replayable POST | Check actual socket destinations and redirects |
| [Journal](../internal/journal) | Logical requests, attempts, capacity, session affinity, delivery and recovery | Race two independent pools and interrupt each output phase |
| [Meter](../internal/meter) | Counter normalization and fixed-unit arithmetic | Check duplicates, cache inclusion, conflict and quote bounds |
| [Account adapter](../internal/account) | [Fixed PostgreSQL account calls](account-v1.md) for a separately reviewed local authority | Check one-row identity, transaction rollback, quote units and post limits |
| [Ledger](../internal/ledger) | Test wallets, balanced entries, reservations and procurement commitments | Race capture and expiry, reconcile one account at a time |
| [Database](../internal/database) | Pool budgets, transaction isolation and append-only SQL migrations | Bootstrap, rerun, verify digests and restore into an isolated database |
| [Control API](../internal/control) | Role and resource checks, previews, drafts and operation receipts | Revoke access during a blocked publication and check both callers |
| [Web clients](../web) | Separate operator and owner views, shared typed transport | Check [generated types](control.openapi.json), editing and rollback against a running service |
| [HTTP](../internal/gateway) and [CLI](../cmd/legato) | Assemble those owners for callers and local operators | Exercise the exact release image with [synthetic peers](../engineering/fixture) |

The CLI and isolated Studio harness assemble the application. The HTTP layer cannot interpret native provider fields. The policy sees typed facts, never a database handle or outbound client. The simulator, profiles and operator files are outside the host executable. [Boundary checks](../engineering/boundaries_test.go) guard the dependency graph and the most important ownership rules.

## Request path

| Stage | Inputs and decisions | Authority |
| --- | --- | --- |
| Admission | Verify the caller and resolve the approved policy version. | Host |
| Protocol | Identify the operation, required capabilities and replay constraints. | Protocol package, validated by the host |
| Eligibility | Intersect provider, model, region, account and cost limits. | Host |
| Selection | Rank eligible targets by an ordered combination of priority, maximum operator commitment and session preference, or a [frozen ranking strategy](ranking.md). | Policy |
| Execution | Reserve resources, claim a single send permit and contact the chosen target. | Host |
| Reconciliation | Record the upstream outcome, client delivery evidence and usage for each attempt. | Host and the designated billing authority |

A policy may narrow the eligible set or stop the request. It cannot introduce a new destination, read a raw credential, change an accepted price, or grant itself another attempt.

## Packages, policies and bindings

A **package** describes capabilities and their versioned inputs and outputs. A **policy** composes those capabilities in an explicit order. A **binding** connects one approved policy version to a caller scope and locally managed resources.

The first [package format](packages.md) is declarative. It covers bounded field mappings, protocol envelopes, stream events and usage records. An unsupported operation must fail validation. Arbitrary executable extensions are outside the first milestone.

Two connectors can reference the same protocol definition. The protocol owns its canonical route. [Standalone aliases](operations.md#standalone-route-aliases) resolve to that same binding. The site records path ownership at publication and never looks up route history during admission. Removing one connector must leave the other usable.

## Decisions and side effects

One logical request can have multiple attempts. Only one attempt may be active at a time. An attempt may have at most one successor. Only the request coordinator may create a successor, in the same transaction that closes the verified refusal. It checks the current attempt and request version. Recovery settles durable records and never creates a model call.

- **Before sending**, persist authorization to send and reserve the applicable limits.
- **After sending**, treat a missing acknowledgement as an unknown result. A timeout alone does not authorize another call.
- **Before releasing a successful final event**, persist the terminal outcome and usage evidence, including any missing or conflicting measurements.
- **After writing**, keep delivery evidence separate from upstream completion. Reconciliation can retry without invoking the model again.

A scoped, versioned session hint is a preference when context can move. The optional [loopback continuation profile](packages.md#native-text-continuation-on-loopback) uses a confirmed response to restrict eligibility to its original target. The journal rechecks the same attempt at permit time. External state transfer and asynchronous ownership remain outside this contract.

The database represents pending work on the request row. A committed `due_at` is a durable wake-up. A worker uses `FOR UPDATE SKIP LOCKED`, updates the original hold, appends balanced entries and clears the wake-up in one transaction. The regular worker polls after a lost notification. If a single reconciliation takes longer than 75 ms, one more worker can claim due receipts so an unrelated account can progress while a close is blocked. After an empty poll this helper waits at least 250 ms before another check. Together they use at most two of the four completion connections for recovery. A blocked pair can still delay settlement. There is no guarantee that notification order matches receipt order. No transaction spans the upstream network wait. A separate completion pool protects finalization when new admissions are saturated.

| Crash point | Recovery in this release |
| --- | --- |
| Planned, before the permit transaction commits | Invalidate the old attempt and release the hold. |
| A live owner finishes waiting for initial ingress approval without a grant | The transport has not been invoked. Preserve the permit count, close the cost at zero and record `dispatch_withheld`. A crash before recording this outcome remains unknown. |
| A connector suspension is visible at the final delegated send check | The live owner records `connector_suspended` before invoking the transport and stops. Keep the spent permit, close its cost at zero and leave the original drift evidence unchanged. |
| Permit committed, no conclusive result | Mark the effect unknown, retain the procurement commitment and let the customer hold expire. |
| Terminal evidence committed, delivery still pending | Mark delivery unknown after its deadline and withhold automatic capture. |
| Write recorded, settlement still open | Reconcile the original charge if trustworthy and unexpired. Never call the upstream again. |

## Delegation and standalone operation

| Mode | Existing gateway | Legato |
| --- | --- | --- |
| Delegated | Authenticates end users, binds a durable request identity, owns retail billing and returns the response. | Authenticates the delegation, selects the provider, records attempts and returns usage evidence. |
| Standalone | No dependency. | Owns user authorization, routing, usage and retail settlement. |

Standalone uses built-in test credits by default. A new standalone installation can instead select the [local account authority](account-v1.md) once, at first publication. A template limits the grant, while the principal owns status, idempotency and affinity. The authority resolves the payer and owns prices and account movements. The gateway looks up the caller before request admission. Reservation, permission to send and settlement each run in the transaction that records that step in the journal. Model discovery uses its own read path and creates no model request. A pending retail outcome and a supplier obligation retain separate owners. Protocol packages supply no SQL or customer records.

[Strict delegation](delegation.md) is an isolated service contract for a separately tested ingress adapter. The host never writes the other system’s retail ledger. A single upstream URL does not prove the previous gateway will send only once. Before live traffic, verify how it handles retries, timeouts, early stream headers and recovery of billing records.

The [fresh approval exchange](delegation.md#fresh-approval-before-the-first-send) fences the interval between ingress admission and first dispatch. A local permit records authorization to proceed to the next check. It does not prove a network write. The operator can require a distinct, short-lived grant on the original inference exchange. This grant has no successor rights. The socket writer enforces the earlier of the site and grant deadlines.

A receipt number reserved at admission belongs to one delegation per service. If a request was never admitted, a separate [fenced refusal](delegation.md#optional-acknowledgement-for-a-fenced-refusal) can close an interrupted waiver. A missing status row or an ordinary HTTP 503 cannot supply this evidence.

A caller with a shared group identity cannot access personal session history. A model API key cannot grant administrative permission to publish a policy.

## Editing and replay

The canonical policy is a JSON document. The CLI can compile a synthetic scenario or replay recorded facts. The experimental node view, form and JSON editor share the same rules. Their visual arrangement cannot reorder the plan. The service compiles the document and approves an immutable preset separately from publication.

A binding changes the scope of an approved policy. The [control service](control.md) resolves a Key override, explicit Key group, site default or initial Key policy in that order. It freezes the resulting plan at admission. Only an operator may publish to a group or site. Membership is part of the approved local configuration. An authenticated Key owner can select approved standalone presets only for explicitly assigned Keys.

A future user, organization or branded frontend selector needs an authoritative membership owner, revocation rules and a defined precedence. A client-provided name or header cannot establish that identity. Such a selector belongs in scope resolution and publication history. It does not alter the policy language.

Replaying a trace must not contact providers, occupy live capacity, change session affinity or post charges. A simulated alternative must be labelled as a prediction. Unknown outcomes remain unknown.

## Initial deployment

One Go process talks to PostgreSQL. A second replica sharing the same writer can reconcile an interrupted request. Deploy the same approved files to both. See the [operating contract](operations.md). The optional TypeScript clients use the versioned control API on separate origins. The backend remains authoritative for validation and execution.
