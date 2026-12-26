# Licensing review

## Baseline

Review scope is the tracked source at `ca56991` before the [licensing policy](../LICENSING.md). The 12 reachable commits list one author account, `Richyyyyyyyyy`, with no co-author trailers found. The earlier contribution guide granted AGPL-3.0-only. No separate commercial grant was found there. Git attribution does not establish copyright ownership.

Before offering rights beyond the original license, the owner must privately confirm origin and authority for the covered code, including any copied snippets, commissioned work, and employer or university rights. Preserve supporting records outside Git. Obtain missing permissions or exclude or replace affected material. Do not infer retroactive consent from a new CLA or assume a past release contains the exception.

## Binary dependencies

The Go 1.27.5 gateway build recorded these external modules. Their root licenses permit commercial redistribution subject to their terms. Keep the complete [notices](../THIRD-PARTY-NOTICES.txt) with binary distributions, including proprietary builds. Preserve notices in source and respect BSD non-endorsement terms.

| Component | Version | License |
| --- | --- | --- |
| Go runtime and standard library | 1.27.5 | BSD-3-Clause |
| github.com/jackc/pgx/v5 | v5.14.0 | MIT |
| github.com/jackc/pgpassfile | v1.0.0 | MIT |
| github.com/jackc/pgservicefile | v0.0.0-20240606120523-5a60cdf6a761 | MIT |
| github.com/jackc/puddle/v2 | v2.2.4 | MIT |
| golang.org/x/sync | v0.22.0 | BSD-3-Clause |
| golang.org/x/text | v0.41.0 | BSD-3-Clause |

This inventory covers Go module root licenses and the Go distribution license. It does not certify every embedded asset, system certificate, development tool, future web bundle or independently supplied plugin.

## Before a release or transfer

1. Check the exact revision with `git shortlog -s HEAD` and `git log --format=%B` for authors and co-authors. Reconcile merged changes with the [public CLA records and private authority checks](../CONTRIBUTING.md#contributor-agreement). Check for imported code and assets separately.
2. Run `go mod verify`, inspect `go version -m` on each shipped executable and compare its modules with the notices. Read the licenses in the module directories and Go installation. Check additional notices for bundled assets and any web dependencies before shipping them.
3. Verify the archive and image include the AGPL text, plugin exception and dependency notices. Provide matching source as required. Verify the public interfaces covered by the exception against the release.
4. For incorporation, document a sublicense or execute a written transfer and assumption under the [CLA](../CLA.md#future-company-and-succession). Handle the founder's own rights separately. Record effective dates, notify contributors, secure any required consents and update the public owner and contact before accepting new signatures for the company.
