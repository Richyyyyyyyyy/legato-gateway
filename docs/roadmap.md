# Roadmap and acceptance plan

[Project overview](../README.md) · [Architecture](architecture.md)

All milestones below are proposals. A passing design review is not evidence that an implementation works.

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

## 3. Test an existing gateway in front

Use an isolated ingress and a simulated provider first. Count ingress sends, Legato admissions, provider receipts, accepted executions and retail charges separately. Test a timeout, a rejected field, an early stream heartbeat and a late billing receipt.

A failed compatibility check keeps that integration out of live traffic. Standalone development can continue independently.

## 4. Expand only after evidence

Measure policy overhead, tail latency, memory and cancellation under concurrent short requests and long streams. Compare a simple form with a visual editor on the same task before committing to a full workflow canvas.

Multi-region execution, a hosted registry and executable extensions each require a separate failure and recovery plan.
