# Legato Gateway architecture

[Project overview](../README.md) · [Acceptance plan](roadmap.md)

This document separates the implemented single-site request path from proposed extensions. See the [verification record](verification.md) for the tested scope.

## Module map

| Owner | Responsibility | Compatibility check |
| --- | --- | --- |
| [Contract](../internal/contract) and [bundle](../internal/bundle) | Strict input, identifiers, section and file digests | Repack the synthetic sources and compare bytes |
| [Protocol](../internal/protocol) | Request mapping, finite events and evidence extraction | Run both JSON and SSE fixtures, including malformed and interrupted input |
| [Policy](../internal/policy) | Pure compilation and deterministic selection on frozen facts | Preview, live admission and replay must agree on the same facts |
| [Site](../internal/site) | Local resources, key grants, hard filters, approval generation and per-key bindings | Test conflicting publications, expiry and shared protocol ownership |
| [Egress](../internal/egress) | Destination checks, credential injection and one non-replayable POST | Check actual socket destinations and redirects |
| [Journal](../internal/journal) | Logical requests, attempts, capacity, session affinity, delivery and recovery | Race two independent pools and interrupt each output phase |
| [Meter](../internal/meter) | Counter normalization and fixed-unit arithmetic | Check duplicates, cache inclusion, conflict and quote bounds |
| [Ledger](../internal/ledger) | Test wallets, balanced entries, reservations and procurement commitments | Race capture and expiry, reconcile one account at a time |
| [Database](../internal/database) | Pool budgets, transaction isolation and append-only SQL migrations | Bootstrap, rerun, verify digests and restore into an isolated database |
| [HTTP](../internal/gateway) and [CLI](../cmd/legato) | Assemble those owners for callers and local operators | Exercise the exact release image with [synthetic peers](../engineering/fixture) |

Only the CLI and test harness assemble the application. The HTTP layer cannot interpret native provider fields. The policy sees typed facts, never a database handle or outbound client. The simulator, profiles and operator files are outside the host executable. [Boundary checks](../engineering/boundaries_test.go) guard the dependency graph and the most important ownership rules.

## Request path

| Stage | Inputs and decisions | Authority |
| --- | --- | --- |
| Admission | Verify the caller and resolve the approved policy version. | Host |
| Protocol | Identify the operation, required capabilities and replay constraints. | Protocol package, validated by the host |
| Eligibility | Intersect provider, model, region, account and cost limits. | Host |
| Selection | Rank eligible targets by an ordered combination of priority, maximum operator commitment and session preference. | Policy |
| Execution | Reserve resources, claim a single send permit and contact the chosen target. | Host |
| Reconciliation | Record the upstream outcome, client delivery evidence and usage for each attempt. | Host and the designated billing authority |

A policy may narrow the eligible set or stop the request. It cannot introduce a new destination, read a raw credential, change an accepted price, or grant itself another attempt.

## Packages, policies and bindings

A **package** describes capabilities and their versioned inputs and outputs. A **policy** composes those capabilities in an explicit order. A **binding** connects one approved policy version to a caller scope and locally managed resources.

The first [package format](packages.md) is declarative. It covers bounded field mappings, protocol envelopes, stream events and usage records. An unsupported operation must fail validation. Arbitrary executable extensions are outside the first milestone.

Two connectors can reference the same protocol definition. Only the ingress binding owns the public route. Removing one connector must leave the other usable.

## Decisions and side effects

One logical request can have multiple attempts. Only one attempt may be active at a time. An attempt may have at most one successor. Only the request coordinator may create a successor, in the same transaction that closes the verified refusal. It checks the current attempt and request version. Recovery settles durable records and never creates a model call.

- **Before sending**, persist authorization to send and reserve the applicable limits.
- **After sending**, treat a missing acknowledgement as an unknown result. A timeout alone does not authorize another call.
- **Before releasing a successful final event**, persist the terminal outcome and usage evidence, including any missing or conflicting measurements.
- **After writing**, keep delivery evidence separate from upstream completion. Reconciliation can retry without invoking the model again.

A scoped, versioned session hint is a preference when context can move. Private continuations and asynchronous ownership are future contracts. The shipped profiles reject unsupported top-level operations.

The database represents pending work on the request row. A committed `due_at` is a durable wake-up. A worker uses `FOR UPDATE SKIP LOCKED`, updates the original hold, appends balanced entries and clears the wake-up in one transaction. A lost notification changes latency only. No transaction spans the upstream network wait. A separate completion pool protects finalization when new admissions are saturated.

| Crash point | Recovery in this release |
| --- | --- |
| Planned, before the permit transaction commits | Invalidate the old attempt and release the hold. |
| Permit committed, no conclusive result | Mark the effect unknown, retain the procurement commitment and let the customer hold expire. |
| Terminal evidence committed, delivery still pending | Mark delivery unknown after its deadline and withhold automatic capture. |
| Write recorded, settlement still open | Reconcile the original charge if trustworthy and unexpired. Never call the upstream again. |

## Delegation and standalone operation

| Mode | Existing gateway | Legato |
| --- | --- | --- |
| Delegated | Authenticates end users, binds a durable request identity, owns retail billing and returns the response. | Authenticates the delegation, selects the provider, records attempts and returns usage evidence. |
| Standalone | No dependency. | Owns user authorization, routing, usage and retail settlement. |

These modes describe the intended authority split. Standalone uses test credits. Delegation is an isolated service-key contract and has no production adapter. Delegation requires a tested ingress adapter. A single upstream URL does not prove the previous gateway will send only once. Before live traffic, verify how it handles retries, timeouts, early stream headers and recovery of billing records.

A caller with a shared group identity cannot access personal session history. A model API key cannot grant administrative permission to publish a policy.

## Editing and replay

The canonical policy is a JSON document. The CLI can compile a synthetic scenario or replay recorded facts. A future visual editor would use the same document and keep layout separate from execution order.

Replaying a trace must not contact providers, occupy live capacity, change session affinity or post charges. A simulated alternative must be labelled as a prediction. Unknown outcomes remain unknown.

## Initial deployment

One Go process talks to PostgreSQL. A second replica sharing the same writer can reconcile an interrupted request. Deploy the same approved files to both. See the [operating contract](operations.md). A future TypeScript client can edit and inspect policies through versioned interfaces. The backend remains authoritative for validation and execution.
