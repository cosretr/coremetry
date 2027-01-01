package mcptools

// v0.10.2493 (yakınsama audit'i C5) — read_stored_result'ın katalog bedeli
// ve yüzeyi.
//
// Ayar (`cosre_conversation.storedResults`) KAPALIYKEN araç hiçbir katalogda
// yok: catalog_size_test.go'nun C1 pinleri aynen geçer (bu dosya onlara
// dokunmaz). AÇIKKEN sohbet kataloğuna tek araç eklenir; ayrı ratchet satırı
// açık kataloğu pinler. Satır C1 sabitleri + aracın kendi bedeli olarak
// kurulur: başka bir dilim katalog açıklamalarını değiştirip C1 sabitini
// güncellediğinde bu satır kendiliğinden doğru kalır; aracın açıklaması ya da
// şeması uzarsa yalnız readStoredResultCatalogBytes düşer.

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/mcp"
)

// readStoredResultCatalogBytes — aracın CatalogSize bedeli: kısa açıklama
// 160 + şema 280 = 440 B. v0.10.2493 tabanında açık katalog: v1 82 araç /
// 67.793 B, v2 görünümü 86 araç / 70.171 B (C1 pinleri + 1 araç / 440 B).
const readStoredResultCatalogBytes = 440

func TestStoredResultCatalogRatchet(t *testing.T) {
	tool := ReadStoredResultTool(nil)
	own := ChatCatalogSize([]mcp.Tool{tool})
	switch {
	case own.Bytes() > readStoredResultCatalogBytes:
		t.Errorf("read_stored_result BÜYÜDÜ: %d B (açıklama %d + şema %d) > taban %d B. Önce kısalt; bilinçliyse readStoredResultCatalogBytes = %d.",
			own.Bytes(), own.DescBytes, own.SchemaBytes, readStoredResultCatalogBytes, own.Bytes())
	case own.Bytes() < readStoredResultCatalogBytes:
		t.Errorf("read_stored_result küçüldü: %d B < taban %d B — ratchet: readStoredResultCatalogBytes = %d.",
			own.Bytes(), readStoredResultCatalogBytes, own.Bytes())
	}
	d := goldenConditionalDeps()
	for _, tc := range []struct {
		name     string
		tools    []mcp.Tool
		pinTools int
		pinBytes int
	}{
		{"v1 sohbet kataloğu + read_stored_result (ayar açık)", append(ChatToolListFor(d, "full"), tool), chatCatalogFullTools + 1, chatCatalogFullBytes + readStoredResultCatalogBytes},
		{"v2 modelinin gördüğü katalog + read_stored_result (ayar açık)", append(V2ToolList(d, "full"), tool), chatCatalogV2ViewTools + 1, chatCatalogV2ViewBytes + readStoredResultCatalogBytes},
	} {
		got := ChatCatalogSize(tc.tools)
		if got.Tools != tc.pinTools || got.Bytes() != tc.pinBytes {
			t.Errorf("%s: %d araç / %d B, pin %d araç / %d B", tc.name, got.Tools, got.Bytes(), tc.pinTools, tc.pinBytes)
		}
	}
	// v0.10.2494 — VARSAYILAN görünüm (toolDescriptions=v2 + storedResults
	// açık): v2 modelinin turda gördüğü katalog, rehberli açıklama, artı
	// read_stored_result. Yukarıdaki v1 / v2 satırları değişmez.
	if got := ChatCatalogSizeGuided(append(V2ToolList(d, "full"), tool)); got.Tools != chatCatalogV2ViewTools+1 || got.Bytes() != chatCatalogDefaultViewBytes {
		t.Errorf("varsayılan görünüm: %d araç / %d B, pin %d araç / %d B", got.Tools, got.Bytes(), chatCatalogV2ViewTools+1, chatCatalogDefaultViewBytes)
	}
}

// chatCatalogDefaultViewBytes — v0.10.2494 varsayılan görünümün baytı
// (rehberli v2 görünümü + read_stored_result).
const chatCatalogDefaultViewBytes = 82959 // = chatCatalogGuidedV2ViewBytes (82.519; 2027-01-01 get_db_health database argümanı; 2026-12-20 get_log_histogram kısa açıklama; QA 2026-12-20 get_log_histogram services[] + "filo" metni; v0.10.2583 log / trace detay argümanları) + readStoredResultCatalogBytes (440)

// Yüzey: araç kayıt defterinde (ToolList) değil → dış MCP sunucusu (Register)
// ve toolset bölüntüsü onu hiç görmez; sohbet kataloğu kurucuları da (ayar
// kapalıyken bugünkü katalog) içermez.
func TestStoredResultToolNotInRegistry(t *testing.T) {
	d := goldenConditionalDeps()
	for name, list := range map[string][]mcp.Tool{
		"ToolList (dış MCP Register kaynağı)": ToolList(d),
		"ChatToolListFor full":                ChatToolListFor(d, "full"),
		"ChatToolListFor simple":              ChatToolListFor(d, "simple"),
		"V2ToolList full":                     V2ToolList(d, "full"),
	} {
		for _, tl := range list {
			if tl.Name == ReadStoredResultToolName {
				t.Errorf("%s read_stored_result içeriyor", name)
			}
		}
	}
	srv := mcp.New("coremetry", "test")
	Register(srv, d)
	if got, want := srv.ToolCount(), len(ToolList(d))-len(chatOnlyTools); got != want {
		t.Errorf("dış MCP %d araç kaydetti, beklenen %d", got, want)
	}
	if ToolsetOfTool(ReadStoredResultToolName) != "" {
		t.Error("read_stored_result bir toolset'e girmiş — kendi ayarıyla kapılı olmalı")
	}
	tool := ReadStoredResultTool(nil)
	if tool.MinRole != "" || tool.Approval || tool.ShortDescription == "" || tool.Description == "" {
		t.Errorf("rol / onay / açıklama: %+v", tool)
	}
}
