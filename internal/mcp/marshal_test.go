package mcp

import (
	"errors"
	"testing"
)

func TestMarshalResultKeepsLinksReadable(t *testing.T) {
	b, err := MarshalResult(map[string]string{"href": "/traces?service=a&range=1h", "note": "p99 > 5s"})
	if err != nil || string(b) != `{"href":"/traces?service=a&range=1h","note":"p99 > 5s"}` {
		t.Errorf("%s %v", b, err)
	}
}

// Eksik argüman "internal, beklenmeyen hata" sayılırsa model düzeltemez.
func TestCallerErrorsAreClassified(t *testing.T) {
	for msg, want := range map[string]string{
		"give runbook_id, problem_id, rule_id or service":    ToolErrBadArgs,
		"kind=deploy requires namespace and workload (name)": ToolErrBadArgs,
		"query gerekli (≥2 karakter)":                        ToolErrBadArgs,
		"service and query required":                         ToolErrBadArgs,
		"sql: no rows in result set":                         ToolErrNotFound,
		"something exploded":                                 ToolErrInternal,
	} {
		if got := ClassifyToolError(errors.New(msg)).Error; got != want {
			t.Errorf("%q: %s", msg, got)
		}
	}
}
