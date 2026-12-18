package ml

// group_gate.go — v0.10.2015 (anomali tekilleştirme D3,
// docs/anomaly/anomaly-reassessment-audit.md §6 B, §9): grup terfi kararı.
// v0.10.2015'te yalnız GÖLGE ("açardı" kaydı); v0.10.2052 (D4, operatör
// onayı 2026-11-12) aynı karar canlı yolu (group_live.go) da sürer.
//
// KAPI (operatör kuralı, tek cümle): aynı servisin grubunda en az 2 FARKLI
// sinyalden (trace / log / metric) anomali varsa grup Problem açar; tek
// sinyalli grup yalnız anomali kalır.
//   - batch kuralı (batch.go batchKeep) üyelere yeniden uygulanır: `-batch`
//     serviste yük sinyali sayılmaz, gerçek hata oranı sinyali sayılır;
//   - aynı sinyalin iki olayı (iki trace dedektörü dahil) teyit değildir;
//   - bitmiş grup (koşusu açık üyesi kalmamış) yeni Problem açmaz.
//   v0.10.2015 gölgesinden farklar: "≥ 2 farklı DEDEKTÖR" → "≥ 2 farklı
//   SİNYAL"; takvim dilimi ön koşulu kalktı (varsayılan dilim boş = UTC
//   olduğundan kural hiçbir grubu açmazdı). Karne kapı DEĞİL (N2).
//
// ÖNCELİK: şiddet critical; canlı Problem'de Value = Threshold = sinyal
// sayısı (oran 1, büyük sapma yok) → computePriority P2. v0.10.2396: etki
// kuralı consumer lag tek sinyali ≥ 2 × tabansa Value = lag, Threshold =
// taban → computePriority bigBreach P1 (impactLagBigBreach). Audit D4 öncelik
// söylemiyor; brif varsayılanı P2. 4 sa açık kalan critical'ı mevcut
// staleCrit kuralı P1 yapar (merdiven aynen).
//
// GÖLGE = CANLI: karar her tik bu işlevden çıkar, üyenin kanıtına
// (groupShadow) damgalanır; canlı yol Problem'i YALNIZ bu kararın
// WouldOpen'ına göre açar — "açardı" ile "açtı" ayrışamaz.
//
// KAYIT YERİ: şemasız — kararı üyenin ml_events.evidence'ına `groupShadow`
// anahtarıyla yazar (tek yazıcı ML lideri; satır zaten her tik tam
// yazılıyor). Liste ucu kararı satır kanıtından okur (ek sorgu yok).

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// MLGroupRulePrefix — grup Problem'inin kural kimliği öneki (tek kaynak
// chstore; evaluator süpürmeleri de oradan okur).
const MLGroupRulePrefix = chstore.MLGroupRulePrefix

const (
	groupMinSignals = 2
	bigBreachRatio  = 2.0
	groupShadowKey  = "groupShadow"
)

// GroupGateInput — kapının dış girdileri (tik başına bir kez).
type GroupGateInput struct {
	IsBatch   func(string) bool // nil = batch kuralı kapalı
	LoadParts map[string]bool   // Load işaretli metrik serileri (metricLoadParts)
	// Open — koşusu açık olay kimlikleri (tracker + bu tikin olayları).
	// nil = bilinmiyor (replay): stage=closed olmayan üye açık sayılır.
	Open map[string]bool
	// Published — v0.10.2343 / v0.10.2473 (publish_gate_enforce.go): olay id
	// → son yazımın gürültü kapısı kararı. nil = kip on değil (her üye
	// sayılır). Doluyken tutulan (held) üye sayılmaz; etki kuralı olayı her
	// zaman sayılır. Bağımsız kanıt sayısı (K10) hiçbir kolda aranmaz.
	Published map[string]PubVerdict
	// LagHistory — v0.10.2476 (ml_lag_pattern.go): consumer lag serisinin
	// (chstore.MLSeriesKey(servis, kod)) önceki bölüm başlangıçları (unix
	// ns, son 7 gün + 1 sa). nil = kural kapalı (ml.lagDailyPattern) ya da
	// okunamadı: v0.10.2396 önceliği aynen.
	LagHistory map[string][]int64
	// Demoted — v0.10.2486 (precision programı B.2, precision_shadow.go):
	// otomatik gölge kuralının `on` kipinde gölgedeki dedektörleri. nil =
	// kural uygulanmıyor (varsayılan shadow kipi). Doluyken bu dedektörün
	// üyesi hiçbir kolda sayılmaz (groupExcluded / problemCandidate yanında).
	Demoted map[string]bool
}

