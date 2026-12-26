#!/usr/bin/env bash
# Exercise either the checkout or the extracted Linux toolkit, using the same
# local-only database contract as Studio. Do not forward the launch banner.
set -euo pipefail
root=${1:?expected toolkit directory}
exe=${2:?expected absolute binary path}
[[ $exe == /* && -x $exe ]]
export LEGATO_LAB_DATABASE_URL=${LEGATO_TEST_DATABASE_URL:?expected loopback test database}
coproc LAB { cd "$root" && exec "$exe"; }
pid=$LAB_PID
stop() {
  kill -TERM "$pid" 2>/dev/null || true
  wait "$pid"
}
trap stop EXIT
timeout 90s node --experimental-strip-types web/verify-studio.ts <&"${LAB[0]}"
