#!/usr/bin/env bash
# Adds the embedded OpenTelemetry Java agent to a CycloneDX JSON file, like
# sbom-dotnet-auto.sh. Version and sha256 come from fetch-java-auto.sh.
set -euo pipefail

bom="$1"
here="$(cd "$(dirname "$0")" && pwd)"
value() { sed -n "s/^$1=//p" "$here/fetch-java-auto.sh" | tr -d '\r'; }
version="$(value VERSION)" sha="$(value SHA256)" asset="$(value ASSET)"
[ -n "$version" ] && [ -n "$sha" ] && [ -n "$asset" ]

jq --arg v "$version" --arg sha "$sha" --arg asset "$asset" '
  ("pkg:maven/io.opentelemetry.javaagent/opentelemetry-javaagent@" + $v) as $purl
  | .components = ((.components // []) + [{
      "bom-ref": $purl, type: "library", group: "io.opentelemetry.javaagent", name: "opentelemetry-javaagent", version: $v, purl: $purl,
      description: ("embedded file " + $asset + "; its own components are not listed"),
      hashes: [{alg: "SHA-256", content: $sha}],
      licenses: [{license: {id: "Apache-2.0"}}],
      externalReferences: [{type: "distribution",
        url: ("https://repo1.maven.org/maven2/io/opentelemetry/javaagent/opentelemetry-javaagent/" + $v + "/opentelemetry-javaagent-" + $v + ".jar")}]
    }])' "$bom" > "$bom.tmp"
mv "$bom.tmp" "$bom"