// GroupDecision — grup terfi kararı (gölge kaydı; canlıda Live/ProblemID dolu).
type GroupDecision struct {
	Group     string `json:"group"`
	WouldOpen bool   `json:"wouldOpen"`
	RuleID    string `json:"rule"`
	Severity  string `json:"severity,omitempty"`
	Priority  string `json:"priority,omitempty"`
	Reason    string `json:"reason"`
	// ReasonMsg — v0.10.2528: Reason'ın metin anahtarı + sayıları
	// (chstore.StdMsg). EK alan: TR arayüz Reason'ı aynen çizer, öteki dil
	// anahtardan; eski kayıtta yok → Reason.
	ReasonMsg *chstore.StdMsg `json:"reasonMsg,omitempty"`
	Detectors []string        `json:"detectors"`
	Signals   []string        `json:"signals,omitempty"` // v0.10.2052: batch sonrası farklı sinyaller
	At        int64           `json:"at"`                // unix sn
	// Finished — koşusu açık üyesi kalmadı (canlı Problem bu grupla kapanır).
	Finished bool `json:"finished,omitempty"`
	// Live — v0.10.2052 (D4): canlı kip bu grubun Problem'ini açtı ya da
	// tazeledi; ProblemID o Problem (detay bağlantısı). Gölgede boş.
	Live      bool   `json:"live,omitempty"`
	ProblemID string `json:"problemId,omitempty"`
	// SingleWouldOpen — v0.10.2058 (Davis tek-olay kolu): tek sinyalli grubun
	// güçlü + uzun süren kötüleşmesi. v0.10.2092 (operatör kararı
	// 2026-11-13): CANLI — WouldOpen da true; canlı yol (group_live.go) AYNI
	// aile / tekilleştirme / anahtarla Problem açar ve bildirir. Bu bayrak
	// kararın tek-sinyal kolundan geldiğini işaretler (cümle + sayaç).
	SingleWouldOpen bool `json:"singleWouldOpen,omitempty"`
	// SingleEvent — v0.10.2092: tek sinyal kolunu tetikleyen en güçlü üye
	// (Problem cümlesi onu adıyla, değeri ve normaliyle söyler).
	SingleEvent string `json:"singleEvent,omitempty"`
	// Value / Threshold — v0.10.2396 (operatör kararı 2026-11-20): tek sinyal
	// kolunu etki kuralıyla açılmış consumer lag tetikledi ve gözlenen ≥ 2 ×
	// taban → Problem satırının ölçüsü (groupLagMetric): Value = gözlenen
	// lag, Threshold = taban (0 ise 1 kayıt). Oran ≥ 2 mevcut computePriority
	// bigBreach kuralıyla P1 verir. Diğer kararlarda 0 (satır sinyal sayısı).
	Value     float64 `json:"value,omitempty"`
	Threshold float64 `json:"threshold,omitempty"`
	// PatternDays / Pattern — v0.10.2476: tek sinyal kolunu açan consumer lag
	// önceki 7 günün ≥ 3'ünde benzer saatte görüldü → beklenen günlük desen:
	// Problem P3 (Metric chstore.MLGroupLagPatternMetric, Value = gün,
	// Threshold = 7), bastırılmaz. Pattern = chstore.LagDailyPatternText.
	PatternDays int    `json:"patternDays,omitempty"`
	Pattern     string `json:"pattern,omitempty"`
}

// eventRatio — SAF: sapma oranı (≥ 1). Yukarı: gözlenen/taban; aşağı:
// taban/gözlenen. Taban ya da gözlenen 0 → büyük sapma.
func eventRatio(e chstore.MLEvent) float64 {
	num, den := e.Observed, e.Baseline
	if e.Direction == "down" {
		num, den = e.Baseline, e.Observed
	}
	if den <= 0 {
		return bigBreachRatio
	}
	return math.Max(num/den, 1)
}

// groupMemberOpen — SAF: üyenin koşusu açık mı (Open nil → stage'e bak).
func groupMemberOpen(e chstore.MLEvent, open map[string]bool) bool {
	if open == nil {
		return e.Stage != chstore.MLStageClosed
	}
	return open[e.ID]
}

