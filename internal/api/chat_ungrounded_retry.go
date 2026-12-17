package api

// chat_ungrounded_retry.go — 2026-12-17 (prod dışa aktarımı, operatör onayı):
// veri okumadan yazılmış rakamlı cevap teslim edilmez, bir kez yeniden istenir.
//
// Prod örneği: "bu endpointte ortalama süreleri tablo olarak çıkart" devam
// sorusunda model hiç araç çağırmadı, sayıları önceki cevabın metninden yazdı;
// kullanıcı "†" işaretli ve "⚠ Kaynak: hiçbir telemetri aracı çağrılmadı"
// notlu bir tablo aldı. Not doğruydu ama sorunun cevabı değildi: aracı
// çağırmak bir tur ötedeydi.
//
// Şimdi döngünün cevap turunda, bu alışverişte hiçbir veri okunmamışken cevap
// kanıtta olmayan en az ungroundedMinClaims ölçüm taşıyorsa model bir ek tur
// alır: kendi taslağını ve hangi değerlerin okunmadığını görür, aracı çağırır
// ya da o değerleri yazmadan cevaplar. Araç kataloğu ve bütçe aynıdır; hak
// alışveriş başına BİR.
//
// Emniyet: ek tur hiçbir zaman bugünkünden kötü bitmez. Sonraki tur hata
// verir, süreye takılır ya da boş dönerse ilk cevap bugünkü gibi (işaretli)
// teslim edilir (restore).
//
// Kapı: v2 + doğrulama "enforce" (varsayılan). Doğrulama gölgede ya da
// kapalıyken davranış aynen. Karar doğrulayıcının sayısından çıkar; model adı
// okunmaz.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/provider"
	"github.com/cilcenk/coremetry/internal/copilot"
)

const (
	// ungroundedMinClaims — ek turu başlatan en az farklı ölçüm. Tek sayı
	// ("istersen 20 trace daha çekeyim") ek tur doğurmaz.
	ungroundedMinClaims = 2
	// ungroundedMinTime — ek tur için alışverişte kalması gereken süre.
	ungroundedMinTime = 30 * time.Second
	// chatUngroundedRetryLabel — operatörün gördüğü adım satırı.
	chatUngroundedRetryLabel = "cevaptaki değerler bu turda okunmamış — veriden yeniden isteniyor"
)

// ungroundedNoReadTools — başarılı dönse de ölçüm okumayan araçlar: çizim,
// bağlantı ve ad çözümü.
var ungroundedNoReadTools = map[string]bool{"render_chart": true, "build_link": true,
	"resolve_entity": true, "resolve_business_code": true, "resolve_oracle_operation": true}

// ungroundedRetry — alışverişin tek ek tur hakkı ve saklanan ilk cevap.
type ungroundedRetry struct {
	used  bool
	draft *copilot.ChatTurn
}

// ungroundedIn — kararın girdisi.
type ungroundedIn struct {
	Turn        copilot.ChatTurn
	Tools       []string // veri döndüren + tohumlanmış araçlar
	Round, Max  int
	CallsLeft   int
	HasSpecs    bool
	CodeTurn    bool
	ApprovalRun bool
}

// next — cevap turu ek tur gerektiriyorsa konuşmaya eklenecek iki mesaj
// (taslak + düzeltme notu); nil = cevap teslim edilir.
func (u *ungroundedRetry) next(ctx context.Context, in ungroundedIn) []copilot.ChatMessage {
	text := strings.TrimSpace(in.Turn.Text)
	if u.used || text == "" || in.Turn.Degenerated || in.Turn.Truncated() || !in.HasSpecs || in.CodeTurn || in.ApprovalRun ||
		in.Round+1 >= in.Max || in.CallsLeft <= 0 || !verifyEnforceOn(ctx) || !ungroundedSubject(ctx) {
		return nil
	}
	for _, t := range in.Tools {
		if !ungroundedNoReadTools[t] {
			return nil
		}
	}
	if dl, ok := ctx.Deadline(); ctx.Err() != nil || (ok && time.Until(dl) < ungroundedMinTime) {
		return nil
	}
	toks := verifyTurnFrom(ctx).ungroundedValues(text)
	if len(toks) < ungroundedMinClaims {
		return nil
	}
	draft := in.Turn
	u.used, u.draft = true, &draft
	verifyTurnFrom(ctx).noteReread()
	return []copilot.ChatMessage{{Role: "assistant", Text: text}, {Role: "user", Text: copilot.ChatUngroundedValuesNote(toks)}}
}

// restore — ek turdan sonra döngü cevapsız kaldıysa ilk cevap geri gelir.
// Kullanıcı iptalinde gelmez (cevabı bekleyen yok).
func (u *ungroundedRetry) restore(ctx context.Context, turn *copilot.ChatTurn) bool {
	if u.draft == nil || errors.Is(ctx.Err(), context.Canceled) {
		return false
	}
	*turn, u.draft = *u.draft, nil
	return true
}

// restoreUnusable — ek turun metni cevap değilse (yalnız düşünce bloğu) ilk
// cevap geri gelir.
func (u *ungroundedRetry) restoreUnusable(ctx context.Context, turn *copilot.ChatTurn) {
	if provider.IsSalvagedThinking(strings.TrimSpace(turn.Text)) {
		u.restore(ctx, turn)
	}
}

// ungroundedSubject — konuşma bir telemetri öznesi üzerinde mi. Genel bilgi
// cevabındaki sayı ("varsayılan 60 sn") araçla okunacak bir değer değildir.
func ungroundedSubject(ctx context.Context) bool {
	st := chatContextFromCtx(ctx)
	if st == nil {
		return false
	}
	c := st.ctx
	return c.Service != "" || c.Pod != "" || c.Workload != "" || c.Operation != "" || c.Trace != "" || c.Problem != "" || c.TelemetryAt != 0
}

// ungroundedValues — metindeki, o ana dek toplanan kanıtta bulunmayan farklı
// ölçümler (sayı, yüzde, süre); saat, tarih ve ad sayılmaz. Kayda dokunmaz.
func (v *answerVerifyTurn) ungroundedValues(text string) []string {
	if v == nil {
		return nil
	}
	v.mu.Lock()
	ev := v.evidenceLocked()
	catalog := v.catalog
	v.mu.Unlock()
	var out []string
	for _, c := range verifyAnswer(verifyTierLoop, text, ev, catalog).mismatches() {
		switch c.Kind {
		case verifyKindNumber, verifyKindPercent, verifyKindDuration:
			if t := strings.TrimSpace(c.Text); t != "" && !containsFold(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// noteReread — kayıt: verify kolonuna " reread=1".
func (v *answerVerifyTurn) noteReread() {
	if v == nil {
		return
	}
	v.mu.Lock()
	v.reread = true
	v.mu.Unlock()
}
