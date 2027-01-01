# Author a package or a policy

[Quick start](quickstart.md) · [Operator guide](operations.md) · [Verification](verification.md)

The first contract, `legato/v1`, supports bounded request and response mapping within one protocol. Packages contain no executables, network locations, credentials, scripts, or dependencies fetched at runtime. Start with the [chat protocol](../examples/packages/chat.json) and one of its connectors, [Alpha](../examples/packages/alpha.json) or [Beta](../examples/packages/beta.json).

## Connect another endpoint

1. Copy `examples/packages/beta.json` to a new file. Give it a new `name`, `author`, `version` and `license`. Change `spec.path` and the optional response envelope or credential header. Keep only supported capabilities.
2. Pack against the original protocol. Choose a new output file. The command refuses to overwrite an existing archive.

```sh
legato pack -protocol examples/packages/chat.json -connector my-connector.json -out my-connector.legato
```

3. Give the operator the archive, checksum, original declarations and synthetic input and response samples. The operator reviews the change and pins the full SHA-256 digest alongside the relative file in `archives`. A package cannot approve itself.
4. Add a target using that connector's name and the correct public model. Locally bind the endpoint and credential reference. Run `legato check -config site.json`, then exercise the new site against synthetic traffic in a separate database before [activating it](operations.md#publish-and-roll-back).

A single archive is one strict UTF-8 JSON document of at most 128 KiB. It carries `format`, `protocol`, `protocol_sha256`, `connector` and `connector_sha256`. Use the CLI to produce the exact serialization. The connector digest includes the protocol digest. Reusing a published name and version with different content is rejected at activation, even if the new file has a valid pin. Updating a protocol also requires updating dependent connector versions.

Two connectors can share one protocol digest. The protocol owns the public POST route. Removing one connector and its targets preserves the other route. Two different protocol digests cannot claim the same POST route or protocol name in one site. Omit the final unused protocol's models and grants when removing all of its archives.

## Common fields

Each section requires `name`, `author`, `license`, `version` and `spec`. Use ASCII letters or digits for the first character of an identifier and letters, digits, dots, underscores or hyphens thereafter. Identifiers have at most 96 characters. Use three unsigned version components, for example `1.2.0`. Use a license identifier you are entitled to publish.

