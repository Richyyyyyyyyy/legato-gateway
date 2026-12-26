#!/usr/bin/env bash
# Versioned Linux CI tools, verified before extraction. Nothing is installed globally.
set -euo pipefail
tools=$(mktemp -d)
trap 'rm -rf -- "$tools"' EXIT
fetch() {
  curl -fsSL --retry 3 "https://github.com/$1" -o "$tools/tool.tgz"
  echo "$2  $tools/tool.tgz" | sha256sum -c -
  tar -xzf "$tools/tool.tgz" -C "$tools" "$3"
}

fetch golangci/golangci-lint/releases/download/v2.14.0/golangci-lint-2.14.0-linux-amd64.tar.gz \
  ab90aeb7b066f92a33415b638a50fe5344bbb75a0d32ad30cc248d88f81032ab \
  golangci-lint-2.14.0-linux-amd64/golangci-lint
"$tools/golangci-lint-2.14.0-linux-amd64/golangci-lint" run --timeout=4m ./...
fetch gitleaks/gitleaks/releases/download/v8.30.1/gitleaks_8.30.1_linux_x64.tar.gz \
  551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb gitleaks
"$tools/gitleaks" dir . --redact --no-banner
