//go:build dotnetauto

package dotnetauto

import _ "embed"

// The upstream release asset, unchanged. It is not in git:
// hostagent/scripts/fetch-dotnet-auto.sh puts it here.
//
//go:embed opentelemetry-dotnet-instrumentation-windows.zip
var archive []byte
