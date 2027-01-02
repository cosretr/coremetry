package api

// v0.10.2493 (yakınsama audit'i C5) — kırpılan araç sonucu alışveriş
// belleğinde saklanır ve read_stored_result ile geri okunur
// (chat_stored_results.go). Sözleşme: kırp → notta ref → sayfalar birleşince
// özgün metin; bellek tavanı; her çıkışta boşalma; kapalı = bayt aynı.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// bigToolJSON — kaçış gerektiren karakterler (", \, <, >, &, \n) ve çok baytlı
// Türkçe harfler taşıyan, tavanı birkaç kat aşan araç sonucu.
func bigToolJSON(rows int) string {
	type row struct {
		Service string `json:"service"`
		Note    string `json:"note"`
		N       int    `json:"n"`
	}
	rs := make([]row, rows)
	for i := range rs {
		rs[i] = row{Service: fmt.Sprintf("ödeme-servisi-%d", i), Note: "çağrı <gecikme> & \"zaman aşımı\" \\ satır\nşğıüöç", N: i}
	}
	b, _ := json.Marshal(map[string]any{"rows": rs})
	return string(b)
}

var storedNoteRe = regexp.MustCompile(`ref="(r\d+)", toplam (\d+) karakter\. Devamını okumak için read_stored_result\(ref="r\d+", offset=(\d+)\)`)

// Kapalı (nil depo): katalog eklemesi yok, kapı clampToolResultForLoopScaled'in aynısı.
func TestStoredResultsOffIsIdentity(t *testing.T) {
	var m *chatStoredResults = newChatStoredResults(false)
	if m != nil || m.tools() != nil || m.storedBytes() != 0 {
		t.Fatal("kapalı depo nil olmalı ve araç sunmamalı")
	}
	m.release() // nil alıcı no-op
	v2 := &v2LoopPlan{Budget: loopBudget{ToolTextBytes: 2048}}
	for _, in := range []string{"", `{"ok":true}`, bigToolJSON(400)} {
		for _, plan := range []*v2LoopPlan{nil, v2} {
			for _, scale := range []int{1, 4} {
				want, _ := clampToolResultForLoopScaled(plan, in, scale)
				if got := m.clampForLoop(plan, "list_services", in, scale); got != want {
					t.Fatalf("kapalı kapı baytı değiştirdi (plan=%v scale=%d)", plan != nil, scale)
				}
			}
		}
	}
}

