package api

// chat_stored_results.go — v0.10.2493 (docs/audit/cosre-convergence-audit.md,
// dilim C5; Risk 4 "geri dönüşsüz kırpma"; kararlar K4a + K15): kırpılan araç
// sonucu modele GERİ OKUNUR.
//
// Bugün sonuç başına bütçeyi aşan araç sonucu kesilir (chat_tool_budget.go,
// v2'de bayt tavanı ai_loop_budget_settings.go) ve kesilen kısım modelden
// kalıcı düşer; not "daha dar filtreyle tekrar çağır" der. Ayar
// (`cosre_conversation.storedResults`, varsayılan KAPALI) açıkken:
//
//   - kırpılan sonucun TAMAMI alışveriş belleğinde kısa bir ref ("r1") altında
//     saklanır ve modelin zaten aldığı kırpma notunun ARDINA ref + nasıl
//     okunacağı eklenir (taban not bayt aynı kalır);
//   - `read_stored_result(ref, offset, limit)` (mcptools/stored_result_tool.go)
//     sonucun bir dilimini döner: {ref, offset, returned, total, more,
//     next_offset, text}.
//
// Sayfa birimi RUNE: kırpma rune sınırında yapılır ve not "ilk N karakter
// verildi" der — offset tam o N'dir, model notu olduğu gibi kullanır. JSON
// dizi öğesi seçilmedi: sonuçların çoğu tek nesne (dizi değil), kesim zaten
// JSON'un ortasından geçer ve öğe sınırı ancak sonucu yeniden ayrıştırarak
// bulunurdu; rune hem v1 (rune tavanı) hem v2 (rune sınırında bayt tavanı)
// yoluyla birebir örtüşür.
//
// Sayfanın kendisi de AYNI sonuç başına bütçeye tabidir: handler, çıktısının
// JSON hâli (kaçışlar dahil) son kırpmada kullanılan tavana sığacak kadar rune
// alır, yani okuma sonucu bir daha kırpılmaz. Kırpılsa bile (savunma) okuma
// sonucu yeniden saklanmaz.
//
// Bellek sınırı: alışveriş başına en çok chatStoredResultsMaxBytes bayt ve
// chatStoredResultsMaxRefs ref; aşılınca EN ESKİ ref'ler düşer ve yeni notun
// sonunda hangilerinin silindiği yazar. Tavandan büyük tek sonuç saklanmaz
// (not söyler). Depo alışverişe aittir: copilot_chat.go onu `defer release()`
// ile kurar → iptal, hata, tavan, panik dahil HER çıkışta boşalır; sonraki
// istek (takip sorusu, onay devamı) yeni ve boş depo görür (K4a: Redis yok).
//
// Kapalıyken depo nil: tools() nil (katalog aynen), clampForLoop doğrudan
// clampToolResultForLoopScaled (sonuç baytı aynen).

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Alışveriş başına bellek tavanları. 512 KiB: 6000 rune'luk tavanın ~40 katı
// Türkçe metin; mcptools satır klampları (≤500 satır) altında tipik büyük
// sonuç 50–200 KB. Eşzamanlı alışveriş sayısı (onlarca) ile çarpılınca pod
// başına en kötü durumda onlarca MB — süreç belleğinde kabul edilebilir.
const (
	chatStoredResultsMaxBytes = 512 << 10
	chatStoredResultsMaxRefs  = 32
)

// Notlar — kırpma notunun (chatToolResultTruncNote) ARDINA eklenir.
const (
	chatStoredResultNote = "\n[tam sonuç saklandı: ref=%q, toplam %d karakter. Devamını okumak için " +
		mcptools.ReadStoredResultToolName + "(ref=%q, offset=%d) çağır; more=true ise next_offset ile sürdür.]"
	chatStoredResultEvictedNote = "\n[bellek tavanı: eski sonuç(lar) %s silindi, artık okunamaz.]"
	chatStoredResultTooBigNote  = "\n[tam sonuç saklanamadı: %d bayt, bu sorunun bellek tavanı %d bayt.]"
)

// storedResultsOn — ayar açık mı (cosre_conversation.storedResults).
func storedResultsOn() bool { return chstore.CurrentCosreConversation().StoredResults }

type storedRef struct {
	id    string
	text  string
	runes int
}

// storedBudgetCap — son kırpmanın tavanı: bytes > 0 ise v2 bayt tavanı, değilse rune tavanı.
type storedBudgetCap struct {
	runes int
	bytes int
}

// chatStoredResults — tek alışverişin deposu. nil alıcı = ayar kapalı.
// Araç çağrıları paralel koşabilir (C6) → mutex.
type chatStoredResults struct {
	mu       sync.Mutex
	seq      int
	refs     []storedRef // en eski önce
	bytes    int
	evicted  map[string]bool
	released bool
	budget   storedBudgetCap
}