// GroupRuleID — SAF: grup Problem'inin kural kimliği = önek + grubun ilk
// üyesinin olay kimliği (grup kimliği de ondan türer; detay bağlantısı
// /anomalies/ml/<olay> bu kimlikten kurulur).
func GroupRuleID(g MLGroup) string {
	if len(g.Members) == 0 {
		return MLGroupRulePrefix + g.ID
	}
	return MLGroupRulePrefix + g.Members[0]
}

// GroupEventOfRule — SAF: kural kimliğinden detay olayının kimliği.
func GroupEventOfRule(ruleID string) (string, bool) {
	id, ok := strings.CutPrefix(ruleID, MLGroupRulePrefix)
	return id, ok && id != ""
}

// DecideGroupPromotion — SAF: grubun terfi kararı (gölge ve canlı AYNI
// işlev). members: grubun üye satırları (fazlası zararsız; kimliğe göre süzülür).
func DecideGroupPromotion(g MLGroup, members []chstore.MLEvent, in GroupGateInput, now time.Time) GroupDecision {
	d := GroupDecision{Group: g.ID, RuleID: GroupRuleID(g), At: now.Unix()}
	inGroup := make(map[string]bool, len(g.Members))
	for _, id := range g.Members {
		inGroup[id] = true
	}
	dets, sigs := map[string]bool{}, map[string]bool{}
	peak, kept, cut, open := 1.0, 0, 0, 0
	for _, e := range members {
		if !inGroup[e.ID] || groupExcluded(e) || !problemCandidate(e, in.Published) || in.Demoted[e.Detector] {
			continue
		}
		if groupMemberOpen(e, in.Open) {
			open++
		}
		if !batchKeep(e, in.IsBatch, in.LoadParts) {
			cut++
			continue
		}
		kept++
		dets[e.Detector] = true
		sigs[memberSignal(e)] = true
		peak = math.Max(peak, eventRatio(e))
	}
	d.Detectors, d.Signals = sortedKeys(dets), sortedKeys(sigs)
	switch {
	case open == 0:
		d.Finished = true
		d.Reason = "açmazdı: grup bitti (açık olay kalmadı)"
		d.ReasonMsg = chstore.NewStdMsg("mlGate.finished")
	case kept == 0 && cut > 0:
		d.Reason = "açmazdı: batch servisi, yalnız yük sinyali (batch kuralı)"
		d.ReasonMsg = chstore.NewStdMsg("mlGate.batch")
	case len(sigs) < groupMinSignals:
		d.Reason = fmt.Sprintf("açmazdı: tek sinyal (%s), başka sinyal teyit etmedi", strings.Join(d.Signals, ", "))
		d.ReasonMsg = chstore.NewStdMsg("mlGate.single", "sigs", strings.Join(d.Signals, ", "))
		if why, whyMsg, id, ok := singleSignalShadow(members, inGroup, in, now); ok {
			// v0.10.2092 — tek sinyal kolu CANLI (operatör kararı 2026-11-13):
			// ≥ 2 sinyal kolunun aynı şiddeti / önceliği (Value = Threshold =
			// sinyal sayısı → computePriority P2; 4 sa açık critical → P1).
			d.SingleWouldOpen, d.SingleEvent = true, id
			d.WouldOpen = true
			d.Severity = "critical"
			d.Priority = "P2"
			if v, th, ok := impactLagBigBreach(members, id); ok {
				// v0.10.2396: etki kuralı consumer lag'i ≥ 2 × taban → P1
				// (Value/Threshold satıra taşınır, computePriority bigBreach).
				d.Priority, d.Value, d.Threshold = "P1", v, th
			}
			d.Reason = fmt.Sprintf("açardı: tek güçlü sinyal (%s) — %s", strings.Join(d.Signals, ", "), why)
			d.ReasonMsg = chstore.NewStdMsg("mlGate.singleOpen", "sigs", strings.Join(d.Signals, ", "), "whyM", whyMsg)
			if days, ok := lagDailyPattern(members, id, in.LagHistory); ok {
				// v0.10.2476: beklenen günlük desen → P3 (warning; ölçü desen
				// satırı, computePriority dalı). Bastırma yok.
				d.Severity, d.Priority = "warning", "P3"
				d.Value, d.Threshold = float64(days), chstore.LagPatternWindowDays
				d.PatternDays, d.Pattern = days, chstore.LagDailyPatternText(days)
				d.Reason += " · " + d.Pattern
				d.ReasonMsg = chstore.NewStdMsg("mlGate.withPattern", "baseM", d.ReasonMsg,
					"patM", chstore.NewStdMsg("prio.lagPattern", "d", strconv.Itoa(days)))
			}
		}
	default:
		d.WouldOpen = true
		d.Severity = "critical"
		d.Priority = "P2"
		d.Reason = fmt.Sprintf("açardı: %d farklı sinyal teyit etti (%s), en büyük sapma %.1f kat", len(sigs), strings.Join(d.Signals, ", "), peak)
		d.ReasonMsg = chstore.NewStdMsg("mlGate.multi", "n", strconv.Itoa(len(sigs)), "sigs", strings.Join(d.Signals, ", "), "r", fmt.Sprintf("%.1f", peak))
	}
	return d
}

