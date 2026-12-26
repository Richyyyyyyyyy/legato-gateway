#!/usr/bin/env bash
# Linux CI. Keep Node and browser dependencies out of the gateway image.
set -euo pipefail
mode=${1:?expected check or assemble}
[[ $mode == check || $mode == assemble ]]
root=$PWD
bin=$(mktemp -d)
trap 'rm -rf -- "$bin"' EXIT
version=10.5.2
integrity='2p3CjNP/QNBZIYgjWrJdMgKt2KIHr77caCIg5KACn/v/RWIQK55uRrTj+ei9U+bQXeSFRLDFfUsBeeIsdtEZmw=='
curl -fsSL --retry 3 "https://registry.npmjs.org/pnpm/-/pnpm-$version.tgz" -o "$bin/pnpm.tgz"
[[ "$(openssl dgst -sha512 -binary "$bin/pnpm.tgz" | openssl base64 -A)" == "$integrity" ]]
tar -C "$bin" -xzf "$bin/pnpm.tgz"
ln -s "$bin/package/bin/pnpm.cjs" "$bin/pnpm"
export PATH="$bin:$PATH"
cd web
[[ "$(node -p "require('./package.json').packageManager")" == "pnpm@$version" ]]
pnpm install --frozen-lockfile --ignore-scripts
pnpm exec playwright install --with-deps chromium --only-shell
if [[ $mode == check ]]; then
  pnpm check
  pnpm test
  cd "$root"
  go build -o "$bin/studio" ./engineering/cmd/studio
  bash engineering/studio-smoke.sh "$root" "$bin/studio"
else
  pnpm build
fi