// newChatStoredResults — ayar kapalıyken nil.
func newChatStoredResults(on bool) *chatStoredResults {
	if !on {
		return nil
	}
	return &chatStoredResults{evicted: map[string]bool{}, budget: storedBudgetCap{runes: chatToolResultMaxRunes}}
}

// release — alışveriş bitti: her şey düşer; sonraki okuma not_found.
func (m *chatStoredResults) release() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.refs, m.bytes, m.released = nil, 0, true
	m.mu.Unlock()
}

// storedBytes — tutulan bayt (test + tavan kanıtı).
func (m *chatStoredResults) storedBytes() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bytes
}

// tools — sohbet kataloğuna eklenen araç; kapalıyken nil (katalog aynen).
func (m *chatStoredResults) tools() []mcp.Tool {
	if m == nil {
		return nil
	}
	return []mcp.Tool{mcptools.ReadStoredResultTool(m.handle)}
}

// clampForLoop — döngünün sonuç kapısı: clampToolResultForLoopScaled + (açıksa
// ve kırpıldıysa) tam sonucu sakla, nota ref ekle.
func (m *chatStoredResults) clampForLoop(v2 *v2LoopPlan, tool, content string, scale int) string {
	out, truncated := clampToolResultForLoopScaled(v2, content, scale)
	if m == nil {
		return out
	}
	if truncated && v2 != nil && len(content) <= v2.Budget.ToolTextBytes+v2.Budget.ToolTextBytes/8 {
		return content // kısacık kuyruk için ayrı okuma turu gitmesin
	}
	m.mu.Lock()
	m.budget = loopBudgetCapOf(v2, scale)
	m.mu.Unlock()
	if !truncated || tool == mcptools.ReadStoredResultToolName {
		return out
	}
	kept := loopClampKeptRunes(v2, content, scale)
	id, evicted, ok := m.put(content)
	if !ok {
		if m.isReleased() {
			return out
		}
		return out + fmt.Sprintf(chatStoredResultTooBigNote, len(content), chatStoredResultsMaxBytes)
	}
	out += fmt.Sprintf(chatStoredResultNote, id, utf8.RuneCountInString(content), id, kept)
	if len(evicted) > 0 {
		out += fmt.Sprintf(chatStoredResultEvictedNote, strings.Join(evicted, ", "))
	}
	return out
}

func (m *chatStoredResults) isReleased() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.released
}

// loopBudgetCapOf — clampToolResultForLoopScaled'in seçtiği tavan.
func loopBudgetCapOf(v2 *v2LoopPlan, scale int) storedBudgetCap {
	if v2 != nil && v2.Budget.ToolTextBytes > 0 {
		return storedBudgetCap{bytes: v2.Budget.ToolTextBytes}
	}
	return storedBudgetCap{runes: scaleCap(chatToolResultMaxRunes, scale)}
}

// loopClampKeptRunes — SAF: kırpılmış sonuçta modele verilen rune sayısı
// (clampToolResultScaled / clampToolResultBytes ile aynı kesim).
func loopClampKeptRunes(v2 *v2LoopPlan, s string, scale int) int {
	c := loopBudgetCapOf(v2, scale)
	if c.bytes > 0 {
		if len(s) <= c.bytes {
			return utf8.RuneCountInString(s)
		}
		cut := c.bytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return utf8.RuneCountInString(s[:cut])
	}
	return min(c.runes, utf8.RuneCountInString(s))
}

// put — saklar; tavan aşılırsa en eskiler düşer. ok=false: depo bırakıldı ya
// da tek sonuç tavandan büyük.
func (m *chatStoredResults) put(text string) (id string, evicted []string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.released || len(text) > chatStoredResultsMaxBytes {
		return "", nil, false
	}
	for len(m.refs) > 0 && (m.bytes+len(text) > chatStoredResultsMaxBytes || len(m.refs) >= chatStoredResultsMaxRefs) {
		old := m.refs[0]
		m.refs = m.refs[1:]
		m.bytes -= len(old.text)
		m.evicted[old.id] = true
		evicted = append(evicted, old.id)
	}
	m.seq++
	id = "r" + strconv.Itoa(m.seq)
	m.refs = append(m.refs, storedRef{id: id, text: text, runes: utf8.RuneCountInString(text)})
	m.bytes += len(text)
	return id, evicted, true
}

// storedPage — read_stored_result'ın cevabı.
type storedPage struct {
	Ref        string `json:"ref"`
	Offset     int    `json:"offset"`
	Returned   int    `json:"returned"`
	Total      int    `json:"total"`
	More       bool   `json:"more"`
	NextOffset int    `json:"next_offset"`
	Text       string `json:"text"`
}

// storedResultErr — adlandırılmış hata (mcp.ToolErrorer): model sınıf + ipucu görür.
type storedResultErr struct{ te mcp.ToolError }

func (e storedResultErr) Error() string            { return e.te.Error + ": " + e.te.Detail }
func (e storedResultErr) ToolError() mcp.ToolError { return e.te }

