package mcp

import (
	"encoding/json"
	"testing"
)

// Hazır JSON gövdesi (önbellek) kaçışlı gelir; modele yine düz gider ve anlamı
// değişmez.
func TestMarshalResultUnescapesRawBodies(t *testing.T) {
	raw := json.RawMessage(`{"href":"/a?x=1\u0026y=2","cmp":"a \u003e b \u003c c","lit":"\\u0026","q":"\"\u0026"}`)
	got, err := MarshalResult(map[string]any{"body": raw, "link": "/b?x=1&y=2"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"body":{"href":"/a?x=1&y=2","cmp":"a > b < c","lit":"\\u0026","q":"\"&"},"link":"/b?x=1&y=2"}`
	if string(got) != want {
		t.Fatalf("%s\nbeklenen %s", got, want)
	}
	var v map[string]map[string]string
	_ = json.Unmarshal([]byte(`{"body":`+string(raw)+`}`), &v)
	var w struct{ Body map[string]string }
	if err := json.Unmarshal(got, &w); err != nil || w.Body["lit"] != v["body"]["lit"] || w.Body["href"] != v["body"]["href"] {
		t.Errorf("anlam değişti: %v %v", w, err)
	}
}