// Kırp → notta ref → sayfalar birleşince özgün metin. v1 (rune tavanı) ve v2
// (bayt tavanı) iki yolda; her sayfanın JSON'u tavana sığar (bir daha kırpılmaz).
func TestStoredResultsTruncateRefReadBack(t *testing.T) {
	full := bigToolJSON(600)
	for _, tc := range []struct {
		name  string
		plan  *v2LoopPlan
		scale int
	}{
		{"v1 ölçek 1", nil, 1},
		{"v1 ölçek 2", nil, 2},
		{"v2 bayt 2048", &v2LoopPlan{Budget: loopBudget{ToolTextBytes: 2048}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newChatStoredResults(true)
			base, cut := clampToolResultForLoopScaled(tc.plan, full, tc.scale)
			if !cut {
				t.Fatal("girdi tavanı aşmalı")
			}
			out := m.clampForLoop(tc.plan, "list_services", full, tc.scale)
			if !strings.HasPrefix(out, base) {
				t.Fatal("taban kırpma notu bayt aynı kalmalı; ref notu ARDINA eklenir")
			}
			g := storedNoteRe.FindStringSubmatch(out[len(base):])
			if g == nil {
				t.Fatalf("notta ref yok: %q", out[len(base):])
			}
			ref := g[1]
			total, _ := strconv.Atoi(g[2])
			offset, _ := strconv.Atoi(g[3])
			if total != utf8.RuneCountInString(full) {
				t.Fatalf("toplam %d, beklenen %d", total, utf8.RuneCountInString(full))
			}
			// Modelin elindeki ilk parça = özgünün ilk `offset` runesi.
			head := string([]rune(full)[:offset])
			if !strings.HasPrefix(base, head) || strings.HasPrefix(base, string([]rune(full)[:offset+1])) {
				t.Fatalf("notun offset'i (%d) modele verilen kısımla örtüşmüyor", offset)
			}
			var sb strings.Builder
			sb.WriteString(head)
			pages := 0
			for {
				p, err := m.read(mcptools.ReadStoredResultArgs{Ref: ref, Offset: offset})
				if err != nil {
					t.Fatalf("okuma: %v", err)
				}
				if p.Returned == 0 && p.More {
					t.Fatal("ilerlemeyen sayfa")
				}
				b, _ := json.Marshal(p)
				if again := m.clampForLoop(tc.plan, mcptools.ReadStoredResultToolName, string(b), tc.scale); again != string(b) {
					t.Fatalf("sayfa %d sonuç başına bütçeye sığmadı (%d B)", pages, len(b))
				}
				sb.WriteString(p.Text)
				pages++
				if p.Total != total || p.NextOffset != offset+p.Returned {
					t.Fatalf("sayfa alanları: %+v", p)
				}
				offset = p.NextOffset
				if !p.More {
					break
				}
				if pages > 10000 {
					t.Fatal("bitmeyen sayfalama")
				}
			}
			if sb.String() != full {
				t.Fatal("sayfalar birleşince özgün sonuç çıkmadı")
			}
			if pages < 2 {
				t.Fatalf("en az iki sayfa bekleniyordu: %d", pages)
			}
			// limit uyulur.
			p, err := m.read(mcptools.ReadStoredResultArgs{Ref: ref, Offset: 5, Limit: 7})
			if err != nil || p.Returned != 7 || p.Text != string([]rune(full)[5:12]) || !p.More {
				t.Fatalf("limit: %+v %v", p, err)
			}
			// Okuma sonucu kırpılsa bile yeniden saklanmaz.
			before := m.storedBytes()
			_ = m.clampForLoop(tc.plan, mcptools.ReadStoredResultToolName, full, tc.scale)
			if m.storedBytes() != before {
				t.Fatal("okuma sonucu yeniden saklandı")
			}
		})
	}
}

// Kırpılmayan sonuç saklanmaz, not eklenmez.
func TestStoredResultsUntruncatedNotStored(t *testing.T) {
	m := newChatStoredResults(true)
	if out := m.clampForLoop(nil, "list_services", `{"ok":true}`, 1); out != `{"ok":true}` || m.storedBytes() != 0 {
		t.Fatalf("kırpılmayan sonuç değişti ya da saklandı: %q", out)
	}
}

func toolErrClass(t *testing.T, err error) mcp.ToolError {
	t.Helper()
	if err == nil {
		t.Fatal("hata bekleniyordu")
	}
	var te mcp.ToolError
	if e := json.Unmarshal([]byte(mcp.ToolErrorJSON(err)), &te); e != nil {
		t.Fatal(e)
	}
	return te
}

