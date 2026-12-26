#!/usr/bin/env bash
# Run only for the checked tag after downloading the verified CI artifact.
set -euo pipefail
version=$(cat VERSION)
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && "$GITHUB_REF" == "refs/tags/$version" ]]
[[ $(git rev-parse HEAD) == "$GITHUB_SHA" ]]
image="ghcr.io/${GITHUB_REPOSITORY,,}"
(cd dist && sha256sum --check SHA256SUMS)
for arch in amd64 arm64; do
  docker load -i "dist/legato-$version-image-linux-$arch.tar.gz"
  local_tag="legato-gateway:$version-$arch"
  [[ $(docker inspect -f '{{.Architecture}}' "$local_tag") == "$arch" ]]
  [[ $(docker inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$local_tag") == "$GITHUB_SHA" ]]
  docker tag "$local_tag" "$image:$version-$arch"
  docker push "$image:$version-$arch"
done

docker buildx imagetools create -t "$image:$version" -t "$image:${version#v}" \
  "$image:$version-amd64" "$image:$version-arm64"
docker buildx imagetools inspect "$image:$version" --raw > "$RUNNER_TEMP/index.json"
jq -e '[.manifests[].platform.architecture] | sort == ["amd64","arm64"]' "$RUNNER_TEMP/index.json"
docker buildx imagetools inspect "$image:$version" > "$RUNNER_TEMP/image.txt"
digest=$(awk '$1=="Digest:" {sub(/^sha256:/, "", $2);print $2;exit}' "$RUNNER_TEMP/image.txt")
[[ "$digest" =~ ^[a-f0-9]{64}$ ]]
docker buildx imagetools inspect "$image@sha256:$digest" >/dev/null
notes="$RUNNER_TEMP/notes.md"
cp "docs/releases/$version.md" "$notes"
printf '\n## Published image\n\n`%s@sha256:%s`\n' "$image" "$digest" >> "$notes"

gh release create "$version" dist/* --verify-tag --title "Legato Gateway $version" --notes-file "$notes"
docker buildx imagetools create -t "$image:latest" "$image@sha256:$digest"
