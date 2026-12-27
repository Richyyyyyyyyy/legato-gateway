# Legato Gateway

**Route a model request, see why it switched or stopped, and change the next decision without rebuilding the gateway.**

[简体中文](README.zh-CN.md) · [Quick start](docs/quickstart.md) · [Packages](docs/packages.md) · [Operations](docs/operations.md) · [Architecture](docs/architecture.md) · [Verification](docs/verification.md)

Legato is a small, self-hosted Go service with PostgreSQL. The included packages support restricted text profiles for Chat Completions and Responses, including JSON and SSE. Protocols and connectors are installed as offline data. A bare host has no model routes or built-in provider catalog.

**v0.4.0 is for standalone evaluation with test credits and isolated service integration.** A caller can use the [same model name on different protocols](docs/operations.md#model-names). Multiple Keys can share [one test wallet](docs/operations.md#shared-test-wallets). Multiple targets can share [one upstream concurrency limit](docs/operations.md#shared-upstream-capacity). Each relationship requires explicit approval. Production traffic and customer billing migrations require separate acceptance.

**Shared connectors.** A response contract violation [suspends all targets using the same connector](docs/operations.md#connector-suspension). Existing suspension records also take effect across those targets after upgrade. Check the affected routes before resuming service.

**Upgrading an existing site?** Back up the database and approved files, stop new admissions and drain every old writer before migrating. Read the [upgrade procedure](docs/operations.md#upgrade-an-existing-site) before starting replicas. v0.4.0 adds three migrations. In the upgrade rehearsal, v0.3.3 refused to start `serve -approved-only`, `bind` and `apply` against the upgraded database. Startup checks cannot stop a running writer. Some earlier versions can skip these checks.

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
