# Contributing to Legato Gateway

[English overview](README.md) · [中文介绍](README.zh-CN.md)

The project is in design review. Feedback on the [architecture](docs/architecture.md) and [acceptance plan](docs/roadmap.md) is welcome in GitHub Issues. Please hold off on submitting code or provider packages during this stage.

Contributions to this repository are licensed under the same [GNU Affero General Public License, version 3 only](LICENSE) (`AGPL-3.0-only`). Only submit material you have the right to license under these terms.

## Describe a routing problem

A useful discussion starts with a concrete decision. Include the constraints, what the gateway could observe, what it should do, and the smallest example that distinguishes your proposed behavior from the current design.

Use fictional providers and synthetic examples. Never include API keys, account identifiers, private endpoints, real prompts, customer records or raw production logs. Keep sensitive security issues out of public reports.

## Review a change

Identify which component owns the decision and which checks the host must enforce. Consider the outcome if the client disconnects, the upstream response is ambiguous, or a second worker tries to recover the same operation.

Please flag any change that would require a host rebuild for an ordinary provider update.
