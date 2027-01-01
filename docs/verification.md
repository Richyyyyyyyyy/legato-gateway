# Verification record

[Quick start](quickstart.md) · [Architecture](architecture.md) · [Roadmap](roadmap.md)

These checks use synthetic requests, balances and operator identities. The evidence below covers different versions. It does not certify a production migration.

## Cache write components

The [optional Messages pair](packages.md#check-one-write-component) approves one write component and verifies a zero for the other. [Protocol tests](../internal/protocol/write_detail_test.go) exercise buffered and phased evidence. [Gateway tests](../internal/gateway/write_detail_test.go) check permission, settlement, interrupted delivery and replay.

A local Node 22.14.0 and SDK 0.91.1 trial used 64 synthetic cases with two separately built profiles. Three writes, two ordinary input tokens, one cached read and one output token cost 44 retail and 25 procurement units in the five-minute profile. Its retail rates were 5, 2, 7 and 11 for ordinary input, reads, writes and output respectively. Procurement rates were 3, 1, 4 and 6. A separate one-hour fixture changed only the write rates to 14 and 8. Its corresponding totals were 65 and 37. Only the five-minute pair is included here.

Eight cases met the respective counting rules, including explicit zeros. The other 56 did not receive a successful terminal or a customer debit. Some had already delivered early text. A missing confirmation leaves procurement unresolved. These examples cannot establish how an external supplier accounts for cache writes.

## Image listing approval

The [catalog tests](../internal/gateway/image_listing_test.go) compare the offline report and the managed view across explicit labels, a restricted target set, suspensions, expiry, failed publication and approval removal. A change to a credential value affected the runtime fingerprint but did not change the declaration digest. Changing the declared target did change that digest.

An isolated PostgreSQL 17.10 trial upgraded a populated v0.19.0 database twice, keeping the prior migration digests, original token and call view and its direct reader grant. Three token, call and image receipts remained readable. Repeating them did not dispatch another attempt. The v0.19.0 service, apply and bind commands rejected the new schema, while compatible head and trace diagnostics still worked. A separate role with broad default SELECT privileges inherited access to new relations. Review [permissions and rollback](operations.md#upgrade-an-existing-site) before applying the upgrade. The view is not an account authorization or a remote provider test.

## Edit forms and automatic selection

The [edit profile](packages.md#one-png-as-a-form) accepts a single named PNG in a bounded form. [Parser tests](../internal/protocol/image_form_test.go) cover header spelling, duplicate parts, file types and size limits. [Gateway tests](../internal/gateway/image_form_test.go) include alias retries and conflicting inputs. Both JSON and form edits on this profile require a stable operation key.

A local trial used the Python 2.53.0 client, HTTPX 0.28.1, a loopback peer and PostgreSQL. Across four configuration revisions, one edit first arrived as JSON and another as a form. Repeating the same approved input through the other encoding recovered the corresponding receipt. The two original edits spent 28 test credits and confirmed 42 procurement units in total, with no additional purchase. Omission of the count and an explicit count of one are different representations. Preserve the original fields and key on retry. No remote multipart transport was tested.

For [automatic selection](packages.md#one-optional-function-mode), the earlier pair admitted four of 22 synthetic inputs. The new pair admitted those four and five additional requests with a current tool list. The additional cases covered JSON, streams and completed history with new definitions. Each admitted request produced one attempt, charged 19 test credits and confirmed 11 purchase units. Returning to the earlier pin preserved all nine receipts and refused the new option. [Protocol tests](../internal/protocol/function_mode_test.go) also check renamed fields and empty or missing definitions. These inputs measure specific compatibility cases only.

## Paired tool results

The [protocol tests](../internal/protocol/result_parts_test.go) cover matching calls, a renamed content field, result order and shared text budgets. [Gateway tests](../internal/gateway/result_parts_test.go) exercise both protocols with JSON and streaming replies. The client supplies the result of an earlier function call. Legato does not execute the function.

In a local PostgreSQL trial with the Python client 2.53.0, the client carried its first result into a new request. String and text-array results reached the synthetic peer unchanged. The [Chat 1.10.0](../examples/packages/tool-results/chat.json) and [Responses 1.16.0](../examples/packages/tool-results/responses.json) examples each admitted two additional cases compared with their earlier counterparts, one buffered and one streamed. Across the full set of examples, 9 of 14 Chat requests and 11 of 16 Responses requests were admitted. The other ten received HTTP 400 before admission. These are selected input shapes, not a traffic sample.

Each of the 20 admitted requests had a single attempt, written delivery and one capture of 19 test credits. Procurement totaled 220 units. The original v0.17.0 reader rejected the new declarations. Test the peer's real message and invoice shapes separately.

## Authorized image transport

[Site checks](packages.md#direct-https-for-one-png) and [gateway tests](../internal/gateway/direct_image_test.go) keep the original local connector separate from a funded, explicitly bound direct target. In a synthetic TLS exercise, only the test dialer and trusted root changed. A verified 1536 × 1024 PNG produced a customer charge of 53 and confirmed procurement of 21 test units. Swapped dimensions, a redirect to another origin, an unrecognized response field and a different certificate name each prevented delivery. Alias resubmission bought no second output. No public endpoint, external credential, actual DNS selection or live supplier tariff was tested.

## Explicit zero cache writes

The [offline check](operations.md#offline-measurement) reports `unspecified` for the original transcript example and `explicit_zero` for the [new pair](packages.md#require-explicit-zero-cache-writes). The older v0.16.0 executable rejected the new flag and the new pair. With the original transcript, messages, records and PNG configurations and the same synthetic Key, ordinary `check` returned matching summaries in both versions. A second configured target increased the target count to two. The public model name could not select an internal ID.

[Protocol tests](../internal/protocol/zero_write_test.go) exercise exact integers, closed fields and paired approval. [Gateway tests](../internal/gateway/zero_write_test.go) cover text, functions, interrupted writes and original-ID replay. Test with an isolated database as described in [local checks](../CONTRIBUTING.md#local-checks).

In a local simulation with the 2.53.0 Python client, retail rates for ordinary input, cached input and output were 5, 2 and 7 test units. Procurement rates were 3, 1 and 4. Three input tokens including one cached token, one output token and an explicit zero write yielded 19 retail and 11 procurement units. Omitting the required write count or reporting a positive number prevented buffered delivery. A stream could already have delivered text, but its success event was withheld. Resubmissions returned HTTP 409 without a second purchase. The unresolved test cases still had a hold of 68 and a pending purchase of 40 at observation time. This experiment did not measure a live provider's cache behavior.

## Measured image results

Run [the local example](quickstart.md#verify-two-single-image-operations) with an empty test database. In an isolated Windows run, the generation and edit produced two distinct receipts despite sharing a public name and operation key. Alias retries caused no further purchase. Both outputs decoded as one 1536 × 1024 PNG. The customer spent 28 of 100 test credits. The operator confirmed 42 purchase units.

The [protocol checks](../internal/protocol/png_test.go) reject corrupt or incomplete payloads, extra objects, animation chunks and oversized dimensions. [Gateway tests](../internal/gateway/image_test.go) include a swapped width and height. The invalid output was withheld. The 14-credit customer hold expired with no capture and the 21-unit supplier obligation remained pending. A different test interrupted the client write after a verified image. That purchase stayed confirmed without charging the customer.

[Account tests](../internal/gateway/account_images_test.go) use synthetic PostgreSQL routines. An independent migration trial started with one open token charge and one open call charge on schema 018. Running the standard migration twice preserved all 18 earlier migration digests and both quotes. Recovery closed each exactly once. The older reader rejected the upgraded database. A configuration rollback with an outstanding image still needed the image settlement routine. These tests did not exercise a live supplier, model execution or real payments.

## Final Chat invoice

The [optional Chat 1.9.0 pair](packages.md#require-a-verified-final-invoice) checks cumulative terminal counts before releasing a normal finish. In a local trial using the 2.53.0 Python client, one reported input of three including one cached token, and one output including one reasoning token, yielded three customer credits and six purchase units under the synthetic rate card. Ordinary input, cached input and output cost 1, 0 and 1 retail credits and 2, 1 and 1 purchase units respectively. The reasoning subset did not produce a second charge. An explicit zero cache count was accepted. A missing count, a contradictory total or an excessive reasoning subset prevented a normal finish. Original packages retain their earlier behavior.

Using [an isolated PostgreSQL database](../CONTRIBUTING.md#local-checks), check that the selected integration cases run without skips.

```sh
go test -race -count=1 -v -run 'Image|PNG|FinalInvoice' ./internal/meter ./internal/protocol ./internal/account ./internal/site ./internal/gateway ./internal/control ./internal/journal
```

## Streamed text actions

The [standard-library trial](quickstart.md#check-a-streamed-action) checks a stream against an isolated local peer. After the first chunk, the client verified one durable permit and no terminal evidence. A duplicate returned HTTP 409 with the original request ID. The simulator then sent the final chunk. The receipt recorded three ordinary input tokens, two cached input tokens and two output tokens. The wallet paid 14 test credits and the confirmed purchase was 21 units. A retry after completion also returned the original ID. The peer counted one request.

With `--interrupt` on a fresh database, the simulator disconnected after the first text. No successful final event was delivered. The immediate snapshot showed a 28-credit hold, no capture and a pending purchase of 40. Retrying did not buy a replacement. Both runs used synthetic usage. They do not establish a live provider's accounting practice.

Use [the local PostgreSQL setup](../CONTRIBUTING.md#local-checks). Confirm that no database case was skipped.

```sh
go test -race -count=1 -v -run 'FixedAction|ActionQuery' ./internal/protocol ./internal/gateway ./internal/journal
go test -race -count=1 ./engineering/fixture
```

The [protocol checks](../internal/protocol/action_events_test.go) reject malformed events, missing evidence and counter regressions. The [request tests](../internal/gateway/action_events_test.go) cover exact query selection, concurrent alias retries, an exhausted purchase budget, failed writes and conflicting usage. The cached portion can be carried forward only after this stream reported it explicitly and both declarations approved that behavior. A missing observation cannot establish zero.

## Client retries and event metadata

Two independent loopback trials used the 2.53.0 Python client, a synthetic peer and a disposable PostgreSQL database. Both used temporary local credentials.

- With automatic retries and no idempotency key, one request against v0.14.0 reached the peer twice. The first response was unconfirmed. The second request succeeded while the original purchase remained pending. With [retry advice](operations.md#failure-handling), the same client stopped after the first HTTP 502. With a stable key the old reader also sent only one upstream request, but the client retried twice and received two conflicts. This header is advisory. A client may ignore it or lose the response entirely.
- With the [1.14.0 package](packages.md#optional-fields-in-ordered-events), both stream iteration and final-response collection accepted a nine-event reply with an optional creation time and padding. The single reasoning token was part of the one output token. The meter retained two ordinary inputs and one cached input. The customer paid three test credits. The purchase was six. A changed timestamp, missing cache count, invalid padding or excessive reasoning count prevented normal completion.

These checks used bounded local inputs. They do not establish general support for other clients, request options or provider fields.

## Fixed text actions

The [local trial](quickstart.md#retry-a-fixed-action) uses a fixed model path and an ordinary alias. The gateway forwarded one text request, returned the public model name and settled 14 test credits. The purchase was 21 units. Retrying at the other path returned the original request ID. A changed limit conflicted without returning that ID. With `--with-chat` on a fresh database, a separate request used the same public name and idempotency key under Chat. The simulator received two requests in total. The wallet ended at 83 with no open holds.

With [local PostgreSQL](../CONTRIBUTING.md#local-checks), run these checks and confirm that the database tests did not skip.

```sh
go test -race -count=1 -v -run 'FixedAction|StoredHTTPS' ./internal/protocol ./internal/site ./internal/gateway
go test -race -count=1 ./engineering/fixture
```

The [delivery tests](../internal/gateway/action_test.go) exercise missing or inconsistent counts, extra units, an unverified refusal, a charge above the quote and a failed client write. An unverified purchase remains pending even after the customer's hold expires. A failed write after a verified invoice preserves the confirmed purchase without charging the customer.

The [site checks](../internal/site/action_test.go) compile an authenticated synthetic HTTPS target. They reject a missing address list, an expired approval, an insufficient budget and a mismatched model. No public peer was contacted. Check the exact fields, model version, price and four explicit usage counts before approving any external package.

## Client-supplied text history

The [local example](quickstart.md#carry-your-own-conversation-history) uses a synthetic peer that retains only counters. In a local candidate build, the Python standard-library client appended complete output items after a JSON answer and a nine-event stream. It received `oak`, `elm` and `oak`. Two retries of the second operation returned HTTP 409 and the original request ID. Three accepted requests cost 3, 5 and 7 test credits, with confirmed purchases of 6, 10 and 14. The wallet ended at 85 with no holds. No server-side reference was recorded.

Use Go 1.27.5 and the [isolated PostgreSQL test setup](../CONTRIBUTING.md#local-checks) from the source root. Check that the database cases ran without skips.

```sh
go test -race -count=1 -v -run '^Test(ReturnedMessage|Transcript|ContinuationExample)' ./internal/protocol ./internal/gateway ./engineering/fixture
```

The [protocol tests](../internal/protocol/returned_message_test.go) check paired limits, UTF-8 byte boundaries, ID collisions and the shared part budget. The [gateway tests](../internal/gateway/returned_message_test.go) reject reordered retries and preserve the original token evidence. The [simulator test](../engineering/fixture/continuation_test.go) verifies that a fresh peer can answer the third turn from the supplied messages.

In a separate upgrade check, the v0.12.0 and candidate binaries reported matching fingerprints for the stored-turn and projected-query examples. Both read the same schema 018 after the newer binary reapproved the stored-turn site. The v0.12.0 reader rejected the 1.12.0 and 1.13.0 returned-message packages.

A rollback exercise used the candidate binary throughout. A test site first approved a single-message pair (1.12.0, without either count limit), then the shipped 1.13.0 pair. After three turns, restoring the single-message pair as a new revision had two different effects.

- Repeating turn two with one returned message gave HTTP 409 and the original request ID.
- Repeating turn three with two returned messages gave HTTP 400 without a request ID. After reapproving 1.13.0, the same retry gave HTTP 409 and the original ID.

All three original traces remained unchanged across both switches. The simulator received three requests in total. This was a change of package approvals on schema 018. The single-message pair was a test fixture and did not ship in v0.12.0.

These tests use fixed synthetic counters. They do not establish real model costs, cloud compatibility or a provider's storage policy. The example rejects additional fields such as `phase`, `tool_choice` and `parallel_tool_calls`. [Stored text turns](#stored-text-turns) have their own evidence and authorization requirements.

## Single-query answers

Run the [three query examples](packages.md#single-command-text-lookups) from the source root with Go 1.27.5 and the [isolated PostgreSQL test setup](../CONTRIBUTING.md#local-checks). Without the database URL the gateway cases skip. The peers run on loopback and use synthetic data.

```sh
go test -race -count=1 -v -run '^TestLookup' ./internal/protocol ./internal/gateway
```

- [Request checks](../internal/protocol/lookup_context_test.go) exercise the original command and a message with one text part. The query and context share a decoded UTF-8 byte limit. The [gateway checks](../internal/gateway/lookup_test.go) reject a different actor, a changed setting and an oversized input before dispatch. Changing the message on a retry returns a conflict without a second send.
- [Answer checks](../internal/gateway/lookup_answer_test.go) verify one call before the first body write. The example confirms a purchase of 3 test units and charges 7 after successful delivery. An interrupted write preserves the confirmed purchase without posting a customer charge. A missing count, a count of two, an incomplete reply or unexpected fields block the answer. The sent attempt remains unconfirmed and a retry does not contact the peer again.
- On one database, four successive approvals alternated the full and [projected replies](packages.md#project-a-verified-lookup-answer) from package versions 1.1.0 and 1.2.0. Four new operations produced four purchases. Each retry through the alias returned HTTP 409 and the original request ID. The stored receipts were unchanged.

These checks do not establish live search behavior, the accuracy of references or compatibility with a peer that omits usage. The gateway does not fetch the referenced content.


## Stored text turns

The [local example](quickstart.md#try-a-stored-text-turn) uses two ordinary processes and a disposable PostgreSQL database. A local candidate build and the Python standard-library client returned `saved` in JSON and `oak` in a nine-event stream. Two logical requests produced two reference observations, two captures of three test credits and twelve procurement units. A different Key was refused and replay returned the same local receipt. The developer wallet ended at 94 with no holds. The [simulator](../engineering/fixture/continuation.go) uses a two-word vocabulary and keeps state only in its own memory.

With the [test database configured](../CONTRIBUTING.md#local-checks), reproduce the protocol, example and deadline checks from the source root. Database cases skip without the test URL.

```sh
go test -race -count=1 -v -run '^Test(Continuation|ResponseReference|StoredHTTPS|RetainedState)' ./engineering/fixture ./internal/protocol ./internal/gateway ./internal/site ./internal/journal
```

The [gateway checks](../internal/gateway/continuation_test.go) change the preferred target after the first turn. Other requests can move to a cheaper peer. A private turn stays on its original target. A competing observation while the permit waits prevents the send. The [reference checks](../internal/gateway/reference_test.go) also cover missing delivery, repeated IDs, failed terminal commits and a changed resource generation. A separate loopback exercise with `openai` Python 2.53.0 and synthetic account principals used the first response ID directly in the second request. It confirmed two sends to the owner and none to the alternate peer.

An isolated restoration of a paused schema 017 database preserved two earlier receipts. Two normal starts of the candidate on the copy produced one migration 018 record and no invented response references. The older reader refused the upgraded copy. It could open the untouched, stopped 017 source. This test did not replay later 018 writes to an older database.

The [HTTPS approval tests](../internal/site/state_scope_test.go) compile synthetic targets and exercise journal decisions without dialing the configured HTTPS origin. They cover changed credentials, reviewed bindings and the [shorter retention window](../internal/journal/state_scope_test.go). They cannot certify a provider's live session storage, price, billed context, endpoint or deletion procedure.

## Chat tool turns

The [Chat 1.8.0 example](../examples/chat-turns.json) accepts grouped call history, a separate list of new functions and either output limit spelling. Run this check from the source root with Go 1.27.5. It loads the exact site file, compiles the pinned archive, resolves the model and quote, builds an outbound request and reads the supplied JSON and SSE replies without a listener or database.

```sh
go test -count=1 -run '^TestChatTurnsExample$' ./internal/gateway
```

With a [disposable test database](../CONTRIBUTING.md#local-checks), run the integration checks below. Without the database URL, those cases skip. The gateway tests use local HTTP peers and separate test prices.

```sh
go test -race -count=1 -v -run '^Test(GroupedHistory|Turn|LimitAlias)' ./internal/protocol ./internal/gateway
```

- [History](../internal/gateway/grouped_history_test.go) can include parallel calls with results in reverse order. The history-only package rejects a new definition or tool output. A plain text request needs no history grant.
- [New calls](../internal/gateway/turns_test.go) require a fresh declaration for this turn. A response can return two calls to the one allowed function. Streamed arguments can interleave. The first call waits for committed terminal evidence. A missing marker, reused history ID or unauthorized function releases no call payload. See the [field checks](../internal/gateway/turns_contract_test.go).
- [Output limits](../internal/gateway/limit_alias_test.go) use one effective value for both retail and procurement bounds. In the overrun case, the request permits one output token and the peer reports two. The original receipt keeps conflicting evidence, the invoice is withheld and no supplier amount is confirmed. The test advances the hold to expiry and verifies a zero retail release.

A separate local exercise with `openai` Python 2.53.0 used typed Chat messages, two prior results and one new definition. The client read two new calls in JSON and assembled both from six SSE data frames plus the end marker. It reused the JSON message with reversed results and no new definition, then received text. Three accepted requests, two retries, an incomplete history and a request with both limit fields produced three peer receipts and three reconciliations. No external model or function ran.

These checks cover the example signatures and client version. Arbitrary schemas, simultaneous text and call output, private continuations and live provider compatibility remain outside the evidence.

## Request parsing and settlement

The [request benchmarks](../internal/protocol/request_bench_test.go) include short messages, large text and many messages. Also run the [wide object](../internal/protocol/json_bench_test.go) and [guarded response](../internal/protocol/guard_bench_test.go) benchmarks. Report memory and elapsed time separately. An improvement on long text need not carry over to short requests, wide objects or stream fragments.

```sh
go test -run '^$' -bench 'Benchmark(MessageRoundTrip|WideObject|GuardedResponse|GuardedStream)$' -benchmem -count=5 ./internal/protocol
```

With a dedicated test database, the [delivery tests](../internal/journal/delivery_batch_test.go) suppress one terminal write at a time. Confirmation and both rows must roll back together. A [binding failure](../internal/journal/delivery_binding_test.go) leaves delivery pending and returns the connection. The [queue tests](../internal/journal/settlement_batch_test.go) and [account retry](../internal/gateway/settlement_retry_test.go) exercise a failed final update, a preserved hold and a single successful close. The account fixture advances the retry time explicitly.

The [blocked wallet test](../internal/journal/worker_test.go) holds a wallet lock without sending wake-ups. Another wallet must settle before unlock. Each receipt closes once. The test checks progress and ledger effects. It does not measure the exact scheduling delay. Recovery does not resend a model request.

## Public summaries with calls

The [optional annotated profile](packages.md#summaries-and-function-calls) pairs a public summary with a text answer or a closed call group. The [ordered stream checks](../internal/protocol/summary_events_test.go) exercise both branches, part limits and disagreements between fragments and the final envelope. [History tests](../internal/protocol/summary_history_test.go) check permission and ID boundaries. [Metering tests](../internal/protocol/included_output_test.go) exercise missing, conflicting and overlarge output details and inconsistent selector spelling.

The [loopback test](../internal/gateway/annotated_test.go) returns the same completed output in JSON and a 19-event stream. Two calls finish in reverse order. A later request returns both results and declares only one live function. A changed decoded argument copy fails before a send. A valid cancellation after a call opens releases no summary or call payload. The receipt records the interruption and the simulated expiry releases the hold. The next logical request can still use the target. A missing terminal frame cannot authorize capture.

A separate exercise used `openai` Python 2.53.0 against the local gateway and a synthetic HTTP peer. The streaming client collected 19 events, including two summary text fragments. It returned the summary, both calls with decoded arguments, and both results. Three accepted requests, two retries and one conflicting copy led to three peer receipts and three reconciliations. No external model or function ran. This is evidence for the example vocabulary and that client version only.

## Function calls and returned history

The [local function package](packages.md#local-function-example) binds an explicit definition catalog and a closed response shape. [Protocol checks](../internal/protocol/function_events_test.go) cover reversed call completion order, changed names and arguments, missing frames, prior IDs, stopped streams and the retained tail limit. The gateway buffers the function branch until it can verify the complete result. An initial response event can already have been delivered. A client must handle an interrupted body even after terminal validation at the gateway.

[Gateway tests](../internal/gateway/functions_test.go) use PostgreSQL and a deterministic local HTTP peer. The preferred text target lacks the required transport approvals. Preview, admission and replay agree on the eligible target. Two interleaved calls retain their own IDs, arguments and declared order. A partial stream, changed owner or undeclared function releases no function payload. Retrying the same operation does not reach the peer again. The failed stream leaves an unresolved attempt and the simulated expiry releases the customer hold.

In a separate local exercise the Python client `openai` 2.53.0 used its normal JSON and streaming interfaces against the loopback gateway. It read two call items and a twelve-event stream. Its streamed item dump included the extra decoded argument object. The opt-in field accepted a matching copy and stripped it from the outbound history. A changed copy failed before the peer. Two results returned in reverse order with a smaller live catalog produced one text answer. Three requests and two duplicate submissions produced three peer receipts and three reconciliations. This exercise used synthetic data and did not call a remote model or run any function.

These checks cover only the declared text signatures. They do not establish compatibility with arbitrary client versions, automatic server-side continuation, mixed reasoning and tool results, built-in services or arbitrary JSON schemas. Restore earlier package pins through a new approval to remove the capability.

## Stream identity and first text

The [interruption tests](../internal/gateway/interruptions_test.go) distinguish recognized unsuccessful events from protocol errors. They exercise independent supplier review, release on expiry and single dispatch. The [ordered event tests](../internal/gateway/order_test.go) exercise response and item identity, sequence gaps, repeated frames, index changes, text disagreement and cancellation. A received prefix may remain visible when later evidence conflicts. The gateway cannot retract earlier bytes.

The [marker stream tests](../internal/gateway/single_text_test.go) bind an answer to its own invoice. The [early text tests](../internal/gateway/first_text_test.go) require both approvals, a prior role frame, a matching terminal choice and no earlier visible text. They exercise disconnects, invalid final evidence and release without another attempt. Early text changes the number of data frames. It cannot shorten the wait for final counts or authorize a charge.

The [catalog tests](../internal/gateway/account_catalog_test.go) cover two protocols with one public name, target pools, regions, shared suspensions, renewal, expiration and transaction rollback. The [bounded projection test](../internal/site/catalog_test.go) supplies 100,000 repeated model references with 256 targets. Only one target set is materialized per template.

## Single-call records and recovery

The [record tests](../internal/gateway/records_test.go) use a synthetic peer. The connector must report exactly one call, independently of the number of rows. An interrupted client write can leave procurement evidenced without a customer charge. Missing metering cannot authorize a charge or an automatic second attempt.

The [mixed account test](../internal/gateway/account_calls_test.go) starts with the original four account functions. Publishing a call model requires the extension. A token receipt keeps its earlier quote after publication. A managed call reserves 37 account atoms and records three independent procurement units. Removing the model and its settlement function leaves the open request pending. Restoring the function lets the original request settle without another send. A separate case exercises release when usage evidence is missing.

This test changes the catalog within one binary. Follow the [migration instructions](operations.md#upgrade-an-existing-site) before starting it against an existing database.

## Conflicting completion evidence

The [packaged guard tests](../internal/gateway/response_guards_test.go) check explicit nulls and conflicting errors across the shipped Chat, Responses and Messages profiles. The [envelope tests](../internal/gateway/envelope_test.go) cover the separate outer object on the synthetic Beta connector. A protocol guard sees the extracted payload. Only a connector opting into `closed_envelope` also restricts the outer object to its single declared member.

The historical [approval fixture](../internal/journal/testdata/pool-v1/fixture.json) retains its v0.5.1 bytes and fingerprint. Updated examples require new approval. The gateway does not rewrite a previously approved deployment. See [how to upgrade](operations.md#upgrade-response-guards).

## Account authority upgrade

A local rehearsal used the published v0.4.0 Windows amd64 toolkit and a v0.5.0 candidate built with the release flags. A single PostgreSQL 17 instance held two disposable databases. Each writer stopped before another version started. All requests, accounts and peer responses were synthetic.

- The old site had one delivered request and one unknown attempt. A backup restored the original 013 schema in a separate database. Upgrading the working database through 015 preserved the old columns in 23 tables, both traces and the configuration fingerprint.
- On the upgraded site, the original authority was `builtin`. No historical request acquired a managed quote. The path table started empty. Reapproving the current site recorded both paths. An approved alias then returned the same request ID with HTTP 409 and caused no second send.
- The v0.4.0 commands `serve -approved-only`, `bind` and `apply` refused the upgraded schema. The restored old site and the upgraded site released the expired hold independently. A subsequent synthetic termination record allowed a capacity change while the unknown procurement cost remained open.

This exercise did not run mixed-version writers, reconstruct retired paths, transfer balances or test an in-place downgrade. Follow the [upgrade procedure](operations.md#upgrade-an-existing-site).

The separate [account fixture](../internal/gateway/accounts_test.go) exercises an explicitly installed database contract. A delayed permit commit that outlasted the grant produced zero upstream requests. It is not a production billing implementation.

## Direct connection write windows

[Loopback tests](../internal/egress/reuse_test.go) used the standard Go HTTP client connection API with plaintext and a real local TLS handshake. A second request reused a pinned connection. A slow response finished after its write window. The [idle lifetime checks](../internal/egress/reuse_expiry_test.go) use synthetic certificate validity times to check both the leaf and issuer bound, the normal idle cap and rejection of an incomplete verified chain.

A shorter second grant interrupted a blocked upload below the HTTP and TLS writers. The delayed write transferred no additional bytes. A peer closing after receiving the reused request caused no automatic reconnect or replay. Other cases covered TLS name verification, handshake timeout, concurrent requests, incomplete writes and sender isolation.

These checks exercise the local socket write boundary. They do not establish the time a remote service receives an earlier write. See the [existing deadline tests](../internal/egress/deadline_test.go) and [account permit tests](../internal/gateway/accounts_test.go).

## Standalone route aliases

The [HTTP race](../internal/gateway/aliases_test.go) ran two local replicas with independent database pools, one synthetic peer and a shared PostgreSQL database. Sixteen concurrent POSTs split across the canonical and alternate paths used one Key, request body and idempotency key. One succeeded and fifteen returned 409. Both replicas returned the same request ID. The peer recorded one arrival and one acceptance. The recorded charge was eight test credits.

A streaming case retained the request ID across removal and restoration. Delegated credentials, dispatch through the alias, query strings and malformed paths never reached the peer. [Publication tests](../internal/site/aliases_test.go) removed all routes, rejected new owners for both old primary and alias paths and restored the original bindings. The tests used a fresh schema. Pre-migration route history and upstream proxy behavior require a [separate check](operations.md#upgrade-an-existing-site).

## Separate cache write accounting

The [Messages exercise](../internal/gateway/cache_write_test.go) ran against a synthetic loopback peer and disposable PostgreSQL. Each of one JSON and one phased SSE request reported two ordinary inputs, one cached read, three cache writes and four outputs. The [example rates](../examples/messages.json) produced the following results per request.

| Quote | Maximum | Confirmed |
| --- | ---: | ---: |
| Test wallet | 38 | 30 |
| Procurement | 28 | 20 |

Two replays caused no additional sends. The control summary counted six writes. In a separate run, one extra write exceeded the combined input limit. Neither invoice settled automatically and the next request found no eligible target. The [protocol tests](../internal/protocol/cache_write_test.go) cover cumulative and incremental duplicates, conflicting totals, unknown dimensions and incomplete streams. The [browser fixture](../web/tests/console.spec.ts) checks sparse hourly counts and receipt rendering using synthetic control responses. These checks do not establish compatibility with a live provider, cache lifetime pricing or paid billing.

## Client model discovery

[HTTP tests](../internal/gateway/discovery_test.go) exercised the opt-in collection and public-name lookup against disposable PostgreSQL. Two protocols shared one name. Key, target-pool, region, connector suspension and live account restrictions narrowed what callers saw. Unauthorized details returned the same error as absent names. The original catalog still returned one granted name. The synthetic peer received no requests and no reservation or account hold was created.

The combined Responses 1.3.0 test used the same approved site and Key to discover `grove` and submit a completed call and result pair. With nonzero synthetic rates the request settled for three retail units and five procurement units. A subsequent reply containing an unauthorized tool list inside a text item returned HTTP 502 without exposing that list or posting a second retail charge.

An account lookup waited on a publication lock while a separate transaction revoked access. The read returned 401 after the lock was released. Unpublished and stale configurations and a missing account routine returned 503. [Package tests](../engineering/boundaries_test.go) reproduced the original and new archives byte for byte. No external model catalog or SDK compatibility was tested.

## Public summary release

The [protocol cases](../internal/protocol/public_summary_test.go) show why a tag allowlist alone cannot authorize an entire item. Tests exercise public summaries before, after and between answer items, exact selection, aggregate limits, malformed siblings and usage conflicts. The narrower [output contract](packages.md#public-summaries-at-completion) rejects additional fields at every level.

The [loopback gateway test](../internal/gateway/public_summary_test.go) inspected the database when the first summary bytes were written. JSON and named SSE both had committed completion and verified usage before that write. The meter recorded two ordinary inputs, one cached read and one output. Both invoices settled at three test units per request. Replays caused no additional sends. Unselected summaries, unauthorized tools, an unapproved incremental event and an interrupted stream left one unknown attempt and no posted charge. This is synthetic structural evidence only. It does not certify any provider's content classification, live stream format or client support.

## Constrained request options

The [gateway exercise](../internal/gateway/options_test.go) submitted a completed call history, enum object and explicit false flag through an alias. The peer received one valid request. Synthetic preview, admission and recorded replay agreed. Repeating through the canonical path with reordered fields returned the original identifier. A different approved enum value or dropping the flag conflicted without another send. An unapproved JSON reasoning item and named summary event each failed before release.

[Parser and mapping tests](../internal/protocol/options_test.go) cover the 4,096-byte object boundary, exact booleans and renamed fields. [Packing tests](../internal/bundle/bundle_test.go) reject connector declarations that differ from the protocol. These checks used synthetic data and a loopback peer. They do not establish provider support for any particular reasoning behavior.

## Completed function history

A [loopback gateway test](../internal/gateway/history_test.go) used PostgreSQL, two connectors sharing the same protocol and synthetic client-supplied history. The preferred connector lacked history permission. The authorized peer received one JSON and one streaming request in the original item order. Both followed the single-attempt tool rule. Each receipt showed two ordinary inputs, one cached read and one output. Both retail and procurement recorded three test units per request. Replaying the same request returned its original ID. Changing a historical result under the same idempotency key conflicted without another send.

A [control API test](../internal/gateway/history_preview_test.go) compared synthetic previews, live HTTP admissions and recorded replays for completed history, plain text and an existing live-definition protocol. Candidate exclusions, quoted costs, rules and selected targets agreed in all three scenarios.

Undeclared names, file results, live tool definitions and tool selection failed before dispatch. Unapproved function items in a JSON result or an SSE progress event failed before release. [Parser tests](../internal/protocol/history_test.go) cover parallel groups, ID reuse, byte and count limits, alternate field names and repeated outbound mapping. No actual function, model or external service was contacted. This evidence excludes generating new calls or assembling function events from a named stream.

## Multi-turn text inputs

A [gateway test](../internal/gateway/names_test.go) with disposable PostgreSQL and a loopback HTTP peer exercised the optional [text part declarations](packages.md#request). The original profiles rejected both new arrays. After a site update, one Chat request and one Responses request using the same public name reached the peer with the expected native model and ordered messages. Replays, swapped part kinds, malformed fields, media and unauthorized tools produced no additional sends. Restoring the original pins rejected both arrays again.

[Protocol tests](../internal/protocol/items_test.go) cover alternate wire names, top-level renaming, string input and the request-wide part limit. [Repacking](../engineering/boundaries_test.go) checks both sets of archives byte for byte. The gateway exercise used JSON responses from a synthetic peer. It does not establish live peer compatibility, tool history or continuation support.

## Standalone sharing and upgrade

Two independent Windows processes shared one PostgreSQL database in a v0.4.0 rehearsal. Two Keys drew from the same 10,000 test credits. Two protocols used the same caller-facing name, different internal IDs and different prices. Each target allowed two concurrent permits. Their common pool allowed one. Only synthetic requests reached a local peer.

| Outcome | Admitted requests | Peer arrivals | Test credits spent | Confirmed supplier units | Unresolved upper bound |
| --- | ---: | ---: | ---: | ---: | ---: |
| Completed Chat | 2 | 2 | 300 | 360 | 0 |
| Completed Responses | 3 | 3 | 990 | 870 | 0 |
| Process stopped midstream | 1 | 1 | 0 | 0 | 364 |
| Pool full | 5 | 0 | 0 | 0 | 0 |

The final wallet held 8,710 available and zero reserved credits. The journal contained 22 retail movements. The interrupted attempt still occupied a slot after its customer hold expired. Six invalid confirmation cases failed. An operator recorded evidence after observing the stopped process and the end of the synthetic upstream operation. Repeating that confirmation while a new attempt was running did not release the new attempt's slot. The original outcome stayed unknown and its purchasing obligation stayed open.

A separate run used a published v0.3.3 Windows toolkit, a candidate built with the v0.4.0 release flags and a disposable database. After all writers stopped, a restored backup retained the old schema. Upgrading the working copy from migration 010 to 013 preserved the checked content of the original columns in 22 tables, the site fingerprint and the old idempotency results. The v0.3.3 commands `serve -approved-only`, `bind` and `apply` rejected the upgraded copy when restarted. Assigning a previously published Key to a shared wallet failed. A target with an unresolved earlier attempt could join a pool only after an independent termination record. Its outstanding maximum of 32 supplier units was unchanged.

These exercises do not demonstrate a cross-product migration, verify the authority of external evidence or show that a live database can be downgraded. See [model and credit isolation](../internal/gateway/names_test.go), [wallet competition](../internal/journal/wallet_test.go), [shared slots](../internal/journal/capacity_test.go) and [operator visibility](../internal/control/sharing_test.go).

## Standalone recovery and request work

A Windows x64 rehearsal compared the v0.3.2 source and the v0.3.3 candidate with local PostgreSQL. Each run used a fresh database. Half the requests had verified usage and a recorded downstream write. The other half had been canceled before dispatch. All were due before the workers started. No notifications arrived during the first two cases. The clock ran from worker launch until a separate reader observed zero pending requests. It excludes fixture setup and the wait for receipts to become due.

| Already due | Workers | v0.3.2, two runs | Candidate, two runs |
| --- | ---: | --- | --- |
| 256 | 1 | 3.051 s, 3.046 s | 0.224 s, 0.210 s |
| 512 | 2 | 3.074 s, 3.072 s | 0.274 s, 0.244 s |

The order was old, new, new, old. Each run produced the expected capture and release counts, spend, available balance, attempt count and zero remaining holds. [Worker tests](../internal/journal/recovery_test.go) cover the last empty check, failed commit, full batch and cancellation.

In a separate case, one client scheduled 100 new verified writes five milliseconds apart during a two-worker recovery of 512 receipts. Notifications kept both versions busy. All four runs finished in about half a second, including the 495 ms scheduled arrival window. The new calls took 4.8–5.0 ms at P95 in the old runs and 6.0 ms in both candidate runs. These times cover journal operations from admission through recording a downstream write, with no network call to a model. Check database contention under your own workload.

A separate standalone exercise used a local HTTP peer, the candidate Windows binary and a fresh database for each case. With a 160-second request deadline, a 512 KiB message completed in 132 seconds with 1,320 ordered content frames, verified usage, a single terminal marker and one customer capture. In two cases with ten-second deadlines the client disconnected or the process stopped abruptly during output. A third case hit its three-second request deadline. Each customer hold expired without a debit. The corresponding procurement obligations remained unresolved. Each of these four cases and a short control received two same-key retries. All ten returned HTTP 409 with the original request ID. The peer received one request per case.

Strict input validation still runs before dispatch and on the rebuilt request. The candidate avoids an extra array copy and reuses a decoder for repeated field lookups within a single event. The [array](../internal/protocol/items_test.go), [event](../internal/protocol/cursor_test.go), [target selection](../internal/site/candidate_index_test.go) and [transaction](../internal/site/grant_lifecycle_test.go) tests cover these boundaries. This exercise does not measure external model latency or guarantee a throughput improvement.

## Shared connector suspension

In v0.3.2, [synthetic responses](../internal/gateway/suspension_test.go) with missing usage, conflicting counts or a missing stream terminator stop further admissions to every target of the affected connector. A second connector sharing its protocol remains usable. [Two database pools](../internal/journal/suspension_test.go) exercise a planned attempt, waits for an attempt row and a connector lock, a policy edit and explicit resource reapproval. [Dispatch checks](../internal/gateway/dispatch_test.go) suspend a target during the ingress approval wait. The gateway records a spent permit, no provider response and zero cost for the withheld send.

A drained Windows upgrade rehearsal used the published v0.3.1 binary followed by a local build of the v0.3.2 request path. Before upgrade a second deployment of the same connector served a request after the first deployment lost its usage evidence. Starting the new binary with `-approved-only` left all 22 compared tables unchanged. Repeating the old request returned its original ID with HTTP 409. A Key restricted to the suspended connector received HTTP 503. Neither request reached the peer. An independent connector served a new request, and a full reapproval restored the tested deployment. The original 20 test units of unresolved procurement remained pending throughout.

An additional two-instance test used a shared database, two handlers, two connection pools and a synthetic ingress. A missing usage record or a stream ending cleanly without its terminal event suspended a sibling during approval. The peer received no request from that sibling. When recording zero cost failed, both commitments remained unresolved. In a separate successor exercise the verified first refusal retained its fee of 2 test units and the withheld second attempt cost zero. These exercises did not run an external billing service.

These checks cover one approved site and its named connectors. They cannot detect every upstream contract change or recall an attempt after the final local decision.

## Owner preset display

The v0.3.1 control tests exercise explicit user-facing names, unnamed presets, rejected grant entries and revocation on file replacement. The [browser suite](../web/tests/console.spec.ts) checks that a current preset outside the selectable list remains visible but cannot be chosen, and that a display label does not replace the original ID on submission. [Studio](../web/verify-studio.ts) checks a single-Key change, a region exclusion, group impact and rollback. These are scripted checks with synthetic identities. They do not measure human task completion rates.

## Isolated delegation and procurement

These v0.3.0 checks use test balances and local service identities.

| Question | Reproducible evidence | Limit |
| --- | --- | --- |
| Can a service stop a queued send? | [Dispatch tests](../internal/gateway/dispatch_test.go) require a fresh approval, reject missing, stale and repeated grants, and check that no model call occurs on timeout. [Delayed writes](../internal/egress/deadline_test.go) cannot cross the earlier write deadline. | Same-host, direct HTTP/1.1. A grant already issued is in flight. A working control path and synchronized clocks are necessary. |
| Can an error close the wrong receipt? | [Admission tests](../internal/gateway/no_admission_test.go) cover concurrent reuse, a lost acknowledgement, a competing admitted request and the absence of a proof. [A blocked write](../internal/gateway/receipt_wait_test.go) rolls back after expiry. | Unverified delivery may still require manual review. Never infer a waiver from an HTTP status alone. |
| Is a late supplier bill still visible? | [Ledger tests](../internal/ledger) and [attempt statement tests](../internal/journal/statement_test.go) exercise replay, conflicts, original booking months, excess recording and a stop on new purchasing. | These checks use synthetic statements. The operator must independently verify each supplier document. |
| Do old approvals survive an upgrade? | [Migration tests](../internal/database) check existing obligations, assigned receipt numbers and refusal to start writers with a mismatched migration history. [Publication tests](../internal/site/release_wait_test.go) exercise readers blocked by a concurrent publisher. | Rehearse on a restored copy before migration. Mixed-version writers are unsupported. |
| Does a partial permit become spendable? | [Batch tests](../internal/journal/batch_test.go) force each permit update to affect zero rows and verify the request, attempt and procurement commitment together after rollback. | A committed permit with no conclusive result remains pending. |

An offline upgrade rehearsal started from a populated v0.2.1 database. Four non-migrating commands refused the older migration history without modifying it. Normal startup advanced the migration count from seven to ten while retaining the original release, outstanding purchases and receipt assignments. A separate restore matched all 22 tables compared. This was a drained upgrade.

A separate two-service experiment used 8 KiB synthetic user messages, a 100 ms first event, a 400 ms final event, cold client connections and one slot per arm. Both arms completed 100 of 100 steady pairs on each of two Linux machines. The paired first-event increase was 102.32 ms and 26.69 ms at P95, both above the predeclared 25 ms target. The machines had different background load and local database images. The experiment establishes no production capacity or real-provider latency guarantee. Earlier single-service results below do not measure this second hop.

## v0.2.1 output checks

Two independent agents worked from the released v0.2.0 CLI, public documentation and synthetic examples. One installed a new connector with separate input and cache counters and a shared protocol. The other wrote a policy with different session premiums for streamed and non-streamed text. All 20 recorded decisions matched the policy replay. Changing one Key and restoring inheritance left its peer unchanged.

The connector trial also exposed two output problems. A peer could volunteer tool calls to a plain text request. A completed standalone response could surface counts that the journal later rejected at the quote boundary. The revised Chat protocol declares complete tool output and an exclusive finish signal. The [gateway tests](../internal/gateway/tool_output_test.go) reject unsolicited actions, including case variants and invalid stream branches. Separate [delivery tests](../internal/gateway/usage_test.go) check that the final committed evidence controls the invoice shown to the caller. Independent usage deltas and phased opening counters keep their provisional meaning.

The [visit budget test](../internal/protocol/path_checks_test.go) checks the 2,048-visit boundary. Each guard consumes visits even on shared paths. A separate [benchmark](../internal/protocol/guard_bench_test.go) measures 24 guards with shared paths. Run `go test ./internal/protocol -run '^$' -bench=Guarded -benchmem` to measure scanning and allocation on your hardware. These are in-process fixtures. They cannot establish an end-to-end service latency.

## v0.2.0 additions

| Exercise | Observed result | Limit |
| --- | --- | --- |
| Independent connector author | Two runs of 42 HTTP scenarios on a frozen earlier host. Deliberately approving an incompatible cache convention for identically named fields understated usage. Samples matching the approved convention were correct. | An independent agent used public documentation, the CLI and examples. The current [connector contract](packages.md) supports a separate upstream meter and a known-answer sample. Operators still need to confirm the provider’s actual convention. |
| Independent policy author | 18 logical requests, 20 peer receipts and 16 simulated acceptances. Static predictions matched 16 decisions. Replaying the facts recorded at admission matched all 18. | Two requests observed a suspension missing from the static scenario. The author also needed a limit on the extra cost of session affinity. The new rule supports `max_affinity_premium`. These agent exercises do not measure human usability. |
| Management | Tests block the final publication write, revoke the grant and verify that bindings, approval, publication and rollback leave no new revision. A dedicated unsigned decimal representation preserves large replay seeds. | A grant change after the last check cannot undo an already authorized commit. |
| Web clients | 22 browser cases on synthetic API fixtures cover editing, out-of-range values, uncertain write receipts, keyboard interaction, scope selection and rollback. A separate [Studio check](../web/verify-studio.ts) exercises the actual sites with PostgreSQL. | Synthetic local identities only. No general workflow canvas or commercial tenant authentication. |
| Integration | A strict service identity has one send permit for a scoped delegation, separate cancellation and a separate ingress receipt. The test suite covers replay, authority conflicts and zero local retail posting. | No third-party gateway, actual upstream subscription, customer charge or service-level objective is certified by these checks. |

## v0.1.0 baseline

The following sections describe the first standalone evaluation. Recheck the relevant workload and artifacts for every release.

## What was exercised

| Surface | Evidence | Limit |
| --- | --- | --- |
| Bare host | Empty configuration started on PostgreSQL. Unknown POSTs failed without dispatch. The binary dependency check rejects provider SDKs and test peers. | Package authors must still review data semantics. |
| Local inference | A CPU-only local inference server with a small quantized model served both example text routes. Ordinary JSON and SSE produced the requested text and verified usage. Each same-key replay returned HTTP 409 and the original ID. | The tested scope covers two specific text profiles. Other SDKs and options require their own checks. |
| Two instances | Sixteen HTTP submissions with one scoped key produced one logical request. Alpha declined, Beta accepted. There were two peer receipts, one execution and one capture. | Independent handlers and database pools shared a single local PostgreSQL writer. |
| Output safety | A witness queried PostgreSQL from another connection during the success write. Both JSON and SSE already had terminal and usage evidence with delivery pending. Interrupted tool output never switched providers. | Local writes do not prove remote consumption. |
| Settlement | Starting at 100 credits, reserve 10, capture 8 and release 2. The final wallet had 92 available and zero held. Two competing procurement commitments of 8 against 10 allowed one. | Integer test credits only. No production invoice integration. |
| Authorization | Tests exercised a key-specific rebind, stale publication, resource revocation, cross-key denial, isolated service identities and a delayed session write. Delegation created zero retail entries. | Service-key trials do not qualify an existing gateway for paid use. |
| Data portability | A database dump of the crash trial was restored to a fresh database and opened read-only. All 14 table snapshots matched. The original receipt and wallet were readable. Twelve exported movement rows summed to 8 spent and zero held. | No cross-region recovery or zero-loss guarantee. |
| Packaging | Linux CI builds the host in a non-root image, runs with a read-only filesystem and uses a loopback simulator. Release assembly compares each Linux binary with its counterpart in the image. | Only the Linux amd64 image runs in this CI smoke test. |

## Reproduce the automated checks

Use [the contributor instructions](../CONTRIBUTING.md#local-checks) for the disposable database setup. The test database login must have `CREATEDB`. Confirm the verbose test output contains no skipped database fixtures.

```sh
go test -count=1 -v ./engineering ./internal/protocol ./internal/site
go test -race -count=1 -v ./internal/ledger ./internal/journal ./internal/gateway
go test -run '^$' -bench . -benchmem ./internal/policy ./internal/protocol
go test ./internal/protocol -fuzz '^FuzzParse$' -fuzztime 20s
go test ./internal/meter -fuzz '^FuzzBound$' -fuzztime 12s
```

The [synthetic peer](../engineering/fixture/peer.go) uses the first message's content to select a fault. Use the [fixture site](../examples/fixture.json), fresh idempotency keys and `max_tokens` set to 4. A failed semantic check can [suspend all targets sharing a connector](operations.md#connector-suspension). Reset the isolated site between independent drift cases.

| Content | Expected result |
| --- | --- |
| `ok` | Ordinary JSON or a complete stream. Input 5 includes 1 cache read, plus 4 output. |
| `decline` | Alpha refuses before execution. An ordinary request under `session` can use Beta. A tool request or `once` stops after Alpha. |
| `unknown` | Unverified service error. Stop with no successor. |
| `partial-tool`, streaming | One incomplete tool call, then interruption. No success marker. |
| `truncated`, streaming | An early finish signal without the required end marker. The host withholds success. |
| `missing` or `conflict` | Preserve untrusted metering state. Block automatic retail capture and suspend the connector. |

## Process interruption drill

Two separate gateway processes used the same executable, local site and database in succession. The original process was forcibly stopped at six boundaries. Test-only delays in the disposable database held transitions open. The successor tried the same idempotency key and ran the recovery worker. All six repeats returned HTTP 409. No recovery made another upstream call.

| Last observable boundary | Peer received | Durable result after recovery |
| --- | --- | --- |
| Permit transaction uncommitted | 0 | Canceled, released |
| Send committed, peer received | 1 | Unknown, released on expiry |
| First content written | 1 | Interrupted, released on expiry |
| Terminal transaction uncommitted | 1 | Interrupted, no success marker, released on expiry |
| Terminal committed, delivery transaction uncommitted | 1 | Delivery unknown, released on expiry |
| Delivery committed, settlement uncommitted | 1 | Written, captured once |

The six-case wallet moved from 500 available to 492 available, zero held and 8 spent. Two confirmed attempts accounted for 26 procurement units in total. Three unresolved procurement obligations remained pending. The [journal tests](../internal/journal/journal_test.go) separately force recovery deadlines without terminating a process.

## Local load baseline

These measurements are diagnostic samples from development on a Windows x64 workstation with an Intel Core i5-12600KF, 32 GiB RAM and PostgreSQL 17.10. The synthetic upstream waited 100 ms. The gateway had four Go execution threads per process. All cases used a single local host and a shared test key. Results include loopback HTTP and database contention.

- A 180-pair alternating direct and proxied SSE run used an 8 KiB text payload. The P95 of paired first-output differences was 10.06 ms in the initial trial. This was measured before further changes to the admission transaction.
- A second trial with a Go load client sent 1,600 requests per configuration at 64 concurrent clients. All completed. One replica delivered approximately 399 requests per second and two delivered 306. This workload did not show a throughput gain from adding a second process. Shared admission locks remained a bottleneck.
- At 120 clients against two processes, 2,281 of 2,400 completed and 119 received HTTP 503. Returning to eight clients completed 160 of 160. The run ended with zero open receipts and 9,515 recorded captures matching 9,515 accepted synthetic calls.
- A 90-second stream completed. A canceled client and a non-reading client each interrupted one upstream call, in about 0.08 and 10 seconds respectively. A subsequent ordinary call succeeded. A 1 MiB input passed. Declared 16 and 64 MiB inputs were rejected with HTTP 413.

These are closed-loop local measurements, with different clients for the paired and concurrency runs. They do not establish an internet-facing throughput target, production latency or linear scaling.

## Remaining gates

The project supplies two synthetic connectors and policy composition fixtures. Automated replacement tests cannot establish that an unfamiliar external author can complete the same task without help. Independently authored packages, unrelated operators and production migrations need separate evidence.

In an isolated experiment two legacy ingress builds both submitted a second request after removing a rejected output limit. Conflicting usage sources produced different accounting. Keeping only one upstream account did not preserve an end-to-end idempotency guarantee. A real delegation adapter must durably claim the intent, control every send, propagate cancellation, verify exact usage and reconcile the original retail record before any customer traffic is considered.
