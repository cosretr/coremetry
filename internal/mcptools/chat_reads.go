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
func messagingProblemsTR(probs []chstore.Problem, capped bool) string {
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
		name := p.RuleName
		if name == "" {
			name = p.Metric
		}
		parts = append(parts, p.Service+": "+name)
	}
	return fmt.Sprintf("Açık kuyruk problemi %d: %s.", len(probs), strings.Join(parts, "; "))
}

// readMessagingProblems — açık problemler (tek sınırlı okuma).
func readMessagingProblems(ctx context.Context, d Deps, rows []MessagingHealthRow) (string, error) {
	probs, err := d.Store.ListProblems(ctx, chstore.ProblemFilter{NotStatuses: []string{"resolved"}, Limit: msgProblemScan})
	if err != nil {
		return "", err
	}
	return messagingProblemsTR(messagingProblems(probs, rows), len(probs) >= msgProblemScan), nil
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
