package api

// explain_anomaly.go — anomaly ✨ Explain (POST /api/copilot/explain-anomaly/{id}).
//
// v0.10.1405 (Tek CoSRE adım 2; operatör: "Trace ve exception üzerinden
// çalışan Ask CoSRE açıklamaları güzel ama sanki ayrı drawer hissi, CoSRE
// bütünselliğine uymuyor."): api.go'dan taşındı; buildAnomalyExplain'in iki
// çağıranı (HTTP düğmesi + sohbetin açıklama turu) aynı explainBuilt'i — yani
// aynı istem çiftini ve explainCacheKey(SystemPromptAnomaly(), user, "")
// anahtarını — kullanır. Gövde v0.10.1404'teki handler'ın aynısı.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// buildAnomalyExplain — log-pattern / trace-op anomali satırının girdisi.
// Bulunamayan anomali → explainNotFound("anomaly not found").
func (s *Server) buildAnomalyExplain(ctx context.Context, id string) (explainBuilt, error) {
	st := s.explainReads()
	// v0.9.343 — ask for the row, don't page 30 days and scan.
	//
	// The old comment argued "anomalies have short retention (30d) so the
	// universe is small", but the read was capped at 2000 rows AND — since
	// v0.9.326 — ordered `status = 'active' DESC, last_seen DESC`. So a
	// CLEARED anomaly past the 2000th row could not be explained: the handler
	// answered "anomaly not found" for a row the operator had open in front
	// of them. GetAnomalyEvent does WHERE id = ?, which is both correct and
	// cheaper than the window it replaces.
	ev, err := st.GetAnomalyEvent(ctx, id, 0)
	if err != nil {
		return explainBuilt{}, err
	}
	if ev == nil {
		return explainBuilt{}, explainNotFound("anomaly not found")
	}
	user := anomalyExplainHeadTR(ev)
	// v0.9.418 (CoSRE fikir #3 — korelasyon zinciri): explain-problem'ın
	// üçlüsü artık anomaly'de de. Sıra bilinçli: deterministik hipotez
	// ÖNCE (model onu birincil kanıt sayar), sonra deploy penceresi,
	// sonra topology komşuları + hata-trace örnekleri. Hepsi best-effort.
	if hyp, herr := st.GetHypothesis(ctx, "anomaly", ev.ID); herr == nil {
		if block := anomaly.HypothesisPromptBlockTR(hyp); block != "" {
			user += "\n" + block
		}
	}
	if ev.Service != "" {
		started := time.Unix(0, ev.StartedAt)
		if deps, derr := st.GetServiceDeploys(ctx, ev.Service,
			started.Add(-6*time.Hour), time.Unix(0, ev.LastSeen)); derr == nil && len(deps) > 0 {
			if parts := anomaly.PickDeploysAroundStart(deps, ev.StartedAt); len(parts) > 0 {
				user += "\n\nAynı servisin yakın DEPLOY'ları: " + fmt.Sprintf("%v", parts) +
					"\n" + anomalyDeployVerdictTR(ev, anomaly.PickDeploysAroundStartRefs(deps, ev.StartedAt))
			}
		}
		user += s.serviceCorrelationContext(ctx, ev.Service, started)
		user += anomalyChainTaskTR
	}
	b := newExplainBuilt(copilot.SystemPromptAnomaly(), user)
	b.Label = clipRunes(firstNonEmpty(ev.Pattern, ev.Kind), chatExplainLabelMax)
	b.Service = ev.Service
	// anomalyDetailHref (lib/inboxHref.ts) — anomalinin tam sayfa detayı.
	b.Links = []guidedAnswerLink{{Label: "Anomaliyi aç", Href: "/inbox?anomaly=" + url.QueryEscape(ev.ID)}}
	return b, nil
}

// anomalyChainTaskTR — kapanış görevi. Yön sözleri bilerek çağıran / çağrılan:
// model "downstream"i ters kullanıyordu (gerçek model denemesi, 2027-01-02).
const anomalyChainTaskTR = "\n\nZİNCİRİ anlat: anomali → (DEPLOY HÜKMÜ aday diyorsa) deploy → komşu servislere etkisi. " +
	"Yön sözleri: ÇAĞIRAN (callers) bu servise istek atan, ÇAĞRILAN (callees) bu servisin istek attığı taraftır; upstream / downstream yazma. " +
	"Komşu servis kanıtı yoksa yön için yalnız 'bilinmiyor' de. Commit, sorgu planı ya da veritabanı ayrıntısı yukarıda yoksa varmış gibi anma."