// Tek sinyal kolu eşikleri — Davis özne kapısının (evaluator
// subjectPromotionGate) VARSAYILAN değerleri; yeni ayar yok: 600 sn
// sürdürme, tabanın 2 katı, taban 0 iken sayım ≥ 20 (countOnlyMinCount).
var (
	singleMinSustained = time.Duration(chstore.DefaultAnomalySubjects().PromotionMinSustainedSec) * time.Second
	singleMinRatio     = chstore.DefaultAnomalySubjects().PromotionMinRatio
	singleCountOnlyMin = float64(chstore.DefaultAnomalyPromotion().CountOnlyMinCount)
)

// groupExcluded — SAF (v0.10.2118): grup kapısının HİÇBİR kolunda
// sayılmayan üye. svc_volume_spike (servis span hacmi sıçraması) operatör
// kararıyla (2026-11-13) Problem değil ANOMALİ ve açılış bildirimi
// GÖNDERİLMEZ: üye sayılsaydı başka bir sinyalle "≥ 2 farklı sinyal"
// kolunu ya da tek-sinyal kolunu besleyip Problem + bildirimi arka
// kapıdan geri getirirdi. Açık üye de sayılmaz (yalnız o kalmış grup
// "bitti" kabul edilir). Pin: group_gate_volume_pin_test.go.
// v0.10.2242 (Dilim B): halefi svc_telemetry_volume da aynı kuralla (sınıfı
// ne olursa olsun; servis etkisi hata/gecikme dedektörlerinden gelir).
//
// v0.10.2477 (operatör kararı 2026-11-26): yük / yapı dedektörleri
// (chstore.MLLoadStructureDetectors: trafik düşüşü, servis sustu, log hacmi,
// aykırı pod, yeni log kalıbı) da aynı kuralla. Tek-sinyal kolu bunları
// zaten kötüleşme saymıyordu (singleWorsening), ama "≥ 2 farklı sinyal"
// kolunda sayılıyorlardı: ana anomali listesinde görünmeyen bir üye Problem
// açtırabiliyordu. TEK liste: chstore.MLOffFeedDetector.
func groupExcluded(e chstore.MLEvent) bool {
	// v0.10.2515: bellek sızıntısı grup kuralına girmez — Problem'i yalnız
	// servis kapısından (svc_shadow; sinyal olayları orada da sayılmaz).
	// pod_cpu_throttle (dilim 2): bellek sızıntısıyla aynı — Problem yalnız
	// servis kapısından (sinyal kipinde orada da sayılmaz).
	// v0.10.2590: endpoint_tail GÖLGE — hiçbir kolda sayılmaz (Problem / bildirim yok).
	return chstore.MLOffFeedDetector(e.Detector) || e.Detector == detPodMemLeak || e.Detector == detPodCPUThrottle || e.Detector == detEndpointTail ||
		e.Detector == detSvcDownstream // gölge: downstream CLIENT hata oranı (svc_downstream.go)
}

