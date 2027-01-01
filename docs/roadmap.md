# Roadmap and acceptance plan

[Project overview](../README.md) · [Architecture](architecture.md)

The [verification record](verification.md) separates automated checks, controlled local experiments and unverified production capabilities. These milestones are acceptance criteria. A single passing fixture cannot certify the whole plan.

| Milestone | Current evidence |
| --- | --- |
| Request path | Implemented for the shipped text profiles. Synthetic peers, two instances, a real local model and process interruption have been tested. |
| Cache write evidence | [Single-component checks](verification.md#cache-write-components) verify totals and a declared zero component in local JSON and event streams. Mixed-duration pricing remains outside this profile. |
| Account image listing | [Publication and migration](verification.md#image-listing-approval) cover an opt-in read interface and scope comparison. Retail approval remains an independent account decision. |
| Closed input options | [Form and tool selection tests](verification.md#edit-forms-and-automatic-selection) check one PNG, operation identity and a fixed mode with approved tool definitions. External encodings and additional client options require separate acceptance. |
| Text parts in function results | [Local round trips](verification.md#paired-tool-results) preserve each part and enforce prior call ownership. No function execution, file input or general client compatibility is implied. |
| Explicit zero cache writes | [Offline checks and invoice tests](verification.md#explicit-zero-cache-writes) distinguish omission from a measured zero. A real peer's reporting scope still needs independent verification. |
| Measured images | [Synthetic PNG checks](verification.md#measured-image-results) exercise request, output, purchase, receipt and account recovery for one approved size. [Direct HTTPS](packages.md#direct-https-for-one-png) has synthetic tests only. A [single-file form](packages.md#one-png-as-a-form) has a separate local example. Live provider compatibility, multipart output, other formats and asynchronous jobs require separate acceptance. |
| Final Chat invoice | [Strict stream checks](verification.md#final-chat-invoice) cover omitted or inconsistent counts, incomplete delivery and included output detail. Check the actual peer's stream before opting in. |
| Streamed actions | [Loopback tests](verification.md#streamed-text-actions) cover a literal query, early text, cumulative usage, interrupted delivery and duplicate requests. Verify real clients, finality and omitted counters before enabling a live peer. |
| Fixed text actions | [Checks](verification.md#fixed-text-actions) cover a literal path, an alias and a same-name Chat model. An authenticated direct HTTPS target was compiled offline. Actual service compatibility and additional usage dimensions require separate evidence. |
| Single-query answers | [Loopback tests](verification.md#single-query-answers) cover optional text context, an explicit call count, two client reply shapes, interrupted delivery and package rollback. A live peer must independently demonstrate its usage contract. |
| Settlement recovery | [Failure and progress tests](verification.md#request-parsing-and-settlement) cover database rollback, a lost wake-up and one blocked wallet. Measure production queue delay and simultaneous failures separately. |
| Function transport | [Closed calls and returned history](verification.md#function-calls-and-returned-history) have synthetic JSON, ordered event, eligibility and recovery tests. The [optional summary](verification.md#public-summaries-with-calls) can precede either Responses branch. [Chat tool turns](verification.md#chat-tool-turns) have separate tests for grouped results, new definitions and output limits. Other schema types, mixed text and call output, and continuation ownership require separate contracts. |
| Client-supplied history | [Returned message checks](verification.md#client-supplied-text-history) cover ordered JSON and streamed answers, repeated submissions, the shared byte limit and rollback to a single message. External peer retention and support for additional client fields need independent checks. |
| Stored text turns | [Loopback continuation](verification.md#stored-text-turns) checks two replies, wrong-owner refusal, replay and a conflicting observation during admission. [HTTPS approval](operations.md#retained-context-on-https) has offline and synthetic journal checks. Live state ownership and retention require separate evidence. |
| Standalone sharing | [Two-process exercises](verification.md#standalone-sharing-and-upgrade) covered a shared alias, a test wallet, a capacity pool and an unresolved attempt. Paid accounts, identity transfer and commercial billing are outside this evidence. |
| Account integration | The [local extension](account-v1.md) and [upgrade checks](verification.md#account-authority-upgrade) cover a synthetic payer, versioned authorization and post-delivery settlement. A production account implementation, customer enrollment and balance transfer require their own acceptance. |
| Independent change | Package replacement, typed policy composition, preview, replay and per-key rollback have executable fixtures. Two independent synthetic author trials identified the need to declare upstream counter semantics separately and to bound the extra cost of session affinity. See the [verification record](verification.md). |
| Existing gateway | Isolated compatibility trials exposed hidden resubmission and metering differences. The [single-send protocol](delegation.md#fresh-approval-before-the-first-send) supports a final approval after capacity waits. The [verification record](verification.md#isolated-delegation-and-procurement) documents remaining performance and rollout limits. Paid customer traffic remains out of scope. |
| Expansion | The [local Studio](studio.md) has a bounded experimental node editor. A general canvas, multi-region routing, commercial extensions and payments remain proposals. |

## 1. Prove the request path

| Check | Evidence required |
| --- | --- |
| Start with no packages | The host starts with an empty model catalog. Unknown operations cannot dispatch. |
| Install a protocol and connector | A synthetic request reaches the simulated provider and produces a usage receipt. |
| Repeat the same request | Two replicas resolve the same scoped idempotency key to one logical request. Changing its meaning produces a conflict. |
| Interrupt a stream | A client that has received part of a tool call never receives a continuation from a different provider. |
| Recover from a crash | A worker can reconcile a pending receipt without sending a second model request. |

## 2. Prove independent change

Keep the host binary fixed. Ask a second author to install a compatible connector using only the public contract and synthetic fixtures.

Next, keep both connectors fixed. Have a policy author express a rule that the host does not know by name. Tool requests get one attempt. Ordinary text requests prefer the existing session and may switch providers after a verified rejection before execution. An uncertain outcome always stops.

Compare the preview with recorded decisions. Changing one key's preference must leave a second key in the same group unaffected.

The current release defaults to publishing a single Key. Administrators can also publish a site default, explicit Key group or selected Keys. Future selectors for a user, a user group or a branded frontend depend on verified identity and membership. Test conflicting memberships, revocation during a wait, scope previews, rollback against the current parent and cross-brand isolation before enabling each selector.

## 3. Test an existing gateway in front

Use an isolated ingress and a simulated provider first. Count ingress sends, Legato admissions, provider receipts, accepted executions and retail charges separately. Test a timeout, a rejected field, an early stream heartbeat and a late billing receipt.

A failed compatibility check keeps that integration out of live traffic. Standalone development can continue independently.

## 4. Expand only after evidence

Measure policy overhead, tail latency, memory and cancellation under concurrent short requests and long streams. Compare a simple form with a visual editor on the same task before committing to a full workflow canvas.

Multi-region execution, a hosted registry and executable extensions each require a separate failure and recovery plan.
