package tools

// stuck.go — v0.10.2493 (yakınsama audit'i C4, karar K3 (a)): sohbet araç
// döngüsünde tıkanma tespiti. Birebir tekrar (aynı araç + kanonik argüman)
// zaten yürütülmüyor (MarkRepeatedCall); burada yürüyen çağrıların SONUCUNA
// bakılır:
//
//   - same_result — aynı araç farklı argümanla ≥2 kez çağrıldı ve sonuç
//     imzası öncekiyle aynı (aynı boş sonuç ya da birebir aynı çıktı).
//   - empty_streak — art arda 2 yürüyen araç sonucu boş.
//
// Tepki yalnız modele ipucu: sonuç metnine eklenir, döngü sürer; yeni durma
// koşulu yok, tavanlar değişmedi (K17). Her neden alışveriş başına EN ÇOK
// bir kez. Paket SAF: ayar okuması, span ve olay yazımı api tarafında
// (api/chat_stuck_hint.go).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"

	"github.com/cilcenk/coremetry/internal/sourcestate"
)

// Tıkanma nedenleri (kapalı küme; loop_stop künyesi ve span özniteliği).
const (
	StuckSameResult  = "same_result"
	StuckEmptyStreak = "empty_streak"
)

// stuckEmptyStreakN — empty_streak'i doğuran art arda boş sonuç sayısı.
const stuckEmptyStreakN = 2

// Modele giden ipucu metinleri (RepeatedCallJSON ipucuyla aynı ses).
const (
	StuckSameResultHint = "Tıkanma: bu araç farklı argümanlarla yeniden çağrıldı ama sonuç " +
		"öncekiyle aynı; son çağrılar ilerleme sağlamadı. Başka bir parametre dene " +
		"(pencereyi genişlet, servisi ya da filtreyi değiştir) ya da başka bir araç " +
		"kullan; veri yoksa kullanıcıya bu verinin olmadığını açıkça söyle."
	StuckEmptyStreakHint = "Tıkanma: son araç sonuçları art arda boş döndü; son çağrılar " +
		"ilerleme sağlamadı. Aynı yoldan devam etme: başka bir parametre dene " +
		"(pencereyi genişlet, filtreyi gevşet) ya da başka bir araç kullan; veri yoksa " +
		"kullanıcıya bu verinin olmadığını açıkça söyle."
)

// StuckDetector — alışveriş başına tıkanma durumu. nil alıcı = kapalı
// (Observe hiçbir şey döndürmez).
type StuckDetector struct {
	mu     sync.Mutex
	sigs   map[string]map[string]string // araç → sonuç imzası → ilk argüman anahtarı
	streak int
	fired  map[string]bool
	order  []string
}

// NewStuckDetector — boş durum.
func NewStuckDetector() *StuckDetector {
	return &StuckDetector{sigs: map[string]map[string]string{}, fired: map[string]bool{}}
}

// Observe — yürüyen bir çağrının sonucunu kaydeder; bu çağrıda İLK kez
// tetiklenen nedenleri döndürür (sıra: same_result, empty_streak). Hata
// sonucu boş sayılmaz ve boş serisini keser; imza tablosuna girmez.
func (d *StuckDetector) Observe(name string, args json.RawMessage, content string, isErr bool) []string {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if isErr {
		d.streak = 0
		return nil
	}
	empty := IsEmptyToolResult(content)
	sig := "empty"
	if !empty {
		h := sha256.Sum256([]byte(content))
		sig = hex.EncodeToString(h[:8])
	}
	key := RepeatCallKey(name, args)
	var out []string
	bySig := d.sigs[name]
	if bySig == nil {
		bySig = map[string]string{}
		d.sigs[name] = bySig
	}
	if first, ok := bySig[sig]; ok && first != key {
		out = d.fire(out, StuckSameResult)
	} else if !ok {
		bySig[sig] = key
	}
	if empty {
		d.streak++
		if d.streak >= stuckEmptyStreakN {
			out = d.fire(out, StuckEmptyStreak)
		}
	} else {
		d.streak = 0
	}
	return out
}

func (d *StuckDetector) fire(out []string, reason string) []string {
	if d.fired[reason] {
		return out
	}
	d.fired[reason] = true
	d.order = append(d.order, reason)
	return append(out, reason)
}

// Fired — alışverişte tetiklenen nedenler (tetiklenme sırası; yoksa nil).
func (d *StuckDetector) Fired() []string {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.order) == 0 {
		return nil
	}
	return append([]string(nil), d.order...)
}