// singleWorsening — SAF: olay kötüleşme yönünde mi; count = değeri bir SAYI
// mı (taban 0 iken sayım kolu yalnız sayılarda anlamlı). Davis emsali:
// yalnız hata / gecikme / consumer lag ARTIŞI; yük (hacim, trafik düşüşü,
// sessizlik), yapı (pod aykırısı, nadir şablon) ve diğer metrik serileri
// kötüleşme sayılmaz.
func singleWorsening(e chstore.MLEvent) (worse, count bool) {
	if e.Direction != "up" {
		return false, false
	}
	switch e.Detector {
	case detErrorRate, detTraceErrorCount:
		return true, true
	case detChangePoint:
		return e.Level == "error", true
	case detOpErrorRate:
		return true, false
	case detOpLatency, detDependencyLatency, detTraceChangePoint:
		return true, false
	case "metric_kafka":
		_, id, _ := splitThanosPart(e.Code)
		return id == "consumer_lag", true
	case detSvcErrorRate, detSvcBreadth, detSvcResponseTime, detEndpointImpact:
		// v0.10.2089: servis düzeyi olaylar kendi gölge kapısını izler
		// (svc_shadow.go); tek sinyal kolu onları saymaz (çift sayım olmaz).
		// v0.10.2385 (I4): servis yanıt süresi de.
		return false, false
	}
	return false, false
}

// singleSignalShadow — SAF: tek sinyalli grubun Davis tek-olay kolu. Açık,
// batch kuralından geçen bir üye ≥ 600 sn sürmüş, kötüleşme yönünde ve
// tabanın ≥ 2 katıysa (taban 0: sayım ≥ 20) gölgede "açardı". En güçlü
// üyenin cümlesi döner. v0.10.2382 (I5): etki kuralıyla açılmış üye (bugün
// VM consumer lag) süre ve kat şartı aranmadan sayılır; diğer şartlar (açık,
// kötüleşme yönü, batch) aynen. v0.10.2473: K10 (≥ 2 bağımsız kanıt) hiçbir
// kipte aranmaz — tek etki olayı Problem açar (operatör kararı 2026-11-19).
// Üye şartı singleArmCheck'te (v0.10.2482; Sinyaller durumu da onu okur).
// v0.10.2528: cümlenin metin anahtarı (WhyMsg) da döner.
func singleSignalShadow(members []chstore.MLEvent, inGroup map[string]bool, in GroupGateInput, now time.Time) (string, *chstore.StdMsg, string, bool) {
	best, bestID, bestR := "", "", 0.0
	var bestMsg *chstore.StdMsg
	for _, e := range members {
		if !inGroup[e.ID] {
			continue
		}
		c := singleArmCheck(e, in, now)
		if c.Unmet != "" {
			continue
		}
		if best == "" || c.Ratio > bestR {
			best, bestMsg, bestID, bestR = c.Why, c.WhyMsg, e.ID, c.Ratio
		}
	}
	return best, bestMsg, bestID, best != ""
}

// Tek sinyal kolunun üye başına karşılanmayan şartları (v0.10.2482). Kod
// sırası değerlendirme sırasıdır; ilk karşılanmayan döner.
const (
	SingleUnmetExcluded     = "excluded"      // grup kapısının hiçbir kolunda sayılmaz (groupExcluded)
	SingleUnmetHeld         = "held"          // gürültü kapısında tutuldu (problemCandidate)
	SingleUnmetDemoted      = "demoted"       // v0.10.2486: dedektör gölgede (precision kuralı, on kipi)
	SingleUnmetClosed       = "closed"        // koşusu kapalı
	SingleUnmetBatch        = "batch"         // batch kuralı (yalnız yük ölçüsü)
	SingleUnmetNotWorsening = "not_worsening" // kötüleşme yönünde değil (singleWorsening)
	SingleUnmetBelowRatio   = "below_ratio"   // normalin singleMinRatio katının altında
	SingleUnmetBelowCount   = "below_count"   // taban 0: sayım singleCountOnlyMin'in altında
	SingleUnmetShort        = "short"         // YALNIZ süre: singleMinSustained dolmadı
)

// singleArm — singleArmCheck sonucu. Unmet "" → kol bu üyeyle açar (Why,
// Ratio dolu). Unmet SingleUnmetShort → diğer BÜTÜN şartlar şimdi
// karşılanıyor; Wait = sürdürme penceresi − geçen süre (> 0).
type singleArm struct {
	Unmet  string
	Why    string
	WhyMsg *chstore.StdMsg // v0.10.2528: Why'ın metin anahtarı + sayıları
	Ratio  float64
	Wait   time.Duration
}