Use a fixed absolute path, for example `/text/generate`. Segments accept letters, digits, underscores, hyphens and interior dots. The optional [fixed text action](#fixed-text-action-on-loopback) also permits a single colon in the last segment of its two approved POST paths. The maximum is 256 bytes. The host rejects empty segments, traversal, percent escapes, templates, fragments, query strings and the reserved `/_legato` prefix, `/readyz` and `/livez`. An [event action](#fixed-text-action-streams) can require a separate literal format query. Inference uses POST. Only [model discovery](#model-discovery) can declare read-only GET operations.

A field name starts with an ASCII letter or underscore and contains at most 64 letters, digits, underscores or hyphens. A selector is a dot-separated sequence of up to eight field names or a `0` selecting the first array element. No expressions or wildcards are evaluated.

| Section | Field | Meaning |
| --- | --- | --- |
| Protocol | `path`, `auth` | Public route and a single credential header. The header uses `Authorization`, `Api-Key`, an `X-Api-` prefix or an `-Api-Key` suffix. Its prefix is empty or `Bearer ` with a trailing space. |
| Connector | `path` | Relative to the operator's origin. No input can change the origin or path. |
| Connector | `auth` | Optional outbound credential header with the same syntax. The host injects the exact locally bound secret. No caller headers are forwarded. |
| Connector | `envelope` | Optional top-level object field to unwrap on every successful JSON body or JSON data frame. A literal end marker stays unwrapped. |
| Connector | `closed_envelope` | Set to `true` only with `envelope` to require that payload to be the sole outer field. Omit for the legacy behavior. |
| Connector | `tools`, `streaming`, `call_history` | Booleans, off by default. The protocol must declare matching support. History and new tool calls have separate permissions. |
| Connector | `decline` | Optional pre-execution refusal certificate described below. |

### Model discovery

An optional `spec.discovery` on a protocol declares an authenticated GET collection at `path` and a detail lookup at that exact path followed by a slash and one public model name. Both inherit the protocol's credential header. The [sample site](../examples/discovery.json) installs the [Chat](../examples/packages/discovery/chat.json) and [Responses](../examples/packages/discovery/responses.json) packages. This is the Chat declaration.

```json
{
  "path": "/v1/models", "items": "data", "id": "id", "tag": "object",
  "list": "list", "item": "model", "labels": "protocols", "label": "chat-completions"
}
```

- `tag` names the discriminator field. Its two literal identifier values `list` and `item` must differ. `items` names the array of entries. `id` names the public model field. No other model attributes or inferred timestamps are included.
- Optionally declare `labels` and `label` together. `labels` names the array of caller-visible protocol identifiers. `label` is this protocol's public identifier. Omit both for a response without this extension. All field names must be distinct even ignoring case.
- Sharing a discovery path requires identical authentication and output declarations except for unique public labels. Other discovery paths cannot nest or collide, including case-only variants. Keep the namespace separate from inference routes, aliases, control and reserved paths. A protocol without a matching declaration contributes no models.

The Responses 1.3.1 discovery example retains the [completed function history](#completed-function-history) input contract and text-only output guards from version 1.2.1. Its [connector](../examples/packages/discovery/local-responses.json) explicitly accepts that history. Discovery alone grants no permission to submit history or receive new calls.

Publish a new protocol version and repack all dependent connectors before approving replacement pins. To remove discovery restore the earlier approved pins in a new revision. Existing request receipts are unchanged. See [authorization and examples](operations.md#client-model-discovery).

### Connector-specific mappings

A connector may declare up to four fixed `headers` whose names end in `-Version` or `-Revision`. Values are single ASCII labels without whitespace. A `session_header` ending in `-Session` or `-Session-Id` carries an opaque, target-specific identifier. Without an approved personal affinity hint it is scoped to one request. Names are ASCII and compared without regard to case. Header names with underscores or reserved proxy, forwarding, control and transport prefixes fail validation on either side. Recheck previously installed archives before upgrading. Replace any invalid header with a compatible peer contract or keep the original host isolated until the publisher supplies one. Outbound requests identify the gateway via User-Agent. Credential and metadata destinations cannot collide. No credentials or body fields may be inserted into a URL.

For a same-protocol peer, `"rename":{"max_tokens":"max_completion_tokens"}` changes an existing outbound field. It cannot overwrite a declared field, use an undeclared source, duplicate destinations (including case-only variants) or introduce a new value. The final mapped bytes are validated using the corresponding destination field names. Usage projections cannot overlap content, finish, tool or event selectors. The original operation, effective output limit and quoted units stay fixed.

A trusted relay may opt into `attempt_header`, a name of the form `X-Relay-Attempt-Id`. The value is the host-generated 32-character lowercase hexadecimal physical attempt ID. It is distinct from a session hint, logical ID and caller identity. Do not bind this field to an ordinary peer that does not need it.

### One measured PNG

The [image trial](../examples/png.json) installs two independent operations with the same public name. The [first](../examples/packages/png/draw.json) accepts a text description. The [second](../examples/packages/png/change.json) also requires one inline PNG. No service is started by loading either archive. Use [these isolated tests](../internal/gateway/image_test.go) to exercise both operations with a local HTTP peer.

```json
{"model":"canvas","prompt":"test","size":"1536x1024","n":1}
```

The protocol and connector must both declare the same `single_image` object. Set `content_type` to `single_png`, `default_limit` to 1 and the usage unit and mode to `image` and `measured`. The approved size is exact and each edge is between 1 and 2048 pixels. The size field contains the two decimal dimensions joined by a lowercase `x`. Omit the output count or use the integer 1. The UTF-8 length of the nonblank prompt must fit `max_input` and the 16 KiB protocol limit. Set the site's `max_output` to 1. Each target and model needs its own explicit image price, for example `{"image":14}`. This is a price for one approved output, independent of the HTTP request count.

When `source` is declared, the named field is mandatory. Its value starts with `data:image/png;base64,` followed by standard padded Base64. The entire JSON request must fit 2 MiB. Those original pins refuse file paths, external URLs, additional outputs, multipart bodies and streams. The host rewrites only the model. Both connectors in the sample require a credential-free loopback target.

The bounded JSON reply must include a positive integer creation time in Unix seconds and one result item. The field declared in `usage.path` inside that item holds a Base64 PNG without a data URL prefix. If an optional model or size is present it must match. No additional keys are accepted. The [connector example](../examples/packages/png/local-draw.json) includes a test raster and its expected invoice. The meter requires a complete non-animated file of the approved width and height. A mismatching or incomplete output is withheld. Delivery failure after verification retains the supplier obligation. A customer charge requires written delivery.

The sample uses a test wallet. A managed site must explicitly opt into the [single-image account extension](account-v1.md#single-image-extension). Ordinary token or call quotes and delegation cannot authorize an image. The two operation paths have different receipt scopes. Retrying on an approved alias of the same path must return the original ID. To remove the operations, drain work and [approve the earlier package pins](operations.md#publish-and-roll-back) in a new revision. Retain the original receipts and any pending supplier charges.

### One PNG as a form

The [form example](../examples/png-form.json) keeps generation unchanged and replaces only the edit pair. Set `multipart` to `true` inside each `single_image` profile in the [protocol](../examples/packages/png-form/change.json) and [connector](../examples/packages/png-form/local-change.json). This requires a source field. Use a stable `Idempotency-Key` for each logical edit with this pair, including JSON edits. A new key can authorize a second purchase.

This opt-in accepts a bounded subset of `multipart/form-data`, with one literal boundary parameter (1–70 letters, digits, hyphens or underscores), CRLF framing and a final CRLF. Use one named field each for the approved model, prompt and size. The optional count must be the string `1`. Field names come from the protocol. Every text part has only `Content-Disposition: form-data; name="FIELD"`. For the one required source add a quoted filename without path separators and exactly one `Content-Type: image/png` line. The filename is discarded. No additional fields, repeated parts, encoding declarations, masks, source arrays or URLs are supported.

The content type is limited to 128 bytes, each part header to 1 KiB and the form to five parts. Both the whole form and its normalized inline JSON must fit the original 2 MiB request limit. The prompt keeps its original UTF-8 byte limit. The source is checked as one complete still PNG within 2048 pixels per edge. The caller's PNG bytes are preserved. This is an input adapter only. The outbound connector sends the approved inline JSON format. Confirm that the peer supports it before use.

A changed multipart boundary, part order or filename does not change request identity. The exact PNG bytes, model, prompt, approved size and presence of the count remain significant. Returning an earlier receipt never replays its output bytes. One metered result and written delivery still govern the charge. Reapprove both declarations after upgrading all readers. To withdraw the form, drain affected requests, approve the earlier pair and retain all receipts.

### Direct HTTPS for one PNG

Keep the original loopback pair for local tests. For a peer with exactly the approved operation, publish a distinct connector and version, for example `direct.draw` at `1.1.0`. Keep the original protocol, matching `single_image` declaration, fixed outbound path and verified meter sample. Add only the connector credential slot, for example `"auth":{"name":"Authorization","prefix":"Bearer "}`. Repack and independently approve the new archive digest and local target. An unauthenticated connector stays on loopback. No connector can select a host, secret, proxy, redirect, second attempt or additional request field.

Require the [image account extension](account-v1.md#single-image-extension), an approved model grant and a positive image procurement price. Bind a direct HTTPS origin, [approved public IPs](operations.md#egress-and-cost), an upstream credential reference and a capacity pool. Set a finite approval deadline and a non-test procurement budget covering at least one image. Do not set a proxy, local address or stored-context scope. Confirm the provider contract and charging rules independently before sending any real input.

Supply one stable `Idempotency-Key` per logical request. Retrying the same intent through its approved path alias returns the original receipt ID without purchasing another output, even after a target change. A changed body conflicts. Never submit a fresh key to resolve an uncertain delivery. To withdraw access, drain work and [reapprove the prior pins](operations.md#publish-and-roll-back). Keep the original quote, receipts, open purchases and settlement routines.

[Offline approval and journal checks](../internal/gateway/direct_image_test.go) and a [synthetic TLS test](../internal/egress/direct_image_test.go) exercise the contract. These checks do not establish compatibility with an external service.

### Fixed text action on loopback

The [sample site](../examples/action.json) uses the public name `shared` for Chat and a separate synchronous text operation. Only standalone callers granted the corresponding internal model may use that operation. Authenticate with the existing gateway bearer key. A query string or a provider credential cannot authorize the request.

The [protocol](../examples/packages/action/text.json) binds one literal POST path, `/v1beta/models/shared:generateContent`. In this profile `request.model` is the public name in the final path segment. The [connector](../examples/packages/action/local.json) binds its own literal path, `/v1beta/models/native:generateContent`. Its `action_model` must match both the final segment's model and the target's native name. Both paths use the same action after the colon. This action follows the field-name syntax. Neither path is a template. The supplied connector omits `auth`. It can reach only a direct target pinned to `127.0.0.1` without a proxy or an upstream credential. Run `./tools/legato-simulator -action` as described in the [quick start](quickstart.md#retry-a-fixed-action).

```json
{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"maxOutputTokens":4}}
```

Set `content_type` to `single_text` and declare `fixed_action`. Accept one item in `request.content`, with the declared sender in `actor` and a single part in `parts`. Each part contains only `text`, a nonblank string of at most 64 KiB after UTF-8 decoding. The only other top-level field is `settings`, an object containing just the positive integer named by `request.limit`. Use `default_limit: 0` to disable defaults. Forward the checked body unchanged. No extra fields, tools, storage, streaming or renames are permitted.

```json
{"modelVersion":"native","candidates":[{"content":{"role":"model","parts":[{"text":"pine"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"cachedContentTokenCount":2,"candidatesTokenCount":2,"totalTokenCount":7}}
```

The reply has only the native model, one result list and one cumulative token invoice. Its single result holds the declared success value and an `answer` in the same message shape with the responder role. Return the public model name. Require exactly four explicit counts and a matching connector meter test. The input includes the cached portion. The total equals input plus output. Here the meter records three ordinary input tokens, two cached and two output. The sample charges 14 test credits after delivery and confirms 21 purchase units. Additional accounting dimensions require another contract.

Check [the loopback tests](../internal/gateway/action_test.go) with an [isolated database](../CONTRIBUTING.md#local-checks). The site also approves the ordinary alias `/action`. Retry with the same key and body at either spelling to obtain HTTP 409 with the original request ID. An invalid reply or unverified refusal leaves the attempt unknown. A complete invoice above the quote records a conflict and withholds the reply. Neither permits another purchase. Interrupted delivery leaves a confirmed purchase intact.

Upgrade every reader before approving the pair. To withdraw it, drain requests and [approve the previous site and pins](operations.md#publish-and-roll-back) as a new revision. Retain original receipts and reconcile pending obligations. This fixture does not establish external service compatibility.

#### Direct HTTPS actions

For a peer with exactly this wire contract, publish a separate connector with an explicit `auth` header, for example `{"name":"X-Api-Key","prefix":""}`. Use the [normal site approval](operations.md#publish-and-roll-back) to bind the new archive and its target. The target must provide the named upstream credential, a direct HTTPS origin, explicit `approved_ips` and a capacity pool. The site needs a live approval deadline and a positive procurement budget in an explicit non-test unit covering one maximum purchase. The normal attempt limit and available funds are checked at admission. A proxy, a private address pin and a retained-state scope are incompatible with this profile.

The client still sends its own Bearer key to the gateway. Only the host supplies the upstream credential. No header, origin or path is taken from the request body. Omitting `auth` cannot enable HTTPS purchases against a public endpoint. The [offline tests](../internal/site/action_test.go) compile a synthetic target without contacting it. Confirm the actual response fields, usage convention, prices and authorization independently before enabling a live peer.

#### Fixed text action streams

The [event example](../examples/action-stream.json) accepts the same single text request body as the synchronous example. Use `POST /v1beta/models/shared:streamGenerateContent?alt=sse` or its alias `POST /action-stream?alt=sse` with the gateway bearer key. Neither the synchronous action nor Chat acquires a query parameter.

- The [protocol](../examples/packages/action-stream/text.json) declares `request.fixed_action.events`. Set `streaming: true` and the identical `action_events` object on the [connector](../examples/packages/action-stream/local.json). The operation always streams. A body flag cannot select the format.
- Declare exactly one literal `query` of the form `name=value`. Each side starts with a lowercase ASCII letter followed by at most 15 lowercase letters, digits, underscores or hyphens. The raw query must match exactly. Omission, extra fields, repeated keys and percent escapes fail. Use only a public format label. The outbound query comes exclusively from the approved connector. Never place credentials there.
- Each unnamed SSE data event must carry the expected model and exactly one candidate. Each text fragment has the responder role and one text part. Together they must contain nonblank text of at most 64 KiB after UTF-8 decoding. Streaming uses the [common frame limits](#completion-and-streaming). The first approved success value closes the attempt. The terminal candidate can omit its text only if previous events supplied nonblank text.
- Progress events can omit usage. Each reported observation is cumulative. Require input, output, the matching total and a cache reading. Repeated amounts do not add charges. Only when both declarations set `retain_cached: true` may a later observation omit the cache reading. It then retains the last explicitly measured value on this stream. The first measurement must include the cache count, even when zero. Null counters, decreasing normalized counts, additional dimensions and conflicting totals fail.
- The terminal event requires a complete observation under those rules. Only progress text can be released before the gateway records the outcome. The terminal event includes any retained cache count and is withheld if settlement evidence conflicts with the quote. EOF or a marker without the approved terminal event cannot establish successful delivery. Never resend after partial output.

The v0.14.0 reader predates these declarations. Use the [isolated test setup](../CONTRIBUTING.md#local-checks) and run `go test -race -count=1 -v -run FixedAction ./internal/protocol ./internal/site ./internal/journal ./internal/gateway`. The [loopback tests](../internal/gateway/action_events_test.go) supply their own peer. For a separate [interactive trial](quickstart.md#check-a-streamed-action), start the simulator with `-action` and run `examples/action.py --stream` against the event site. A peer that corrects counts after a success indicator, omits all cache evidence or adds other metadata requires a separate contract.

### Request

For ordinary text profiles, `request.model`, `content`, `limit` and optional `stream` and `tools` identify distinct top-level fields. The protocol chooses one `content_type`.

| Type | Accepted content |
| --- | --- |
| `text` | A nonblank string. Omit `items`. |
| `array` | An array of 1 to 1,024 messages matching `items`. |
| `text_or_array` | Either of the above. Declare `items` for the array form. |

Every message needs the exact fields named by `items.actor` and `items.text`. The actor must match one of 1 to 32 distinct identifiers in `items.roles`. The content is a string unless the protocol also permits text parts. Extra fields, case variants of declared fields and duplicate keys are rejected. Field names within each object must be distinct even ignoring case. Recheck older declarations for case collisions before upgrading.

- Optional `items.tag` permits one additional field on a message. If present, the field named by `field` must equal the literal identifier in `value`.
- Optional `items.parts` allows a nonempty array in place of a message string. Each part has exactly two fields. The field named by `kind` must equal the identifier assigned to the actor in `by_role`. The field named by `text` must contain a nonempty string. Map at least one declared role. Unmapped roles still require a string. All messages together can contain at most 1,024 parts.

See the optional [Chat](../examples/packages/multiturn/chat.json) and [Responses](../examples/packages/multiturn/responses.json) profiles. Chat permits only `text` parts. In this Responses example a caller supplies the entire history. The optional message tag is shown on the second turn.

```json
{
  "model": "shared",
  "input": [
    {"role": "user", "content": [{"type": "input_text", "text": "Name a tree."}]},
    {"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": "Oak."}]},
    {"role": "user", "content": "Name another."}
  ]
}
```

These profiles preserve message and part order. They reject tool history, media, files and private continuation IDs. The host performs no tokenization, execution, fetching or nested translation. Approve only peers that support the declared shapes and role meanings. The original example sites retain their narrower inputs. To enable parts, publish the new protocol and every dependent connector together and approve the replacement pins. Restore the old pins in another revision to roll back. Existing receipts retain their original evidence.

An omitted output limit uses `default_limit`, a positive integer. The final request always contains this limit and the target's native model. Both are re-read after mapping. Streaming uses a boolean flag. Optional `stream_flag` inserts a single nested true flag declared by `field` and `key`. An incoming override must exactly match it and requires streaming. `tools` must contain 1 to 32 nonempty objects when present. Only grant tool capability to peers that can safely interpret the approved tool definitions.

`options` maps additional top-level fields to `text`, `boolean`, `number` (0 to 2) or `probability` (0 to 1). Unknown top-level fields, duplicate names at any depth, ambiguous names, nulls at required positions and invalid numeric forms fail before dispatch. A caller cannot include a private continuation ID using an undeclared option. Input is limited to 2 MiB, 64 levels and 131,072 JSON tokens. Mapped input must fit the same byte limit.

### Constrained request options

The [Responses 1.4.1 protocol](../examples/packages/options/responses.json) adds bounded input fields to the discovery and completed-history example. Declare the following in the protocol's `spec.request` and repeat the exact declarations in every [connector's `spec`](../examples/packages/options/local-responses.json). An omitted field, changed boolean or different enum list, including a different value order, prevents packing. The site never needs a second routing decision for these options.

```json
{
  "enum_objects": {
    "reasoning": {
      "effort": ["low", "medium", "high"],
      "summary": ["auto", "concise", "detailed"]
    }
  },
  "fixed_flags": {"store": false}
}
```

- `options`, `enum_objects` and `fixed_flags` together allow 16 additional top-level fields. Their names must be distinct from one another and from all other request fields, ignoring case.
- An enum object declares 1–8 distinct field names. Each field allows 1–16 distinct identifier strings. A supplied object must contain a nonempty subset of those fields, use exact spelling and fit in 4,096 JSON bytes. Extra levels, arrays, other value types and duplicate names fail.
- A fixed flag accepts only the declared JSON boolean. Omission stays omission. The gateway never inserts a default, so `"store": false` here restricts a submitted value without establishing the peer's storage policy.
- Connector renames apply only to the top-level option names. Declare the original names on both sides. The host rechecks the mapped request and rejects additions, omissions and substitutions even if the replacement would also be valid.

To try the sample, copy [the discovery site](../examples/discovery.json) and replace its Responses archive entry with `{"file":"packages/options/local-responses.legato","sha256":"5109984c0d2238ff3fec872fd3b5453271b4c26a4474ceaf8e96346e051d7e50"}`. Check and approve the complete site. Submit this synthetic request through a compatible isolated peer.

```json
{
  "model": "grove",
  "input": "Name a tree.",
  "reasoning": {"effort": "high", "summary": "concise"},
  "store": false,
  "max_output_tokens": 4
}
```

This example approves input only. The original text output guards and named event list remain in force. A peer returning a reasoning item or summary event outside that contract interrupts the attempt. Test peer behavior before approval. To roll back, restore the previous set of pins in a new revision. Existing receipts keep their original facts and usage.

### One optional function mode

The [Responses 1.17 example](../examples/packages/automatic/responses.json) and its [connector](../examples/packages/automatic/local-responses.json) both declare `function_mode` as `{"field":"tool_choice","value":"auto"}`. The field may be omitted. If present, the request must include valid current definitions from the closed function catalog. A previous call and its result cannot substitute for them. The field counts against the existing option limit. The gateway preserves its value and checks its presence again after any approved field rename.

Use only a value that preserves the existing choice between a text reply and a call to an explicitly supplied function. This example rejects `none`, `required`, named choices, additional policy fields and empty tool lists. It cannot enforce a forced call, a ban on calls or a single-call restriction. A mode grants no additional function or response shape. The [explicit zero cache write requirement](#require-explicit-zero-cache-writes) still applies to both outcomes.

Use the [paired archive](../examples/packages/automatic/local-responses.legato) only after upgrading all readers, verifying the peer and approving the new pin. Keep the earlier archive for rollback and stop sending the new field before reverting. These synthetic checks do not verify an external service.

### Closed function definitions

A protocol that already declares `request.tools` can narrow accepted definitions with `request.function_catalog`. Without this field the existing object-list rule is unchanged. This option checks input only. It grants no execution, retry, history or output capability.

```json
{
  "tag": {"field": "kind", "value": "procedure"},
  "name": "method", "description": "help", "schema": "shape", "strict": "closed",
  "members": "keys", "required": "needed", "extra": "more",
  "object": "record", "text": "word", "functions": {"find": ["term"], "clock": []}
}
```

The tool list is optional. If supplied it contains 1–32 distinct approved definitions and occupies at most 512 KiB. Each definition has the declared tag, exact name, a true strict flag and its parameter schema. The schema must use the object tag and contain the complete member map, all required names in any order, and a false extra-members flag. Each member has only its text tag and an optional description. A description on either a definition or a member is a string encoded in at most 4,096 bytes. Up to 16 field names are allowed per signature. Use empty members and an empty required list for no arguments. Other shapes are rejected.

With the catalog above the following is one valid definition.

```json
{
  "kind": "procedure", "method": "find", "closed": true,
  "shape": {"kind": "record", "keys": {"term": {"kind": "word"}}, "needed": ["term"], "more": false}
}
```

Version and repack the protocol, update its dependent connectors and explicitly approve the change. Restore the prior pins to return to the previous input rules.

### Function items in a JSON response

Use `response.function_items` with [closed function definitions](#closed-function-definitions) for a direct JSON result. Choose exactly one output contract. This profile replaces `response.tools` and cannot declare it alongside `response.function_items`. It requires a single success status and direct cumulative token observations without a connector meter override. A streaming profile additionally needs [ordered function events](#ordered-function-events). It does not execute a function.

```json
{
  "object": {"field": "object", "value": "reply"},
  "id": "rid", "call": "invoke", "call_id": "cid", "arguments": "args",
  "speaker": {"field": "actor", "value": "bot"},
  "answer": {"item": "message", "parts": "parts", "part": "print"},
  "text": "value", "part_list": "notes", "text_list": "scores",
  "problem": "fault", "details": "reason"
}
```

The result object carries a fixed object tag, an ID, the model, completion status, the result list and optional usage. Both diagnostic fields must be absent or null. Reject any other top-level field. Item kinds and function names use the catalog's tag field and name field. IDs and status fields use the same spelling as the result object.

Accept exactly one completed text item or 1–32 completed call items. Text requires a single nonblank part, up to 64 KiB, with an empty part list and an optional empty text list. Caller and connector must both permit new calls. Require every name in this request's subset, and check arguments against the complete approved text signature. The combined decoded argument strings cannot exceed 512 KiB. Response, call and item IDs must be 1–96 ASCII characters, start with a letter or digit, and use only letters, digits, underscores, hyphens or periods. Call and item IDs must be distinct across the list. Never mix a text answer and calls in this profile. The [tests](../internal/protocol/function_items_test.go) include full synthetic objects.

Approve a new protocol version and matching connector pins together. Roll back to the prior approved packages to remove this capability.

### Completed function history

The optional [history protocol](../examples/packages/history/responses.json) and [connector](../examples/packages/history/local-responses.json) transport completed calls as client-supplied context. No function is executed. These records do not prove that an external operation occurred. The example still permits only text responses in JSON and named SSE. It does not accept new tool definitions, tool selection, media or private continuation references.

`request.items.call_history` requires `items.tag` and an array-capable request. Its `call` and `result` literals share the message discriminator field. Use three distinct identifier values. Within a message or history item the speaker, content, tag, `id`, `name`, `arguments` and `output` field names must all be distinct even ignoring case.

- A call has exactly four fields. Supply the call tag, a unique identifier, an approved function name and a JSON object encoded as a string. `functions` maps 1–32 names to the exact required argument field names. Declare up to 16 fields per function. All argument values must be strings. An empty field list requires an empty object.
- A result has exactly three fields. Supply the result tag, a pending ID and a nonblank string. Calls in a group may have their results returned in any order. Once the first result arrives, supply all remaining results before the next call. Every pending call needs its result before any message or the end of input.
- Each request permits at most 32 calls and 512 KiB combined UTF-8 bytes of decoded argument strings and result strings. All records count toward the message limit. The host preserves order and rechecks the same contract after outbound mapping.

```json
{
  "model": "sample",
  "input": [
    {"role": "user", "content": "What is an oak?"},
    {"type": "function_call", "call_id": "one", "name": "lookup", "arguments": "{\"term\":\"oak\"}"},
    {"type": "function_call_output", "call_id": "one", "output": "tree"}
  ],
  "max_output_tokens": 4
}
```

The connector must explicitly declare `call_history: true`. A connector without that grant can still serve ordinary text on the same protocol. A request containing history sets the policy fact `tools` to true. The [control preview](control.md) interprets `tools: true` as history for models on this protocol and as new definitions on older tool protocols. Recorded facts retain the original exclusions for replay. The original history profile cannot be combined with `request.tools`. Configure that peer to return text only and constrain its output item types with guards. History never grants permission for [new tool output](#tool-output-authorization).

### Grouped function history

The [Chat 1.6.0 protocol](../examples/packages/grouped/chat.json) and [connector](../examples/packages/grouped/local-chat.json) accept completed calls in a single assistant message followed by a separate message for each result. The following request supplies both results in reverse order.

```json
{
  "model": "grove",
  "messages": [
    {"role": "user", "content": "question"},
    {"role": "assistant", "content": null, "tool_calls": [
      {"id": "one", "type": "function", "function": {"name": "lookup", "arguments": "{\"term\":\"oak\"}"}},
      {"id": "two", "type": "function", "function": {"name": "list", "arguments": "{}"}}
    ]},
    {"role": "tool", "tool_call_id": "two", "content": "oak"},
    {"role": "tool", "tool_call_id": "one", "content": "tree"}
  ]
}
```

Declare `request.items.grouped_history` on untagged messages without `items.call_history` or `request.tools`. Set `speaker` to a declared role and reserve a separate `result` role outside that list. The speaker message contains a nonempty `calls` list. Its text may be absent, null or a string. Each call contains only its unique ID, the declared tag and a method object with a name and encoded arguments. Use the [same closed signatures](#completed-function-history) as flat history. A result message contains only its role, a pending ID in `result_id` and nonblank text. Finish the group before adding a message or starting another group. The 32 calls and 512 KiB of decoded arguments and results are shared across the request.

Enable `call_history` on the connector. Policy and preview use `tools: true` for this history. Ordinary text still works without the grant. These messages supply client context only. The example keeps the [early text stream](#early-text-after-a-role-frame) and rejects new call definitions and tool output. The gateway never executes a function. See the [JSON and streaming tests](../internal/gateway/grouped_history_test.go).

Upgrade all archive readers first. In a copy of the [discovery site](../examples/discovery.json), replace the Chat archive entry with `{"file":"packages/grouped/local-chat.legato","sha256":"6c34c1cd6395fb4162db0578be328dbbfe18f8474cfbc4e21b8db56c7a16e25a"}`. This example replaces live Chat tool support with history and text replies. Check the peer and explicitly approve the revision in isolation. To roll back, approve the previous pins in a new revision. Earlier receipts retain their original evidence.

### Text arrays in tool results

The [grouped](../examples/packages/tool-results/chat.json) and [item-based](../examples/packages/tool-results/responses.json) examples opt in to one existing text part kind with `request.items.parts.result`. The [grouped connector](../examples/packages/tool-results/local-chat.json) and [item-based connector](../examples/packages/tool-results/local-responses.json) explicitly grant the same value in `result_part`. A target without that grant can still carry its approved string results. Both examples retain the original call history grant and closed function catalog.

Replace only the result string in a matched tool turn. Each part must contain the declared type and nonblank text, with no other fields. Keep the array nonempty. For the grouped example use `[{"type":"text","text":"oak"}]` in the tool message content. For an item-based function output use `[{"type":"input_text","text":"oak"}]` in its output field. The gateway preserves array order and boundaries. Result parts share the 1,024-part limit with ordinary message parts, and their decoded UTF-8 bytes share the 512 KiB history budget with arguments and string results.

Returning a result grants no live function call, file, URL, stored state or earlier server context. Review the destination before forwarding caller-supplied results. Upgrade readers before approving the new pins. The item-based example retains the [explicit zero cache write requirement](#require-explicit-zero-cache-writes). To withdraw array input, stop sending it, drain work and reapprove the prior pins under a new revision. Preserve existing receipts. See the [loopback tests](../internal/gateway/result_parts_test.go).

### Grouped history with new calls

The [Chat 1.7.0 protocol](../examples/packages/turns/chat.json) and [connector](../examples/packages/turns/local-chat.json) let the caller offer new functions on the same turn as [grouped history](#grouped-function-history). Add the following top-level field to that example request. Both prior results are still required. Only `lookup` is available for this turn.

```json
{
  "tools": [
    {"type": "function", "function": {
      "name": "lookup", "strict": true,
      "parameters": {
        "type": "object", "properties": {"term": {"type": "string"}},
        "required": ["term"], "additionalProperties": false
      }
    }}
  ]
}
```

Use `request.tools` together with a [closed catalog](#closed-function-definitions) matching the history tag, function name field and exact ordered signatures. Each definition contains the tag and a nested object under the history `method` field. This object holds the name, strict flag, schema and optional description. The connector approves both `tools` and `call_history` or neither. A plain request can use either connector. History alone cannot authorize a new call. Policy preview uses `tools: true` for either form of tool input.

- For [JSON](../internal/gateway/testdata/turns.json), `response.tools.object` supplies the completion tag in the kind field from [single-answer streams](#single-answer-marker-streams). Use the same identity fields, one choice at index zero, the approved speaker and a dedicated call finish. Return either nonblank text or 1–32 calls with absent, null or empty text. Call IDs must be unique and fresh across the history and result. Each name must occur in this request's definitions. All decoded argument strings together can use up to 512 KiB.
- For [SSE](../internal/gateway/testdata/turns.sse), append a blank line to the fixture. Open calls in ascending index order from zero with the entire ID, tag, name and a string argument fragment, possibly empty. Later fragments may interleave. Supply just the index and a method object with a nonempty argument fragment. Each index can occur once per frame. The call finish checks the assembled arguments. A role frame may already be visible. The gateway holds every call frame through the final marker and terminal commit within the 1 MiB tail limit. Wait for the complete reply before using any call. Legato executes no function.
- Both formats require matching call selectors, a direct connector and cumulative token billing. Only declared counters are accepted. Check the [transport tests](../internal/gateway/turns_test.go) and [rejection cases](../internal/gateway/turns_contract_test.go). This profile excludes mixed text and call output, arbitrary schemas, client-added fields and private continuations.

Upgrade all package readers. To try it locally, replace the Chat pin in a copy of the [discovery site](../examples/discovery.json) with `{"file":"packages/turns/local-chat.legato","sha256":"8b2a641623a834c7b2a739784c040db9f111a29bef8970f2ec5990cc6d9679a4"}`. Change the fixture model from `native` to `local-demo` at that peer. Review and approve the new configuration explicitly. To disable the capability, restore the earlier pins under a new revision. Existing receipts keep their original evidence.

### Alternate output limit spelling

The [Chat 1.8.0 protocol](../examples/packages/limits/chat.json) adds `request.limit_alias` to [grouped history with new calls](#grouped-history-with-new-calls). Either of these requests selects the same output budget.

```json
{"model":"grove","messages":[{"role":"user","content":"hello"}],"max_completion_tokens":4}
```

```json
{"model":"grove","messages":[{"role":"user","content":"hello"}],"max_tokens":4}
```

Choose a distinct top-level name on a token protocol. Both spellings require a positive integer. Omit both for the ordinary default. Supplying both fails before admission even if the values agree. A single effective limit controls the model check, price bounds and final usage check. Keep the original spelling when retrying with the same idempotency key. Changing the spelling changes the request digest and returns a conflict without another send.

The [connector](../examples/packages/limits/local-chat.json) maps the primary limit to the exact alias, so the peer receives only `max_completion_tokens`. Without a rename the peer gets the primary spelling. Only the primary limit can map to the alias. The alias cannot be a rename source. Approve only peers whose output units match the declared limit. See the [mapping checks](../internal/protocol/limit_alias_test.go) and [settlement tests](../internal/gateway/limit_alias_test.go).

The [ready-to-check site](../examples/chat-turns.json) pins this archive and maps `grove` to `native`, matching the [JSON](../internal/gateway/testdata/turns.json) and [SSE](../internal/gateway/testdata/turns.sse) replies. Follow the [offline check](quickstart.md#check-a-chat-tool-turn). To customize the functions, edit the matching signatures in `request.items.grouped_history.functions` and `request.function_catalog.functions` together, increment both package versions, repack and pin the new digest. Upgrade all readers and review the peer before approval. Restore earlier pins in a new revision to withdraw this capability. Existing receipts keep their original limits and evidence.

### Completed calls alongside new definitions

To reuse an earlier completed function item and separately allow new definitions, specify both [closed definitions](#closed-function-definitions) and [function items](#function-items-in-a-json-response). Set `returned` in `request.items.call_history`. The following example continues the synthetic vocabulary above.

```json
{
  "id": "rid",
  "status": {"field": "status", "value": "ok"}
}
```

This permits two extra fields together on a historical call, the item ID and the completed status. Ordinary four-field calls remain valid. The history tag, message tag value, call tag, method name, argument and call ID fields, returned ID and status must match the output contract. Both declarations must specify the same allowed functions and the same ordered argument lists. The caller may declare only a subset for the current turn. Every earlier call must still have a result. Keep all historical item and call IDs unique and do not reuse them for new output.

Optionally name a client-only `decoded_arguments` field inside `returned`. A six-field completed call may then carry one extra object of at most 512 KiB, including its braces and internal whitespace. Its keys and decoded string values must match the original encoded argument object exactly. Member order and JSON escapes may differ. Null, other types, changed values, new keys and duplicate fields fail. The copy is removed before dispatch. The original argument string is preserved. A short call or result cannot carry this field. Without an explicit declaration the extra field stays invalid.

Connectors for this joint profile must approve both `tools` and `call_history` or neither. Plain text can use a connector with neither permission. A prior call alone cannot enable another call. The single preview flag selects the same combined transport grant for either kind of tool-bearing input. Use new versioned pins for this profile and revert them together to remove it.

Approve the history protocol and repack every sharing connector together. To withdraw the capability, restore the prior reviewed pins under a new site revision. Earlier receipts retain their original facts and meter evidence.

### Completion and streaming

`response.model` is a top-level field in the completed object. Its value must match `target.native` and is rewritten to the public model. `response.result` must resolve to a non-null value. `response.finish` must resolve to a string in `response.success`. The host accepts one HTTP 200 response with the declared media type. Non-streaming responses are limited to 8 MiB.

All arrays traversed by a `0` result selector must be single-selection arrays. A later sibling cannot carry an unexamined answer or terminal. When upgrading, check that usage write paths are disjoint from business fields. Read-only result and completion fields may share a parent.

`response.guards` can constrain optional branches before any output. For example `{"path":"items.*.kind","values":["text"]}` requires a text kind on every element of a present items array. `{"path":"action","absent":true}` rejects non-null actions. A guard with a missing intermediate branch does nothing. A present parent must supply its required leaf. A profile may have 24 guards, each up to eight components and 32 values, with 2,048 aggregate visits per frame. Use these constraints on intermediate items, content parts, nested results and completed data for a text-only service.

Choose exactly one streaming contract, or omit streaming.

| Shape | Evidence required |
| --- | --- |
| [Literal end marker](../examples/packages/chat.json) | A JSON `chunk` containing an object, then an allowed finish value, any trailing usage frames, and exactly one forwarded literal `marker`. A finish indicator and the tail are withheld until the terminal transaction commits. |
| [Named terminal event](../examples/packages/responses.json) | The JSON `event_field` is in the declared `events` list or equals `terminal`. A supplied SSE event name must agree. The terminal object inside `envelope` must satisfy the response contract. |
| Phased text stream | Declare both `phases` and `blocks` on a named stream. A start envelope and indexed text blocks precede a completion update and an independent end event. |

The frame reader supports UTF-8 SSE data, event names, comments and multiline data. It accepts LF and CRLF. Each event must end in a blank line. Other SSE fields, unknown required events, malformed JSON and EOF without a terminal marker interrupt the stream. Limits are 512 KiB per frame, 32 MiB of input and 16,384 frames per stream. At most 1 MiB of terminal frames is withheld. The first terminal marker closes the attempt.

### Single-answer marker streams

The [Chat 1.4.0 protocol](../examples/packages/single/chat.json) and [connector](../examples/packages/single/local-chat.json) opt into `stream.single_text`. It binds a plain-text marker stream to one response. This check applies to JSON **frames** in SSE. It does not impose the same frame shape on buffered JSON requests.

- The package names `id`, `created` and `kind` and supplies the expected `value`. Every frame, including a separate invoice, must carry the same ID, integer creation time (0 through 2⁵³−1), object kind and native model. The gateway retains its normal public model projection. Up to four declared `metadata` fields may be omitted, null or ID-shaped strings. The sample treats these as descriptive only. Approve it only when these fields cannot change the authorized rate.
- The existing chunk and finish selectors must address distinct fields of item zero in the same top-level array. Each content frame carries one item with `index` equal to integer zero, an object delta and an explicit finish field. A declared `null_field` is optional and can only be null. The first delta may give the declared `role` with the exact `speaker`. Only `text` (a string or null) can also occur in deltas. At least one nonblank text fragment must precede or accompany the approved finish.
- At most one cumulative usage observation is allowed, either on that finish or on a subsequent frame with the same identity and an explicitly empty choice array. The usual literal marker and delivery requirements still apply. Missing or conflicting counts do not become zero. In particular, the sample requires explicit cached reads and rejects automatic pricing for nonzero cache writes. The complete finish frame, including any text it contains, stays withheld until the terminal transaction commits.

A mixed response, nonzero index or misplaced invoice interrupts the attempt without another send or a retail capture. Previously written text can remain visible. This profile supports no new tools, connector envelope, counter override, refusal text or filtered completion. It retains the sample's existing `length` finish policy. Check this policy against the caller's handling of truncated text before approval.

Upgrade readers first. To try it in isolation, copy [the discovery site](../examples/discovery.json) and replace its Chat pin with `{"file":"packages/single/local-chat.legato","sha256":"02998e5c6e8399b259cac68e2f6b3c8e418898351bec7a595f3c125fc011a83d"}`. Check the complete site and explicitly approve it as a new revision. See the [synthetic acceptance tests](../internal/gateway/single_text_test.go).

### Require a verified final invoice

The [Chat 1.9.0 protocol](../examples/packages/final-invoice/chat.json) adds `stream.single_text.final_invoice` to the [grouped history and new calls profile](#grouped-history-with-new-calls). The [connector](../examples/packages/final-invoice/local-chat.json) must declare the same `final_invoice`, approve streaming and supply a meter test with a cache hit and a positive output subset. This opt-in changes only SSE. It retains the Chat 1.8.0 request limits, tool permissions and buffered JSON rules.

- Require one cumulative invoice on the finish frame or immediately after it in the approved empty choice frame. Require the matching response identity and final marker. The invoice must include input, explicit cache reads (including zero), output and the total. Input includes cache reads. The total must equal input plus output.
- Set `final_invoice.included_output` to an object selector within the invoice. In this example `completion_tokens_details.reasoning_tokens` may be absent. If present, it must be an integer from zero through `completion_tokens`. Count it once inside output. An extra charge, a nonzero cache write or an unknown counter has no approved interpretation. Only approve a peer that includes this subset in its output count.
- Earlier text may already be visible. Release the finish, any pending tool calls, the invoice and the marker only when the committed evidence verifies the same counts within the approved limits. A missing or conflicting invoice interrupts delivery. Do not resubmit the work. Check the receipt and resolve outstanding purchases separately. A verified purchase may remain payable even if the final write fails.

Upgrade all readers first. In an isolated copy of [the Chat site](../examples/chat-turns.json), use `{"file":"packages/final-invoice/local-chat.legato","sha256":"ce20737b88895ffe242c871be9e8b7a5b5658fe372f55fb9b0fccad1b533648f"}`. Check the complete site and approve a new revision. To roll back, drain requests and reapprove the previous pins in another revision. Old receipts retain their original evidence. The [loopback tests](../internal/gateway/final_invoice_test.go) cover this synthetic contract.

### Early text after a role frame

The [Chat 1.5.0 protocol](../examples/packages/early/chat.json) and [connector](../examples/packages/early/local-chat.json) can deliver the first text before the end marker arrives. This is a separate opt-in for [single-answer marker streams](#single-answer-marker-streams). Set `stream.single_text.first_text_on` in the protocol and `first_text_on` in the streaming connector to the same approved success value. Only choose an ordinary successful finish. The example selects `stop`.

Use this only with clients that accept a change in framing. **One eligible JSON frame becomes two.** The order of the text, finish and usage is preserved. The raw event count, byte representation and timing change. Never enable it for signed, sequenced, resumable or frame-sensitive streams. Upgrade the host before approving these packages. For an isolated test, change the Chat archive in a copy of [the discovery site](../examples/discovery.json) to `{"file":"packages/early/local-chat.legato","sha256":"93a5627c891f1c0b8a2f75fe4f09c0f0f22bc1f028e057c7fd78b786a59478da"}` and check the complete configuration.

The first frame must have emitted the approved role with absent, null or empty text. The immediately following frame must supply the first nonblank text and the selected finish, with no non-null invoice. Both frames must omit optional metadata or set it to null. Other cases keep the original buffering, including a first frame containing both text and finish, a prior text fragment, an inline bill or a different finish.

After validation, the gateway emits the original text delta with a null finish and holds the original finish with an empty delta. Both projections retain the same public model, response identity, timestamp and choice index. The real finish, any later invoice and the actual end marker still wait for durable terminal evidence. The gateway invents no usage or completion. A client can see the entire text before a later disconnect or rejected invoice. Visible text alone never proves successful completion or authorizes a charge. See the [delivery and recovery tests](../internal/gateway/first_text_test.go).

### Recognized unsuccessful events

The optional [Responses 1.6.0 protocol](../examples/packages/interruptions/responses.json) and [connector](../examples/packages/interruptions/local-responses.json) extend the 1.4.1 options profile with `stream.interruptions`. The example covers a limited subset of named text events. With this profile, the finish field belongs only to the nested response. A second occurrence at the event root, including null or a case variant, is invalid. This restriction does not affect non-streaming responses. It does not include the separate summary profile. No existing site opts in by default. Upgrade all binaries that read the archive before trying it. In a copy of the [discovery site](../examples/discovery.json), replace the Responses archive entry with `{"file":"packages/interruptions/local-responses.legato","sha256":"e119adf40465bd4586c5c1d6102f5e2cce65e8ae0053cfaa52a67788b7a3db2c"}`. Review the peer and approve the complete changed site as a new revision.

| Branch | Matching event and status in the sample | Required evidence | Attempt reason |
| --- | --- | --- | --- |
| Failure | `response.failed` and `failed` | A problem object with only an ID-shaped code and nonblank message of at most 4,096 UTF-8 bytes | `peer_failed` |
| Cancellation | `response.cancelled` and `cancelled` | Neither a problem nor partial details | `peer_cancelled` |
| Partial output | `response.incomplete` and `incomplete` | A details object with only the declared reason. This sample accepts `max_output_tokens` | `peer_partial` |

Declare three distinct events and statuses, disjoint from normal progress and success. A diagnostic for a different branch must be absent or null. The protocol must guard both diagnostic paths as absent on ordinary envelopes. A progress event may not carry a terminal status. This declaration is limited to direct named streams with cumulative nested usage. On its own it grants only the text profile. Calls require the separate [ordered function event extension](#ordered-function-events). Marker streams, phases, public summaries, connector wrappers and usage overrides remain incompatible.

The event object must contain exactly the event discriminator, an integer sequence from 0 through 300,000,000 and the envelope. An SSE event name, when supplied, must match the discriminator. The envelope must contain the matching native model, status and an output array. An optional ID and the exact object label must occur together. Only the declared diagnostics and usage can accompany these fields. The output may be empty or contain up to 32 text items with at most 256 nonblank parts in total. Each item and part must have exactly its two declared fields. Any present non-null usage must agree with the cumulative counts, approved dimensions and request bounds. These checks validate one event and do not reconstruct sequence continuity or missing text.

A recognized interruption closes the attempt without forwarding the event, its text or diagnostics. The request stays `unknown`. No success signal or second attempt is authorized. Before the first write the caller receives a generic HTTP 502. After an earlier write the gateway retains the visible prefix and can send its generic interruption signal. See [settlement and suspension](operations.md#connector-suspension) and the [synthetic acceptance tests](../internal/gateway/interruptions_test.go). An unrecognized status, conflicting terminal, malformed count or unapproved field still triggers protocol drift.

### Ordered single-text streams

The opt-in [Responses 1.7.0 protocol](../examples/packages/ordered/responses.json) and [connector](../examples/packages/ordered/local-responses.json) extend the [interruption profile](#recognized-unsuccessful-events) with `stream.order`. They support a single text item and a single content part. The [synthetic event sequence](../internal/gateway/testdata/ordered.sse) shows the required wire fields. Existing packages retain their previous behavior.

With this declaration, the eight names in `stream.events` have these positions in order. The ninth event uses the separate `terminal` name.

| Position | Required behavior |
| --- | --- |
| 1 and optional 2 | Open a response, then optionally report progress once. Both envelopes carry the same response ID, object label, native model, active status and empty output. Usage must be absent or null. |
| 3 and 4 | Open the one item and its empty text part. Pin the item ID separately from the response ID. Require the declared item and part tags and speaker. |
| 5 | Append one or more nonempty string fragments. The aggregate limit is 64 KiB of decoded UTF-8 text. |
| 6, 7 and 8 | Finish text, part and item. Each must repeat the exact accumulated text. The final item contains exactly one part. |
| Terminal | Require the original response identity, successful status, item and complete text. The usual usage, commit and delivery checks still apply. |

Number every JSON event consecutively, beginning at zero or one. An item position and a part position must each be the integer zero wherever they occur. Content and text events carry the bound item ID. The declared `part_list` must be an empty array on a part. The declared `text_list` must be an empty array on each text event and may also occur as an empty array on a part. Additional event or output fields, multiple items, annotations, tools, hidden reasoning and resuming a previous stream are outside this profile. A recognized interruption can also be the first frame. Require the same consecutive numbering and response identity on interruptions, with either empty output or the corresponding previously opened item and exact text.

An inconsistent frame stops the stream before that frame is forwarded. Earlier progress can remain visible. Identical consecutive text with distinct event numbers can be legitimate. An inconsistent closing copy can therefore be detected only when it arrives. The [admission tests](../internal/gateway/order_test.go) cover both cases. No structural failure confirms a supplier invoice, authorizes a new attempt or captures a customer charge.

Upgrade all readers first. To test in isolation, use a copy of the [discovery site](../examples/discovery.json) with its Responses pin replaced by `{"file":"packages/ordered/local-responses.legato","sha256":"f0094bfa2b96b0442a1ace095af824cd855afa6b6e7c58aa61715f17c0102c58"}`. Review and explicitly approve the changed site. Keep the earlier approved archive for rollback under a new revision.

### Optional fields in ordered events

The [Responses 1.14.0 example](../examples/packages/event-fields/responses.json) retains the [completed message profile](#return-completed-text-messages) and adds two optional fields to its ordered stream. The [connector](../examples/packages/event-fields/local-responses.json) must repeat the same `stream.order.metadata` object as `ordered_metadata`, approve streaming and supply a matching meter test. Existing packages keep their original field and completion rules.

- `opened` names an optional Unix timestamp in the nested response on creation, progress and completion. The example uses `created_at`. Each occurrence must be the same integer from 1 to 253402300799. It does not set a deadline or establish delivery.
- `padding` names an optional string on text fragments only. The example uses `obfuscation`. Permit 1 to 128 ASCII letters, digits or characters from `_+/=-`. Preserve the field separately from the text. Neither field may replace another required field. Other metadata remains outside this contract.

A successful stream needs verified cumulative input, cached input, output and total counts in the final envelope. Include the cache count even when zero. The optional `output_tokens_details.reasoning_tokens` is an [included output count](#public-summaries-at-completion). It cannot exceed the reported output and adds no second charge. Missing or conflicting evidence withholds the entire success event. Earlier text can remain visible. A failed last write can leave a confirmed purchase without a customer capture.

Upgrade all readers before installing this pair. In an isolated copy of [the transcript site](../examples/transcript.json), replace the archive with `{"file":"packages/event-fields/local-responses.legato","sha256":"ab016b016a54011599707bc89d8ae103baaf05d18d8fe141ed62d72372b8ba79"}`. Check the [synthetic cases](../internal/gateway/ordered_metadata_test.go) and approve the reviewed site. To roll back, drain requests and reapprove the previous pins in a new revision. Keep old receipts and settle outstanding obligations separately. The new declarations do not authorize new request fields, arbitrary JSON responses or another upstream attempt.

### Ordered function events

A protocol may add `stream.function_events` to [ordered single-text streams](#ordered-single-text-streams) with [function items](#function-items-in-a-json-response). Keep the original eight text event names and the terminal. Specify two additional distinct names outside that list.

```json
{"fragment":"args_piece","complete":"args_end"}
```

The response and stream declarations must agree on all shared names, status values and object, speaker and text shapes. Use cumulative token counters inside the final envelope, with the corresponding direct JSON path as the primary observation. The selected connector must approve streaming and, for a request with live definitions, tools. When using [returned history](#completed-calls-alongside-new-definitions), approve both permissions together.

- After opening the response and optional progress, the first item selects either the ordinary one-answer text path or the function path. A stream cannot switch between them.
- Open each call at the next index starting at zero. Its item contains the active status, unique item and call IDs, call kind, the name of a function supplied in this request and an empty argument string. Never reuse a historical ID.
- Fragment events carry the index, item owner and a nonempty string in the declared fragment field. Fragments of open calls may interleave. The completion event includes the same index, owner and method name plus the exact assembled argument string. Check the signature before closing the item. The item end and final response must repeat the approved data, including the original call order.
- The existing 32-call and 512 KiB argument limits apply. The serialized, withheld tail including all call frames and the final envelope is bounded at 1 MiB. The caller may see the initial response but no function frame is released before terminal validation and the gateway's normal completion step. Network delivery itself can still fail partway. A client must wait for a complete response before using a call.
- Interrupted calls cannot provide a successful tool result. A recognized interruption during a call requires an empty output list. Missing or contradictory evidence cannot authorize a replacement attempt.

See the [interleaving and cancellation tests](../internal/protocol/function_events_test.go). Restore the prior signed-off protocol and connector pins together to remove this extension.

### Local function example

The [Responses 1.8.0 protocol](../examples/packages/functions/responses.json) and [connector](../examples/packages/functions/local-responses.json) demonstrate this restricted profile. Upgrade every reader first. To try it in isolation, copy [the discovery site](../examples/discovery.json) and change its Responses archive entry to `{"file":"packages/functions/local-responses.legato","sha256":"93758e526ded1f16676b8aceac7f5d6d1e2178c3b921f9ad13bbb653ad679a60"}`. Approve that revision explicitly. Retain the previous archive and approve the old pins under a new revision to roll back.

The synthetic functions are `lookup` with one required string `term` and `list` with no arguments. A client may offer one or both. For example, send this request to the isolated peer through the configured route.

```json
{
  "model": "grove", "input": "Find oak", "stream": true,
  "tools": [
    {"type": "function", "name": "lookup", "strict": true, "parameters": {
      "type": "object", "properties": {"term": {"type": "string"}},
      "required": ["term"], "additionalProperties": false
    }},
    {"type": "function", "name": "list", "strict": true, "parameters": {
      "type": "object", "properties": {}, "required": [], "additionalProperties": false
    }}
  ]
}
```

The [JSON result](../internal/gateway/testdata/functions.json) and [12-event stream](../internal/gateway/testdata/functions.sse) use synthetic model and call IDs. Return only completed calls and their results as history. The optional `parsed_arguments` copy is checked and removed. To reuse the fixtures with the discovery site, replace the test model `native` with the selected target's native name (`local-demo` in that configuration). Supply a final blank event delimiter when serving the SSE fixture. The test handler appends the last newline. Re-declare any functions to be available in the new turn. The [loopback tests](../internal/gateway/functions_test.go) compare preview decisions, live selection and replay. These examples do not handle arbitrary tool schemas, mixed reasoning and tools, server-side continuation, external execution or arbitrary client metadata.

### Return completed text messages

The [Responses 1.13.0 example](../examples/packages/returned/responses.json) extends the [function example](#local-function-example). A caller can include up to 16 completed assistant messages from earlier JSON or streamed replies. Supply the history in order and use a fresh idempotency key for each new turn. For example, send this body to `POST /v1/responses` on a site with the public model `grove`.

```json
{"model":"grove","store":false,"input":[{"role":"user","content":"Name a place."},{"id":"msg_prior","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"lake","annotations":[],"logprobs":[]}]},{"role":"user","content":"Describe it."}],"max_output_tokens":4}
```

Declare `request.items.call_history.returned.message` and enable `returned_message: true` in the [connector](../examples/packages/returned/local-responses.json). Set `max_messages` inside that protocol declaration and `max_returned_messages` on the connector to the same integer from 1 through 32. Omitting both keeps the 1.12.0 limit of one completed message. A one-sided limit, zero or null is invalid. Neither limit enables the feature by itself.

The protocol's `storage` field selects a fixed false option, required when returning a completed message. The actor, item and part tags, ID, completion status and text fields must agree with the reply contract. Use a connector without field renames or a session header. Each completed message needs a distinct ID and a single nonblank part. Decoded UTF-8 text is limited to 64 KiB per completed message and 512 KiB across all completed messages. The separate budget for call history, the shared 1,024-item and 1,024-part limits, the 2 MiB request limit and the site's token limits still apply.

Annotations must be empty and log probabilities absent or empty. The optional `null_copy` declaration accepts a client-added field only when its value is JSON null. The gateway strips this empty copy before sending and keeps the original request for the operation digest. Preserve all fields and message order on retry. Additional metadata, including a phase, is rejected.

The caller supplies the text and item IDs. This grants no access to stored responses or live functions. Message IDs cannot collide with a returned function or a new output item. The profile excludes response references and private continuation. Review the destination for the entire history before approval. Upgrade all readers, version both declarations together and approve the new pins. To roll back, drain requests, stop sending histories that exceed the earlier limits and reapprove the previous package pair in a new revision. See the [loopback test](../internal/gateway/returned_message_test.go).

### Response reference evidence

The [Responses 1.10.0 protocol](../examples/packages/references/responses.json) and [connector](../examples/packages/references/local-responses.json) extend the [function example](#local-function-example). They let a standalone caller check whether a delivered response has a unique, settled reference in this gateway. The example retains `store: false` when supplied. It does not request private state on a new turn. The native `previous_response_id` input remains undeclared and is rejected. Do not map a private reference through a free-form text option.

Set `response.reference_prefix` to an identifier of at most 32 characters ending in an underscore. The example uses `resp_`. The complete response ID must match that prefix and contain a suffix. It must differ from every item and call ID in the result. Use a closed `response.function_items` profile. A stream must also have ordered events with a consistent response ID through the terminal envelope. Each connector must explicitly set `response_reference: true`. Existing profiles omit both declarations.

Use [migration 018](operations.md#response-reference-checks) before trying the capability. In a copy of the [discovery site](../examples/discovery.json) replace the Responses pin with `{"file":"packages/references/local-responses.legato","sha256":"fcc48a82db7d5d41ccf3c9631f14d926ef9904b4589fdc550563abfe49c73322"}`. Use a synthetic peer that returns a fresh high-entropy response ID per logical reply. Reusing the same literal fixture ID makes both lookups unavailable. The [tests](../internal/gateway/reference_test.go) exercise JSON, streaming and repeated IDs. Approve the prior pins in a new revision to disable the feature. Earlier receipts have no retroactive evidence.

### Native text continuation on loopback

For an end-to-end example, start with the [built-in simulator](quickstart.md#try-a-stored-text-turn), [dedicated site](../examples/continuation.json) and [two-turn client](../examples/continuation.py). The separate discovery configuration below is for operators supplying their own compatible test peer.

The optional [Responses 1.11.0 protocol](../examples/packages/continuation/responses.json) and [connector](../examples/packages/continuation/local-responses.json) use [response evidence](#response-reference-evidence) from a credential-free local peer. This separate profile accepts only text. Unlike the evidence-only example it requires an explicit storage request on **every** turn. It does not enable tools, delegated traffic, session hints, private state transfer or arbitrary options.

Use a new isolated database with all migrations, including 018, and the [discovery example](../examples/discovery.json). In a copy next to that file, replace its Responses pin with `{"file":"packages/continuation/local-responses.legato","sha256":"358a232d4b40fe554c482dab0b42f9a6f3463d1e05748ab72efcc752249af5b4"}`. Configure a dedicated synthetic peer on the loopback endpoint using the approved native model name. Require a fresh high-entropy response ID and exclusive ownership of its state namespace. Check the configuration and approve it explicitly. Earlier approved replies cannot seed this example.

Send the first request with a fresh `Idempotency-Key`. With storage enabled the peer may retain the supplied context. Use synthetic inputs only.

```json
{"model":"grove","input":"Name a tree.","store":true,"max_output_tokens":32}
```

Wait for the complete reply and the [reference check](operations.md#response-reference-checks) on the local receipt. Start the next request with a different idempotency key and use the first reply's native response ID in place of the example value.

```json
{"model":"grove","input":"Name a second one.","store":true,"previous_response_id":"resp_example","max_output_tokens":32,"stream":true}
```

- `request.continuation` declares the previous ID field, the required fixed true storage flag, the same prefix as the response and an eligibility window of 1–3600 seconds. The example uses 600 seconds from the previous attempt's completion. This deadline does not set retention on the peer. The connector also declares `continuation: true`. Only a direct 127.0.0.1 pin is permitted. Proxies, credential injection, fixed headers and renames are unavailable.
- Require one closed answer in JSON or the matching [ordered stream](#ordered-single-text-streams). Use the same standalone principal, approved model, resource generation and target. The gateway checks the original attempt and deadline before a new permit. A cheaper or idle target cannot replace the owner. A missing, duplicate, expired or foreign reference cannot authorize a call. There is no fallback to an empty history.
- Each accepted turn has its own budget and receipt. Reuse the exact same body and key to check a lost reply. A repeated request returns the original local ID without another send. The gateway retains digests and existing accounting facts. It does not store raw response IDs, fetch prior answers or estimate cached input.

The [loopback tests](../internal/gateway/continuation_test.go) cover ownership and a competing observation. The [contract tests](../internal/gateway/continuation_contract_test.go) cover storage consent and transport limits. They establish no external provider support or retention guarantee. Drain the installation and restore earlier pins with a new approval to disable continuation. Clear the synthetic peer's state separately.

### Reviewed HTTPS continuation

An independent site approval can authorize a new connector for the [same text contract](#native-text-continuation-on-loopback) on a direct HTTPS target. Existing loopback connectors cannot contact HTTPS suppliers with credentials. Declare `continuation: true`, `response_reference: true`, `https_continuation: true` and the exact outbound `auth` header on a new connector version. No request renames, fixed labels, proxy, session header, attempt header or refusal-based switching is available. Responses must still match the closed JSON or ordered stream format. The peer must explicitly support storage, accept the previous ID under the approved account, and report the full billed context within the model limit.

Review the [site scope and timing](operations.md#retained-context-on-https) separately from the protocol. See the [synthetic approval tests](../internal/site/state_scope_test.go). They build and check a private sample locally and simulate the journal transitions without making an HTTPS request. They do not establish live compatibility or confirm external retention.

### Summaries and function calls

The optional [Responses 1.9.0 protocol](../examples/packages/annotated/responses.json) and [matching connector](../examples/packages/annotated/local-responses.json) extend the [function example](#local-function-example). Replace only the Responses archive in a copy of the [discovery site](../examples/discovery.json) with `{"file":"packages/annotated/local-responses.legato","sha256":"3a85426dd950143da833e6c34defd2c3357c7b8db597d5ea225acf3360682f52"}`. Keep the copy next to the original file so the relative package paths still resolve. Check the configuration and explicitly approve the new revision in an isolated database.

Use the same two tool definitions and add `"reasoning":{"summary":"auto","effort":"medium"}` and `"store":false` to the request. For the synthetic peer, use the [JSON reply](../internal/gateway/testdata/annotated.json) or [19-event stream](../internal/gateway/testdata/annotated.sse). Change the fixture model from `native` to `local-demo` for that site. End the stream with a blank line. The [gateway test](../internal/gateway/annotated_test.go) exercises both forms and a follow-up.

| Package field | Contract |
| --- | --- |
| `response.function_items.summary_prefix` | The connector must approve `public_summary` and the current request must match the `when` enumeration. The summary is optional. One item at index zero can precede either one text answer or the approved calls. Its ID must be distinct. Each of one to eight parts contains only its tag and nonblank text. The combined decoded text limit is 64 KiB. |
| `summary_prefix.events` | In an ordered stream, name the part index and the begin, fragment, text completion and part end events. Close every part and the summary item before starting the answer or calls at index one. Keep indices, IDs, sequence, contents and optional summary status consistent through the final envelope. |
| `request.items.call_history.returned.summary` | The shape and text field must match the response declaration. A returned summary can open a completed call group with item IDs and completion status. Include every matching result. Decoded summary text shares the 512 KiB request history budget with arguments and results. History needs `call_history` and `public_summary` permission. It does not request a new summary, resume a private session or grant live functions. |
| `usage.included_output` | An optional detail already included in the cumulative output count. Use a distinct selector with consistent parent spelling in the closed function profile. If present the value must be a nonnegative integer at most the output count. Never add it to output or total. A conflicting value invalidates metering evidence. A connector cannot override or project this detail. |

After a summary opens, the stream retains that item and all following frames for terminal validation. The retained wire bytes share the 1 MiB tail limit. Initial progress can still be visible. A summary alone does not complete a request. Private reasoning fields, encrypted context, summary-only history, and a mixture of final text and calls are outside this profile. See the [verification record](verification.md#public-summaries-with-calls).

### Conflicting completion evidence

The following example protocols check for explicit errors on JSON responses and on every JSON stream frame. `absent: true` allows either an omitted field or JSON null. A non-null value rejects the object even when the finish signal and usage counts look valid.

| Protocol | Updated versions | Guarded paths |
| --- | --- | --- |
| Chat | Base 1.1.1, multiturn 1.2.1, discovery 1.3.1 | `error`, `choices.*.error`, `choices.*.message.error` and `choices.*.delta.error` |
| Responses | Base 1.0.2, multiturn 1.1.1, history 1.2.1, discovery 1.3.1, options 1.4.1 | `error`, `incomplete_details`, `response.error` and `response.incomplete_details` |
| Messages | 1.0.1 | `error` and `message.error` |

Earlier progress may already be visible. The conflicting frame, successful terminal signal and diagnostic payload are withheld. The attempt becomes unknown and the connector is suspended. The gateway keeps the supplier obligation unresolved and releases the retail hold at expiry. Never retry the model call to recover a missing invoice. See the [synthetic tests](../internal/gateway/response_guards_test.go) and [upgrade steps](operations.md#upgrade-response-guards).

Guards inspect the protocol object **after** a connector unwraps its payload. The named SSE envelope, such as `response`, is inside the protocol object and is covered by the nested guards. The closed summary and single-call profiles already reject undeclared top-level fields, including explicit nulls.

### Closed connector envelopes

[Beta 1.1.2](../examples/packages/beta.json) sets `"envelope":"result"` and `"closed_envelope":true`. The outer object must contain exactly one field with the declared spelling and an object value. The check runs on a successful JSON reply and on each JSON stream frame before protocol guards and metering. All siblings fail, even nulls, identical counts and harmless metadata. An ambiguous wrapper cannot supply a final invoice or authorize another attempt. Literal end markers stay unwrapped. HTTP refusal evidence is checked separately. The payload keeps its own protocol fields, including any named stream event metadata the protocol permits.

Omitting `closed_envelope` retains the previous behavior of ignoring otherwise unrelated outer fields. Do not use that mode if a sibling can carry an error, status, bill or other material evidence. A present flag must be the JSON literal `true`. A missing payload selector, `false` and `null` are invalid declarations. Meter test observations still describe the extracted protocol object. Follow the [binary and archive upgrade order](operations.md#upgrade-response-guards) and verify the peer's reply shape with both JSON and streaming requests.

### Public summaries at completion

The [Responses 1.5.0 example](../examples/packages/summary/responses.json) is an opt-in, narrower output contract. Its [connector](../examples/packages/summary/local-responses.json) must explicitly set `public_summary: true`. It retains the 1.4.0 input options, completed call history and discovery. It cannot be combined with new tool definitions, a connector envelope or a measurement override. Use only a peer that guarantees the selected summary field contains a public explanation suitable for the caller. Structural checks cannot determine whether text inside an approved field is private.

The following declaration belongs under `response.public_summary`.

```json
{
  "when": {"path": "reasoning.summary", "values": ["auto", "concise", "detailed"]},
  "kind": "type", "text": "text", "delta": "delta",
  "answer": {"item": "message", "parts": "content", "part": "output_text"},
  "summary": {"item": "reasoning", "parts": "summary", "part": "summary_text"}
}
```

- `when.path` selects a declared enum object field. Its nonempty `values` must be a subset of the approved strings. The caller must explicitly supply one of those values for a summary to appear. An answer without a summary is always permitted by this gate.
- The JSON completion may contain only the direct model, finish, result and usage fields. The result contains 1–32 items and must include an answer. Each item contains only the discriminator and the matching nonempty parts array. Each part contains only the matching discriminator and a nonblank text string. At most 256 parts and 64 KiB of decoded UTF-8 summary text are allowed in aggregate. Items keep their original order.
- Use cumulative, object-only usage selectors. Only declared numeric counters and their object parents may appear, with missing and conflicting counts still subject to the usual metering rules. The JSON shape uses one top-level usage field. With streaming, set `alternate` to the same field inside the terminal envelope.
- A named stream declares exactly one nonterminal text event. Its object must contain only the event field and a string at `delta`. The terminal event must contain only the event field and the same completion object inside its envelope. A JSON-only profile omits `delta` and `alternate`. No summary progress events or auxiliary payloads are accepted. An unexpected field, event or missing terminal interrupts the attempt. Clients may already have received approved answer text.
- Broader event sets and extra metadata accepted by other peers require a separate review. To exercise this sample, replace only the Responses entry in a copy of [the discovery site](../examples/discovery.json) with `{"file":"packages/summary/local-responses.legato","sha256":"4215962b113a9890480a5a0268ad3a2f932d7721b08e34ee1ca0e9b859e11b61"}`. Check the peer against this contract before approval. Restore the previous complete package set in another revision to roll back. Earlier receipts retain their original evidence.

### Tool output authorization

An execution may return tool calls only when the request included valid tool definitions and the selected connector declared `tools: true`. This is a transport capability. The client still has to check names, arguments and its own execution permissions. Legato never executes a tool.

A protocol exposing `request.tools` must declare exactly one output contract. Choose [`response.function_items`](#function-items-in-a-json-response) for a closed list with named functions and a single success status. For the call-list format below, choose `response.tools` with a dedicated tool finish status.

The [Chat example](../examples/packages/chat.json) uses the following response fields.

```json
{
  "items": "choices.0.message.tool_calls",
  "id": "id",
  "arguments": "function.arguments",
  "finish": "tool_calls"
}
```

`items` is a direct child of the protocol's result selector. Both `id` and `arguments` are relative to each call. A complete list has 1–32 entries with distinct IDs up to 128 bytes and JSON object arguments encoded as strings. The combined argument limit is 512 KiB. `finish` must be a dedicated member of the protocol's successful finish values, with at least one other value for ordinary results. A tool finish requires calls and calls require that finish. Field names on protected selector and guard paths are exact. Case variants are rejected even when the correctly spelled field is also present.

A streaming `response.tools` protocol uses a marker and `stream.tools.items` directly under the chunk. JSON and stream call lists are distinct. The host rejects a list on the wrong branch, including in a usage frame. Use unconditional `response.guards` to exclude unsupported aliases and alternative locations. Undeclared vendor-specific field meanings cannot be inferred by the host. A malformed or unauthorized call interrupts the attempt without another send. Earlier permitted text may already be visible.

**Upgrade older tool profiles together.** Earlier profiles with `request.tools` but no corresponding output contract fail validation. Assign a new version to the protocol and to every connector that uses it, pack again, review and replace the pins together, then explicitly approve the new site. For the base Chat example use version `1.1.1`. Protocols without tool support do not need this declaration.

For interleaved tool arguments a marker stream declares `tools.items`, a selector for an array, plus per-item `index`, `id` and `fragment` selectors. Indices start at zero and may interleave. Each call starts with a unique stable string ID. A later fragment can omit the ID. An explicit ID must be a nonempty string matching the original. Arguments must assemble into complete JSON objects within 32 calls and 512 KiB of combined arguments. The client may see partial arguments before a failure. Never execute a partial call.

### Phased text streams

This example is a `stream` section. The [synthetic tests](../internal/protocol/phases_test.go) show the corresponding input frames.

```json
{
  "event_field": "kind",
  "events": ["begin", "open", "part", "close", "tick", "done"],
  "terminal": "end",
  "envelope": "data",
  "phases": {"start": "begin", "delta": "done", "finish": "change.status"},
  "blocks": {
    "open": "open", "part": "part", "close": "close", "index": "n",
    "text": "change.word",
    "open_guard": {"path": "block.format", "values": ["plain"]},
    "part_guard": {"path": "change.format", "values": ["word"]}
  }
}
```

1. The first frame contains only the event field and the envelope. The envelope must identify the native model, have an empty result array and omit the finish value or set it to null.
2. Text blocks open and close in sequence starting at index zero. An opening may include the text leaf alongside its required discriminator. Each part must carry the declared discriminator and a text string. A block must contribute nonempty text before closing. At least one block must close. Other declared events such as `tick` are heartbeats, allowed only between start and the completion update and carrying just the event field.
3. The single `delta` must have an approved finish value. Its finish object can have null siblings. The next event is the terminal discriminator alone. The host withholds both events until it records the outcome. Repeated starts, gaps, open blocks, unexpected payloads or an absent terminal interrupt the stream.

Use cumulative usage at one top-level field without `alternate` or `total`. The opening envelope can carry public input and cache counts plus an optional provisional output. A final observation must provide cumulative output. If the connector uses the exact ingress measurement rules, missing final input and cache counts can be taken from a verified opening. Otherwise the final observation must include the complete connector measurement. Repeated input and cache counts must agree, and output cannot decrease. Only public counts are projected. Invalid or missing evidence blocks delegated completion. Tools are unsupported.

Publish a new protocol version and repack every dependent connector together. To roll back, restore the approved previous set under a new site revision. Earlier receipts retain their original evidence and never trigger another send.

### Single-call records

The [lookup protocol](../examples/packages/records.json) and [connector](../examples/packages/local-records.json) describe a bounded JSON operation for a standalone test wallet or a [managed call account](account-v1.md#single-call-extension). The [example site](../examples/records.json) sends only to a loopback peer. Approved packages supply all field names, paths and success values. The client can submit this synthetic input.

```json
{"model":"sample","query":"lakes","max_results":5}
```

The peer receives the mapped text, limit and native model. A valid synthetic reply could be

```json
{"model":"local-demo","status":"complete","results":[{"title":"East","url":"https://example.invalid/a","snippet":"A lake"}],"usage":{"requests":1}}
```

- Use `content_type: "text"` and a positive result limit. The model's `max_input` caps decoded UTF-8 bytes (at most 16,384). `max_output` caps the record count (at most 64) and must cover the default limit. Options, tools, streams and call history are unavailable.
- Declare 1–8 distinct `response.record_fields`. Only the model, terminal indicator, record array and optional usage object may appear at the top level. Each record requires exactly those fields, each a nonblank string of at most 16,384 UTF-8 bytes. The array may be empty. Values are opaque text. No link is followed or authenticated.
- Set `usage.unit` to `call`, `mode` to `cumulative` and specify a top-level `path` and one flat `calls` selector. The usage object must contain that sole counter as the integer `1`. The connector requires a matching `meter_test` with `expected` equal to `{"calls":1}`. No envelopes, alternate counters, usage overrides, refusal certificates or successor attempts are allowed.
- A missing or null usage object gives `missing` evidence. Unexpected counts or extra usage fields give `conflict`. The ordinary suspension and withholding rules apply. An invalid response shape cannot complete the request. Neither completion nor the number of records supplies a count. Do not approve a peer that cannot provide an independently verified invoice.

### Single-command text lookups

The [query protocol](../examples/packages/lookup/query.json) and [direct connector](../examples/packages/lookup/local-query.json) add a separate opt-in profile for one command and a complete text answer. The [sample site](../examples/lookup.json) uses a local synthetic peer. The [gateway test](../internal/gateway/lookup_test.go) supplies that peer. No external search engine or provider account is involved.

For this example, send the following JSON to `POST /v1/catalog-query`.

```json
{"model":"sample","id":"demo","commands":{"search_query":[{"q":"oak","recency":7}]}}
```

The peer receives the same command and optional ID with its native model name. It must supply a complete answer and an explicit invoice, for example

```json
{"model":"local-demo","status":"complete","output":"oak","results":[{"type":"text_result","ref_id":"ref1","url":"https://example.invalid/oak"}],"usage":{"requests":1}}
```

- Set `request.content_type` to `lookup`. Declare the optional client identifier field in `request.lookup.id`. Its value must satisfy the [identifier rules](#common-fields). Keep using the normal idempotency header for retries. Changing the client ID changes the request intent.
- The content field holds one object with just the declared `items` array, containing exactly one object. Its required `text` is nonblank and bounded by the model's `max_input` in decoded UTF-8 bytes, at most 16,384. Its optional `number` is a positive integer through the package's `maximum` (1–100,000,000). No other fields, options, tools, streams or history are accepted.
- Use `default_limit` for the local reference count bound, 1–64 within `max_output`. Omit the client limit and alias declarations. Neither the client nor the gateway adds a limit to the wire. The optional numeric argument cannot change the bound, quote or call count.
- Declare `response.lookup` and one success value. Require the native model, success field, nonblank result up to 65,536 UTF-8 bytes and the exact [single-call invoice](#single-call-records). The optional reference list can be empty. Each entry contains the declared tag, unique identifier, nonblank locator (up to 2,048 bytes) and optionally a nonblank title (up to 1,024 bytes). Treat these as untrusted text. The gateway neither follows nor verifies links. Null fields, additional fields and duplicate reference IDs are invalid.
- The connector must set `lookup: true`, supply a matching meter test and use direct framing without field renames. Existing call restrictions apply. Missing, malformed or conflicting counts prevent this answer from completing. No text, result count or HTTP status implies a purchase. A sent request with an invalid answer retains its unresolved supplier obligation. Inspect the original receipt before any further action.

The original records profile keeps its own wire shape and missing-usage behavior. Upgrade readers and approve the new archive explicitly. To withdraw it, drain requests and reapprove the previous pins in a new revision. Retain original receipts and audit any unresolved purchases separately.

### Project a verified lookup answer

For clients that accept only answer text and optional references, the [1.2.0 protocol](../examples/packages/answer/query.json) sets `response.lookup.project_answer` to `true`. Omit the flag to retain the full reply. Explicit false, null and non-boolean values fail package decoding. The [example site](../examples/answer.json) pins the new archive separately. The [connector](../examples/packages/answer/local-query.json) also moves to 1.2.0 because its digest binds the protocol. Its upstream contract and [input limits](#optional-text-context-for-one-query) stay the same.

Given the complete metered reply in the [single-command example](#single-command-text-lookups), the client receives

```json
{"output":"oak","results":[{"type":"text_result","ref_id":"ref1","url":"https://example.invalid/oak"}]}
```

The gateway uses the declared result and reference field names. It preserves the validated entries in order, including optional titles. A missing or empty list leaves only the result. The public body omits the model, terminal indicator and invoice. Text and locators remain untrusted data. The gateway does not rewrite their contents.

The peer must still return the complete success indicator, native model and explicit one-call usage. An unknown field, an incomplete answer or an invalid invoice blocks delivery and leaves a sent attempt's procurement unresolved. The [loopback test](../internal/gateway/lookup_answer_test.go) checks the receipt before the first byte, purchase confirmation on a failed write and duplicate submission through an alias. To restore full replies, drain requests and reapprove the [previous site and pins](../examples/context-query.json) in a new revision. The same-database test switches from 1.1.0 to 1.2.0, back to 1.1.0 and again to 1.2.0. Every earlier receipt remains readable and each retry returns the original request ID without another purchase.

### Optional text context for one query

The [1.1.0 query package](../examples/packages/context-query/query.json) and its [connector](../examples/packages/context-query/local-query.json) must declare the same complete object under `request.lookup.context` and `lookup_context`. The [site example](../examples/context-query.json) pins the new archive separately. An older package continues to reject both extra fields.

```json
{"model":"sample","id":"demo","commands":{"search_query":[{"q":"oak","recency":7}]},"settings":{"allowed_callers":["direct"],"external_web_access":false},"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"forest"}]}]}
```

Send the original command alone or add both fields together. The settings object requires a single-element array containing the declared choice and an explicit boolean equal to `enabled`. The other field must be an array containing one message with the exact tag and actor, and one part with its exact kind and nonblank text. The query and part together must fit `max_input` in decoded UTF-8 bytes. Unknown fields, extra messages, nulls, additional parts and different choices or flags fail before dispatch.

Approval lets the connector forward both fields, including the entire text, to the selected target. Review that data transfer and the peer's behavior before installing the archive. A pinned boolean cannot enforce a remote service's network policy. The [loopback check](../internal/gateway/lookup_test.go) covers forwarding, the shared byte limit, charging once and rejecting a changed message on retry. The original completion and explicit single-call evidence requirements still apply.

### Usage

For token protocols, `usage.unit` is `tokens`. `path` selects the usage object. Optional `alternate` selects another representation of the same measurement. If both occur they must agree. Within that object `input` and `output` are required selectors. A declared `cached` or `total` must be present as an integer. A missing count is never interpreted as zero. `cache_included` means input already includes cached reads. For example 100 total input with 80 cached and 2 output becomes 20 ordinary input, 80 cached and 2 output. The downstream protocol payload keeps its original counting convention.

- `cumulative` counts must not decrease. Duplicate totals do not add to the bill. A progress sample alone is insufficient. The last phase must include usage at or after content completion.
- `delta` requires an `event_id` selector for a stable string ID on each observation. Equal repeats count once. Conflicts or gaps in identity prevent automatic settlement. At most 4,096 distinct IDs are kept per stream.

A confirmed standalone completion may have `missing` or `conflict` evidence. The host records the discrepancy, [suspends all deployments of that connector](operations.md#connector-suspension) for the current generation and leaves the retail hold for expiry. The experimental delegation path withholds successful completion when usage cannot be verified. No additional model request is made for reconciliation.

By default, standalone clients still receive the completed content and end marker. Profiles that explicitly require verified evidence withhold their successful terminal instead. If the committed evidence is unverified, including when counts exceed the approved input or output limit, the host replaces present usage values with `null` at both declared locations in the JSON response or throughout the withheld stream tail. A missing field stays absent. Ordinary cumulative progress frames also carry no usable counts. Delta events and phased opening counters retain their separate meanings. Check the request receipt for delivery and settlement.

### Require explicit zero cache writes

For a peer that reports every cache write and permits none, set `usage.require_zero_write` to `true` and declare the exact `usage.cache_write` selector. The streaming connector must repeat that selector in `zero_write`. Its meter test must present one closed invoice with a positive cached read and an explicit integer zero at the write selector. Review the peer's actual counting scope and rates before approval.

Use the ordered text and function event contract with direct framing and a single cumulative invoice. Require explicit cached reads included in input and a total equal to input plus output. No aliases, usage overrides, separate write prices or stored response references are allowed. This option grants no tool permissions.

Opening and progress events cannot carry an invoice. Only the final invoice can prove the write count. It must carry the literal JSON number `0`. An omitted value, null, another number or an undeclared counter cannot establish this condition. The caller may have received early text. The gateway withholds the buffered response, pending tool frames and successful terminal until committed evidence agrees with the approved quantities. Check the receipt for any unconfirmed purchase.

Keep earlier pins for rollback. A legacy `cache_write` guard alone permits an omitted field. Upgrade all readers, version and repack both declarations, and approve a new revision. To withdraw the requirement, drain requests and reapprove the prior reviewed pins. Preserve original receipts and reconcile open obligations independently. A peer with separately priced writes needs a different contract.

The [Responses 1.15.0 protocol](../examples/packages/zero-write/responses.json) and [local connector](../examples/packages/zero-write/local-responses.json) require `input_tokens_details.cache_write_tokens` inside the final usage object. In an isolated copy of [the transcript site](../examples/transcript.json), use `{"file":"packages/zero-write/local-responses.legato","sha256":"ccffd95efe05452996b9f759dee3e5666492581bbf623796bc8ab8b6b2aec833"}`. The earlier peer fixture omits that field. Use the [loopback cases](../internal/gateway/zero_write_test.go) to check the new contract. No package can establish that a real peer reports all writes or that a separate write fee is absent.

### Separate cache writes

The [Messages text profile](../examples/packages/messages.json) opts in with `"separate_cache_write":true`. Ordinary input, cached reads, writes and output must be disjoint. Set `input`, `cached`, `cache_write` and `output` to distinct field names directly inside the usage object. Each full observation must provide all four nonnegative integers, including explicit zeroes. If `total` is declared, it must be present and equal their sum. The normal rules for [phased streams](#phased-text-streams) allow a verified opening to supply the three input counts when the final update reports only output.

Use this shape only for a single write price. Extra usage fields, including an unpriced breakdown, prevent automatic settlement. Input inclusion, aliases, optional totals, summaries, connector measurement overrides and cache lifetime tiers are unsupported. Each connector needs a [meter test](../examples/packages/local-messages.json) with positive read and write counts. Explicitly price writes in both the [model and target](../examples/messages.json). Without the new switch, existing `cache_write` and `cache_write_alt` selectors still reject nonzero observations.

The example site accepts this synthetic request at `POST /v1/messages` with its local Key in `X-Api-Key`. It requires a matching loopback peer. The bundled Chat simulator does not implement this profile.

```json
{
  "model": "sample",
  "messages": [{"role": "user", "content": [{"type": "text", "text": "Hello"}]}],
  "max_tokens": 4,
  "stream": true
}
```

The [loopback test](../internal/gateway/cache_write_test.go) includes JSON and SSE replies. Only plain text blocks are accepted. The profile excludes tools, reasoning blocks, media, cache configuration and unrecognized billing details.

### Check one write component

The [optional message protocol](../examples/packages/write-detail/messages.json) and [connector](../examples/packages/write-detail/local-messages.json) require the same `write_detail` selectors alongside `separate_cache_write`. In the sample, `usage.cache_creation` contains exactly two integer fields. `ephemeral_5m_input_tokens` must equal the independently reported `cache_creation_input_tokens`, and `ephemeral_1h_input_tokens` must be present and zero. Both components and the total may be zero. Never add the component to the total. A missing, null, partial or contradictory report cannot authorize completion.

A buffered response and the opening of a phased stream must carry the complete breakdown. A closing update must report cumulative output. It may omit unchanged inputs after a verified opening. A repeated total must agree. A repeated breakdown needs both components and its own total. The stream returns the breakdown on opening and the final four counters on completion. Missing evidence, changed counters or an overrun withhold completion. Text already sent may still be visible. Preserve the receipt and investigate any open supplier obligation before attempting another purchase.

To rehearse locally, copy the [message site](../examples/messages.json) and replace its archive entry with `{"file":"packages/write-detail/local-messages.legato","sha256":"2615e572d69b7b7db7ba9f92c6166c232b97e679658de7c35357ba87458208fe"}`. Use a fresh test database and a loopback peer with the exact declared vocabulary. Verify both retail and procurement rates for that one component before approval. Old readers reject the new pins. Keep earlier receipts and review outstanding charges before reapproving the old package.

This profile does not request caching or accept cache directives. It excludes additional usage metadata, multiple priced components and inferred defaults. It requires prior confirmation that the upstream supports this reporting convention. The existing single write price cannot express a second effective rate.

### Verify a peer's counting convention

Before projecting an override, the host checks every independently present ingress input, output, cache read, alias and cache write against the connector evidence. This includes both usage locations and the final counters of a phased stream. Equal totals cannot reconcile unequal components. Shared input and total selectors are read once under the declared source convention. A conflict removes the public invoice and prevents automatic settlement.

A connector may opt into `"summary_input":"exclusive_without_detail"` when a peer explicitly defines a second, abbreviated input counter. This requires an exclusive source input and cache with separate selectors, a source total that is optional, and an inclusive ingress. If the peer also supplies the ingress input but omits the ingress cache detail branch, its cache alias and the total, that input must match ordinary input alone and an output count must corroborate it. When detail or total is present, the ingress input must include cache. For example, a complete source invoice with 20 ordinary, 80 cached and 2 output units can have a summary of 20 input and 2 output, or detailed ingress counts of 100 input, 80 cached and 2 output. An undeclared convention, malformed counter or inconsistent repeated value cannot authorize settlement.

When a connector specifies its own `usage`, it must use the same cumulative usage locations as the ingress. Supply a `meter_test` with a synthetic, independently reconciled observation and expected disjoint counts. At least one cached read is required for contracts with cached input. An exact byte match cannot reveal what the peer meant by a count. Review the peer's accounting documentation and expected invoice separately before approving a package.

For example, a peer reports nine ordinary input units, six additional cached units and three output units. Its total excludes the cache. The following fields go inside the connector's `spec` for the example chat protocol.

```json
{
  "usage": {
    "path": "usage", "unit": "tokens", "mode": "cumulative",
    "input": "ordinary", "cached": "hit", "output": "generated",
    "cache_included": false, "total": "total_tokens", "total_excludes_cache": true
  },
  "meter_test": {
    "observation": {"usage":{"ordinary":9,"hit":6,"generated":3,"total_tokens":12}},
    "expected": {"input":9,"cached":6,"output":3}
  }
}
```

The public chat response reports 15 input including six cached reads, three output and a total of 18. Only the ingress's declared counters are projected from an override. Unexpected private fields in that usage object are dropped. Keep `total` equal to the ingress selector. Set `total_optional` when a peer sometimes omits it. An explicitly supplied total still must reconcile. A second `cached_alias` must agree with `cached` when both appear. Connector overrides retain the guard-only interpretation of `cache_write` and `cache_write_alt`.

### Declines and retries

A switch requires a connector declaration, a local `verified_decline_cost` approval and a policy allowing a second attempt. A declaration such as `{"status":429,"field":"error.code","equals":"not_started"}` requires exactly that status and the complete single-leaf JSON object `{"error":{"code":"not_started"}}`. Status must be 409, 429 or 503. The leaf must be a string. A generic HTTP error, extra evidence, a credential failure, or an uncertain transport result cannot qualify. Only configure this rule when the upstream contract guarantees no prior execution for that receipt.

## Compose a policy

See [observed ranking](ranking.md) for fixed-input weighted and least-loaded selection. Sites using either require a `valid_until` and explicit capacity signals on each granted target. An ordered rule can use `max_affinity_premium` with `affinity`. This nonnegative integer is the maximum extra procurement commitment for a warm target relative to the cheapest eligible target. A higher difference removes the affinity bonus. Other ordering rules still apply. An `on_decline` result is conditional. Without both an approved refusal declaration and an approved local fee, an alternative cannot be executed.

A policy has an `id` and 1 to 8 ordered `rules`. A rule is a named branch, with a unique `id`. The compiler expands the four combinations of streaming and tools at activation. The first matching branch wins. The last branch must be `always`. Unreachable rules, duplicate identifiers and unknown fields fail compilation.

| Field | Accepted values |
| --- | --- |
| `when` | `tools`, `text` (no tools), `stream` or `always` |
| `order` | One to three distinct signals. `affinity` prefers the current session target. `priority` prefers lower integers. `cost` prefers the lower operator commitment ceiling. Final ties use ascending target ID. |
| `attempts` | 1 or 2 total sends. A delegation always permits at most 1. |
| `distinct_domain` | Optional boolean for two-attempt rules. A successor must be in another declared failure domain when true. |

A policy cannot add candidates, alter the model, read secrets or override the host's decision to stop. A cost ceiling represents operator risk in test credits. It does not predict cache hits, actual upstream charges or the cheapest retail price.

Run an offline prediction using [this scenario](../examples/preview.json).

```sh
legato preview -file examples/preview.json
```

The example selects `a` and permits `b` only on a verified refusal. Set `facts.tools` to `true` and observe a single attempt. Each synthetic candidate needs an ID, domain, priority and explicit cost. A nonempty `excluded` reason removes it from consideration. `legato replay` uses the same decision function with facts recorded during admission. A prediction does not establish how an untried upstream would have responded.
