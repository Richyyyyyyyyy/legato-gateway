# Legato Gateway architecture

[Project overview](../README.md) · [Acceptance plan](roadmap.md)

This is a proposed architecture. The design separates decisions that an operator can change from actions that create costs or expose data.

## Request path

| Stage | Inputs and decisions | Authority |
| --- | --- | --- |
| Admission | Verify the caller and resolve the approved policy version. | Host |
| Protocol | Identify the operation, required capabilities and replay constraints. | Protocol package, validated by the host |
| Eligibility | Intersect provider, model, region, account and cost limits. | Host |
| Selection | Rank eligible targets using the policy and a bounded snapshot of health, cost and session signals. | Policy |
| Execution | Reserve resources, claim a single send permit and contact the chosen target. | Host |
| Reconciliation | Record the upstream outcome, client delivery evidence and usage for each attempt. | Host and the designated billing authority |

A policy may narrow the eligible set or stop the request. It cannot introduce a new destination, read a raw credential, change an accepted price, or grant itself another attempt.

## Packages, policies and bindings

A **package** describes capabilities and their versioned inputs and outputs. A **policy** composes those capabilities in an explicit order. A **binding** connects one approved policy version to a caller scope and locally managed resources.

The first package format is declarative. It covers bounded field mappings, protocol envelopes, stream events and usage records. An unsupported operation must fail validation. Arbitrary executable extensions are outside the first milestone.

Two connectors can reference the same protocol definition. Only the ingress binding owns the public route. Removing one connector must leave the other usable.

## Decisions and side effects

One logical request can have multiple attempts. Only one attempt may be active at a time. An attempt may have at most one successor. A recovery worker must check the current attempt and request version before claiming that successor.

- **Before sending**, persist authorization to send and reserve the applicable limits.
- **After sending**, treat a missing acknowledgement as an unknown result. A timeout alone does not authorize another call.
- **Before releasing a successful final event**, persist the terminal outcome and usage evidence, including any missing or conflicting measurements.
- **After writing**, keep delivery evidence separate from upstream completion. Reconciliation can retry without invoking the model again.

Session affinity is a preference when context can move. A provider-owned continuation or asynchronous task binds the request to its original owner. A preference cannot override that constraint.

## Delegation and standalone operation

| Mode | Existing gateway | Legato |
| --- | --- | --- |
| Delegated | Authenticates end users, binds a durable request identity, owns retail billing and returns the response. | Authenticates the delegation, selects the provider, records attempts and returns usage evidence. |
| Standalone | No dependency. | Owns user authorization, routing, usage and retail settlement. |

Delegation requires a tested ingress adapter. A single upstream URL does not prove the previous gateway will send only once. Before live traffic, verify how it handles retries, timeouts, early stream headers and recovery of billing records.

A caller with a shared group identity cannot access personal session history. A model API key cannot grant administrative permission to publish a policy.

## Editing and replay

The canonical policy is a versioned document. The visual editor and text editor operate on that same document. Layout changes cannot alter execution order.

Replaying a trace must not contact providers, occupy live capacity, change session affinity or post charges. A simulated alternative must be labelled as a prediction. Unknown outcomes remain unknown.

## Initial deployment

Start with one Go process and PostgreSQL. Add a second replica to test recovery and contention. A future TypeScript client can edit and inspect policies through versioned interfaces. The backend remains authoritative for validation and execution.