// singleArmCheck — SAF (v0.10.2482'de singleSignalShadow'dan ayrıldı; karar
// AYNI): tek sinyal kolunun tek üye için şartı. Açık, batch kuralından
// geçen bir üye ≥ 600 sn sürmüş, kötüleşme yönünde ve tabanın ≥ 2 katıysa
// (taban 0: sayım ≥ 20) kol açar. v0.10.2382 (I5): etki kuralıyla açılmış
// üye (bugün VM consumer lag) süre ve kat şartı aranmadan sayılır; diğer
// şartlar (açık, kötüleşme yönü, batch) aynen. v0.10.2473: K10 (≥ 2 bağımsız
// kanıt) hiçbir kipte aranmaz — tek etki olayı Problem açar (operatör kararı
// 2026-11-19). Sinyaller'in "neden Problem değil" durumu (WhyNotProblemOf)
// da bu işlevi okur: metin kapının yapmayacağını söyleyemez.
func singleArmCheck(e chstore.MLEvent, in GroupGateInput, now time.Time) singleArm {
	switch {
	case groupExcluded(e):
		return singleArm{Unmet: SingleUnmetExcluded}
	case !problemCandidate(e, in.Published):
		return singleArm{Unmet: SingleUnmetHeld}
	case in.Demoted[e.Detector]:
		return singleArm{Unmet: SingleUnmetDemoted}
	case !groupMemberOpen(e, in.Open):
		return singleArm{Unmet: SingleUnmetClosed}
	case !batchKeep(e, in.IsBatch, in.LoadParts):
		return singleArm{Unmet: SingleUnmetBatch}
	}
	worse, count := singleWorsening(e)
	if !worse {
		return singleArm{Unmet: SingleUnmetNotWorsening}
	}
	// v0.10.2382 (I5): etki kuralıyla açılmış olay (kanıt rule=impact) 600 sn
	// sürdürme ve "≥ 2 × taban" tekrarı OLMADAN açar: kuralın 5'te 3
	// penceresi sürdürmedir, eşiği zaten göreli + mutlak tabanı içerir;
	// uzatma tikinde (en yeni dakika eşiğin altında) karar değişmez.
	if m, ok := impactMarkOf(e.Evidence); ok {
		why, whyMsg, r := impactSingleWhy(e, m)
		return singleArm{Why: why, WhyMsg: whyMsg, Ratio: r}
	}
	dur := now.Sub(time.Unix(0, e.StartedAt))
	var r float64
	if e.Baseline <= 0 {
		if !count || e.Observed < singleCountOnlyMin {
			return singleArm{Unmet: SingleUnmetBelowCount}
		}
		r = math.Inf(1)
	} else {
		r = e.Observed / e.Baseline
		if r < singleMinRatio {
			return singleArm{Unmet: SingleUnmetBelowRatio}
		}
	}
	if dur < singleMinSustained {
		return singleArm{Unmet: SingleUnmetShort, Wait: singleMinSustained - dur}
	}
	if e.Baseline <= 0 {
		return singleArm{Why: fmt.Sprintf("%s %d dk sürdü, normalde hiç yokken %.0f", e.Detector, int(dur.Minutes()), e.Observed),
			WhyMsg: chstore.NewStdMsg("mlGate.why.count", "det", e.Detector, "min", strconv.Itoa(int(dur.Minutes())), "obs", fmt.Sprintf("%.0f", e.Observed)), Ratio: r}
	}
	return singleArm{Why: fmt.Sprintf("%s %d dk sürdü, normalin %.1f katı (kötüleşme)", e.Detector, int(dur.Minutes()), r),
		WhyMsg: chstore.NewStdMsg("mlGate.why.ratio", "det", e.Detector, "min", strconv.Itoa(int(dur.Minutes())), "r", fmt.Sprintf("%.1f", r)), Ratio: r}
}

