# Contributing to Legato Gateway

[Overview](README.md) · [中文介绍](README.zh-CN.md) · [Architecture](docs/architecture.md) · [Acceptance plan](docs/roadmap.md)

Keep security reports private. Use synthetic examples. Never commit credentials, real site configurations, customer data, internal discussions or production traces.

## Contributor agreement

Before merging any external contribution, including documentation, obtain [CLA 1.0](CLA.md) from every rights holder. **Contributors keep copyright and permit proprietary commercial relicensing and transfer to a future operating company under the CLA.** The public grant includes the [plugin exception](PLUGIN-EXCEPTION.md). Reporting an issue or selling an independent plugin outside this repository requires no CLA.

1. Open a PR. Identify co-authors by account and list third-party sources, licenses and affected paths. Use an email linked to your GitHub account for commits. Obtain any employer or entity authorization privately before signing.
2. Read the agreement linked by [CLA Assistant](.github/workflows/cla.yml). Each external contributor signs once for this version by posting the exact line below as a new PR comment from their own account. The comment and account-linked record are public. Never post legal documents or private contact details.

   > I have read and agree to the Legato Gateway CLA 1.0 for my current and future contributions.

3. The bot checks PRs on opening, reopening and new pushes. It prompts unsigned committers and checks again on signature or a new comment containing only `recheck`. If an account is missing, correct the commit attribution and request another check.
4. Before merge, verify the passing CLA check on the final revision, all authors including co-authors, entity authority and third-party licenses. Resolve missing or conflicting records before merge. Only the founder account is exempt from bot signing. A DCO sign-off or checkbox cannot substitute for the agreement.

The bot stores public account-based records on `cla-signatures` in `signatures/cla-v1.json`. On first use it creates the branch from main and initializes the ledger. Preserve that branch and its original agreement. After deployment, make `cla-check` required on protected merge targets. For new terms, publish a new version with its own document, signing phrase and ledger. Earlier contributions need separate permission where existing grants are insufficient. See the [rights review](docs/licensing-review.md).

## Start with a failing example

Describe the observed decision, available evidence and expected behavior. Locate the owner in the [module map](docs/architecture.md#module-map). A count marked cumulative instead of incremental belongs in its package. A broken cumulative counter belongs in the meter with cross-package tests. When a unit is missing from the contract, propose a versioned capability change before interpreting it as an existing unit.

Keep ordinary provider changes outside the host. Use the [package guide](docs/packages.md) to author offline JSON. Repack changed declarations, inspect the semantic diff, and test them against the unchanged binary. Changing a path, terminal marker, usage interpretation or retry authorization requires a new version and explicit local approval.

## Local checks

Use Go 1.27.5, PostgreSQL 17 and a C compiler for the race detector. Set `LEGATO_TEST_DATABASE_URL` to a separate PostgreSQL URL whose database name starts with `test_`. The role must be able to create disposable databases. Each integration fixture creates and drops only its own randomly named database. No production database or external model is required.

```sh
gofmt -w cmd internal engineering
go mod tidy -diff
go mod verify
go vet ./...
go test -race -count=1 -shuffle=on ./...
go build ./cmd/legato
git diff --check
```

Without the test URL the PostgreSQL cases **skip**. CI supplies it. Run `go test -v ./internal/gateway ./internal/journal ./internal/ledger` to see which integration checks ran. Linux CI pins the linter and secret scanner in [engineering/lint.sh](engineering/lint.sh). [Boundary tests](engineering/boundaries_test.go) check the linked module graph, imports, native protocol literals, SQL write ownership and reproducible package bytes. They complement review of actual semantics.

For changed behavior cover success, failure and a competing or interrupted request where applicable. Financial changes need fixed-unit and concurrency tests. Streaming changes need a terminal write observer. Administrative changes need stale-revision and cross-key tests. Document the inverse operation and what old receipts mean under the new code.

## Releases

The [checks workflow](.github/workflows/checks.yml) runs the database suite, lints and a non-root image smoke test. The [release workflow](.github/workflows/release.yml) assembles archives on `release/**` branches and manual runs. Publication requires a pushed version tag matching [VERSION](VERSION). Build with a clean checkout. Confirm the exact image contains the Linux archive executable and inspect the checksum manifest. Publish only verified capabilities and record omissions in the release notes.
