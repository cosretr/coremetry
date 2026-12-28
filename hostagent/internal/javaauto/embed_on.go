//go:build javaauto

package javaauto

import _ "embed"

// The upstream release, unchanged. It is not in git:
// hostagent/scripts/fetch-java-auto.sh puts it here.
//
//go:embed opentelemetry-javaagent.jar
var archive []byte
