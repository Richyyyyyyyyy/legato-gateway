# Legato Gateway

**Route a model request, see why it switched or stopped, and change the next decision without rebuilding the gateway.**

[简体中文](README.zh-CN.md) · [Quick start](docs/quickstart.md) · [Packages](docs/packages.md) · [Operations](docs/operations.md) · [Architecture](docs/architecture.md) · [Verification](docs/verification.md)

Legato is a small, self-hosted Go service with PostgreSQL. The included packages support restricted text profiles for Chat Completions, Responses and Messages, including JSON and SSE. Protocols and connectors are installed as offline data. A bare host has no model routes or built-in provider catalog.

**[v0.13.0](docs/releases/v0.13.0.md)** adds a [three-turn Responses example](docs/quickstart.md#carry-your-own-conversation-history). Send completed messages from JSON and stream replies with `store: false`. The 1.13.0 package accepts up to 16 such messages. [Stored turns](docs/quickstart.md#try-a-stored-text-turn) require separate approval. The upgrade from v0.12.0 keeps database schema 018.

**[v0.12.0](docs/releases/v0.12.0.md)** adds optional [single-query examples](docs/quickstart.md#check-a-projected-query-answer). Send one text query with optional context. Choose a full reply or just the answer and references. Both require the peer to report exactly one call, regardless of the number of references. Sites on v0.11.0 keep schema 018 and must approve the new packages to enable them.

**[v0.11.0](docs/releases/v0.11.0.md)** adds an optional [two-turn Responses example](docs/quickstart.md#try-a-stored-text-turn). The simulator remembers a synthetic word. A follow-up with `previous_response_id` can reach only the original target after delivery and settlement are confirmed. [Migration 018](docs/operations.md#upgrade-an-existing-site) requires a backup. An upgraded database cannot be downgraded in place to v0.10.0.

**[v0.10.0](docs/releases/v0.10.0.md)** includes an optional [Chat example](examples/chat-turns.json). Return completed calls and their results together, then choose which functions to offer again. The client can use either output limit spelling. [Check the example offline](docs/quickstart.md#check-a-chat-tool-turn) before approving the package.

**[v0.9.0](docs/releases/v0.9.0.md)** adds an optional [public summary before text or function calls](docs/packages.md#summaries-and-function-calls). A client can send that summary back with completed calls and their results. An included output count does not add another charge. Read the [streaming checks](docs/verification.md#public-summaries-with-calls) before enabling this profile.

**[v0.8.1](docs/releases/v0.8.1.md)** reduces repeated JSON parsing and database exchanges. If one settlement stalls, a second worker can claim unrelated receipts. See the [recovery checks](docs/verification.md#request-parsing-and-settlement) and [connection budget](docs/operations.md#start-and-inspect).

**v0.8.0 added [closed function calls](docs/packages.md#local-function-example) for JSON and named streams.** An optional package can specify the allowed names and required text fields. A request can return completed calls as history while separately authorizing new ones. The gateway checks interleaved arguments against the final reply. It never executes a function. [See what the loopback tests cover](docs/verification.md#function-calls-and-returned-history).

**v0.7.0 added optional [ordered text events](docs/packages.md#ordered-single-text-streams), [single-answer streams](docs/packages.md#single-answer-marker-streams) and a [read-only account catalog](docs/account-v1.md#read-only-template-catalog).** A matching protocol and connector can also release the [first text after a role frame](docs/packages.md#early-text-after-a-role-frame) while the gateway waits for final usage. Existing packages retain their original framing. Review [migration 017](docs/operations.md#upgrade-an-existing-site) before upgrading.

**v0.6.0 added [single-call records](docs/packages.md#single-call-records).** A bounded JSON query can return a list of records. Charge once only when the connector confirms a single call and the response is delivered. A site can use a test wallet or install the [account extension](docs/account-v1.md#single-call-extension). Upgrade the schema and strict receipt readers before enabling this profile.

**If you use the example packages**, [upgrade the response guards](docs/operations.md#upgrade-response-guards) to reject completions carrying contradictory errors. Existing sites keep their original pins until explicit approval.

**v0.5.1 can reuse a pinned direct HTTP/1 connection across requests with independent write deadlines.** A sender retains at most one idle connection. Every request needs a new permit. The gateway continues to reject late writes and never resends after an uncertain outcome. Check [connection eligibility](docs/operations.md#egress-and-cost) and the [verification record](docs/verification.md#direct-connection-write-windows).

**v0.5.0 added a [local account contract](docs/account-v1.md) for isolated integration.** A fresh site can authorize customers, reserve an approved amount and settle a delivered request with its own account implementation in the same PostgreSQL database. The included [test wallets](docs/operations.md#shared-test-wallets) remain the default. Live customer traffic, payments and migration require separate acceptance.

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