// anomalyRatioTR — SAF: taban oranının hazır sözü. 3.90 → "normalin 3,9 katı
// (%290 artış)": model katı yüzdeye kendisi çevirince %390 yazıyordu. Oran
// ölçülmemişse ("" taban / 0) ok=false.
func anomalyRatioTR(ratio float64) (string, bool) {
	if ratio <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		return "", false
	}
	ratio = math.Round(ratio*100) / 100
	kat := strings.Replace(strconv.FormatFloat(ratio, 'f', -1, 64), ".", ",", 1)
	pct := math.Round((ratio - 1) * 100)
	switch {
	case pct > 0:
		return fmt.Sprintf("normalin %s katı (%%%.0f artış)", kat, pct), true
	case pct < 0:
		return fmt.Sprintf("normalin %s katı (%%%.0f azalış)", kat, -pct), true
	}
	return "normal düzeyde (1 katı)", true
}

// anomalyExplainHeadTR — SAF: anomali satırının girdisi; oranlar hazır sözle.
func anomalyExplainHeadTR(ev *chstore.AnomalyEvent) string {
	peak, cur := "taban yok (ilk görülme); oran ya da yüzde yazma", "taban yok"
	if !chstore.AnomalyBaselineless(*ev) {
		word := func(r float64) string {
			if t, ok := anomalyRatioTR(r); ok {
				return t
			}
			return "oran ölçülmedi"
		}
		peak, cur = word(ev.PeakRatio), word(ev.CurrentRatio)
	}
	return fmt.Sprintf(
		"Anomaly kind: %s\nPattern: %s\nService: %s\nPeak ratio (en yüksek): %s\nCurrent ratio (şu an): %s\nCurrent count: %d\nSample: %s",
		ev.Kind, ev.Pattern, ev.Service, peak, cur, ev.CurrentCount, truncate(ev.Sample, 600))
}

// anomalyDeployVerdictTR — SAF: deploy satırlarının sunucu hükmü. Yakınlık
// eşiği listelerin "yakın deploy" penceresi (problemDeployLookback, 30 dk):
// sayfadaki deploy çipiyle aynı kural (düzenli yinelenen anomalide çip gibi
// burada da aday yok: AnomalyPredatesDeploy).
func anomalyDeployVerdictTR(ev *chstore.AnomalyEvent, refs []anomaly.NearbyDeploy) string {
	limit := int64(problemDeployLookback / time.Second)
	limMin := int64(problemDeployLookback / time.Minute)
	var near *anomaly.NearbyDeploy // en son "önce" adayı (liste eskiden yeniye)
	for i := range refs {
		if !refs[i].After && refs[i].OffsetSec <= limit {
			near = &refs[i]
		}
	}
	if near != nil && chstore.AnomalyPredatesDeploy(ev.FirstStartedAt, ev.StartedAt, ev.EpisodeCount, ev.StartedAt-near.OffsetSec*int64(time.Second)) {
		return "DEPLOY HÜKMÜ (sunucu): bu anomali deploy'dan önce de düzenli yineleniyordu; deploy sebep sayılmaz. \"Tetikledi\" ya da \"olası neden\" deme."
	}
	if near == nil {
		return fmt.Sprintf("DEPLOY HÜKMÜ (sunucu): başlangıçtan önceki %d dakikada deploy yok; listedeki deploy'lar sebep sayılmaz. \"Tetikledi\" ya da \"olası neden\" deme.", limMin)
	}
	name := near.Version
	if name == "" {
		name = "sürümü bilinmeyen deploy"
	}
	return fmt.Sprintf("DEPLOY HÜKMÜ (sunucu): %s başlangıçtan %d dk önce, %d dakikalık yakınlık eşiğinin içinde: olası neden ADAYI, kanıtlanmış sebep değil. Daha eski ya da başlangıçtan sonraki deploy'lar sebep sayılmaz. Deploy'un neyi değiştirdiği kanıtta yok.", name, near.OffsetSec/60, limMin)
}

// copilotExplainAnomaly handles log-pattern / trace-op anomaly
// rows. Different model prompt — anomalies are soft signals
// ("something changed") so the response should help an
// operator decide whether to act, not assume something is
// broken.
func (s *Server) copilotExplainAnomaly(w http.ResponseWriter, r *http.Request) {
	b, err := s.buildAnomalyExplain(r.Context(), r.PathValue("id"))
	if err != nil {
		writeExplainBuildErr(w, err)
		return
	}
	r, xid := withExchange(r)
	s.deliverExplain(w, r, xid, nil, s.explainPrompt(r, b.System, b.User), "", b.CacheKey)
}
