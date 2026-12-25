#!/usr/bin/env bash
# Adds the embedded OpenTelemetry .NET Automatic Instrumentation release to a
# CycloneDX JSON file: it is data inside the exe, so cyclonedx-gomod cannot
# see it. Version and sha256 come from fetch-dotnet-auto.sh.
set -euo pipefail

bom="$1"
here="$(cd "$(dirname "$0")" && pwd)"
value() { sed -n "s/^$1=//p" "$here/fetch-dotnet-auto.sh" | tr -d '\r'; }
version="$(value VERSION)" sha="$(value SHA256)" asset="$(value ASSET)"
[ -n "$version" ] && [ -n "$sha" ] && [ -n "$asset" ]

jq --arg v "$version" --arg sha "$sha" --arg asset "$asset" '
  ("pkg:github/open-telemetry/opentelemetry-dotnet-instrumentation@v" + $v) as $purl
  | .components = ((.components // []) + [{
      "bom-ref": $purl, type: "library", name: "opentelemetry-dotnet-instrumentation", version: $v, purl: $purl,
      description: ("embedded release asset " + $asset + "; its own components are not listed"),
      hashes: [{alg: "SHA-256", content: $sha}],
      licenses: [{license: {id: "Apache-2.0"}}],
      externalReferences: [{type: "distribution",
        url: ("https://github.com/open-telemetry/opentelemetry-dotnet-instrumentation/releases/download/v" + $v + "/" + $asset)}]
    }])' "$bom" > "$bom.tmp"
mv "$bom.tmp" "$bom"
