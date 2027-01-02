package mcptools

// v0.10.2494 (cosre-convergence-audit C9, gölge) — skill kaydının yapısal
// sözleşmesi ve boy raporu.
//
//   - sohbette görünen her yerli araç (v1 tam katalog ∪ v2 modelinin gördüğü
//     katalog, koşullu bağımlılıklar dolu) çekirdekte ya da en az bir skill'de;
//   - kayıtta bilinmeyen ad yok, skill'ler arasında ve çekirdekte tekrar yok;
//   - çekirdek ve her çekirdek+skill için araç sayısı ve katalog baytı
//     (CatalogSize: len(ChatDescription()) + len(json(InputSchema)), C1
//     tanımı) PİNLİ: kayıt ya da açıklama değişince sayı görünür kayar.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/mcp"
)

// skillUniverse — skill daraltmasının konusu olan yerli araçlar (ad → araç).
func skillUniverse(t *testing.T) map[string]mcp.Tool {
	t.Helper()
	d := goldenConditionalDeps()
	out := map[string]mcp.Tool{}
	for _, tl := range append(ChatToolListFor(d, "full"), V2ToolList(d, "full")...) {
		if _, ok := out[tl.Name]; !ok {
			out[tl.Name] = tl
		}
	}
	return out
}

func TestSkillRegistryCoversChatCatalog(t *testing.T) {
	u := skillUniverse(t)
	for name := range u {
		if !SkillRegistered(name) {
			t.Errorf("sohbet aracı %q ne çekirdekte ne bir skill'de", name)
		}
	}
	// read_stored_result yalnız storedResults açıkken eklenir (api); kayıtta
	// bilinen ad sayılır.
	known := func(n string) bool { _, ok := u[n]; return ok || n == ReadStoredResultToolName }
	seen := map[string]bool{}
	for _, n := range CoreTools {
		if !known(n) {
			t.Errorf("çekirdekte bilinmeyen araç %q", n)
		}
		if seen[n] {
			t.Errorf("çekirdekte tekrar %q", n)
		}
		seen[n] = true
	}
	names := map[string]bool{}
	for _, s := range Skills {
		if names[s.Name] || s.Name == "" || s.Description == "" || s.Instructions == "" || s.Source != SkillSourceBuiltin {
			t.Errorf("skill %q: ad tekil, açıklama + talimat dolu, kaynak builtin olmalı", s.Name)
		}
		names[s.Name] = true
		in := map[string]bool{}
		for _, n := range s.Tools {
			if !known(n) {
				t.Errorf("skill %s: bilinmeyen araç %q", s.Name, n)
			}
			if in[n] {
				t.Errorf("skill %s: tekrar %q", s.Name, n)
			}
			if seen[n] {
				t.Errorf("skill %s: %q çekirdekte zaten (çekirdek hep açık)", s.Name, n)
			}
			in[n] = true
		}
	}
	if len(Skills) < 5 || len(Skills) > 8 {
		t.Errorf("5–8 skill beklenir, %d var", len(Skills))
	}
}

// Pinli boylar (v0.10.2494, tam bağımlılık, v1 açıklaması). Bugünkü v2 modeli
// 85 araç / 69.731 B görür (catalog_size_test.go chatCatalogV2View*). Çekirdek
// 11 sayılır: read_stored_result evrende yok (yalnız storedResults açıkken).
var skillSizePins = map[string][2]int{
	"core":           {11, 8843},
	"core+health":    {23, 22714}, // get_operation_health servissiz de okur; açıklaması kısaldı
	"core+traces":    {30, 26860}, // v0.10.2583 — find_traces pod; v0.10.2570 http_status
	"core+logs":      {20, 17081}, // 2026-12-20 — get_log_histogram açıklaması kısaldı (−280 B); QA 2026-12-20 services[] (+237 B)
	"core+metrics":   {24, 21941}, // 2027-01-02 — + list_hosts (Host'lar sayfasının okuması); QA 2026-12-20 — "filo" → "tüm servisler"
	"core+changes":   {17, 14360},
	"core+topology":  {22, 16209}, // 2027-01-01 — get_db_health `database` argümanı (+118 B); QA 2026-12-20 — "filo" → "tüm servisler"
	"core+problems":  {24, 17548},
	"core+knowledge": {21, 14371}, // v0.10.2540 — + repo_overview
}

func skillSetSize(u map[string]mcp.Tool, set map[string]bool) CatalogSize {
	var c CatalogSize
	for n, tl := range u {
		if set[n] {
			c.Add(tl.ChatDescription(), tl.InputSchema)
		}
	}
	return c
}

func TestSkillCatalogSizes(t *testing.T) {
	u := skillUniverse(t)
	rows := []struct {
		key string
		set map[string]bool
	}{{"core", SkillToolSet(nil)}}
	for _, s := range Skills {
		rows = append(rows, struct {
			key string
			set map[string]bool
		}{"core+" + s.Name, SkillToolSet([]string{s.Name})})
	}
	var b strings.Builder
	b.WriteString("\nskill katalog boyu (CatalogSize, tam bağımlılık):\n")
	for _, r := range rows {
		c := skillSetSize(u, r.set)
		fmt.Fprintf(&b, "  %-15s araç=%2d  bayt=%6d\n", r.key, c.Tools, c.Bytes())
		pin, ok := skillSizePins[r.key]
		if !ok || pin[0] != c.Tools || pin[1] != c.Bytes() {
			t.Errorf("%s: pin %v, ölçülen {%d, %d} — kayıt ya da açıklama değişti; pini ölçülen değere çek ve commit gövdesine yaz", r.key, pin, c.Tools, c.Bytes())
		}
	}
	all := skillSetSize(u, SkillToolSet(SkillNames()))
	fmt.Fprintf(&b, "  %-15s araç=%2d  bayt=%6d (sohbet evreni)\n", "core+all", all.Tools, all.Bytes())
	t.Log(b.String())
	if all.Tools != len(u) {
		t.Errorf("çekirdek + tüm skill'ler %d araç, evren %d", all.Tools, len(u))
	}
}

func TestSkillToolSetAndKeeps(t *testing.T) {
	set := SkillToolSet([]string{SkillLogs, "yok"})
	if !set["get_service_health"] || !set["log_patterns"] || set["get_trace"] {
		t.Fatalf("küme yanlış: %v", set)
	}
	if !SkillKeeps(set, "ext_server__tool") || SkillKeeps(set, "get_trace") || !SkillKeeps(set, "query_logs") {
		t.Fatal("SkillKeeps: kayıtsız ad kalır, seçim dışı kayıtlı ad düşer")
	}
	if !IsSkillName(SkillTraces) || IsSkillName("core") {
		t.Fatal("IsSkillName kapalı küme")
	}
}
