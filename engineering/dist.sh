#!/usr/bin/env bash
# Build service binaries and data packages from this checkout only.
set -euo pipefail
version=$(cat VERSION)
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
revision=$(git rev-parse HEAD)
epoch=$(git show -s --format=%ct HEAD)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
out=$PWD/dist
mkdir "$out"
export CGO_ENABLED=0

package() {
  local os=$1 arch=$2 ext="" name="legato-$version-$1-$2"
  local dir="$work/$name"
  [[ "$os" != windows ]] || ext=".exe"
  mkdir -p "$dir/tools"
  GOOS="$os" GOARCH="$arch" go build -mod=readonly -trimpath -buildvcs=false \
    -ldflags="-s -w -buildid= -X main.version=$version" -o "$dir/legato$ext" ./cmd/legato
  GOOS="$os" GOARCH="$arch" go build -mod=readonly -trimpath -buildvcs=false \
    -ldflags="-s -w -buildid=" -o "$dir/tools/legato-simulator$ext" ./engineering/cmd/simulator
  # Ship the corresponding tracked source, license and linked docs alongside
  # each binary. Never package untracked site files from the checkout.
  git archive "$revision" | tar -C "$dir" -xf -
  printf '%s\n' "$revision" > "$dir/REVISION"
  find "$dir" -exec touch -d "@$epoch" {} +
  if [[ "$os" == windows ]]; then
    (cd "$work" && zip -q -X -r "$out/$name.zip" "$name")
  else
    tar --sort=name --mtime="@$epoch" --owner=0 --group=0 --numeric-owner -C "$work" -cf - "$name" | gzip -n > "$out/$name.tar.gz"
  fi
}

image() {
  local arch=$1 tag="legato-gateway:$version-$1"
  docker buildx build --load --provenance=false --platform "linux/$arch" \
    --build-arg "VERSION=$version" --build-arg "REVISION=$revision" -t "$tag" .
  local container
  container=$(docker create --platform "linux/$arch" "$tag")
  docker cp "$container:/legato" "$work/container-$arch"
  docker rm "$container" >/dev/null
  cmp "$work/container-$arch" "$work/legato-$version-linux-$arch/legato"
  if [[ "$arch" == amd64 ]]; then
    [[ $(docker run --rm "$tag" version) == "$version" ]]
    bash engineering/smoke.sh "$tag"
  fi
  docker save "$tag" | gzip -n > "$out/legato-$version-image-linux-$arch.tar.gz"
}

for arch in amd64 arm64; do
  for os in linux windows darwin; do package "$os" "$arch"; done
  image "$arch"
done
(cd "$out" && sha256sum ./*.tar.gz ./*.zip > SHA256SUMS && sha256sum -c SHA256SUMS)
