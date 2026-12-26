# Legato Gateway contributor guide

Read [the overview](README.md), [architecture](docs/architecture.md) and [acceptance plan](docs/roadmap.md) before changing a contract.

- Keep changes scoped to one behavior. Identify the owner of each fact and the consumers that need compatibility checks.
- Keep provider-specific identifiers, endpoints and request semantics outside the host. Use synthetic data in examples.
- Preserve the distinction between a logical request, an upstream attempt, delivery evidence and settlement.
- Never place credentials, private configurations, internal discussions, customer data or production traces in the repository.
- For documentation changes, check relative links, examples, language consistency and whitespace. Describe proposed behavior as proposed until verified.
- Use the [contributor checks](CONTRIBUTING.md#local-checks). PostgreSQL tests skip without `LEGATO_TEST_DATABASE_URL`. Report only checks actually performed.
- When interacting with Cloudflare, use the cf CLI unless the project has a Wrangler configuration file.
