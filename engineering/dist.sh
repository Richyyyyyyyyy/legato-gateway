#!/usr/bin/env bash
# Run after engineering/web.sh assemble in a clean release checkout.
# Only the package and separate static-site archives receive web assets.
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
  GOOS="$os" GOARCH="$arch" go build -mod=readonly -trimpath -buildvcs=false \
    -ldflags="-s -w -buildid=" -o "$dir/tools/legato-studio$ext" ./engineering/cmd/studio
  # Ship the corresponding tracked source, license and linked docs alongside
  # each binary. Never package untracked site files from the checkout.
  git archive "$revision" | tar -C "$dir" -xf -
  for role in admin user; do
    cp -R "$work/static-$role" "$dir/web/$role/dist"
  done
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

# Keep sources separate on a static deployment. Both clients also ship in
# each toolkit so that the launcher has no Node dependency.
static_package() {
  local role=$1
  local src="web/$role/dist" dir="$work/static-$role"
  mkdir -p "$dir/assets"
  cp "$src/index.html" "$src/THIRD-PARTY-LICENSES.md" "$src/Manrope-LICENSE.txt" LICENSE "$dir/"
  grep -Fq "data-audience=\"$role\"" "$dir/index.html"
  for asset in "$src"/assets/*; do
    [[ -f $asset && ! -L $asset && $(basename "$asset") =~ ^[a-zA-Z0-9_-]+-[a-zA-Z0-9_-]{8}\.(css|js|woff2|svg)$ ]]
    cp "$asset" "$dir/assets/"
  done
  printf 'Source: https://github.com/Richyyyyyyyyy/legato-gateway/tree/%s\n' "$revision" > "$dir/SOURCE.txt"
  find "$dir" -exec touch -d "@$epoch" {} +
  (cd "$dir" && zip -q -X -r "$out/legato-$version-web-$role.zip" .)
}

export TZ=UTC
git archive --format=tar --prefix="legato-$version-source/" "$revision" | gzip -n > "$out/legato-$version-source.tar.gz"
static_package admin
static_package user
for arch in amd64 arm64; do
  for os in linux windows darwin; do package "$os" "$arch"; done
  if [[ "$arch" == amd64 ]]; then
    mkdir "$work/extracted"
    tar -xzf "$out/legato-$version-linux-amd64.tar.gz" -C "$work/extracted"
    kit="$work/extracted/legato-$version-linux-amd64"
    for role in admin user; do
      unzip -q "$out/legato-$version-web-$role.zip" -d "$work/$role"
      diff -qr "$work/$role" "$kit/web/$role/dist"
    done
    bash engineering/studio-smoke.sh "$kit" "$kit/tools/legato-studio"
  fi
  image "$arch"
done
(cd "$out" && sha256sum ./*.tar.gz ./*.zip > SHA256SUMS && sha256sum -c SHA256SUMS)
