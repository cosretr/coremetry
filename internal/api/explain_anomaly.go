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
	"github.com/cilcenk/coremetry/internal/correlator"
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
	var hypDeploy *chstore.RecentDeploy // hipotezin tarttığı deploy (ölçülmüş etkisiyle)
	if hyp, herr := st.GetHypothesis(ctx, "anomaly", ev.ID); herr == nil {
		if hyp != nil {
			hypDeploy = hyp.RecentDeploy
		}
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
					"\n" + anomalyDeployVerdictTR(ev, anomaly.PickDeploysAroundStartRefs(deps, ev.StartedAt), hypDeploy)
			}
		}
		corr := s.serviceCorrelationContext(ctx, ev.Service, started)
		user += corr + anomalyTaskTR(strings.Contains(corr, neighboursHead))
	}
	user += anomalyUnmeasuredTR(ev.Kind)
	b := newExplainBuilt(copilot.SystemPromptAnomaly(), user)
	b.Label = clipRunes(firstNonEmpty(ev.Pattern, ev.Kind), chatExplainLabelMax)
	b.Service = ev.Service
	// anomalyDetailHref (lib/inboxHref.ts) — anomalinin tam sayfa detayı.
	b.Links = []guidedAnswerLink{{Label: "Anomaliyi aç", Href: "/inbox?anomaly=" + url.QueryEscape(ev.ID)}}
	return b, nil
}

// anomalyTaskTR — SAF: kapanış görevi, eldeki kanıta göre. Model "downstream"i
// ters kullanıyordu; kural olarak "upstream / downstream yazma" demek de bu iki
// sözü cevaba taşıdı. Komşu kanıtı varsa yön sözleri verilir, yoksa yön hiç
// sorulmaz.
func anomalyTaskTR(neighbours bool) string {
	if neighbours {
		return "\n\nZİNCİRİ anlat: anomali → (DEPLOY HÜKMÜ aday diyorsa) deploy → komşu servisler. " +
			"Yön: callers satırındakiler ÇAĞIRAN (bu servise istek atan), callees satırındakiler ÇAĞRILAN (bu servisin istek attığı) servislerdir; yalnız bu iki sözü kullan."
	}
	return "\n\nKOMŞU SERVİS (sunucu): bu pencere için komşu servis kanıtı yok. Yön, yayılma ve komşu servis tahmini yazma; bir cümleyle \"komşu servis kanıtı yok\" de."
}

// anomalyUnmeasuredTR — SAF: girdide OLMAYAN ölçüler. Model ölçülmemiş etkiyi
// ("kullanıcı deneyimini bozar", "hata oranını artırma riski") kesin söylüyordu.
func anomalyUnmeasuredTR(kind string) string {
	what := "kullanıcı etkisi, CPU, bellek"
	switch {
	case kind == elasticMLKind: // iş CPU ya da belleği ölçmüş olabilir; değer Sample satırındadır
		what = "kullanıcı etkisi"
	case strings.Contains(kind, "latency"):
		what = "hata oranı, " + what
	}
	return "\n\nÖLÇÜLMEYENLER (sunucu): " + what + ". Bunlar için sonuç ya da risk yazma; bakılacak yer olarak anarsan \"ölçülmedi\" de."
}

// anomalyRatioTR — SAF: taban oranının hazır sözü. 3.90 → "normalin 3,9 katı
// (%290 artış)": model katı yüzdeye kendisi çevirince %390 yazıyordu. Oran
// ölçülmemişse ("" taban / 0) ok=false.
func anomalyRatioTR(ratio float64) (string, bool) {
	if ratio <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		return "", false
	}
	kat := healthNum(ratio) // çok küçük oran "0 katı" yazılmaz
	if ratio >= 0.1 {
		ratio = math.Round(ratio*100) / 100
		kat = strings.Replace(strconv.FormatFloat(ratio, 'f', -1, 64), ".", ",", 1)
	}
	pct := math.Round((ratio - 1) * 100)
	switch {
	case pct > 0:
		return fmt.Sprintf("normalin %s katı (%%%.0f artış)", kat, pct), true
	case pct < 0:
		return fmt.Sprintf("normalin %s katı (%%%s azalış)", kat, healthPct((1-ratio)*100)), true
	}
	return "normal düzeyde (1 katı)", true
}

// elasticMLKind — Elastic ML kaydı (elasticml/poller.go): oran kolonları
// taban oranı değil, record_score / 100'dür.
const elasticMLKind = "elastic_ml"