// impactLagBigBreach — SAF (v0.10.2396, operatör kararı 2026-11-20): tek
// sinyal kolunu tetikleyen üye (id) etki kuralıyla açılmış consumer lag ise
// ve gözlenen ≥ 2 × taban ise (taban 0 da sayılır: kuralın mutlak tabanı
// zaten ≥ 1000 kayıt ister) Problem ölçüsü: Value = gözlenen, Threshold =
// taban (0 → 1 kayıt; oran tanımlı kalsın). Oran 2'nin altı ok=false:
// bugünkü P2 satırı (sinyal sayısı) aynen. Diğer üyeler (etki kuralsız
// olay, Thanos lag) ok=false.
func impactLagBigBreach(members []chstore.MLEvent, id string) (float64, float64, bool) {
	for _, e := range members {
		if e.ID != id || e.Detector != "metric_kafka" {
			continue
		}
		if _, part, _ := splitThanosPart(e.Code); part != "consumer_lag" {
			return 0, 0, false
		}
		if _, ok := impactMarkOf(e.Evidence); !ok {
			return 0, 0, false
		}
		th := e.Baseline
		if th <= 0 {
			th = 1
		} else if e.Observed/th < bigBreachRatio {
			return 0, 0, false
		}
		return e.Observed, th, true
	}
	return 0, 0, false
}

// lagDailyPattern — SAF (v0.10.2476): tek sinyal kolunu tetikleyen üye (id)
// consumer lag ise ve serisi önceki 7 günün ≥ 3'ünde benzer saatte bölüm
// başlattıysa desenli gün sayısı. hist nil = kural kapalı.
func lagDailyPattern(members []chstore.MLEvent, id string, hist map[string][]int64) (int, bool) {
	if hist == nil {
		return 0, false
	}
	for _, e := range members {
		if e.ID != id {
			continue
		}
		if _, ok := lagEventTopic(e); !ok {
			return 0, false
		}
		days := chstore.LagDailyPatternDays(e.StartedAt, hist[chstore.MLSeriesKey(e.Service, e.Code)])
		return days, chstore.IsLagDailyPattern(days)
	}
	return 0, false
}

// impactSingleWhy — SAF: etki kuralıyla açılmış üyenin tek sinyal kolu
// cümlesi ve gücü (gözlenen / taban; taban 0 → sonsuz). Cümle kuralı söyler,
// süre iddia etmez ("10 dk sürdü" değil).
// v0.10.2528: cümlenin metin anahtarı da döner (sayılar cümledeki biçimiyle).
func impactSingleWhy(e chstore.MLEvent, m impactMark) (string, *chstore.StdMsg, float64) {
	r, normal := math.Inf(1), "normalde hiç yok"
	normalMsg := chstore.NewStdMsg("mlGate.why.normalNone")
	if e.Baseline > 0 {
		r, normal = e.Observed/e.Baseline, "normalde "+fmtNum(e.Baseline)
		normalMsg = chstore.NewStdMsg("mlGate.why.normal", "base", fmtNum(e.Baseline))
	}
	tail := fmt.Sprintf("eşik %s, şimdi %s (%s)", fmtNum(m.Threshold), fmtNum(e.Observed), normal)
	if !m.Fired {
		return fmt.Sprintf("%s etki kuralıyla açık: pencerede %d ihlal sürüyor, %s", e.Detector, m.Violations, tail),
			chstore.NewStdMsg("mlGate.why.impactOpen", "det", e.Detector, "v", strconv.Itoa(m.Violations),
				"thr", fmtNum(m.Threshold), "obs", fmtNum(e.Observed), "normalM", normalMsg), r
	}
	return fmt.Sprintf("%s etki kuralı: son %d dakikada %d ihlal, %s", e.Detector, m.Window, m.Violations, tail),
		chstore.NewStdMsg("mlGate.why.impact", "det", e.Detector, "win", strconv.Itoa(m.Window), "v", strconv.Itoa(m.Violations),
			"thr", fmtNum(m.Threshold), "obs", fmtNum(e.Observed), "normalM", normalMsg), r
}

// memberSignal — SAF: olayın sinyali (eski satırda dedektörden).
func memberSignal(e chstore.MLEvent) string {
	if e.Signal != "" {
		return e.Signal
	}
	return chstore.MLDetectorSignal(e.Detector)
}

// stampGroupShadow — SAF: kararı kanıt JSON'una yazar (mevcut alanlar korunur).
func stampGroupShadow(evidence string, d GroupDecision) string {
	return mergeEvidence(evidence, map[string]any{groupShadowKey: d})
}

