# Management API

[Overview](../README.md) · [API contract](control.openapi.json) · [Operations](operations.md)

Run `legato control` separately from inference. It serves only the management API on a loopback IP. The process needs the approved site, its original environment and a database already migrated by the matching binary. It neither bootstraps a site nor serves static files.

For a complete example with local web clients, see [Studio](studio.md) or [中文演示](studio.zh-CN.md). For a separate deployment, follow the [web hosting guide](../web/README.md#hosting).

## Try the two audiences

From a source checkout, build the binary and run the [synthetic example](quickstart.md#run-the-synthetic-example). Keep that terminal's environment. The [example grants](../internal/control/testdata/access.json) target site `lab`, generation `1`. Check the generation before starting.

```sh
./legato head -config examples/fixture.json
export LEGATO_CONTROL_ADMIN="$(./legato keygen)"
export LEGATO_CONTROL_USER="$(./legato keygen)"
./legato control -config examples/fixture.json -access internal/control/testdata/access.json &
control_pid=$!
```

Use the registered host for each request. These Bash commands send the bearer header through standard input.

```sh
for role in admin user; do
  name="LEGATO_CONTROL_${role^^}"
  printf 'Authorization: Bearer %s\n' "${!name}" |
    curl --noproxy '*' --resolve "$role.localhost:9080:127.0.0.1" -fsS -H @- \
      "http://$role.localhost:9080/control/v1/session"
done
kill "$control_pid"
unset LEGATO_CONTROL_ADMIN LEGATO_CONTROL_USER
```

## Issue and revoke access

Keep actual grants outside the checkout. Protect the file, environment, database and backups. Each grant requires one exact origin, audience, unique subject, RFC 3339 expiry and secret reference under `LEGATO_CONTROL_`. Generate an independent random value of 32–256 characters from letters, digits and `._~-`. Reusing an active model key, upstream credential, proxy username or password, or another management token fails validation. Use short lifetimes and stable IDs. Never reassign an existing key or subject to another person.

- `read` is mandatory. An `admin` grant covers the whole site and omits `keys`. It can inspect requests, attempts, procurement, policies and publications, and compare decisions. Grant `draft` to save shared drafts, `approve` to add policies and `bind` to preview and publish binding changes. These permissions are independent. `GET /session` lists the current permissions.
- A `user` grant lists owned keys and their approved preset IDs. An empty list makes a key read-only. Changing a preset also requires `bind` and a standalone key. Only one user grant may claim each key. A delegated key accepts an empty list only and exposes metadata without request history, usage or binding rights.
- Every operation checks the host, bearer, expiry, file contents and current approval. Replacing or removing the file invalidates access on that listener. Restart all control replicas with the reviewed file and freshly issued secrets after a change. A full `apply` changes the generation and requires new grants. A binding changes only the revision. The transaction rechecks authorization after writing the new revision and its audit receipt, before commit. Revocation after the final check does not undo a publication.

To help a Key owner distinguish presets, a `user` grant may add `preset_names` next to `keys`. For example, use `"preset_names": {"once": "Choose by priority and send once"}` when `once` is selectable. A label must be 1–80 characters of visible text for a preset already listed on that grant. It grants no rights. Review the text against the approved rules before issuing the grant. Keep provider, procurement and internal account details out of labels.

For a user, `GET /policies` returns only these selectable IDs and the optional per-grant `name`. Missing names fall back to IDs. The API never copies an administrator's policy names or rules to the user. Older access files remain valid. Deploy the updated control process before adding this field to a grant file.

Host the two client distributions on distinct HTTPS hostnames. Plain HTTP is reserved for loopback trials. Preserve Host, Authorization and Origin at the proxy. Every POST requires a matching Origin. A GET may omit it. No cross-origin access is granted. Disable caching, header and body logging, and automatic retries at the proxy.

## Check shared resources

`GET /control/v1/sharing` is a read-only administrator operation. It returns the current grant generation and three collections. Use the separate [OpenAPI contract](control.openapi.json) for this view. The existing resources endpoint retains its earlier shape.

- `models` lists only internal IDs with a different caller-facing name, alongside the approved protocol. Operator previews continue to use the internal ID.
- `wallets` lists each shared test wallet once with its present member Keys, request concurrency and balance. A Key owner cannot use this endpoint. Key listings omit a shared balance even for an operator. Do not sum balances across individual Keys to infer a site's funds.
- `capacity_pools` lists approved pools, their present targets, concurrency, held slots and unresolved slots. `unknown` is a subset of `held`. Outstanding permits from retired targets can still consume capacity. A lower limit can leave a pool temporarily over its limit. Resolve lost outcomes only with [independent termination evidence](operations.md#resolving-a-lost-outcome).

These counts describe activity at read time. They are not permission to send. The balance and slot queries share a grant generation but can observe different instants within one response. Do not use this view for atomic reconciliation. A control client must discard a view after a change of grant generation.

## Inspect, publish and undo

[Single-call records](packages.md#single-call-records) add `unit: "call"` to model inventory and frozen decision facts. The input limit measures UTF-8 bytes and the output limit counts records. Preview uses a positive record limit with tools and streaming off. The same one-attempt ceiling applies to preview, replay and admission. In an offline CLI scenario, omit `facts.unit` for token decisions. A call scenario cannot set tools, streaming, delegation or a nonzero trial generation. A verified call has `units: {"calls":"1"}` in the control API. Hourly and daily `calls` are optional decimal strings summed separately from token quantities. These measure verified upstream usage, including a verified reply whose delivery failed. Check delivery and settlement separately. Upgrade strict clients before installing these packages.

For a single image, the model and its frozen decision declare `unit: "image"`. The input limit is the prompt size in UTF-8 bytes and the output limit is one image. An example of verified control evidence is `{"state":"verified","units":{"image":{"count":"1","width":"1536","height":"1024"}}}`. Dimensions describe the actual PNG in pixels. Requested dimensions and a successful HTTP status alone cannot establish this evidence.

The optional decimal string `images` counts verified images separately in each hour and in the rolling 24-hour summary. Zero counts omit the field. Only the current attempt of each logical request contributes, including a measured image whose delivery was interrupted. An image contributes no calls or tokens. Inspect delivery and settlement separately before interpreting a charge. Upgrade strict consumers before enabling the new unit. To withdraw it, drain requests and restore the previous package approvals. Retain a reader for existing image receipts.

Requests, usage, replay and drafts use the authorized generation. The summary counts logical requests over 24 rolling hours and sums only verified units. Positive [cache write](packages.md#separate-cache-writes) counts appear in `cache_write` alongside ordinary input, cached reads and output in verified receipts, hourly buckets and the summary. The field is optional and uses the same decimal string encoding. Old receipts and zero counts omit it. Update strict clients before enabling these packages. Missing or conflicting evidence still contributes no counts. Follow `next_cursor` with the same filters. A written response records the local writer's observation. A null posted amount remains distinct from zero.

Use a synthetic sample with model `sample` and output limit `"4"` for the fixture. Preview runs the policy on synthetic or recorded facts without executing a model, changing a session or reserving funds. A draft is validated against its version and the release revision. Each generation supports 128 draft IDs.

For `POST /preview`, `tools` selects a policy scenario. Its transport requirements come from the internal model's approved protocol. On a [completed history](packages.md#completed-function-history) protocol, `tools: true` models a completed call and result group. The preview excludes targets without `call_history` permission. On ordinary tool protocols the same flag still models new tool definitions. On [joint function profiles](packages.md#completed-calls-alongside-new-definitions) it requires the paired history and live tool permissions. Set it to false for plain text. `stream` is independent. A replay submitted with `request_id` uses the recorded candidates and exclusions without reinterpreting the original request.

Start with one Key. Send its approved preset ID, latest revision, reason and fresh operation ID to `POST /bindings`. The audit record and binding commit together. A retry with the same authorized subject, operation ID and payload can recover the original reply. On HTTP 409, refresh before deciding on a new operation. Keep sensitive data out of names and reasons. In-flight requests retain their original decisions. Selecting the same effective preset can still create a Key override. An administrator must clear this override to restore inheritance. Users cannot roll back publications or restore inheritance themselves. Treat approved preset IDs as visible to the affected Key owners.

## Approve a policy

An authorized administrator can submit the exact reviewed document to `POST /approve`. Include `expected_revision`, `operation_id` and a display `name` of 1–80 characters. The service compiles the document and creates a new immutable preset. Its ID is derived from the site, resource generation and canonical rules. Editing the name or draft ID cannot overwrite it. Duplicate approvals and a full catalog return HTTP 409. The limit is 128 local and online policies combined per generation.

Approval advances the revision and leaves every binding unchanged. Each replica loads the approved plan on first use. A user can select an online preset only after an operator explicitly includes its generated ID in the user's grant. A full `apply` starts a new generation from the trusted site file. Reapprove online policies and review grants before reusing them.

## Optional administrator scopes

Single-Key operation needs no groups. To try group inheritance, add `"groups": [{"id": "lab-pair", "name": "Lab pair"}]` to the site configuration and `"group": "lab-pair"` to each intended Key. Configure membership locally and review it through the [operator workflow](operations.md). Each Key can belong to one explicit group. Group IDs are stable references. Names are display labels. User identities, membership in user organizations and branded frontends are outside this scope model.

The first explicit value wins in this order.

1. A Key override, including a choice made through the CLI or owner portal.
2. A group override.
3. The site default.
4. The initial `policy` on the Key in the trusted site configuration.

`GET /scopes` shows explicit settings, effective policies and each Key's source. A group without a group or site default has an empty effective value, since its members may have different initial policies. Before migrating, pause all publication writers, including older CLI processes. After migration, inspect the active bindings and their sources before enabling writes with the new version. Older writers cannot maintain the scope history. During upgrade, a Key whose policy ever differed from its initial value in the active generation remains an override, including one subsequently rebound to its initial value. An old selection that never changed the stored value is indistinguishable from the initial configuration.

Use `POST /impact` to review a proposed change. For example, a group change on revision 3 uses this body.

```json
{"expected_revision":"3","scope":{"kind":"group","group":"lab-pair"},"policy":"once"}
```

Other selectors are `{"kind":"site"}` and `{"kind":"keys","keys":["one","two"]}`. An explicit selection requires 1–256 unique Key IDs. The service resolves site and group membership itself. An empty policy string clears the selected layer and restores inheritance. More specific exceptions remain in place. A change of source counts even if the effective policy ID stays the same.

For `POST /publish`, add `operation_id` and `reason` to the proposal. The server repeats the impact calculation under the publication lock. A blocked Key rejects the entire change. One successful operation creates one revision. `GET /publications` includes scope changes and single-Key publications from the API and CLI. The older `GET /history` lists only single-Key API bindings.

To undo revision 4 against revision 6, preview `{"expected_revision":"6","rollback_revision":"4"}` with `POST /impact`. Add a new `operation_id` and `reason` and submit to `POST /rollback`. This restores the selected layer's prior settings against the current parents. A batch can restore different overrides, so inspect each item when the summary policy is empty. Rollback requires the original resource generation and current permissions. It creates another revision.
