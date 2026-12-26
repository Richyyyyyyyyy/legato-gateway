# Legato Gateway

**A programmable AI gateway for teams that need to explain and change how model requests are routed.**

[简体中文](README.zh-CN.md) · [Architecture](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Contributing](CONTRIBUTING.md)

> **Design stage.** This repository contains the project design and acceptance criteria. There is no runnable gateway, published image, or stable API yet.

## One conversation, two very different failures

A coding assistant has a warm session with provider A. Its owner allows one fallback to provider B, provided the model and processing region stay the same.

| What the gateway knows | What the policy may do |
| --- | --- |
| A explicitly declined the request before execution | Try B if the request is replayable and the remaining limits permit it. |
| A may have accepted the request, but the connection dropped | Stop and reconcile. A second paid call could duplicate the first. |
| The client has already received part of a tool call | End the stream explicitly. Never splice in output from B. |

Legato aims to make that behavior visible before a change goes live. An operator should be able to compare two policy versions on the same recorded facts, see which decision changed, and roll back without rebuilding the gateway.

## What can change independently?

- **Provider packages** describe protocol mappings, capability limits, error semantics and usage units.
- **Routing policies** combine conditions, session preferences and fallback rules within an approved set of providers.
- **Bindings** select which policy applies to a tenant, group or API key. Credentials stay local to the operator.

The runtime owns authorization, resource limits, permission to send a request, and the records needed to reconcile usage. The same rules apply whether a policy comes from a text editor or a visual editor.

## First milestone

Run a single request through a simulated provider, then submit it again with the same idempotency key through two gateway replicas. The evidence should show which attempts reached the provider, which were accepted, and what was charged. A second package author should be able to add a compatible provider without touching the gateway binary.

See the [first milestone and failure cases](docs/roadmap.md) for the proposed checks.

## License status

A project license has not been selected. Please see [Contributing](CONTRIBUTING.md) before submitting material.
