#!/usr/bin/env bash
set -euo pipefail

version=${1:?release version required}
output=${2:?output directory required}
version_pattern='^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'
if [[ ! "$version" =~ $version_pattern ]]; then
    echo "Invalid release version: $version" >&2
    exit 1
fi

goos=$(go env GOOS)
goarch=$(go env GOARCH)
case "$goos/$goarch" in
    linux/amd64|linux/arm64|darwin/amd64|darwin/arm64) ;;
    *) echo "Unsupported release platform: $goos/$goarch" >&2; exit 1 ;;
esac

commit=$(git rev-parse HEAD)
date=$(date -u +%F)
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
CGO_ENABLED=0 make build BINARY="$stage/mihosh" VERSION="$version" COMMIT="$commit" DATE="$date"

# Keep the gzip member name as mihosh for Homebrew's gunzip -N.
asset="mihosh-$goos-$goarch-${version//+/_}"
gzip -c "$stage/mihosh" > "$stage/$asset.gz"
mkdir -p -- "$output"
mv -- "$stage/$asset.gz" "$output/$asset.gz"
mv -- "$stage/mihosh" "$output/$asset"
printf '%s\n' "$version" > "$output/version.txt"
