#!/usr/bin/env bash
# Puts the pinned OpenTelemetry .NET Automatic Instrumentation release where
# "go build -tags dotnetauto" embeds it. Version and sha256 must equal
# internal/dotnetauto/dotnetauto.go. A file that is there and right stays.
# The Dockerfile runs it with Alpine's sh: no bash-only syntax here.
set -euo pipefail

VERSION=1.21.0
SHA256=ba158d746e5144c9bf9b25ba1127750dff5b007990ad66aac741850af7e8a901
ASSET=opentelemetry-dotnet-instrumentation-windows.zip

dir="$(cd "$(dirname "$0")/.." && pwd)/internal/dotnetauto"
sum() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }

if [ -f "$dir/$ASSET" ] && [ "$(sum "$dir/$ASSET")" = "$SHA256" ]; then
  echo "$ASSET $VERSION: already there"
  exit 0
fi
tmp="$dir/$ASSET.part"
trap 'rm -f "$tmp"' EXIT
curl -fsSL --retry 3 -o "$tmp" \
  "https://github.com/open-telemetry/opentelemetry-dotnet-instrumentation/releases/download/v$VERSION/$ASSET"
got="$(sum "$tmp")"
if [ "$got" != "$SHA256" ]; then
  echo "$ASSET $VERSION: sha256 is $got, want $SHA256" >&2
  exit 1
fi
mv "$tmp" "$dir/$ASSET"
echo "$ASSET $VERSION: fetched"