// GroupShadowOf — SAF: kanıttan gölge kararı (yoksa ok=false).
func GroupShadowOf(evidence string) (GroupDecision, bool) {
	if evidence == "" {
		return GroupDecision{}, false
	}
	var m struct {
		G *GroupDecision `json:"groupShadow"`
	}
	if json.Unmarshal([]byte(evidence), &m) != nil || m.G == nil || m.G.Group == "" {
		return GroupDecision{}, false
	}
	return *m.G, true
}

// ReplayGroupDecisions — SAF replay kancası: geçmiş ml_events satırları
// üzerinde gruplama + kapı. S1 örnekleri gelince backtest/replay
// karşılaştırması bunu çağırır (grup sırası GroupMLEvents'inki).
func ReplayGroupDecisions(evs []chstore.MLEvent, slack time.Duration, in GroupGateInput, now time.Time) []GroupDecision {
	gs := GroupMLEvents(evs, slack)
	out := make([]GroupDecision, 0, len(gs))
	for _, g := range gs {
		out = append(out, DecideGroupPromotion(g, evs, in, now))
	}
	return out
}

// shadowCounts — tik sayaçları.
type shadowCounts struct{ Groups, WouldOpen, SingleWouldOpen int64 }

// decidedGroup — bu tikte karar verilen grup + üye satırları.
type decidedGroup struct {
	G       MLGroup
	D       GroupDecision
	Members []chstore.MLEvent
}

// decideGroups — recorder tik adımı (SAF çekirdek): bu tikte yazılacak
// olaylar + süreç-içi koşu durumu (tracker; son 24 sa koşuları, kapanmışlar
// dahil) ile grupları kurar; bu tikin bir olayını ya da koşusu açık bir
// üyeyi taşıyan her grup için karar verir (servis, başlangıç sırası).
// CH/ES/VM okuması YOK. Lider değişince koşu durumu sıfırlanır (kabul
// edilen sapma, audit N7): yeni liderin ilk tiklerinde grup yalnız o anda
// açık olaylardan kurulur.
func decideGroups(kept, running []chstore.MLEvent, slack time.Duration, in GroupGateInput, now time.Time) ([]decidedGroup, shadowCounts) {
	byID := make(map[string]chstore.MLEvent, len(running)+len(kept))
	for _, e := range running {
		byID[e.ID] = e
	}
	keptIDs := make(map[string]bool, len(kept))
	for _, e := range kept {
		byID[e.ID] = e
		keptIDs[e.ID] = true
	}
	all := make([]chstore.MLEvent, 0, len(byID))
	for _, e := range byID {
		all = append(all, e)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	var out []decidedGroup
	var c shadowCounts
	for _, g := range GroupMLEvents(all, slack) {
		touch := false
		var mem []chstore.MLEvent
		for _, id := range g.Members {
			e := byID[id]
			mem = append(mem, e)
			if keptIDs[id] || groupMemberOpen(e, in.Open) {
				touch = true
			}
		}
		if !touch {
			continue
		}
		d := DecideGroupPromotion(g, mem, in, now)
		out = append(out, decidedGroup{G: g, D: d, Members: mem})
		c.Groups++
		if d.WouldOpen && !d.SingleWouldOpen { // v0.10.2092: tek sinyal kendi sayacında
			c.WouldOpen++
		}
		if d.SingleWouldOpen {
			c.SingleWouldOpen++
		}
	}
	return out, c
}

// stampGroupDecisions — SAF: kararı yazılacak üyelerin kanıtına damgalar
// (kronik kayıt gruba girmez, damgalanmaz).
func stampGroupDecisions(kept []chstore.MLEvent, groups []decidedGroup) {
	byMember := map[string]GroupDecision{}
	for _, g := range groups {
		for _, id := range g.G.Members {
			byMember[id] = g.D
		}
	}
	for i := range kept {
		if d, ok := byMember[kept[i].ID]; ok {
			kept[i].Evidence = stampGroupShadow(kept[i].Evidence, d)
		}
	}
}

// shadowPromoteGroups — karar + damga (canlı kip kapalıyken recorder'ın
// tek adımı; testler eski adıyla çağırır).
func shadowPromoteGroups(kept, running []chstore.MLEvent, slack time.Duration, in GroupGateInput, now time.Time) shadowCounts {
	gs, c := decideGroups(kept, running, slack, in, now)
	stampGroupDecisions(kept, gs)
	return c
}