// anomalyExplainHeadTR — SAF: anomali satırının girdisi; oranlar hazır sözle.
func anomalyExplainHeadTR(ev *chstore.AnomalyEvent) string {
	peak, cur := "taban yok (ilk görülme); oran ya da yüzde yazma", "taban yok"
	switch {
	case ev.Kind == elasticMLKind:
		peak = fmt.Sprintf("ölçülmedi; Elastic ML önem skoru %s / 100 (skor oran değildir, kat ya da yüzde artış yazma). Sample satırında actual ölçülen, typical beklenen değerdir", healthNum(ev.PeakRatio*100))
		cur = "ölçülmedi"
	case !chstore.AnomalyBaselineless(*ev):
		word := func(r float64) string {
			if t, ok := anomalyRatioTR(r); ok {
				return t
			}
			// Tabanı bilinen olayda 0 ölçülmüş bir orandır
			// (chstore.AnomalyBaselineless): değer sıfıra düştü.
			if r == 0 && ev.BaselineKind != "" && ev.BaselineValue > 0 {
				return "sıfıra düştü (%100 azalış)"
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
// sayfadaki deploy çipiyle aynı kural. Düzenli yinelenen anomalide çip gibi
// burada da aday yok (AnomalyPredatesDeploy); tek istisna hipotez motorunun
// istisnası: o deploy'dan sonra ölçülmüş gerileme varsa aday kalır, yoksa aynı
// istemde iki sunucu hükmü çelişirdi. hyp nil olabilir.
func anomalyDeployVerdictTR(ev *chstore.AnomalyEvent, refs []anomaly.NearbyDeploy, hyp *chstore.RecentDeploy) string {
	limit := int64(problemDeployLookback / time.Second)
	limMin := int64(problemDeployLookback / time.Minute)
	const notCause = " \"Tetikledi\" ya da \"olası neden\" deme."
	name := func(d anomaly.NearbyDeploy) string {
		if d.Version == "" {
			return "sürümü bilinmeyen deploy"
		}
		return d.Version
	}
	var cands []string
	var before *anomaly.NearbyDeploy // en yakın önceki deploy (liste eskiden yeniye)
	recurring, measured := false, false
	for i := range refs {
		d := refs[i]
		if d.After {
			continue
		}
		before = &refs[i]
		if d.OffsetSec > limit {
			continue
		}
		if chstore.AnomalyPredatesDeploy(ev.FirstStartedAt, ev.StartedAt, ev.EpisodeCount, ev.StartedAt-d.OffsetSec*int64(time.Second)) {
			recurring = true
			if hyp == nil || hyp.Version != d.Version || !correlator.DeployImpactRegressed(hyp.Impact) {
				continue
			}
			measured = true
		}
		cands = append(cands, fmt.Sprintf("%s başlangıçtan %d dk önce", name(d), d.OffsetSec/60))
	}
	switch {
	case len(cands) > 0:
		note := ""
		if measured {
			note = " Bu anomali deploy'dan önce de düzenli yineleniyordu, ama deploy'dan sonra ölçülmüş gerileme var (Deploy etkisi satırı); ikisini birlikte söyle."
		}
		return fmt.Sprintf("DEPLOY HÜKMÜ (sunucu): %s, %d dakikalık yakınlık eşiğinin içinde: olası neden ADAYI, kanıtlanmış sebep değil.%s Listedeki diğer deploy'lar sebep sayılmaz. Deploy'un neyi değiştirdiği kanıtta yok.", strings.Join(cands, "; "), limMin, note)
	case recurring:
		return "DEPLOY HÜKMÜ (sunucu): bu anomali deploy'dan önce de düzenli yineleniyordu; deploy sebep sayılmaz." + notCause
	case before != nil:
		at := fmt.Sprintf("%d dk", before.OffsetSec/60)
		if before.OffsetSec/60 == limMin { // liste "30 dk ÖNCE" derken eşik dışı: saniyesi yazılır
			at += fmt.Sprintf(" %d sn", before.OffsetSec%60)
		}
		return fmt.Sprintf("DEPLOY HÜKMÜ (sunucu): en yakın önceki deploy (%s) başlangıçtan %s önce, %d dakikalık yakınlık eşiğinin dışında; listedeki deploy'lar sebep sayılmaz.", name(*before), at, limMin) + notCause
	}
	return "DEPLOY HÜKMÜ (sunucu): listedeki deploy'ların hepsi başlangıçtan sonra; sebep sayılmaz." + notCause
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
