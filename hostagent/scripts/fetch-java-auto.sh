#!/usr/bin/env bash
# Puts the pinned OpenTelemetry Java agent where "go build -tags javaauto"
# embeds it. Version and sha256 must equal internal/javaauto/javaauto.go. A
# file that is there and right stays. Maven Central is where the project
# publishes it. The Dockerfile runs this with Alpine's sh: no bash-only syntax.
set -euo pipefail

VERSION=2.34.0
SHA256=da44154cea128257779c8a782b9651fd7c0c6aa177cd3810f9a867ac8509555d
ASSET=opentelemetry-javaagent.jar

dir="$(cd "$(dirname "$0")/.." && pwd)/internal/javaauto"
sum() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }

if [ -f "$dir/$ASSET" ] && [ "$(sum "$dir/$ASSET")" = "$SHA256" ]; then
  echo "$ASSET $VERSION: already there"
  exit 0
fi
tmp="$dir/$ASSET.part"
trap 'rm -f "$tmp"' EXIT
curl -fsSL --retry 5 --retry-delay 5 -o "$tmp" \
  "https://repo1.maven.org/maven2/io/opentelemetry/javaagent/opentelemetry-javaagent/$VERSION/opentelemetry-javaagent-$VERSION.jar"
got="$(sum "$tmp")"
if [ "$got" != "$SHA256" ]; then
  echo "$ASSET $VERSION: sha256 is $got, want $SHA256" >&2
  exit 1
fi
mv "$tmp" "$dir/$ASSET"
echo "$ASSET $VERSION: fetched"