// Bellek tavanı: toplam bayt tavanı ve ref sayısı tavanı aşılınca EN ESKİ
// ref'ler düşer, not söyler; silinen ref not_found; tavandan büyük tek sonuç
// saklanmaz.
func TestStoredResultsMemoryCap(t *testing.T) {
	m := newChatStoredResults(true)
	chunk := strings.Repeat("a", chatStoredResultsMaxBytes/2-10) // iki tanesi sığar, üçüncüsü r1'i düşürür
	for i := 1; i <= 2; i++ {
		if out := m.clampForLoop(nil, "t", chunk, 1); strings.Contains(out, "bellek tavanı") {
			t.Fatalf("%d. sonuçta erken düşürme", i)
		}
	}
	out := m.clampForLoop(nil, "t", chunk, 1)
	if !strings.Contains(out, `ref="r3"`) || !strings.Contains(out, "[bellek tavanı: eski sonuç(lar) r1 silindi, artık okunamaz.]") {
		t.Fatalf("düşürme notu yok: %q", out[len(out)-300:])
	}
	if b := m.storedBytes(); b > chatStoredResultsMaxBytes || b != 2*len(chunk) {
		t.Fatalf("tutulan bayt %d (tavan %d)", b, chatStoredResultsMaxBytes)
	}
	_, err := m.read(mcptools.ReadStoredResultArgs{Ref: "r1"})
	if te := toolErrClass(t, err); te.Error != mcp.ToolErrNotFound || !strings.Contains(te.Detail, "bellek tavanı") || te.Hint == "" {
		t.Fatalf("silinen ref: %+v", te)
	}
	if _, err := m.read(mcptools.ReadStoredResultArgs{Ref: "r2"}); err != nil {
		t.Fatalf("r2 hâlâ okunmalı: %v", err)
	}
	// Tavandan büyük tek sonuç: saklanmaz, not söyler, mevcutlar korunur.
	huge := strings.Repeat("b", chatStoredResultsMaxBytes+1)
	if out := m.clampForLoop(nil, "t", huge, 1); !strings.Contains(out, "[tam sonuç saklanamadı:") || strings.Contains(out, "ref=") {
		t.Fatal("tavandan büyük sonuç notu yok")
	}
	if m.storedBytes() != 2*len(chunk) {
		t.Fatal("büyük sonuç mevcutları düşürmemeli")
	}
	// Ref sayısı tavanı.
	n := newChatStoredResults(true)
	small := strings.Repeat("c", chatToolResultMaxRunes+1)
	var last string
	for i := 0; i <= chatStoredResultsMaxRefs; i++ {
		last = n.clampForLoop(nil, "t", small, 1)
	}
	if !strings.Contains(last, "r1 silindi") || len(n.refs) != chatStoredResultsMaxRefs {
		t.Fatalf("ref tavanı: %d ref", len(n.refs))
	}
}

