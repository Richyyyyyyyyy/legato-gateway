#!/usr/bin/env bash
# Run against a fresh database and the exact local container tag under test.
set -euo pipefail

image=${1:?expected an image tag}
: "${LEGATO_DATABASE_URL:?expected an empty, disposable database}"
work=$(mktemp -d)
name="legato-smoke-$$"
peer=""
cleanup() {
  if [[ -n "$peer" ]]; then kill "$peer" 2>/dev/null || true; fi
  docker rm -f "$name" >/dev/null 2>&1 || true
  rm -rf -- "$work"
}
trap cleanup EXIT

for id in KEY_ONE KEY_TWO KEY_BRIDGE UPSTREAM_ALPHA UPSTREAM_BETA; do
  export "LEGATO_$id=$(openssl rand -hex 24)"
done

go build -o "$work/peer" ./engineering/cmd/simulator
"$work/peer" > "$work/peer.log" 2>&1 &
peer=$!
docker run --detach --name "$name" --network host --read-only --cap-drop ALL \
  --security-opt no-new-privileges --mount "type=bind,src=$PWD/examples,dst=/examples,readonly" \
  -e LEGATO_DATABASE_URL -e LEGATO_KEY_ONE -e LEGATO_KEY_TWO -e LEGATO_KEY_BRIDGE \
  -e LEGATO_UPSTREAM_ALPHA -e LEGATO_UPSTREAM_BETA \
  "$image" serve -config /examples/fixture.json -listen 127.0.0.1:59185 >/dev/null

api=http://127.0.0.1:59185
curl --noproxy '*' -fsS --retry 12 --retry-delay 1 --retry-connrefused "$api/readyz" || {
  docker logs "$name"
  exit 1
}
curl -fsS http://127.0.0.1:59187/receipts | jq -e '.received == 0'
query() {
  curl -sS -H "Authorization: Bearer $LEGATO_KEY_ONE" -H "Idempotency-Key: $1" \
    -H 'Content-Type: application/json' -D "$work/headers" -o "$work/body" -w '%{http_code}' \
    -d "$2" "$api/v1/chat/completions"
}
body='{"model":"sample","messages":[{"role":"user","content":"decline"}],"max_tokens":4}'
[[ $(query first "$body") == 200 ]]
jq -e '.model == "sample" and .choices[0].message.content == "ok"' "$work/body"
id=$(awk 'tolower($1)=="x-legato-request-id:" {print $2}' "$work/headers" | tr -d '\r')
[[ -n "$id" && $(query first "$body") == 409 ]]
jq -e '.error.code == "request_already_admitted"' "$work/body"
for i in {1..30}; do
  curl -fsS -H "Authorization: Bearer $LEGATO_KEY_ONE" "$api/_legato/requests/$id" > "$work/receipt"
  if jq -e '.settlement=="captured"' "$work/receipt" >/dev/null; then break; fi
  sleep 0.1
done
jq -e '.posted == 8 and .delivery == "written"' "$work/receipt"
docker exec "$name" /legato trace -id "$id" | jq -e '.attempts | map(.state) == ["declined","succeeded"]'
docker exec "$name" /legato replay -config /examples/fixture.json -id "$id" -policy once \
  | jq -e '.observed.on_decline == "b" and .prediction.stop == "attempt_limit"'
curl -fsS http://127.0.0.1:59187/receipts | jq -e '.received == 2 and .accepted == 1'
[[ $(query second '{"model":"sample","messages":[{"role":"user","content":"ok"}],"stream":true,"max_tokens":4}') == 200 ]]
grep -q '^data: \[DONE\]$' "$work/body"
curl -fsS http://127.0.0.1:59187/receipts | jq -e '.received == 3 and .accepted == 2'
echo 'Image passed JSON, SSE, failover, duplicate, trace, replay and settlement checks.'
