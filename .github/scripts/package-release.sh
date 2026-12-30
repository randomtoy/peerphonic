#!/usr/bin/env bash
# Run from the repository root with an empty output directory.
set -euo pipefail

version=${1:?expected a version without the v prefix}
out=${2:-dist}
mkdir -p "$out"
out=$(cd "$out" && pwd)
if [[ -n $(ls -A "$out") ]]; then
  echo "Release directory must be empty: $out" >&2
  exit 1
fi
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

for os in linux darwin windows; do
  for arch in amd64 arm64; do
    name="peerphonic-${version}-${os}-${arch}"
    echo "Building $name"
    mkdir "$stage/$name"
    cp LICENSE README.md backend/config.example.json "$stage/$name/"
    binary=peerphonic
    if [[ $os == windows ]]; then binary=peerphonic.exe; fi
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -C backend -trimpath \
      -ldflags="-s -w" -o "$stage/$name/$binary" ./cmd/peerphonic
    if [[ $os == windows ]]; then
      (cd "$stage" && zip -qr "$out/$name.zip" "$name")
    else
      tar -czf "$out/$name.tar.gz" -C "$stage" "$name"
    fi
  done
done

helm package deploy/helm/peerphonic --destination "$out" \
  --version "$version" --app-version "$version"
cd "$out"
shasum -a 256 ./*.tar.gz ./*.zip ./*.tgz > SHA256SUMS
shasum -a 256 -c SHA256SUMS
