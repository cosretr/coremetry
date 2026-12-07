package mcptools

import (
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/internal/mcp"
)

// v0.10.2621 — kapsamsız çağrı "internal" değil needs_scope: eylem kullanıcıya
// takımı sormak, başka araçla filo geneli arama değil.
func TestNoScopeErrorsClassifyAsNeedsScope(t *testing.T) {
	for name, err := range map[string]error{
		"open_problems": errNoProblemScope,
		"find_traces":   errFindTracesNoScope,
		"search_logs":   errSearchLogsNoScope,
	} {
		te := mcp.ClassifyToolError(err)
		if te.Error != ErrNeedsScope || te.Retryable || te.Hint != needsScopeHint || te.Detail == "" {
			t.Errorf("%s: got %+v", name, te)
		}
		if !errors.Is(err, err) {
			t.Errorf("%s: sentinel identity lost", name)
		}
	}
}
