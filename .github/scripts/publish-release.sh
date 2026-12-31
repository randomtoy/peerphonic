#!/usr/bin/env bash
set -euo pipefail

tag=${1:?expected a release tag}
version=${tag#v}
registry="ghcr.io/${GITHUB_REPOSITORY_OWNER:?}"
chart="dist/peerphonic-$version.tgz"

if gh release view "$tag" --json isDraft --jq '.isDraft' | grep -qx false; then
  echo "$tag is already published"
  exit 0
fi
(cd dist && shasum -a 256 -c SHA256SUMS)
test -s "$chart"
test -s images/peerphonic.tar
test -s images/peerphonic-web.tar
test -s images/peerphonic-player.tar
for arch in amd64 arm64; do
  test -s "dist/peerphonic-$version-linux-$arch.tar.gz"
  test -s "dist/peerphonic-$version-darwin-$arch.tar.gz"
  test -s "dist/peerphonic-$version-windows-$arch.zip"
done
for archive in images/*.tar; do
  image=$(basename "$archive" .tar)
  regctl image import "$registry/$image:$version" "$archive"
done
helm push "$chart" "oci://$registry/charts" --registry-config "${DOCKER_CONFIG:-$HOME/.docker}/config.json"

options=(--verify-tag --title "Peerphonic $tag")
if [[ -f ".github/releases/$tag.md" ]]; then
  options+=(--notes-file ".github/releases/$tag.md")
else
  options+=(--generate-notes)
fi
if [[ $version == *-* ]]; then
  options+=(--prerelease)
else
  for archive in images/*.tar; do
    repo="$registry/$(basename "$archive" .tar)"
    regctl image copy "$repo:$version" "$repo:${version%.*}"
    regctl image copy "$repo:$version" "$repo:latest"
  done
fi
gh release create "$tag" "${options[@]}" dist/*
