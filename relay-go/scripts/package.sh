#!/usr/bin/env bash
set -euo pipefail

version=${1:?Usage: bash scripts/package.sh VERSION OUTPUT_DIRECTORY}
output=${2:?Usage: bash scripts/package.sh VERSION OUTPUT_DIRECTORY}
if [[ ! "$version" =~ ^([0-9]+\.[0-9]+\.[0-9]+|dev-[0-9a-f]+)$ ]]; then
  echo "Invalid relay build version: $version" >&2
  exit 1
fi

mkdir -p "$output"
output=$(cd "$output" && pwd)
cd "$(dirname "$0")/.."
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
cp ../LICENSE README.md "$stage/"
mkdir "$stage/deploy"
cp deploy/doriterm-relay.service "$stage/deploy/"

archives=()
for os in linux darwin; do
  for arch in amd64 arm64; do
    archive="doriterm-relay-$version-$os-$arch.tar.gz"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
      go build -mod=readonly -trimpath -ldflags "-X doriterm-relay/internal/config.buildVersion=$version" \
      -o "$stage/doriterm-relay" ./cmd/relay
    files=(doriterm-relay LICENSE README.md)
    if [[ "$os" == linux ]]; then
      files+=(deploy/doriterm-relay.service)
    fi
    tar -czf "$output/$archive" -C "$stage" "${files[@]}"
    archives+=("$archive")
  done
done

cd "$output"
shasum -a 256 "${archives[@]}" > SHA256SUMS.txt
