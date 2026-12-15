package chstore

import (
	"strings"
	"testing"
)

func TestOpampAgentListWhere(t *testing.T) {
	w, args := opampAgentListWhere(OpampAgentFilter{})
	if w != "1 = 1 AND forgotten = 0" || len(args) != 0 {
		t.Fatalf("varsayılan: %q %v", w, args)
	}
	w, args = opampAgentListWhere(OpampAgentFilter{Env: "prod", Kind: "collector", Connected: "0", Search: "node-a", IncludeForgotten: true})
	if strings.Contains(w, "forgotten") {
		t.Fatalf("forgotten dahil edilmeliydi: %q", w)
	}
	for _, want := range []string{"env = ?", "agent_kind = ?", "connected = 0", "positionCaseInsensitive(host_name, ?)"} {
		if !strings.Contains(w, want) {
			t.Fatalf("%q yok: %q", want, w)
		}
	}
	if len(args) != 6 || args[0] != "prod" || args[1] != "collector" || args[2] != "node-a" {
		t.Fatalf("args: %v", args)
	}
	// Değer yapıya sızmaz (enjeksiyon): bilinmeyen connected değeri yok sayılır.
	w, _ = opampAgentListWhere(OpampAgentFilter{Connected: "1 OR 1=1"})
	if strings.Contains(w, "OR 1=1") || strings.Contains(w, "connected") {
		t.Fatalf("connected serbest metin almamalı: %q", w)
	}
}

func TestOpampAgentLightColsKeepsOrder(t *testing.T) {
	full := strings.Split(opampAgentCols, ",")
	light := strings.Split(opampAgentLightCols, ",")
	if len(full) != len(light) {
		t.Fatalf("sütun sayısı farklı: %d / %d", len(full), len(light))
	}
	for _, c := range []string{"description_json", "health_json", "packages_json"} {
		if !strings.Contains(opampAgentLightCols, "'' AS "+c) {
			t.Fatalf("%s hafif listede boşaltılmamış", c)
		}
	}
}