// Temizlik: release sonrası her ref not_found ("süresi doldu"), bellek sıfır,
// yeni kırpma saklanmaz ve not eklemez. Döngü depoyu kurduğu satırda defer'ler.
func TestStoredResultsReleasedOnExit(t *testing.T) {
	m := newChatStoredResults(true)
	full := bigToolJSON(300)
	_ = m.clampForLoop(nil, "t", full, 1)
	if m.storedBytes() == 0 {
		t.Fatal("saklanmadı")
	}
	m.release()
	if m.storedBytes() != 0 {
		t.Fatal("release belleği boşaltmadı")
	}
	_, err := m.read(mcptools.ReadStoredResultArgs{Ref: "r1"})
	if te := toolErrClass(t, err); te.Error != mcp.ToolErrNotFound || !strings.Contains(te.Detail, "süresi doldu") {
		t.Fatalf("bırakılmış depo: %+v", te)
	}
	base, _ := clampToolResultForLoopScaled(nil, full, 1)
	if out := m.clampForLoop(nil, "t", full, 1); out != base || m.storedBytes() != 0 {
		t.Fatal("bırakılmış depo sakladı ya da not ekledi")
	}
	// Kaynak pini: depo kurulur kurulmaz defer release (iptal / hata / tavan /
	// panik — fonksiyonun her çıkışı).
	b, err := os.ReadFile("copilot_chat.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "srs := newChatStoredResults(storedResultsOn())")
	if i < 0 || !strings.HasPrefix(strings.TrimLeft(src[i:][strings.Index(src[i:], "\n"):], " \t\n"), "defer srs.release()") {
		t.Fatal("copilot_chat.go: depo kurulumunun hemen ardından defer srs.release() bekleniyor")
	}
}

// Hatalar: bilinmeyen ref, boş ref, aralık dışı offset — adlandırılmış sınıf.
func TestStoredResultsErrors(t *testing.T) {
	m := newChatStoredResults(true)
	_ = m.clampForLoop(nil, "t", bigToolJSON(300), 1)
	for _, tc := range []struct {
		a     mcptools.ReadStoredResultArgs
		class string
	}{
		{mcptools.ReadStoredResultArgs{Ref: "r9"}, mcp.ToolErrNotFound},
		{mcptools.ReadStoredResultArgs{}, mcp.ToolErrBadArgs},
		{mcptools.ReadStoredResultArgs{Ref: "r1", Offset: -1}, mcp.ToolErrBadArgs},
		{mcptools.ReadStoredResultArgs{Ref: "r1", Offset: 1 << 30}, mcp.ToolErrBadArgs},
	} {
		_, err := m.read(tc.a)
		if te := toolErrClass(t, err); te.Error != tc.class {
			t.Errorf("%+v: sınıf %q, beklenen %q", tc.a, te.Error, tc.class)
		}
	}
	// Handler: bozuk JSON → decode args (bad_args sınıfı).
	_, err := m.handle(context.Background(), json.RawMessage(`{`))
	if err == nil || !strings.HasPrefix(err.Error(), "decode args:") {
		t.Fatalf("bozuk argüman: %v", err)
	}
	var own mcp.ToolErrorer
	if _, err := m.handle(context.Background(), json.RawMessage(`{"ref":"r1","offset":0}`)); err != nil || errors.As(err, &own) {
		t.Fatalf("geçerli okuma: %v", err)
	}
}

// jsonEscSize encoding/json ile aynı (ya da üst sınır) boyu verir.
func TestStoredResultsJSONEscSize(t *testing.T) {
	for _, r := range []rune{'a', 'ş', '€', '😀', '"', '\\', '\n', '\t', '\r', '<', '>', '&', 0x01, ' '} {
		b, _ := json.Marshal(string(r))
		wb, wr := jsonEscSize(r)
		if got := len(b) - 2; got > wb {
			t.Errorf("%q: json %d B > tahmin %d", r, got, wb)
		}
		if got := utf8.RuneCount(b) - 2; got > wr {
			t.Errorf("%q: json %d rune > tahmin %d", r, got, wr)
		}
	}
}

// Ayar API'si: storedResults PUT ile açılır/kapanır (yalnız admin), geçersiz
// tip 400 ve yazmaz, her yazım audit satırında önce/sonra taşır.
func TestCosreConversationStoredResultsPut(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	setStoredResults(t, false)
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)
	if w := rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, ""); !strings.Contains(w.Body.String(), `"storedResults":false`) {
		t.Fatalf("GET alanı göstermiyor: %s", w.Body)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"storedResults":true}`, auth.RoleEditor, ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor PUT %d", w.Code)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"storedResults":"evet"}`, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest || st.saves != 0 {
		t.Fatalf("geçersiz tip %d", w.Code)
	}
	w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"storedResults":true}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || !chstore.CurrentCosreConversation().StoredResults || !st.saved.StoredResults || !storedResultsOn() {
		t.Fatalf("admin PUT %d: %s", w.Code, w.Body)
	}
	if a := nextAudit(t, s); a.Action != "settings.cosre_conversation.update" ||
		!strings.Contains(a.Details, `"before":{`) || !strings.Contains(a.Details, `"storedResults":false,`) || !strings.Contains(a.Details[strings.Index(a.Details, `"after":`):], `"storedResults":true,`) { // v0.10.2494 — sonraki alanlar (parallelTools, …) eklenince de geçerli
		t.Fatalf("audit = %+v", a)
	}
}

// ── uçtan uca: gerçek sohbet döngüsü ─────────────────────────────────────

func setStoredResults(t *testing.T, on bool) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := loopSettingsOff() // v0.10.2494 — diğer döngü ayarları açıkça kapalı
	c.StoredResults = on
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// storedLoopSeam — büyük sonuç döndüren sahte araç; read_stored_result GERÇEK handler'a gider.
func storedLoopSeam(t *testing.T, big string) {
	t.Helper()
	chatLoopHandlerSeam = func(name string, h mcp.ToolHandler) mcp.ToolHandler {
		if name == mcptools.ReadStoredResultToolName {
			return h
		}
		return func(context.Context, json.RawMessage) (any, error) { return json.RawMessage(big), nil }
	}
	t.Cleanup(func() { chatLoopHandlerSeam = nil })
}

type wireBody struct {
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
}

func parseWire(t *testing.T, raw []byte) wireBody {
	t.Helper()
	var b wireBody
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b wireBody) hasTool(name string) bool {
	for _, tl := range b.Tools {
		if tl.Function.Name == name {
			return true
		}
	}
	return false
}

