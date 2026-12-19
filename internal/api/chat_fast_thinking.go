package api

// chat_fast_thinking.go — v0.10.2499 (operatör: "basit sorulara bile geç
// cevap dönüyor"): basit turda kısa düşünme.
//
// Ölçüm (operatör, iki üretim ucu): tek araçlı bir turda düşünme, tamamlama
// token'larının yarısı ile üçte ikisini yiyor. Ayar cosre_conversation.
// fastThinking (varsayılan AÇIK). Açıkken BASİT sınıflanan turun model
// turları profilin mevcut düşünme anahtarıyla düşünme KAPALI gider
// (copilot.WithFastThinking → modelcaps şablon anahtarı). Anahtarı olmayan
// profil değişmez.
//
// "Basit" kararı YENİ bir sınıflandırıcı değil; kodda zaten koşan iki işaretin
// kesişimi (ek model çağrısı yok, yeni sözcük listesi yok):
//
//   - karmaşıklık kademesi (chat_complexity.go resolveLoopComplexity: niyet
//     sınıflandırıcısının kaydı, yoksa deterministik döngü işareti) = basit;
//   - yönlendirme sınıfı (chat_skill_select.go chatWouldRoute, K13 a) = fast
//     (investigation = araştırma sınıfı: neden / kıyas / kök neden / trace …).
//
// Derin kip ve Problem kapsamı (araştırma) basit sayılmaz. Araştırma sınıfı ve
// Derin turlar bugünkü düşünme ayarıyla koşar.
//
// Kapsam: yalnız döngünün model turları (loopTurn — tek model-çağrı kapısı).
// Karar ctx'te api işaretiyle taşınır; aynı alışverişin diğer çağrıları
// (doğrulayıcı, anlatım, özet) dokunulmaz. Ayar kapalıyken ya da tur basit
// değilken ctx aynen döner: istek baytı ve loop_stop künyesi aynı.

import (
	"context"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// fastThinkIn — basit tur kararının girdileri.
type fastThinkIn struct {
	Deep         bool           // Derin kip
	ProblemScope bool           // sohbet bağlamında problemId (araştırma)
	Tier         complexityTier // karmaşıklık kademesi
	Route        string         // chatWouldRoute: fast | investigation
	Health       bool           // servis / takım sağlığı sorusu (chat_health_thinking.go) — düşünür
}

// fastThinkingTurn — SAF karar tablosu (TestFastThinkingTurn).
func fastThinkingTurn(on bool, in fastThinkIn) bool {
	return on && !in.Deep && !in.ProblemScope && !in.Health && in.Tier == complexitySimple && in.Route == wouldRouteFast
}

type fastThinkTurnKey struct{}

// chatFastThinking — tur kararı: basitse ctx işaretlenir ve künyeye yazılır.
// Ayar kapalıyken ya da tur basit değilken ctx AYNEN döner (kayıt yok).
func (s *Server) chatFastThinking(ctx context.Context, x *chatExchange, in fastThinkIn) context.Context {
	// v0.10.2513 — değerlendirme koşusu düşünmeyi açıkça seçtiyse basit tur
	// kısaltması uygulanmaz (seçim kazanır, künye yanlış "1" yazmaz). Üretim
	// ctx'inde seçim yok: aşağıdaki yol aynen.
	if copilot.EvalThinkingFrom(ctx) != "" {
		return ctx
	}
	if !fastThinkingTurn(chstore.CurrentCosreConversation().FastThinking, in) {
		return ctx
	}
	x.noteFastThinking(s.copilot.FastThinkingApplies(ctx))
	return context.WithValue(ctx, fastThinkTurnKey{}, true)
}

// fastThinkingRoundCtx — döngünün model turu: karar varsa sağlayıcı işareti.
func fastThinkingRoundCtx(ctx context.Context) context.Context {
	if on, _ := ctx.Value(fastThinkTurnKey{}).(bool); !on {
		return ctx
	}
	return copilot.WithFastThinking(ctx)
}

// noteFastThinking — loop_stop künyesi (en son anahtar): 1 = düşünme kapalı
// gitti, 0 = profilin anahtarı yok (istek değişmedi).
func (x *chatExchange) noteFastThinking(applied bool) {
	if x == nil {
		return
	}
	v := "0"
	if applied {
		v = "1"
	}
	x.mu.Lock()
	x.loopShape.FastThinking = v
	x.mu.Unlock()
}
