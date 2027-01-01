# First request

[Overview](../README.md) · [中文快速开始](quickstart.zh-CN.md) · [Operator guide](operations.md) · [Package guide](packages.md)

The smallest trial takes one executable and a JSON file. To serve requests, add an empty PostgreSQL 17 database and either the supplied synthetic peer or a local inference server. No account, external inference service or commercial component is required.

## Get the executable

Once v0.20.0 is available, download the archive for your OS and CPU and `SHA256SUMS` from the [release page](https://github.com/Richyyyyyyyyy/legato-gateway/releases/latest). Compare its SHA-256 with the corresponding line, then extract it. Examples below run from the extracted directory. On Linux, for example, run these commands from the download directory.

```sh
sha256sum --ignore-missing -c SHA256SUMS
tar -xzf legato-v0.20.0-linux-amd64.tar.gz
cd legato-v0.20.0-linux-amd64
./legato version
./legato preview -file examples/preview.json
```

The prediction chooses `a` with `b` available only after a verified refusal. Change `facts.tools` to `true` in a copy of the file. The prediction now stops after one attempt. Preview has no database or credential dependency.

A source checkout with Go 1.27.5 can produce the gateway and simulator with `go build -o legato ./cmd/legato` and `go build -o tools/legato-simulator ./engineering/cmd/simulator`.

## Check a model offline

Use a fresh terminal in the toolkit directory. The following commands generate a temporary local Key and compile two examples. Neither command needs a database or a running peer.

```sh
export LEGATO_KEY_LOCAL="$(./legato keygen)"
./legato check -config examples/transcript.json -meter-model text
./legato check -config examples/messages.json -meter-model sample
```

Both reports use `tokens`. The first has `cache_writes: unspecified`. It cannot establish that writes are zero. The second has `cache_writes: separate`, so provide a distinct write price. Use the internal model ID from the site file. See the [report fields](operations.md#offline-measurement) and the [explicit zero example](packages.md#require-explicit-zero-cache-writes).

## Pack a cache write profile

Use a new output path. From the toolkit directory, rebuild the [single-component example](packages.md#check-one-write-component) and compare it with the included archive.

```sh
folder=examples/packages/write-detail
./legato pack -protocol "$folder/messages.json" -connector "$folder/local-messages.json" -out sample-writes.legato
cmp sample-writes.legato "$folder/local-messages.legato"
```

In this example, the five-minute count must match the entire reported write count and the one-hour count must be explicitly zero. Do not add the breakdown to the original count. Do not install this pair for a peer with mixed durations. The [account image listing](account-v1.md#current-image-listings) is a separate option for managed sites.

## Pack a tool result profile

From the toolkit directory, use an unused output path. This exercise needs no Key or database and sends nothing.

```sh
folder=examples/packages/tool-results
./legato pack -protocol "$folder/chat.json" -connector "$folder/local-chat.json" -out sample-chat.legato
cmp sample-chat.legato "$folder/local-chat.legato"
```

The two files should match. For the Responses example, replace `chat` with `responses` in all four filenames. Review [the accepted parts](packages.md#text-arrays-in-tool-results) before changing a site. The Responses example also requires [an explicit zero write count](packages.md#require-explicit-zero-cache-writes). Packing does not publish a revision or authorize a tool.

## Check an automatic function mode

In the [automatic profile](packages.md#one-optional-function-mode), the client can add `"tool_choice":"auto"` to a request with approved current tool definitions. An earlier function call and result do not authorize that option. Both normal text and a call to a declared function are possible. The gateway executes neither a tool nor a client callback.

Rebuild the profile using the [offline packing procedure](#pack-a-tool-result-profile) with `folder=examples/packages/automatic` and the two Responses filenames. Its [meter](operations.md#offline-measurement) requires an explicit zero cache write count.

## Try a stored text turn

Use the v0.20.0 toolkit, Python 3.10 or later and an **empty, disposable PostgreSQL 17 database**. Leave ports 59187 and 8080 free. This trial initializes schema 020. The v0.19.0 writer requires schema 019. [Do not downgrade in place](operations.md#upgrade-an-existing-site).

In one terminal, start the [synthetic peer](../engineering/fixture/continuation.go). Leave it running for both turns.

```sh
./tools/legato-simulator -continuation
```

In a fresh, interactive Bash terminal in the extracted directory, set `LEGATO_DATABASE_URL` to the empty trial database. Start the [example site](../examples/continuation.json) and run the [client](../examples/continuation.py). It needs only the Python standard library.

```sh
export LEGATO_KEY_LOCAL="$(./legato keygen)"
export LEGATO_KEY_OTHER="$(./legato keygen)"
./legato check -config examples/continuation.json
./legato serve -config examples/continuation.json &
curl -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
python3 -I -B examples/continuation.py
curl -fsS http://127.0.0.1:59187/receipts
./legato balance -key developer
```

The first JSON answer is `saved`. The client waits for a [confirmed reference](operations.md#response-reference-checks) using the local request ID. The next request uses the upstream response ID. A different Key gets 403. The owner receives `oak` in a nine-event stream. Replay returns 409 with the original receipt. Expect two acceptances and 94 available test credits after two charges of three each.

The peer accepts only `remember oak`, `remember elm` or `recall` with a valid previous ID. Use `store: true`, `max_output_tokens: 4` and a new idempotency key for each new turn. In the gateway terminal use `fg` and press Ctrl+C. Press Ctrl+C in the simulator terminal too. The simulator keeps up to 256 answers for ten minutes each and discards them on exit. Use another empty database for the next trial. No external model runs. [HTTPS targets](operations.md#retained-context-on-https) need separate approval.

## Carry your own conversation history

Use the v0.20.0 toolkit containing [transcript.json](../examples/transcript.json) and a simulator with `-transcript`. The v0.12.0 reader cannot load this package. Use Python 3.10 or newer, a separate empty PostgreSQL 17 test database and free loopback ports 59187 and 8080. Stop the previous example first.

Run this in one terminal from the toolkit root.

```sh
./tools/legato-simulator -transcript
```

In another Bash terminal in the same directory, set `LEGATO_DATABASE_URL` to the new test database. The [client](../examples/continuation.py) uses only the standard library.

```sh
export LEGATO_KEY_LOCAL="$(./legato keygen)"
./legato check -config examples/transcript.json
./legato serve -config examples/transcript.json &
curl -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
python3 -I -B examples/continuation.py --transcript
curl -fsS http://127.0.0.1:59187/receipts
./legato balance -key developer
```

Expect `oak` in JSON, `elm` in nine stream events and `oak` in JSON. Each turn uses a fresh idempotency key. The client repeats the second request twice with its original key. Both retries return HTTP 409 with the original request ID in `X-Legato-Request-Id`. They do not repeat the answer. Expect three requests received and accepted by the simulator.

Each new request sends `store: false`, `max_output_tokens: 4` and the conversation so far. Append the complete `output` items from the JSON reply or `response.output` from the terminal event, then add the next question. Keep the original message IDs. The [stored example](#try-a-stored-text-turn) uses `previous_response_id` instead. Here the simulator retains only counters. No model or function runs.

The [1.13.0 package](packages.md#return-completed-text-messages) permits 16 completed messages, up to 64 KiB of text each and 512 KiB combined. The simulator accepts just these three scripted turns. Its synthetic input counts are 3, 5 and 7, including one cached token each. Each reply reports one output token. The site's input limit is 7. Each request reserves 11 test credits. Charges of 3, 5 and 7 leave 85 available and zero held. The corresponding purchases are 6, 10 and 14 test units.

In the gateway terminal use `fg` and press Ctrl+C. Stop the simulator with Ctrl+C too. Start another trial with a fresh database.

## Verify two single-image operations

Use a v0.20.0 toolkit with [the PNG example](../examples/png.json), Python 3.10 or later and a new empty PostgreSQL 17 test database. This trial initializes schema 020. Stop earlier examples and leave loopback ports 8080 and 59189 free. Use two terminals in the extracted toolkit directory. Set `LEGATO_DATABASE_URL` to the test database in the first terminal. Give both terminals the same fresh `LEGATO_KEY_LOCAL` generated by `./legato keygen`. Never reuse an existing customer key.

Start the gateway in the first terminal.

```sh
./legato check -config examples/png.json
./legato serve -config examples/png.json
```

In the other terminal run `python3 -I -B examples/verify_png.py`. The [standard-library client](../examples/verify_png.py) runs a temporary loopback peer. It uses the same test PNG from the connector as an inline input and a fixed response. It does not contact an image service or save a file.

A request for two images must fail. One generation and one edit share the public name and the operation key but return distinct receipts. Each alias retry returns its own original ID. Expect two upstream requests and two confirmed outputs of 1536 × 1024 pixels. Stop the local gateway with Ctrl+C. In the first terminal, `./legato balance -key developer` should show 28 test credits spent, 72 available and none held. Use `./legato trace -id ID` with each printed receipt to check one attempt and 21 purchase units.

### Try the optional edit form

Use a toolkit containing [the form site](../examples/png-form.json), another empty test database and fresh test Key. Follow the [two-terminal procedure](#verify-two-single-image-operations) with `examples/png-form.json` for both gateway commands. In the other terminal use an isolated Python environment with `openai==2.53.0` and `httpx==0.28.1` installed and run `python3 -I -B examples/verify_png.py --sdk-form`. The client sends a generation request as JSON, an edit as one named PNG, then repeats the edit with a different filename and boundary. Both paths also check their original receipts through the aliases. Expect exactly two requests at the fixed local peer. No external image service is needed.

The [form contract](packages.md#one-png-as-a-form) requires a prompt, model and size. Supply a stable `Idempotency-Key` yourself. The SDK does not supply this header automatically. Use a single image tuple with an explicit PNG MIME type. The default inline-only example still runs without the SDK.

## Retry a fixed action

Use the v0.20.0 toolkit containing [action.json](../examples/action.json) and a simulator with `-action`. The v0.13.0 reader cannot load this package. Use Python 3.10 or later, a new **empty PostgreSQL 17 test database** and free loopback ports 59188 and 8080. Stop any previous trial. No external account or model is needed.

In one terminal at the toolkit root, start the [synthetic peer](../engineering/fixture/action.go).

```sh
./tools/legato-simulator -action
```

In another interactive Bash terminal in the same directory, set `LEGATO_DATABASE_URL` to the new test database. The [standard-library client](../examples/action.py) uses the gateway bearer key for HTTP and runs the local operator command `legato trace` to verify the purchase.

```sh
export LEGATO_KEY_LOCAL="$(./legato keygen)"
./legato check -config examples/action.json
./legato serve -config examples/action.json &
curl -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
python3 -I -B examples/action.py
curl -fsS http://127.0.0.1:59188/receipts
./legato balance -key developer
```

The [fixed action](packages.md#fixed-text-action-on-loopback) gets its model from the path. The client sends this body to `POST /action` and receives `pine`. It repeats the same body and idempotency key at `POST /v1beta/models/shared:generateContent`. HTTP 409 returns the original `X-Legato-Request-Id`. Changing the limit to 3 while reusing that key gives 409 without a request ID.

```json
{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"maxOutputTokens":4}}
```

Expect one request received and accepted. The receipt records 3 ordinary input tokens, 2 cached and 2 output. Delivery costs 14 test credits and leaves 86 available with zero held. The purchase is 21 test units.

To include a separate Chat call, append `--with-chat` to the Python command **on a fresh run**. Chat takes its model in the body at `POST /v1/chat/completions`. The client checks that swapping these two request formats gives 400 before dispatch.

```json
{"model":"shared","messages":[{"role":"user","content":"hello"}],"max_tokens":4}
```

Even with the same public name and idempotency key, Chat returns `ok` under its own request ID. It costs 3 more credits and zero purchase units. Expect two receipts, 83 available and 21 total purchase units. The simulator accepts only these scripted prompts and limits. Use `fg` and Ctrl+C to stop the gateway, then Ctrl+C in the simulator terminal. Restart both with another empty database for each new trial.

## Check a streamed action

Use the v0.20.0 toolkit containing [action-stream.json](../examples/action-stream.json) and a client with `--stream`. The v0.14.0 reader cannot load the streamed action package. Stop previous examples and use a fresh empty PostgreSQL 17 test database, Python 3.10 or later and free loopback ports 59188 and 8080.

At the toolkit root, start a fresh [simulator](../engineering/fixture/action_events.go) with the same flag as the synchronous example.

```sh
./tools/legato-simulator -action
```

In a second interactive Bash terminal in the same directory, set `LEGATO_DATABASE_URL` to the test database. Run this [standard-library client](../examples/action.py) with the matching gateway. The client uses the operator CLI to inspect each stage.

```sh
export LEGATO_KEY_LOCAL="$(./legato keygen)"
./legato check -config examples/action-stream.json
./legato serve -config examples/action-stream.json &
curl -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
python3 -I -B examples/action.py --stream
curl -fsS http://127.0.0.1:59188/receipts
./legato balance -key developer
```

The body is the same as in the [synchronous example](#retry-a-fixed-action). The new site selects the stream at `POST /action-stream?alt=sse`. Omitting the query, repeating it or adding a field returns 400 before admission. The [format](packages.md#fixed-text-action-streams) is fixed by both packages.

1. The simulator sends `pi` and waits up to 15 seconds. The client checks the send permit, the absence of a final bill and an in-flight retry at `POST /v1beta/models/shared:streamGenerateContent?alt=sse`. It expects 409 with the original request ID.
2. The client signals the simulator directly on loopback without the gateway key. The final event contains `ne`, `STOP` and all four counts. The answer is `pine`. Of the 5 input tokens, 2 are cached. The 2 output tokens bring the total to 7. The receipt therefore records 3 ordinary input, 2 cached and 2 output. Delivery costs 14 test credits and the purchase is 21 units.
3. Another retry returns the original ID. Expect one simulator request received and accepted, 86 available and zero held. Simulator controls do not count as model calls.

For an interruption, restart both processes with another empty test database and append `--interrupt` to `--stream`. The simulator stops after `pi`. Expect `stream_interrupted`, an unknown outcome and one physical request despite both retries. Initially 28 credits are held, nothing is captured and the purchase of up to 40 units remains unresolved. The connector is suspended. Never submit a new idempotency key to recover the missing text.

Use `fg` and Ctrl+C to stop the gateway. Stop the simulator with Ctrl+C. The original [synchronous and Chat trial](#retry-a-fixed-action) still uses `action.json` and its original flags.

## Try the web clients

With a local test PostgreSQL database, run the [Studio tutorial](studio.md). It uses two independent origins, temporary access and a synthetic peer. This exercise is separate from the manual gateway setup below.

## Run the synthetic example

Use the binary, configuration and archives from the same release. Earlier binaries cannot load Beta 1.1.2. Existing sites must [review and approve the updated response guards](operations.md#upgrade-response-guards) before switching pins.

Use Bash with `curl` and `jq`. Set `LEGATO_DATABASE_URL` to a database reserved for this trial. Its user needs permission to create the `legato` schema. If PostgreSQL is already available, skip the following optional Docker block.

```sh
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
docker run -d --name legato-trial-pg -e POSTGRES_PASSWORD -e POSTGRES_DB=legato \
  -p 127.0.0.1:55432:5432 postgres:17.10-bookworm
until docker exec legato-trial-pg pg_isready -U postgres -d legato >/dev/null; do sleep 1; done
export LEGATO_DATABASE_URL="postgresql://postgres:$POSTGRES_PASSWORD@127.0.0.1:55432/legato?sslmode=disable"
```

Keep the following environment in one terminal. A fresh start generates new keys. Retain them securely for a later restart of this same site. Replacing a secret requires a new approval.

```sh
for name in KEY_ONE KEY_TWO KEY_BRIDGE UPSTREAM_ALPHA UPSTREAM_BETA; do
  export "LEGATO_$name=$(./legato keygen)"
done
./legato check -config examples/fixture.json
./tools/legato-simulator &
peer=$!
./legato serve -config examples/fixture.json &
gateway=$!
curl -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
```

The example grants two personal keys and one synthetic service identity. The first personal key starts with 100 test credits. The peer only listens on loopback. Send the word `decline` to make the first connector explicitly refuse before execution.

```sh
api=http://127.0.0.1:8080
body='{"model":"sample","messages":[{"role":"user","content":"decline"}],"max_tokens":4}'
headers=$(mktemp)
ask() {
  curl -sS -D "$headers" -H "Authorization: Bearer $LEGATO_KEY_ONE" \
    -H "Idempotency-Key: $1" -H 'Content-Type: application/json' \
    -d "$body" "$api/v1/chat/completions"
}
ask sample-1
id=$(awk 'tolower($1)=="x-legato-request-id:" {print $2}' "$headers" | tr -d '\r')
curl -fsS http://127.0.0.1:59187/receipts
curl -fsS -H "Authorization: Bearer $LEGATO_KEY_ONE" "$api/_legato/requests/$id"
./legato trace -id "$id"
./legato balance -key one
```

On a fresh database the peer reports two receipts and one acceptance. The request reserves 10 test credits and captures 8 after the terminal bytes are written. The remaining balance is 92, with zero held. Settlement is asynchronous. A receipt can briefly be `open`. Run `ask sample-1` again to get HTTP 409 with the same request ID. The peer counters stay unchanged. No response body is retained for replay.

## Preview, bind and roll back

```sh
./legato replay -config examples/fixture.json -id "$id" -policy once
revision() { ./legato head -config examples/fixture.json | jq -r .revision; }
./legato bind -config examples/fixture.json -expect "$(revision)" -key one -policy once
ask sample-2
./legato bind -config examples/fixture.json -expect "$(revision)" -key one -policy session
./legato export -key one > movements.csv
```

The preview has no side effects. The fresh request `sample-2` now stops at the first refusal with HTTP 502 and no retail capture. Key `two` retains its original behavior. Rollback creates another revision. Existing requests keep their original decision.

For a successful stream, use a new intent.

```sh
curl -N -H "Authorization: Bearer $LEGATO_KEY_ONE" -H 'Content-Type: application/json' \
  -d '{"model":"sample","messages":[{"role":"user","content":"ok"}],"max_tokens":4,"stream":true}' \
  "$api/v1/chat/completions"
kill "$gateway" "$peer"
```

If you used the optional trial database, `docker stop legato-trial-pg` stops it and preserves the container. Keep your database and key material out of source control.

## Connect a local inference server

Use a **separate empty database** for [local.json](../examples/local.json). This example expects a compatible local server listening on `127.0.0.1:59188` with model alias `local-demo`. The connector does not contact a public endpoint or supply a remote credential. Start a local model you have permission to use. An example server invocation is `llama-server -m /path/to/model.gguf --host 127.0.0.1 --port 59188 -a local-demo`.

```sh
export LEGATO_KEY_LOCAL="$(./legato keygen)"
./legato serve -config examples/local.json &
gateway=$!
curl -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
curl -fsS -H "Authorization: Bearer $LEGATO_KEY_LOCAL" -H 'Content-Type: application/json' \
  -d '{"model":"chat","messages":[{"role":"user","content":"Say hello."}],"max_tokens":32}' \
  http://127.0.0.1:8080/v1/chat/completions
curl -N -H "Authorization: Bearer $LEGATO_KEY_LOCAL" -H 'Content-Type: application/json' \
  -d '{"model":"text","input":"Say hello.","max_output_tokens":32,"stream":true}' \
  http://127.0.0.1:8080/v1/responses
kill "$gateway"
```

The included profiles support a restricted text subset. They require the declared terminal signals, native model alias, usage totals and cached-token details. A different server may need its own [package](packages.md). If those fields disappear, inspect the receipt before approving the target again. A missing measurement is never silently priced at zero.

## Check a Chat tool turn

The optional [Chat 1.8.0 site](../examples/chat-turns.json) uses model `grove` with zero test prices and one attempt. In a fresh shell, compile the configuration without opening a database or contacting the peer.

```sh
export LEGATO_KEY_LOCAL="$(./legato keygen)"
./legato check -config examples/chat-turns.json
```

Expect one model, one key and one target. To exercise both reply formats offline with Go 1.27.5, run `go test -count=1 -run '^TestChatTurnsExample$' ./internal/gateway` from the source root. The test reads that same site and the included JSON and SSE fixtures.

For an isolated server trial use a fresh database and a compatible peer at `127.0.0.1:59188` with model `native`. Use this site file instead of `local.json`. Return the [two calls and results](packages.md#grouped-function-history) and [offer only one function](packages.md#grouped-history-with-new-calls). Send either `max_tokens` or `max_completion_tokens` and keep that spelling on retries. The supplied simulator uses a different protocol. See [verification limits](verification.md#chat-tool-turns).

## Check a projected query answer

Choose one example per test site. All three accept a single synchronous JSON command. Use the [request and reply examples](packages.md#single-command-text-lookups) to compare the wire formats.

| Protocol and connector | Optional message | Client receives |
| --- | --- | --- |
| [1.0.0](../examples/lookup.json) | Unavailable | Full reply |
| [1.1.0](../examples/context-query.json) | One text part with fixed settings | Full reply |
| [1.2.0](../examples/answer.json) | Same as 1.1.0 | Answer and any nonempty list of references |

The 1.2.0 example changes only what the client sees. For all three examples, the peer must report the native model, completion status and exactly one call. A peer that omits usage is incompatible. Reference counts never establish usage.

From a source tree containing [the answer site](../examples/answer.json), use Go 1.27.5 and the [isolated PostgreSQL test setup](../CONTRIBUTING.md#local-checks). Run the following at the repository root and confirm the cases pass without skips.

```sh
go test -count=1 -v -run '^TestLookupAnswer' ./internal/gateway
```

The tests run a temporary loopback peer. The [query example](packages.md#project-a-verified-lookup-answer) returns only the answer and any nonempty list of references. Its successful receipt still records one call, a purchase of 3 test units and a customer charge of 7. A missing invoice blocks delivery. The bundled Chat simulator does not serve this route.

`TestLookupAnswerRepublish` uses one database for four revisions. The protocol and connector move together from 1.1.0 to 1.2.0, back to 1.1.0 and again to 1.2.0. Expect four purchases total. Retrying an earlier operation returns its original ID.

## Use the container

Choose either the registry tag or the image archive from the release. The latter works without logging into a registry. Use the matching CPU architecture and verify checksums before loading.

```sh
docker load -i legato-v0.20.0-image-linux-amd64.tar.gz
docker run --rm legato-gateway:v0.20.0-amd64 version
```

On Linux the following runs the local inference example with the same host loopback addresses. Use a freshly configured database or the identical previously approved site and key. Run from the extracted binary archive or repository root.

```sh
docker run --rm --network host --read-only --cap-drop ALL --security-opt no-new-privileges \
  -e LEGATO_DATABASE_URL -e LEGATO_KEY_LOCAL \
  --mount "type=bind,src=$PWD/examples,dst=/examples,readonly" \
  legato-gateway:v0.20.0-amd64 serve -config /examples/local.json -listen 127.0.0.1:8080
```

The binary archives include their corresponding source. The service image contains only the host, CA certificates and license. The simulator, example packages, database and model weights are separate. In an isolated container network configure an explicit reachable origin and pinned local address. Container loopback normally points at the container itself.