func storedNotFound(ref, why string) error {
	return storedResultErr{mcp.ToolError{Error: mcp.ToolErrNotFound, Retryable: false,
		Hint:   "bu ref okunamaz — aynı veriyi asıl aracı daha dar limit/filtre ile yeniden çağırarak al; bu ref'i tekrar deneme",
		Detail: fmt.Sprintf("ref %q %s", ref, why)}}
}

func storedBadArgs(detail string) error {
	return storedResultErr{mcp.ToolError{Error: mcp.ToolErrBadArgs, Retryable: false,
		Hint: "kırpma notundaki ref ve offset değerini aynen kullan", Detail: detail}}
}

// handle — read_stored_result handler'ı.
func (m *chatStoredResults) handle(_ context.Context, raw json.RawMessage) (any, error) {
	var a mcptools.ReadStoredResultArgs
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("decode args: %w", err)
		}
	}
	return m.read(a)
}

// read — SAF çekirdek (kilit altında okuma; dilimleme kilit dışı, metin değişmez).
func (m *chatStoredResults) read(a mcptools.ReadStoredResultArgs) (storedPage, error) {
	a.Ref = strings.TrimSpace(a.Ref)
	if a.Ref == "" {
		return storedPage{}, storedBadArgs("ref zorunlu")
	}
	if a.Offset < 0 {
		return storedPage{}, storedBadArgs("offset ≥ 0 olmalı")
	}
	m.mu.Lock()
	var ref *storedRef
	for i := range m.refs {
		if m.refs[i].id == a.Ref {
			r := m.refs[i]
			ref = &r
			break
		}
	}
	released, evicted, budget := m.released, m.evicted[a.Ref], m.budget
	m.mu.Unlock()
	switch {
	case ref != nil:
	case released:
		return storedPage{}, storedNotFound(a.Ref, "süresi doldu (soru cevaplandı)")
	case evicted:
		return storedPage{}, storedNotFound(a.Ref, "bellek tavanı nedeniyle silindi")
	default:
		return storedPage{}, storedNotFound(a.Ref, "bu soruda yok")
	}
	if a.Offset > ref.runes {
		return storedPage{}, storedBadArgs(fmt.Sprintf("offset %d > toplam %d karakter", a.Offset, ref.runes))
	}
	return pageOf(*ref, a.Offset, a.Limit, budget), nil
}

// pageOf — SAF: offset'ten başlayıp JSON hâli tavana sığan en uzun dilim
// (limit verilmişse onu da aşmadan).
func pageOf(ref storedRef, offset, limit int, c storedBudgetCap) storedPage {
	rest := ref.runes - offset
	want := rest
	if limit > 0 && limit < want {
		want = limit
	}
	p := storedPage{Ref: ref.id, Offset: offset, Total: ref.runes}
	// Zarfın (metinsiz) boyu — sayılar en geniş hâliyle.
	p.Returned, p.NextOffset, p.More = want, offset+want, true
	env, _ := json.Marshal(p)
	room := capOf(c) - len(env)
	start := runeByteOffset(ref.text, offset)
	body := ref.text[start:]
	n, used := 0, 0
	for _, r := range body {
		if n == want {
			break
		}
		b, rr := jsonEscSize(r)
		cost := b
		if c.bytes <= 0 {
			cost = rr
		}
		if used+cost > room {
			break
		}
		used += cost
		n++
	}
	for {
		p.Text = body[:runeByteOffset(body, n)]
		p.Returned, p.NextOffset = n, offset+n
		p.More = p.NextOffset < ref.runes
		if n == 0 || fitsCap(p, c) {
			return p
		}
		n -= max(1, n/10) // savunma: tahmin kaçarsa daralt
	}
}

func capOf(c storedBudgetCap) int {
	if c.bytes > 0 {
		return c.bytes
	}
	return c.runes
}

func fitsCap(p storedPage, c storedBudgetCap) bool {
	b, err := json.Marshal(p)
	if err != nil {
		return false
	}
	if c.bytes > 0 {
		return len(b) <= c.bytes
	}
	return utf8.RuneCount(b) <= c.runes
}

// runeByteOffset — n. runenin bayt konumu (n ≤ rune sayısı).
func runeByteOffset(s string, n int) int {
	i := 0
	for pos := range s {
		if i == n {
			return pos
		}
		i++
	}
	return len(s)
}

// jsonEscSize — SAF: runenin encoding/json (HTML kaçışı açık) çıktısındaki
// bayt ve rune boyu. Belirsiz kontrol karakterleri için üst sınır (\u00XX).
func jsonEscSize(r rune) (bytes, runes int) {
	switch {
	case r == '"' || r == '\\' || r == '\n' || r == '\r' || r == '\t':
		return 2, 2
	case r < 0x20 || r == '<' || r == '>' || r == '&' || r == ' ' || r == ' ' || r == utf8.RuneError:
		return 6, 6
	}
	return utf8.RuneLen(r), 1
}