func (b wireBody) lastTool() string {
	for i := len(b.Messages) - 1; i >= 0; i-- {
		if b.Messages[i].Role == "tool" {
			return b.Messages[i].Content
		}
	}
	return ""
}

// Açık: katalogda araç var; kırpılan sonucun notunda ref; model notla okur ve
// sayfa ilk parçanın tam devamıdır.
func TestStoredResultsLoopOn(t *testing.T) {
	setStoredResults(t, true)
	big := bigToolJSON(2500)
	var pageErr string
	l := newSplitLLM(t, func(_ string, n int, body map[string]any) (int, map[string]any) {
		switch n {
		case 0:
			return 200, toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
		case 1:
			raw, _ := json.Marshal(body)
			var wb wireBody
			_ = json.Unmarshal(raw, &wb)
			g := storedNoteRe.FindStringSubmatch(wb.lastTool())
			if g == nil {
				pageErr = "notta ref yok"
				return 200, answerMsg("yok")
			}
			return 200, toolCallMsg([2]string{mcptools.ReadStoredResultToolName, fmt.Sprintf(`{"ref":%q,"offset":%s}`, g[1], g[3])})
		}
		return 200, answerMsg("checkout p95 1830 ms.")
	})
	s, _ := splitServer(t, l, nil, false)
	storedLoopSeam(t, big)
	splitPost(t, s)
	if pageErr != "" {
		t.Fatal(pageErr)
	}
	bodies := l.bodies()
	if len(bodies) != 3 {
		t.Fatalf("3 model turu bekleniyordu: %d", len(bodies))
	}
	first := parseWire(t, bodies[0])
	if !first.hasTool(mcptools.ReadStoredResultToolName) {
		t.Fatal("açıkken katalogda read_stored_result yok")
	}
	note := parseWire(t, bodies[1]).lastTool()
	g := storedNoteRe.FindStringSubmatch(note)
	offset, _ := strconv.Atoi(g[3])
	var p storedPage
	if err := json.Unmarshal([]byte(parseWire(t, bodies[2]).lastTool()), &p); err != nil {
		t.Fatalf("sayfa JSON değil: %v", err)
	}
	sent, err := mcp.MarshalResult(json.RawMessage(big)) // modele giden biçim (HTML kaçışsız)
	if err != nil {
		t.Fatal(err)
	}
	if p.Offset != offset || p.Returned == 0 || !strings.HasPrefix(string([]rune(string(sent))[offset:]), p.Text) {
		t.Fatalf("sayfa ilk parçanın devamı değil: %+v", p.Offset)
	}
}

// Kapalı (varsayılan): katalogda araç yok, sonuç taban kırpma notuyla biter
// (ref yok) — istek baytı ayar öncesiyle aynı yol.
func TestStoredResultsLoopOffIdentical(t *testing.T) {
	setStoredResults(t, false)
	big := bigToolJSON(2500)
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) {
		if n == 0 {
			return 200, toolCallMsg([2]string{"compare_periods", `{"service":"checkout"}`})
		}
		return 200, answerMsg("checkout p95 1830 ms.")
	})
	s, _ := splitServer(t, l, nil, false)
	storedLoopSeam(t, big)
	splitPost(t, s)
	bodies := l.bodies()
	if len(bodies) != 2 {
		t.Fatalf("2 model turu bekleniyordu: %d", len(bodies))
	}
	for i, raw := range bodies {
		if strings.Contains(string(raw), mcptools.ReadStoredResultToolName) || strings.Contains(string(raw), "tam sonuç saklandı") {
			t.Fatalf("kapalıyken %d. istekte saklanan sonuç izi var", i)
		}
	}
	got := parseWire(t, bodies[1]).lastTool()
	if !strings.Contains(got, "[kırpıldı: sonucun ilk ") || !strings.HasSuffix(got, "tekrar çağır.]") {
		t.Fatalf("taban kırpma notu yok ya da sonrasına ek var: %q", got[max(0, len(got)-200):])
	}
}