// StuckHintText — SAF: nedenlerin ipucu metni (boş liste → "").
func StuckHintText(reasons []string) string {
	var parts []string
	for _, r := range reasons {
		switch r {
		case StuckSameResult:
			parts = append(parts, StuckSameResultHint)
		case StuckEmptyStreak:
			parts = append(parts, StuckEmptyStreakHint)
		case StuckErrorSignalUnread: // v0.10.2494 — K14 a (error_signal.go)
			parts = append(parts, ErrorSignalUnreadHint)
		}
	}
	return strings.Join(parts, " ")
}

// AppendStuckHint — SAF: ipucunu modele giden sonuca ekler. JSON nesnesi →
// başa "stuck_hint" alanı (annotateEnvBlind kalıbı); başka geçerli JSON →
// {"stuck_hint":…,"result":…}; JSON değilse metin sonuna satır. hint "" →
// content aynen.
func AppendStuckHint(content, hint string) string {
	if hint == "" {
		return content
	}
	q, _ := json.Marshal(hint)
	t := strings.TrimSpace(content)
	if strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}") && json.Valid([]byte(t)) {
		rest := strings.TrimSpace(t[1:])
		if rest == "}" {
			return `{"stuck_hint":` + string(q) + `}`
		}
		return `{"stuck_hint":` + string(q) + `,` + rest
	}
	if t != "" && json.Valid([]byte(t)) {
		return `{"stuck_hint":` + string(q) + `,"result":` + t + `}`
	}
	return content + "\n\nstuck_hint: " + hint
}

// emptyCountKeys — "toplam / sayı" alanları: 0 ise (ve dolu dizi yoksa) boş.
var emptyCountKeys = map[string]bool{"total": true, "count": true, "returned": true, "total_count": true}

// emptyParamKeys — sonuçta yankılanan sorgu parametreleri; sayı olsalar da
// veri sayılmaz.
var emptyParamKeys = map[string]bool{
	"limit": true, "range_s": true, "offset": true, "page": true,
	"from_ns": true, "to_ns": true, "window_s": true, "step_s": true,
}

// IsEmptyToolResult — SAF: araç sonucu yapısal olarak boş mu. Kurallar,
// sırayla:
//
//  1. null, [], {} → boş. JSON değilse → boş DEĞİL (karar verilemez).
//  2. Nesnede "source" / "sources" (sourcestate.Status) varsa yetkili: tüm
//     durumlar sourcestate.Empty ise boş, değilse değil.
//  3. total / count / returned / total_count = 0 ve dolu üst düzey dizi yok
//     → boş.
//  4. En az bir üst düzey dizi var, hepsi boş, ve kalan alanlar yalnız metin /
//     bool / null / boş nesne ya da parametre yankısı (limit, range_s, …) →
//     boş. Sıfırdan farklı başka bir sayı ya da dolu nesne → boş DEĞİL.
func IsEmptyToolResult(content string) bool {
	t := strings.TrimSpace(content)
	switch t {
	case "", "null", "[]", "{}":
		return t != ""
	}
	var v any
	if json.Unmarshal([]byte(t), &v) != nil {
		return false
	}
	switch x := v.(type) {
	case []any:
		return len(x) == 0
	case map[string]any:
		return emptyObject(x)
	}
	return false
}

func emptyObject(m map[string]any) bool {
	if st, ok := sourceStatesEmpty(m); ok {
		return st
	}
	arrays, fullArray := 0, false
	for _, v := range m {
		if a, ok := v.([]any); ok {
			arrays++
			if len(a) > 0 {
				fullArray = true
			}
		}
	}
	if fullArray {
		return false
	}
	for k := range emptyCountKeys {
		if n, ok := m[k].(float64); ok && n == 0 {
			return true
		}
	}
	if arrays == 0 {
		return false
	}
	for k, v := range m {
		switch x := v.(type) {
		case []any, string, bool, nil:
		case float64:
			if x != 0 && !emptyParamKeys[k] {
				return false
			}
		case map[string]any:
			if len(x) > 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// sourceStatesEmpty — "source" (nesne) ve "sources" (dizi) durumları; ok =
// en az bir durum okundu (kural 2 yetkili).
func sourceStatesEmpty(m map[string]any) (empty, ok bool) {
	var states []string
	add := func(v any) {
		if o, isObj := v.(map[string]any); isObj {
			if s, isStr := o["state"].(string); isStr && s != "" {
				states = append(states, s)
			}
		}
	}
	add(m["source"])
	if arr, isArr := m["sources"].([]any); isArr {
		for _, v := range arr {
			add(v)
		}
	}
	if len(states) == 0 {
		return false, false
	}
	for _, s := range states {
		if s != string(sourcestate.Empty) {
			return false, true
		}
	}
	return true, true
}
