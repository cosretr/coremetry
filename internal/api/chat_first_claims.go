package api

// chat_first_claims.go — veri okunmadan akan iddia ekrana düşmez.
//
// Model araç çağırmadan "15:48'de restart" diye kanıt uyduruyordu; sunucu
// cevabı geri alıyordu ama metin o ana dek ekranda akmış oluyordu. Bu turda
// hiçbir okuma yokken rakam ya da olay sözcüğü taşıyan ilk cümleden itibaren
// metin bekletilir; doğrulanan cevap `answer` olayıyla bütün gelir. İddiasız
// giriş cümleleri (netleştirme sorusu, yol tarifi) bugünkü gibi akar.

import (
	"strings"
	"sync"
	"unicode"
)

// claimStems — telemetri olayı anlatan sözcük kökleri.
var claimStems = []string{"restart", "yeniden başla", "deploy", "sürüm", "rollout", "timeout", "zaman aşım", "hata", "exception", "istisna", "log", "crash", "çök", "oom",
	"artt", "artış", "düşt", "düşüş", "yavaş", "sağlıklı", "kesinti", "bağlantı havuz", "pool", "trafik"}

// carriesClaim — SAF: parça rakam ya da olay sözcüğü taşıyor mu.
func carriesClaim(s string) bool {
	if strings.IndexFunc(s, unicode.IsDigit) >= 0 {
		return true
	}
	low := normalizeGuidedMsg(s)
	for _, st := range claimStems {
		if strings.Contains(low, st) {
			return true
		}
	}
	return false
}

// claimGate — bir model turunun akış süzgeci.
type claimGate struct {
	mu      sync.Mutex
	pending string // cümlesi bitmemiş parça
	held    bool
}

// pass — SAF adım: yeni parça → ekrana gidecek metin. Cümle bitmeden yazılmaz;
// iddia taşıyan ilk cümleden sonrası bekler.
func (g *claimGate) pass(text string, reset bool) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if reset {
		g.pending, g.held = "", false
	}
	if g.held {
		return ""
	}
	g.pending += text
	if carriesClaim(g.pending) {
		g.held = true
	}
	// Son cümle sınırına kadar olan bölüm; iddialı cümle dışarıda kalır.
	out := ""
	for {
		loc := offerSentenceStopRe.FindStringIndex(g.pending)
		if loc == nil || loc[1] == len(g.pending) && !strings.HasSuffix(g.pending, " ") && !strings.HasSuffix(g.pending, "\n") {
			return out // "3." ile "3.5" ayrımı için sınırın ardı beklenir
		}
		sent := g.pending[:loc[1]]
		if carriesClaim(sent) {
			return out
		}
		out += sent
		g.pending = g.pending[loc[1]:]
	}
}

// holdUnreadClaims — SAF sarmalayıcı: on değilse emit aynen.
func holdUnreadClaims(emit func(string, any), on bool) func(string, any) {
	if !on {
		return emit
	}
	g := &claimGate{}
	return func(kind string, v any) {
		m, ok := v.(map[string]any)
		if kind != "delta" || !ok {
			emit(kind, v)
			return
		}
		text, _ := m["text"].(string)
		reset, _ := m["reset"].(bool)
		if out := g.pass(text, reset); out != "" || reset {
			p := map[string]any{"text": out}
			if reset {
				p["reset"] = true
			}
			emit(kind, p)
		}
	}
}

// nothingRead — SAF: veri okuyan bir araç henüz koşmadı.
func nothingRead(tools []string) bool {
	for _, t := range tools {
		if !ungroundedNoReadTools[t] {
			return false
		}
	}
	return true
}
