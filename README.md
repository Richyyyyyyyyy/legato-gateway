# Legato Gateway

**Route a model request, see why it switched or stopped, and change the next decision without rebuilding the gateway.**

[简体中文](README.zh-CN.md) · [Quick start](docs/quickstart.md) · [Packages](docs/packages.md) · [Operations](docs/operations.md) · [Architecture](docs/architecture.md) · [Verification](docs/verification.md)

Legato is a small, self-hosted Go service with PostgreSQL. The included packages support restricted text profiles for Chat Completions, Responses and Messages, including JSON and SSE. Protocols and connectors are installed as offline data. A bare host has no model routes or built-in provider catalog.

[v0.18.0](docs/releases/v0.18.0.md) supports [ordered arrays of text in tool results](docs/packages.md#text-arrays-in-tool-results). Rebuild the [example archives](docs/quickstart.md#pack-a-tool-result-profile) offline. A separately authorized [single PNG connector](docs/packages.md#direct-https-for-one-png) can use direct HTTPS with a managed image account. The bundled image examples remain on loopback.

**All sites use [schema 019](docs/operations.md#upgrade-an-existing-site).** From v0.16.0 or v0.17.0 keep the database and update readers before approving new declarations. From 018, stop writers and recovery workers and verify a restorable backup first. Older readers requiring 018 cannot open 019.

## Choose an example

| Goal | Start here |
| --- | --- |
| Verify an image | Check [one measured PNG](docs/packages.md#one-measured-png) per operation. Use the built-in wallet or a separately installed [account extension](docs/account-v1.md#single-image-extension). |
| Inspect a partial reply | Try [streamed text actions](docs/quickstart.md#check-a-streamed-action) and compare the result with a [synchronous action](docs/quickstart.md#retry-a-fixed-action). |
| Continue a conversation | Carry [complete replies](docs/quickstart.md#carry-your-own-conversation-history) in the next request, or [use a stored reference](docs/quickstart.md#try-a-stored-text-turn) tied to the original target. |
| Exchange function calls | Send [Chat history and results](docs/quickstart.md#check-a-chat-tool-turn), or check [public summaries and calls](docs/packages.md#summaries-and-function-calls) in Responses. The gateway never executes functions. |
| Charge per call | Return [records](docs/packages.md#single-call-records) or [an answer with references](docs/quickstart.md#check-a-projected-query-answer). The peer must confirm one call. |
| Stream text | Review [ordered events](docs/packages.md#ordered-single-text-streams), [answer markers](docs/packages.md#single-answer-marker-streams) and [the earliest safe text frame](docs/packages.md#early-text-after-a-role-frame). |
| Integrate accounts | Start with [test wallets](docs/operations.md#shared-test-wallets). A fresh installation can choose a [local account authority](docs/account-v1.md) in the same PostgreSQL database. Live enrollment and payments require separate acceptance. |
| Check latency and recovery | Inspect [direct connection reuse](docs/verification.md#direct-connection-write-windows), [settlement during a blocked close](docs/verification.md#request-parsing-and-settlement) and [connection budgets](docs/operations.md#start-and-inspect). |

Review the [release history](docs/releases), [response guard upgrades](docs/operations.md#upgrade-response-guards) and the [schema upgrade steps](docs/operations.md#upgrade-an-existing-site) before changing an existing installation. Older readers cannot use newer declarations. Keep the upgraded database and reader together when rolling back package approvals.

**For client compatibility**, try [model discovery](docs/operations.md#client-model-discovery), [standalone aliases](docs/operations.md#standalone-route-aliases) and [multi-turn text](docs/verification.md#multi-turn-text-inputs). A protocol can declare completed function history or a narrow [public summary](docs/packages.md#public-summaries-at-completion) profile. Check the exact input and output shapes before changing a package.

**Shared connectors.** A response contract violation [suspends all targets using the same connector](docs/operations.md#connector-suspension). Existing suspension records also take effect across those targets after upgrade. Check the affected routes before resuming service.

**Upgrading an existing site?** Verify a restorable backup, drain requests and stop all old writers. Migrations 014 and 015 record route ownership and fix the account authority. Migration 016 separates call quotes from token quotes. Releases before v0.5.0 did not preserve path history. Inventory the old routes and explicitly reapprove the current site before adding aliases. A full approval resets manual bindings and reopens suspended targets. Follow the [upgrade guide](docs/operations.md#upgrade-an-existing-site) and review the [rehearsal](docs/verification.md#account-authority-upgrade).

**Upgrading a protocol that declares `request.tools`?** Read the [tool output contract](docs/packages.md#tool-output-authorization) first. Repack the protocol and every sharing connector together, including text-only targets with `tools: false`. The previous Chat 1.0.1 archives lack the required output declaration.

## Try the policy studio

Launch [Studio](docs/studio.md) from a toolkit archive with a local test PostgreSQL instance. The two Chinese-language sites use different sign-ins. Follow a request that switched providers, compare a proposed rule and see why an unknown result stops execution. Choose a preset for one Key, preview the impact of a group change and roll it back.

In **连接与模型**, choose **展开核对** to review public names, shared balances and occupied slots. The owner view shows [approved preset names](docs/control.md#issue-and-revoke-access) and explains how to restore inheritance. The administrator can inspect why a cheaper route falls outside the Key's approved region.

[Administrator and user sites](web/README.md) can be built and deployed separately. Both use a dedicated [control API](docs/control.md). A gateway without either site still serves model requests.

## See a decision in 30 seconds

Extract a [release archive](https://github.com/Richyyyyyyyyy/legato-gateway/releases/latest) and run this command from its directory. No server, key or database is needed.

```sh
./legato preview -file examples/preview.json
```

The sample selects `a` because it has the session. It can switch once to `b` in a different failure domain. The cheaper `c` is outside the authorized region. Change `facts.tools` to `true` to see a one-attempt rule. The [quick start](docs/quickstart.md) exercises the same rules against a synthetic upstream and a real local inference server.

## When is a second call allowed?

| What the gateway knows | Result |
| --- | --- |
| A sent the exact approved pre-execution refusal | B may be tried if the frozen policy, grants, time and remaining budget permit it. |
| A may have accepted the request before the connection dropped | Record an unknown outcome. Do not resend. |
| The client has received part of a tool call | Interrupt the stream. Never splice in output from B. |
| Generation finished but the gateway crashed while writing the final bytes | Preserve the usage evidence and reconcile the original receipt. |

## What changes independently?

- **Packages** describe field mappings, event boundaries, usage units and explicit refusal evidence. Share one protocol across multiple connectors.
- **Policies** combine ordered conditions, session preferences, priority, operator cost ceilings and retry limits. Preview synthetic inputs or replay the recorded decision without making another upstream call.
- **Bindings** start with a single Key. Operators can also preview explicit groups, selected Keys or a site default. A conditional update protects concurrent edits. Rollback creates a new revision.

An approved [ingress](docs/delegation.md) can retain the customer ledger. For a single attempt on the same host, require a fresh ingress decision after local capacity checks. Status, cancellation and external receipts remain separate. A second attempt under delegation is available only in the [loopback exercise](docs/delegation.md#optional-loopback-exercise). See [ranking](docs/ranking.md) for the optional load and cost policy.

Inspect [procurement](docs/procurement.md) by attempt. A missing supplier charge remains pending. A verified late overrun stops new purchases in that pool while existing requests can still finish.

The host owns authorization, bounded egress, send permits, delivery evidence and settlement. Model keys cannot administer the service. Inspect one request with `legato trace -id ID` or export a test wallet with `legato export -key ID`.

## Build and contribute

Use Go 1.27.5 and PostgreSQL 17. Build the bare host with `go build -o legato ./cmd/legato`. See [Contributing](CONTRIBUTING.md) for the reusable test suite and [Roadmap](docs/roadmap.md) for acceptance criteria and remaining work.

## License

The core is available under [AGPL-3.0-only](LICENSE) with the [Legato Plugin Exception 1.0](PLUGIN-EXCEPTION.md). Commercial use is welcome. You may develop, distribute and sell qualifying independent plugins under proprietary terms without disclosing their source or buying a core license.

For proprietary distribution or hosted modifications beyond those permissions, see [commercial licensing](LICENSING.md). External contributions to this repository require the [contributor agreement](CLA.md).
