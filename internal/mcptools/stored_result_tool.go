package mcptools

// stored_result_tool.go — v0.10.2493 (docs/audit/cosre-convergence-audit.md,
// dilim C5; kararlar K4a / K15): kırpılmış bir sohbet araç sonucunun devamını
// okuyan `read_stored_result` aracının SÖZLEŞMESİ (ad, açıklama, şema, rol).
//
// Depo ve handler api paketinde (api/chat_stored_results.go): sonuç tek bir
// alışverişin (soru → cevap) belleğinde yaşar; dosya, Redis, şema yok.
//
// KATALOG DIŞI: araç ToolList'te DEĞİL. Bu yüzden
//   - dış MCP sunucusuna (Register) hiç kaydedilmez — chatOnlyTools'a gerek
//     yok; ref'ler yalnız sohbet alışverişinin belleğinde anlamlı;
//   - toolset bölüntüsünde yok (toolset_test.go ToolList'i böler) — kendi
//     anahtarı `cosre_conversation.storedResults` ile açılır/kapanır, toolset
//     süzgecinden geçmez (add_problem_note ile aynı duruş);
//   - kapalıyken sohbet kataloğu, C1 ratchet pinleri ve istek baytı aynen
//     (stored_result_catalog_test.go açık katalog için ayrı satır pinler).

import "github.com/cilcenk/coremetry/internal/mcp"

// ReadStoredResultToolName — aracın adı (api kırpma notu bu adı yazar).
const ReadStoredResultToolName = "read_stored_result"

// ReadStoredResultArgs — argümanlar. offset / limit RUNE (Unicode karakter)
// cinsinden: kırpma notu "ilk N karakter verildi" der ve kesim rune sınırında.
type ReadStoredResultArgs struct {
	Ref    string `json:"ref"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// ReadStoredResultTool — aracın kaydı; handler çağıranın (alışveriş deposu).
func ReadStoredResultTool(h mcp.ToolHandler) mcp.Tool {
	return mcp.Tool{
		Name: ReadStoredResultToolName,
		ShortDescription: "Bu soruda kırpılan bir araç sonucunun devamını okur; yalnız kırpma notunda ref varsa. " +
			"offset = notta yazan sayı; more=true ise next_offset ile sürdür.",
		Description: "Read a slice of a tool result that was truncated earlier in THIS exchange. Use only with a ref " +
			"given in a truncation note. offset and limit count characters (Unicode code points) of the original " +
			"result text; the server clips the page to the per-result budget. Returns {ref, offset, returned, total, " +
			"more, next_offset, text}. Refs live only until the answer; an unknown or expired ref returns not_found — " +
			"then call the original tool again with a narrower filter. Read-only, no external call.",
		MinRole: "", // viewer — salt-okur, yalnız bu alışverişin kendi çıktısı
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ref":    map[string]any{"type": "string", "description": "kırpma notundaki ref"},
				"offset": map[string]any{"type": "integer", "minimum": 0, "description": "başlangıç karakteri"},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "description": "boş = bütçeye sığan en çok"},
			},
			"required": []string{"ref"},
		},
		Handler: h,
	}
}
