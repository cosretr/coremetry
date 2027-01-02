package mcptools

// chat_reads.go — yalnız ürün içi v2 sohbetinin istediği ek okumalar:
// boş search_knowledge → ürün yol tarifi; get_messaging_health → açık kuyruk
// problemleri. Dış MCP istemcilerinin gövdesi değişmez (işaret yoksa ek yok).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type chatReadsKey struct{}

// WithChatReads — bu çağrı v2 sohbetinden.
func WithChatReads(ctx context.Context) context.Context {
	return context.WithValue(ctx, chatReadsKey{}, true)
}

// ChatReadsOn — WithChatReads işareti var mı.
func ChatReadsOn(ctx context.Context) bool {
	on, _ := ctx.Value(chatReadsKey{}).(bool)
	return on
}

const knowledgeGuideNote = "Bu konuda runbook ya da belge yok; guide ürünün kendi yol tarifidir. Adımları ver, bağlantı cevaba çip olarak eklenir."

// knowledgeGuide — SAF: boş belge aramasının yol tarifi karşılığı.
func knowledgeGuide(query string) (GuideAnswer, bool) { return GuideForV2("", query, "", "") }

const (
	msgProblemScan = 200 // okunan açık problem satırı
	msgProblemMax  = 5   // modele giden satır
)

// messagingProblemMetric — SAF: kuyruk / topic ölçüsünün problemi mi.
func messagingProblemMetric(metric string) bool {
	m := strings.ToLower(metric)
	return strings.HasPrefix(m, "mq_") || strings.HasPrefix(m, "kafka") || m == "consumer_lag" || strings.Contains(m, "group_lag")
}

// messagingProblems — SAF: açık problemlerden kuyrukla ilgili olanlar; ölçüsü
// kuyruk ölçüsü olan ya da metninde okunan kuyruk adlarından biri geçen.
func messagingProblems(probs []chstore.Problem, rows []MessagingHealthRow) []chstore.Problem {
	var out []chstore.Problem
	for _, p := range probs {
		hit := messagingProblemMetric(p.Metric)
		text := strings.ToLower(p.Service + " " + p.RuleName + " " + p.Description)
		for i := 0; i < len(rows) && !hit; i++ {
			hit = len(rows[i].Destination) >= 5 && strings.Contains(text, strings.ToLower(rows[i].Destination))
		}
		if hit {
			out = append(out, p)
		}
	}
	return out
}

// messagingProblemsTR — SAF: hazır Türkçe satır. capped: okuma tavana dayandı.
func messagingProblemsTR(probs []chstore.Problem, capped bool, now time.Time) string {
	if len(probs) == 0 {
		if capped {
			return fmt.Sprintf("Okunan ilk %d açık problem içinde kuyruk problemi yok.", msgProblemScan)
		}
		return "Açık kuyruk problemi yok."
	}
	parts := make([]string, 0, msgProblemMax)
	for i, p := range probs {
		if i == msgProblemMax {
			parts = append(parts, fmt.Sprintf("ve %d tane daha", len(probs)-msgProblemMax))
			break
		}
		parts = append(parts, problemShortTR(p, now))
	}
	return fmt.Sprintf("Açık kuyruk problemi %d: %s. %s", len(probs), strings.Join(parts, "; "), ProblemRuleSpanNoteTR)
}

// readMessagingProblems — açık problemler (tek sınırlı okuma).
func readMessagingProblems(ctx context.Context, d Deps, rows []MessagingHealthRow) (string, error) {
	probs, err := d.Store.ListProblems(ctx, chstore.ProblemFilter{NotStatuses: []string{"resolved"}, Limit: msgProblemScan})
	if err != nil {
		return "", err
	}
	now, _ := problemClock(ctx)
	return messagingProblemsTR(messagingProblems(probs, rows), len(probs) >= msgProblemScan, now), nil
}

// chatReadHints — sorudan gelen okuma ipuçları; model argümanı değil (şema büyümez).
type chatReadHints struct {
	serviceSort string        // list_services sırası ("" = çağrı sayısı)
	pastWindow  time.Duration // sorulan geçmiş pencerenin uzunluğu
}

type chatReadHintsKey struct{}

// WithChatReadHints — "en yavaş servis" sorusunda sıra, geçmiş saat sorusunda
// pencere uzunluğu araca sunucudan geçer.
func WithChatReadHints(ctx context.Context, serviceSort string, pastWindow time.Duration) context.Context {
	return context.WithValue(ctx, chatReadHintsKey{}, chatReadHints{serviceSort, pastWindow})
}

func chatReadHintsFrom(ctx context.Context) chatReadHints {
	h, _ := ctx.Value(chatReadHintsKey{}).(chatReadHints)
	return h
}

type flowBaselineKey struct{}

// WithFlowBaseline — "düne göre daha mı yavaş bu kuyruk": messaging_flow aynı
// toplamı shift kadar geriden bir kez daha okur.
func WithFlowBaseline(ctx context.Context, shift time.Duration) context.Context {
	if shift <= 0 {
		return ctx
	}
	return context.WithValue(ctx, flowBaselineKey{}, shift)
}

func flowBaseline(ctx context.Context) time.Duration {
	d, _ := ctx.Value(flowBaselineKey{}).(time.Duration)
	return d
}

// flowCompareTR — SAF: hedef ve taraf başına tek kıyas satırı (önce → şimdi).
func flowCompareTR(prev, cur []mfTopic) []string {
	type key struct{ dest, role, svc string }
	sides := func(t mfTopic) map[string][]mfParty {
		return map[string][]mfParty{"üretici": t.Producers, "tüketici": t.Consumers}
	}
	old := map[key]mfParty{}
	for _, t := range prev {
		for role, ps := range sides(t) {
			for _, p := range ps {
				old[key{t.Destination, role, p.Service}] = p
			}
		}
	}
	var out []string
	for _, t := range cur {
		for _, role := range []string{"tüketici", "üretici"} {
			for _, p := range sides(t)[role] {
				o, ok := old[key{t.Destination, role, p.Service}]
				if !ok {
					out = append(out, fmt.Sprintf("%s, %s %s: kıyas penceresinde kayıt yok; şimdi p95 %s ms, %d mesaj", t.Destination, role, p.Service, dbMsTR(p.P95Ms), p.Spans))
					continue
				}
				out = append(out, fmt.Sprintf("%s, %s %s: p95 %s → %s ms, ortalama %s → %s ms, %d → %d mesaj, hata %%%s → %%%s", t.Destination, role, p.Service,
					dbMsTR(o.P95Ms), dbMsTR(p.P95Ms), dbMsTR(o.AvgMs), dbMsTR(p.AvgMs), o.Spans, p.Spans, dbPctTR(o.ErrPct), dbPctTR(p.ErrPct)))
			}
		}
	}
	return out
}

// rankWithoutNameHint — "kredi tarafında en yavaş 3 ne" gibi sıralama
// sorusunda alan sözcüğü servis adı değildir: katalogda yakın ad çıkmayınca
// model ad isteyip duruyordu, elindeki sıralı listeyi hiç okumuyordu.
const rankWithoutNameHint = "Soru \"en yavaş / en hatalı N\" gibi bir SIRALAMA ise ad isteme: list_services'i name_contains VERMEDEN çağır " +
	"(sorted_by sıralamanın ölçüsüdür) ve listeyi ver; sorudaki alan sözcüğüyle eşleşen servis bulunamadığını bir cümleyle söyle. " +
	"Kullanıcı batch'leri istemiyorsa adında batch geçenleri atla. Soru tek bir servisi soruyorsa tam adı iste."
