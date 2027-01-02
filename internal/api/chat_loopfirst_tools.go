package api

// chat_loopfirst_tools.go — v0.10.2497 (docs/cosre/loop-first-audit.md Bölüm 3,
// dilim 3): döngü-önce sohbet kataloğunun YÜRÜTÜCÜLERİ.
//
// Yedi yeni araç (service_health, team_overview, problems, top_errors,
// metric_chart, compare_windows, dependencies) mevcut guided demet
// kurucularını SARAR: kapalı değerli argüman bir guidedRoute'a çevrilir (SAF
// planlayıcılar) ve rota guided yolunun AYNI dağıtımından geçer
// (guidedBundle; LLM'siz üç rota için cevap işlevinin kendisi). Yeni sorgu,
// yeni veri yolu ve sorgu mantığı kopyası yoktur: sayı ve olgu bugünkü guided
// rotanın ürettiği kanıt metnidir. Kullanıcı kapsamı ve rol de sarılan
// rotadaki gibidir (takım, çağıranın kimliğinden demetin içinde çözülür;
// guided rotalar rol kapısı taşımaz → MinRole boş).
//
// Sonuç gövdesi kırpılmaz: v2 tavanı (2.048 B × kanıt ölçeği) döngünün mevcut
// kapısında uygulanır ve fazlası mevcut saklanan sonuç yolundan okunur
// (chat_stored_results.go clampForLoop). Kısa alanlar (durum, kapsam, pencere)
// gövdenin BAŞINDADIR; kanıt metni sondadır.
//
// Grafik ve bağlantı modele gitmez: demetin sunucu yazımı ```chart``` çitleri
// ve rotanın deterministik bağlantıları (guidedAnswerLinks — guided cevabın
// bugünkü çipleri) alışverişin toplayıcısına (lfTurn) yazılır; döngü onları
// cevaba ekler. Demetin GÖRSEL olayları da (adım çipi, kanıt kartı, trace
// listesi, servis raporu, topoloji, tablo ve grafik blokları) aynı toplayıcıya
// kaydedilir ve döngü onları guided yolun aynı olay türleriyle akışa yazar;
// cevap rotanın özet kartını ve takip çiplerini alır. Toplayıcı yoksa (araç
// döngü dışında koşarsa) hepsi düşer.
//
// Bu dosyadaki araçlar kayıt defterinde değildir (mcptools/loopfirst_tools.go
// başlığı): dış MCP ve bugünkü sohbet katalogları onları görmez.

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/agent/blocks"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/reqid"
)

// lfAnswerKind — demet yerine LLM'siz cevap işlevi koşan rotalar.
type lfAnswerKind string

const (
	lfAnswerNone     lfAnswerKind = ""
	lfAnswerTopology lfAnswerKind = "topology"
	lfAnswerOutbound lfAnswerKind = "outbound"
	lfAnswerPath     lfAnswerKind = "path" // dependencies: servisten hedefe çağrı yolu (chat_answers.go)
	// lfAnswerExternalHosts — hedefsiz outbound (chat_external_hosts.go).
	lfAnswerExternalHosts lfAnswerKind = "external_hosts"
	lfAnswerHealthcheck   lfAnswerKind = "healthcheck"
)

// lfTelemetry değerleri: servisin bu pencerede span gönderip göndermediği.
const (
	lfTelemetryPresent = "present"
	lfTelemetryNone    = "none"
)

// lfCall — bir araç çağrısının planı (SAF planlayıcıların çıktısı).
type lfCall struct {
	Tool   string
	View   string // aspect / view / breakdown / baseline (sonuçta yankılanır)
	Route  guidedRoute
	Answer lfAnswerKind
	RangeS int64
	// Baseline — compare_windows: iki pencere lfRun'da çıpadan kurulur.
	Baseline string
	// ProbePath — dependencies/outbound: yol sondası lfRun'da koşar.
	ProbePath string
	// PairTarget / FanoutTarget — dependencies: düğüm türü lfRun'da çözülür.
	PairTarget, FanoutTarget string
	// PathTarget — dependencies/topology + target: servisten hedefe yol.
	PathTarget string
	// Exception — top_errors exception=<ad>: tek grubun detayı (chat_exception_detail.go).
	Exception string
	// Contains — top_errors contains=<metin>: hata mesajı araması (chat_error_message_search.go).
	Contains string
	// DBUsers — top_errors breakdown=db_users (chat_db_users.go).
	DBUsers dbUsersAsk
	// ChartServices — metric_chart: aynı grafiğin servisleri (chat_metric_chart_series.go).
	ChartServices []string
}

// lfArgErr — adlandırılmış argüman hatası (mcp.ToolErrorer): model sınıfı ve ipucunu görür.
type lfArgErr struct{ te mcp.ToolError }

func (e lfArgErr) Error() string            { return e.te.Error + ": " + e.te.Detail }
func (e lfArgErr) ToolError() mcp.ToolError { return e.te }

func lfBadArgs(detail, hint string) error {
	return lfArgErr{mcp.ToolError{Error: mcp.ToolErrBadArgs, Retryable: true, Hint: hint, Detail: detail}}
}

// lfPick — SAF: kapalı kümeden değer; boş → def; küme dışı → hata.
func lfPick(field, v, def string, allowed []string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return def, nil
	}
	if !containsString(allowed, v) {
		return "", lfBadArgs(fmt.Sprintf("%s=%q", field, v), "geçerli değerler: "+strings.Join(allowed, ", "))
	}
	return v, nil
}

func lfNeedService(svc string) (string, error) {
	svc = strings.TrimSpace(svc)
	if svc == "" {
		return "", lfBadArgs("service boş", "tam servis adını ver; ad belirsizse önce resolve_entity çağır, tahmin etme")
	}
	return svc, nil
}

// lfUniqueServices — SAF: ilk + diğerleri; kırpılmış, boşsuz, tekil, en çok 5.
func lfUniqueServices(first string, others []string) []string {
	out := []string{first}
	for _, o := range others {
		if o = strings.TrimSpace(o); o != "" && !containsString(out, o) && len(out) < 5 {
			out = append(out, o)
		}
	}
	return out
}

// ── SAF planlayıcılar: argüman → guided rota ────────────────────────────

func lfPlanServiceHealth(a mcptools.LFServiceHealthArgs) (lfCall, error) {
	svc, err := lfNeedService(a.Service)
	if err != nil {
		return lfCall{}, err
	}
	aspect, err := lfPick("aspect", a.Aspect, "general", mcptools.LFServiceAspects)
	if err != nil {
		return lfCall{}, err
	}
	env := strings.TrimSpace(a.Env)
	c := lfCall{View: aspect, RangeS: int64(mcptools.LFRangeS(a.RangeS)), Route: guidedRoute{Service: svc, Env: env}}
	if set := lfUniqueServices(svc, a.Others); len(set) > 1 {
		if aspect != "general" {
			return lfCall{}, lfBadArgs("others yalnız aspect=general ile", "tek servis için others'ı boş bırak ya da aspect'i general yap")
		}
		c.Route = guidedRoute{Intent: guidedFamilyHealth, Family: set, Env: env}
		return c, nil
	}
	switch aspect {
	case "general":
		c.Route.Intent = guidedServiceHealth
	case "pods":
		c.Route.Intent = guidedPodHealth
	case "database":
		c.Route.Intent = guidedDBHealth
	case "messaging":
		c.Route.Intent = guidedMessagingHealth
	case "resources":
		c.Route.Intent = guidedResourceInvestigation
		c.Route.ResTarget, c.Route.ResKind, c.Route.ResFamily = svc, "service", "all"
	case "checklist":
		c.Route.Intent, c.Answer = guidedServiceHealthcheck, lfAnswerHealthcheck
	case "report":
		c.Route.Intent = guidedServiceReport
	}
	return c, nil
}

func lfPlanTeamOverview(a mcptools.LFTeamOverviewArgs) (lfCall, error) {
	view, err := lfPick("view", a.View, "services", mcptools.LFTeamViews)
	if err != nil {
		return lfCall{}, err
	}
	team := strings.TrimSpace(a.Team)
	c := lfCall{View: view, RangeS: int64(mcptools.LFRangeS(a.RangeS)), Route: guidedRoute{Team: team, Env: strings.TrimSpace(a.Env)}}
	own := map[string]guidedIntent{"services": guidedMyServices, "problems": guidedMyProblems, "exceptions": guidedMyExceptions, "top_errors": guidedMyTopErrors}
	named := map[string]guidedIntent{"services": guidedTeamServices, "exceptions": guidedTeamExceptions, "top_errors": guidedTeamTopErrors}
	if team == "" {
		c.Route.Intent = own[view]
		return c, nil
	}
	if c.Route.Intent = named[view]; view == "problems" {
		c.Route.Intent = guidedMyProblems // takımı rotadan okur (guidedMyTeamBundle)
	}
	return c, nil
}

// lfShiftDefaultRangeS — pencere olayları özeti: guided vardiya özetinin varsayılanı (12 sa).
const lfShiftDefaultRangeS = 12 * 3600

func lfPlanProblems(a mcptools.LFProblemsArgs) (lfCall, error) {
	view, err := lfPick("view", a.View, "open", mcptools.LFProblemViews)
	if err != nil {
		return lfCall{}, err
	}
	svc := strings.TrimSpace(a.Service)
	c := lfCall{View: view, RangeS: int64(mcptools.LFRangeS(a.RangeS)), Route: guidedRoute{Service: svc, Env: strings.TrimSpace(a.Env)}}
	switch view {
	case "open":
		c.Route.Intent = guidedProblems
	case "root_cause":
		if svc != "" {
			c.Route.Intent = guidedRootCause
		} else {
			c.Route.Intent, c.Route.ProblemsRootCause = guidedProblems, true
		}
	case "window_events":
		c.Route.Intent = guidedShiftSummary
		if a.RangeS <= 0 {
			c.RangeS = lfShiftDefaultRangeS
		}
	}
	return c, nil
}

func lfPlanTopErrors(a mcptools.LFTopErrorsArgs) (lfCall, error) {
	svc := strings.TrimSpace(a.Service)
	if txt := strings.TrimSpace(a.Contains); txt != "" {
		return lfPlanErrorSearch(svc, txt, a)
	}
	if exc := strings.TrimSpace(a.Exception); exc != "" {
		return lfPlanExceptionDetail(svc, exc, a)
	}
	if c, err, ok := lfPlanDBUsers(svc, a); ok {
		return c, err
	}
	def := "services"
	if svc != "" {
		def = "operations"
	}
	bd, err := lfPick("breakdown", a.Breakdown, def, mcptools.LFErrorBreakdowns)
	if err != nil {
		return lfCall{}, err
	}
	if bd == "services" && svc != "" {
		bd = "operations" // servis verilmişken filo sıralaması döndürmek servisi sessizce düşürüyordu
	}
	c := lfCall{View: bd, RangeS: int64(mcptools.LFRangeS(a.RangeS))}
	switch bd {
	case "services":
		c.Route = guidedRoute{Intent: guidedTopErrorServices}
	case logPatternsViewName:
		if svc, err = lfNeedService(svc); err != nil {
			return lfCall{}, err
		}
		c.Route, c.Answer = guidedRoute{Intent: guidedTopErrorOps, Service: svc}, lfAnswerLogPatterns
	case "status": // v0.10.2587 — HTTP durum kodu dağılımı (chat_http_status_breakdown.go)
		if svc, err = lfNeedService(svc); err != nil {
			return lfCall{}, err
		}
		c.Route, c.Answer = guidedRoute{Intent: guidedTopErrorOps, Service: svc}, lfAnswerStatus
	case "operations", "exceptions":
		if svc, err = lfNeedService(svc); err != nil {
			return lfCall{}, err
		}
		c.Route = guidedRoute{Intent: guidedTopErrorOps, Service: svc}
		if bd == "exceptions" {
			c.Route.Intent = guidedServiceExceptions
		}
	}
	return c, nil
}

func lfPlanMetricChart(a mcptools.LFMetricChartArgs) (lfCall, error) {
	metric, err := lfPick("metric", a.Metric, "", mcptools.LFMetricFamilies)
	if err != nil {
		return lfCall{}, err
	}
	groupBy, err := lfPick("group_by", a.GroupBy, "", mcptools.LFMetricGroupBys)
	if err != nil {
		return lfCall{}, err
	}
	promql := strings.TrimSpace(a.PromQL)
	if metric == "" && promql == "" {
		return lfCall{}, lfBadArgs("metric ve promql boş", "bir metrik ailesi seç ya da kullanıcının yapıştırdığı PromQL'i aynen ver")
	}
	env := strings.TrimSpace(a.Env)
	view := metric
	if promql != "" {
		view, metric = "promql", ""
	}
	svc := strings.TrimSpace(a.Service)
	if metric == mcErrorRate {
		if svc, err = lfNeedService(svc); err != nil {
			return lfCall{}, err
		}
	}
	c := lfCall{View: view, RangeS: int64(mcptools.LFRangeS(a.RangeS)), Route: guidedRoute{Intent: guidedMetricChart,
		Service: svc, Env: env, ChartTemplate: metric, ChartGroupBy: groupBy, ChartEnvAsked: env != "", ChartPromQL: promql}}
	if promql == "" {
		c.Answer = lfAnswerChart
		if svc != "" {
			c.ChartServices = lfUniqueServices(svc, a.Others)
		}
	}
	return c, nil
}

func lfPlanCompareWindows(a mcptools.LFCompareWindowsArgs) (lfCall, error) {
	svc, err := lfNeedService(a.Service)
	if err != nil {
		return lfCall{}, err
	}
	base := strings.TrimSpace(a.Baseline)
	if base == "custom" { // compare_periods'un değeri; buradaki küme onu tanımaz
		return lfCall{}, lfBadArgs(`baseline="custom"`, "geçerli değerler: "+strings.Join(mcptools.LFBaselines, ", ")+
			". İki özel aralık için compare_periods kullan: from_iso + to_iso birinci aralık, ref_from_iso + ref_to_iso ikinci aralık (RFC3339, saat dilimiyle)")
	}
	if _, ok := compareShift(base); !ok { // serbest kaymayı yalnız sunucu yazar (chat_compare_ask.go)
		if base, err = lfPick("baseline", a.Baseline, "previous", mcptools.LFBaselines); err != nil {
			return lfCall{}, err
		}
	}
	c := lfCall{View: base, RangeS: int64(mcptools.LFRangeS(a.RangeS)), Route: guidedRoute{Service: svc, Env: strings.TrimSpace(a.Env)}}
	if base == "deploy" {
		c.Route.Intent = guidedDeployImpact
		return c, nil
	}
	c.Route.Intent, c.Baseline, c.RangeS = guidedWindowCompare, base, compareWindowS(base, c.RangeS)
	if _, ok := compareShift(base); ok {
		c.View = "earlier"
	}
	return c, nil
}

func lfPlanDependencies(a mcptools.LFDependenciesArgs) (lfCall, error) {
	if strings.TrimSpace(a.Target) == "/" { // kök yol hedef değildir
		a.Target = ""
	}
	if strings.TrimSpace(a.View) == "outbound" && strings.TrimSpace(a.Target) == "" {
		// Hedefsiz giden çağrı: bütün dış hedeflerin sağlığı (chat_external_hosts.go).
		// Servis verildiyse yalnız onun çağırdıkları.
		return lfCall{View: "outbound", Answer: lfAnswerExternalHosts, RangeS: int64(mcptools.LFRangeS(a.RangeS)),
			Route: guidedRoute{Intent: guidedOutboundCall, Service: strings.TrimSpace(a.Service), Env: strings.TrimSpace(a.Env)}}, nil
	}
	svc, err := lfNeedService(a.Service)
	if err != nil {
		return lfCall{}, err
	}
	view, err := lfPick("view", a.View, "topology", mcptools.LFDependencyViews)
	if err != nil {
		return lfCall{}, err
	}
	target, then := strings.TrimSpace(a.Target), strings.TrimSpace(a.Then)
	c := lfCall{View: view, RangeS: int64(mcptools.LFRangeS(a.RangeS)), Route: guidedRoute{Service: svc, Env: strings.TrimSpace(a.Env)}}
	switch view {
	case "topology":
		c.Route.Intent, c.Answer = guidedServiceTopology, lfAnswerTopology
		if target != "" && !strings.EqualFold(target, svc) {
			c.Answer, c.PathTarget = lfAnswerPath, target
		}
	case "trace_topology":
		// guided trace_topology: örnek trace'in çizimi. target = operasyon ya da
		// 32 haneli trace kimliği; boşsa servisin örnek trace'i.
		c.Route.Intent, c.Answer = guidedTraceTopology, lfAnswerTopology
		if low := strings.ToLower(target); isHex32(low) {
			c.Route.TopoTraceID = low
		} else {
			c.Route.TopoOperation = target
		}
	case "outbound":
		c.Route.Intent, c.Answer = guidedOutboundCall, lfAnswerOutbound
		if strings.HasPrefix(target, "/") {
			c.ProbePath = target
		} else {
			c.Route.OutboundPeer = target
		}
	case "fanout":
		if target == "" || then == "" {
			return lfCall{}, lfBadArgs("fanout için target ve then gerekli", "a→b→c zincirinde b'yi target, c'yi then olarak ver")
		}
		c.Route.Intent, c.Route.PairFrom = guidedFanout, svc
		c.PairTarget, c.FanoutTarget = target, then
	case "call_period":
		c.Route.Intent = guidedCallPeriod
		if target != "" {
			c.Route.PairFrom, c.PairTarget = svc, target
		}
	}
	return c, nil
}

// lfBaselineShift — SAF: kıyas penceresinin kayması.
func lfBaselineShift(baseline string, rangeS int64) time.Duration {
	switch baseline {
	case "yesterday":
		return 24 * time.Hour
	case "last_week":
		return 7 * 24 * time.Hour
	}
	if d, ok := compareShift(baseline); ok {
		return d
	}
	return time.Duration(rangeS) * time.Second
}

// lfCompareWindows — SAF: [taban, şimdiki] iki mutlak pencere (izleyici diliminde).
func lfCompareWindows(baseline string, from, to time.Time, rangeS int64, loc *time.Location) []absWindow {
	if loc == nil {
		loc = time.UTC
	}
	sh := lfBaselineShift(baseline, rangeS)
	cur := absWindow{From: from.In(loc), To: to.In(loc)}
	return []absWindow{{From: cur.From.Add(-sh), To: cur.To.Add(-sh)}, cur}
}

// ── toplayıcı: grafik çitleri, bağlantılar, görsel olaylar, özet kartı ──

// lfEvent — sarılan demetin yaydığı bir olay (yayın sırasıyla).
type lfEvent struct {
	kind    string
	payload any
}

// lfForwardKinds — guided yolun istemciye giden olay türleri: adım çipi ve
// kanıtı ile withBlockSeq'in bloğa çevirdiği türlerden sarılan rotaların
// yaydıkları. delta / error / done araç sonucuna da akışa da girmez.
var lfForwardKinds = map[string]bool{
	"step": true, "step-result": true, "evidence": true, "trace_list": true, "ev_block": true,
	blocks.TypeServiceReport: true, blocks.TypeTopology: true, blocks.TypeTraceEvidence: true,
}

// lfRecorder — bir araç çağrısının emit'i: görsel olayları SIRAYLA kaydeder,
// LLM'siz rotanın "answer" metnini ve bağlantılarını yakalar. Adım çipine
// YEREL kimlik damgalar (demet eşli kanıtı ve blok bağını bu kimlikle kurar);
// gerçek kimlik yeniden yayında atanır (lfReplay). Araçlar eşzamanlı
// koşabildiği için olaylar akışa doğrudan yazılmaz: adım sayacı ve blok
// sıralayıcısı tek gorutinindir.
//
// v0.10.2628 — alt adımın SÜRESİ de kaydedilir: olaylar araç bittikten sonra
// art arda yeniden yayınlandığı için alışveriş kaydı (noteStepResult) her alt
// adımı 0 ms ölçüyordu; 24 saatlik pencerede 20 sn'ye dayanan service_health
// çağrısında hangi okumanın yavaş olduğu görünmüyordu (prod eval 2026-12-13,
// "geçen salı" / "3 gün önce" vakaları). Süre = adım çipi ile kanıtı arasında
// geçen gerçek zaman (guided yolun ölçümüyle aynı tanım), step-result'ın
// durationMs alanında gider; demet alanı kendisi yazdıysa dokunulmaz.
type lfRecorder struct {
	n      int
	events []lfEvent
	text   string
	links  []guidedAnswerLink
	at     map[int]time.Time
	now    func() time.Time // test dikişi; nil → time.Now
}

func (r *lfRecorder) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

func (r *lfRecorder) emit(kind string, v any) {
	switch {
	case kind == "answer":
		if r.text == "" {
			m, _ := v.(map[string]any)
			r.text, _ = m["text"].(string)
			r.links, _ = m["links"].([]guidedAnswerLink)
		}
	case lfForwardKinds[kind]:
		m, isMap := v.(map[string]any)
		switch {
		case kind == "step":
			r.n++
			if isMap {
				m["i"] = r.n
			}
			if r.at == nil {
				r.at = map[int]time.Time{}
			}
			r.at[r.n] = r.clock()
		case kind == "step-result" && isMap:
			// bağlam çipi okuma değildir: süre yazılmaz (emitGuidedContextStep).
			if _, has := m["durationMs"]; !has && m["context"] != true {
				if i, ok := eventInt(m["i"]); ok {
					if t0, ok := r.at[i]; ok {
						m["durationMs"] = int(r.clock().Sub(t0).Milliseconds())
					}
				}
			}
		}
		r.events = append(r.events, lfEvent{kind, v})
	}
}

// lfRemapRef — SAF: "ev<yerel>" / "ev<yerel>.<k>" → gerçek adım kimliğiyle.
func lfRemapRef(ref string, ids map[int]int) string {
	rest, ok := strings.CutPrefix(ref, "ev")
	if !ok {
		return ref
	}
	j := 0
	for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
		j++
	}
	n, err := strconv.Atoi(rest[:j])
	if err != nil {
		return ref
	}
	if real, has := ids[n]; has {
		return "ev" + strconv.Itoa(real) + rest[j:]
	}
	return ref
}

// lfRemapBlock — SAF: bileşik blok yükünün çip bağı (evidenceRef).
func lfRemapBlock(payload any, ids map[int]int) any {
	switch p := payload.(type) {
	case mcptools.EvChartPayload:
		p.EvidenceRef = lfRemapRef(p.EvidenceRef, ids)
		return p
	case mcptools.EvTablePayload:
		p.EvidenceRef = lfRemapRef(p.EvidenceRef, ids)
		return p
	case mcptools.EvTraceListPayload:
		p.EvidenceRef = lfRemapRef(p.EvidenceRef, ids)
		return p
	case map[string]any:
		if ref, ok := p["evidenceRef"].(string); ok {
			p["evidenceRef"] = lfRemapRef(ref, ids)
		}
	}
	return payload
}

// lfReplay — kaydı turun GERÇEK emit'inden yeniden yayınlar: adım sayacı
// (withStepIDs), blok sıralayıcısı (withBlockSeq) ve arşiv yakalaması guided
// yoldakiyle aynı sarmalayıcılardır; olay türleri ve yükler aynen gider.
// Yerel adım kimlikleri gerçek kimliklere çevrilir; kimliği çözülemeyen
// step-result yayınlanmaz (yanlış çipe yapışmasın).
func lfReplay(emit func(string, any), events []lfEvent) {
	ids := map[int]int{}
	for _, e := range events {
		switch e.kind {
		case "step":
			m, ok := e.payload.(map[string]any)
			if !ok {
				emit(e.kind, e.payload)
				continue
			}
			local, _ := m["i"].(int)
			delete(m, "i")
			emit(e.kind, m)
			if real, has := m["i"].(int); has {
				ids[local] = real
			}
		case "step-result":
			m, ok := e.payload.(map[string]any)
			if !ok {
				continue
			}
			local, _ := eventInt(m["i"])
			real, has := ids[local]
			if !has {
				continue
			}
			m["i"] = real
			if ev, ok := m["evidence"].(mcptools.ChatEvidence); ok {
				ev.Ref = lfRemapRef(ev.Ref, ids)
				m["evidence"] = ev
			}
			if evs, ok := m["evidenceList"].([]mcptools.ChatEvidence); ok {
				for k := range evs {
					evs[k].Ref = lfRemapRef(evs[k].Ref, ids)
				}
			}
			emit(e.kind, m)
		case "ev_block":
			if b, ok := e.payload.(mcptools.EvidenceBlock); ok {
				b.Payload = lfRemapBlock(b.Payload, ids)
				emit(e.kind, b)
				continue
			}
			emit(e.kind, e.payload)
		default:
			emit(e.kind, e.payload)
		}
	}
}

// lfOut — bir çağrının akışa giden payı (modele gitmez).
type lfOut struct {
	charts []string
	links  []guidedAnswerLink
	events []lfEvent
	// route / facts — cevabın özet kartı, takip çipleri ve satır durumu guided
	// cevaptaki gibi rotadan türetilir. ask: demet netleştirme istedi (kart ve
	// çip yok). Intent boş = rota taşımayan pay.
	route guidedRoute
	facts guidedSummaryFacts
	ask   bool
	// tail — v0.10.2543: rotanın sunucu eki (route.AnswerTail); cevaba sunucu
	// yazımıyla girer (chat_loopfirst_tail.go). tailKey yinelemeyi düşürür.
	tail, tailKey string
}

// lfTurn — alışverişin toplayıcısı. Araçlar eşzamanlı koşabilir (C6) → mutex.
// nil alıcı no-op.
type lfTurn struct {
	mu      sync.Mutex
	pending []lfOut // henüz akışa yazılmamış paylar
	outs    []lfOut // akışa yazılmış rota payları (kart + çipler); yalnız tur gorutini
	// next — v0.10.2501 (chat_next_steps.go): sonraki adım çipleri; nil = ayar
	// kapalı (cevap olayı aynen). Yalnız tur gorutini yazar ve okur.
	next *nextSteps
	// tails — v0.10.2543 (chat_loopfirst_tail.go): akışa yazılmış rota
	// paylarının sunucu ekleri (yinelemesiz, tavanlı); yalnız tur gorutini.
	// verify: dikişin eki model metninden ayırması için (nil = doğrulama kapalı).
	tails  lfTails
	verify *answerVerifyTurn
	// noPodCharts — restart / bellek sorusunda pod görünümünün HTTP grafikleri çizilmez.
	noPodCharts bool
}

type lfTurnKey struct{}

func withLFTurn(ctx context.Context, t *lfTurn) context.Context {
	if t == nil {
		return ctx
	}
	return context.WithValue(ctx, lfTurnKey{}, t)
}

func lfTurnFrom(ctx context.Context) *lfTurn {
	t, _ := ctx.Value(lfTurnKey{}).(*lfTurn)
	return t
}

func (t *lfTurn) add(o lfOut) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.pending = append(t.pending, o)
	t.mu.Unlock()
}

// drainTo — bekleyen payları turun gorutininde akışa yazar: görsel olaylar
// emit'ten yeniden yayınlanır, liste rotasının satırları konuşma durumuna
// yazılır (guided noteRouteRows); grafik çitleri ve bağlantılar çağırana döner.
func (t *lfTurn) drainTo(emit func(string, any), stt *chatStateTurn) (charts []string, links []guidedAnswerLink) {
	if t == nil {
		return nil, nil
	}
	t.mu.Lock()
	pending := t.pending
	t.pending = nil
	t.mu.Unlock()
	for _, o := range pending {
		lfReplay(emit, o.events)
		if !t.noPodCharts || o.route.Intent != guidedPodHealth {
			charts = append(charts, o.charts...)
		}
		links = append(links, o.links...)
		if o.route.Intent != "" {
			stt.noteRouteRows(o.route)
			t.outs = append(t.outs, o)
		}
		t.tails.add(o) // v0.10.2543 — sunucu eki (yoksa no-op)
	}
	return charts, links
}

// decorate — döngü cevabına guided cevabın iki parçası: özet kartı
// (withSummaryCard; ilk kart üreten rota, bağlantılar o rotanınkiler) ve
// yapısal takip çipleri (guidedFollowups; ilk çip üreten rota, döngünün
// çiplerinden önce). Rota payı yoksa cevap aynen.
func (t *lfTurn) decorate(ans map[string]any, asked []string) {
	if t == nil {
		return
	}
	defer t.next.apply(ans, asked) // v0.10.2501 — sonraki adım çipleri, mevcut çiplerden SONRA karar verir (kapalıyken no-op)
	var chips []chatFollowup
	carded := false
	for _, o := range t.outs {
		if o.ask {
			continue
		}
		if !carded {
			scratch := map[string]any{"links": o.links}
			withSummaryCard(scratch, o.route, o.facts)
			if card, ok := scratch["linkCard"]; ok {
				ans["linkCard"], ans["links"], carded = card, scratch["links"], true
			}
		}
		if chips == nil {
			chips = guidedFollowups(o.route, asked)
		}
	}
	if len(chips) > 0 {
		loop, _ := ans["followups"].([]chatFollowup)
		withAnswerFollowups(ans, withRouteChips(chips, loop))
	}
	t.appendTails(ans) // v0.10.2543 — sunucu ekleri cevabın arkasına (yoksa aynen)
}

// wrapAnswer — turun emit'i: "answer" olayı decorate'ten geçer; diğerleri aynen.
func (t *lfTurn) wrapAnswer(emit func(string, any), asked []string) func(string, any) {
	return func(kind string, v any) {
		if m, ok := v.(map[string]any); ok && kind == "answer" {
			t.decorate(m, asked)
		}
		emit(kind, v)
	}
}

// lfSplitCharts — SAF: kanıttaki sunucu yazımı ```chart``` çitleri ayrılır;
// metin çitsiz döner, çitler sunucunun kendi biçimiyle (chartFence) yeniden
// kurulur. Çözülemeyen çit atılır.
func lfSplitCharts(evidence string) (text string, charts []string) {
	forEachChartFence(evidence, func(body string) {
		var spec guidedChartSpec
		if json.Unmarshal([]byte(body), &spec) == nil && spec.Service != "" {
			charts = append(charts, chartFence(spec))
		}
	})
	text, _ = stripModelChartFences(evidence)
	// v0.10.2551 — bu çitleri MODEL değil sunucu yazdı; stripModelChartFences'in "model burada grafik
	// çizmeye çalıştı" notu modele kendi yapmadığı bir şeyi söylüyordu. Yerine tarafsız bir not.
	text = strings.ReplaceAll(text, modelChartFenceNoteTR, lfServerChartNoteTR)
	return text, charts
}

// lfServerChartNoteTR — kanıttan sökülen SUNUCU grafiğinin yerine modele giden not.
const lfServerChartNoteTR = "(Bu noktadaki grafik kullanıcıya ayrıca gösteriliyor; grafik yazma.)"

// ── yürütme ─────────────────────────────────────────────────────────────

// lfResult — araç gövdesi. Kısa alanlar başta, kanıt sonda (kırpma kanıtın
// sonundan yer).
type lfResult struct {
	Tool    string `json:"tool"`
	View    string `json:"view,omitempty"`
	Service string `json:"service,omitempty"`
	Team    string `json:"team,omitempty"`
	Env     string `json:"env,omitempty"`
	WindowS int64  `json:"window_s,omitempty"`
	// Telemetry — yalnız tek servisli çağrıda: present | none. none = servis bu
	// pencerede span göndermedi (ad yanlış ya da servis sessiz); "veri yok"
	// kanıtın içindeki boş sonuçtan AYRI bir durumdur.
	Telemetry string `json:"telemetry,omitempty"`
	// ErrorRatePct — demetin kendi okuduğu servis hata oranı (yüzde; yalnız
	// service_health genel görünümünde, özet kartının sayısı). Yapısal alan:
	// hata sinyali ipucu (agent/tools HasErrorSignal) düz metni okumaz.
	ErrorRatePct *float64 `json:"error_rate_pct,omitempty"`
	// Returned — yalnız BOŞ sonuçta 0 yazılır (kanıt yok ya da telemetri yok):
	// tıkanma ipucunun yapısal boşluk kuralı (IsEmptyToolResult) bu alanı okur.
	Returned *int   `json:"returned,omitempty"`
	Note     string `json:"note,omitempty"`
	// Ask — demet netleştirme istedi (ör. takım bilinmiyor): kullanıcıya sorulacak metin.
	Ask     string `json:"ask,omitempty"`
	Sources string `json:"sources,omitempty"`
	// ServerTail — v0.10.2543: rotanın sunucu ekinin kısa hâli (olgular + "tekrar
	// yazma, soruyu sen sorma" KURAL'ı). Ekin kendisi kullanıcıya ayrıca gider.
	ServerTail string `json:"server_tail,omitempty"`
	Evidence   string `json:"evidence"`
}

const (
	lfTelemetryNoneNote = "bu servisten bu pencerede hiç span gelmedi: ad tam değilse resolve_entity ile doğrula; doğruysa servis sessiz (sağlıklı demek değil) — pencereyi genişlet ya da bunu söyle"
	lfEmptyEvidenceNote = "rota bu girdiyle kanıt üretmedi; sayı uydurma, bunu söyle"
	lfMaxLinks          = 3
	lfOpenProblemsNote  = "şu an açık olan problemler; zaman aralığı uygulanmadı, cevapta aralık söyleme"
)

// lfServiceTelemetry — servisin penceredeki span varlığı (service_summary_5m;
// pencere kıyası rotasının okuması). Okunamazsa "" (alan yazılmaz).
func (s *Server) lfServiceTelemetry(ctx context.Context, service string, from, to time.Time) string {
	if s.store == nil || service == "" {
		return ""
	}
	red, err := s.store.ServiceWindowRED(ctx, service, from, to)
	if err != nil {
		return ""
	}
	if red.Spans == 0 {
		return lfTelemetryNone
	}
	return lfTelemetryPresent
}

// lfTelemetryNoneNoteFor — "hiç span yok"un nedeni: ad katalogda yok mu
// (yakın adlarla), o saatlerde hiçbir servisten veri yok mu, yoksa yalnız bu
// servis mi sessiz.
func (s *Server) lfTelemetryNoneNoteFor(ctx context.Context, service string, from, to time.Time) string {
	names := s.guidedServiceNames(ctx)
	known := len(names) == 0 || containsString(names, service)
	var near []string
	if !known {
		near = nearNames(service, names, 3)
	}
	fleetEmpty := false
	if s.store != nil {
		if has, err := s.store.FleetHasSpans(ctx, from, to); err == nil {
			fleetEmpty = !has
		}
	}
	return telemetryNoneNoteTR(service, known, near, fleetEmpty)
}

// telemetryNoneNoteTR — SAF.
func telemetryNoneNoteTR(service string, known bool, near []string, fleetEmpty bool) string {
	switch {
	case fleetEmpty:
		return "bu saatlerde HİÇBİR servisten trace verisi yok: kayıt o kadar geriye gitmiyor ya da toplama durmuştu. " + service + " için hüküm verme; trace verisi yok de (metrik olabilir, hiç veri yok deme) ve daha yakın bir zaman öner"
	case !known && len(near) > 0:
		return service + " adında bir servis yok; yakın adlar: " + strings.Join(near, ", ") + ". Hangisi olduğunu sor, servise 'sessiz' deme"
	case !known:
		return service + " adında bir servis yok ve yakın ad da bulunamadı; servise 'sessiz' deme, adı sor"
	}
	return lfTelemetryNoneNote
}

// lfPairKind — çağrılan düğümün türü: guided yönlendiricisiyle aynı ayrım
// (canlı servis kataloğunda ad varsa servis, yoksa topoloji düğümü).
func (s *Server) lfPairKind(ctx context.Context, name string) string {
	if containsString(s.guidedServiceNames(ctx), name) {
		return "service"
	}
	return "node"
}

// lfRun — planı koşar: rota → guided dağıtımı → gövde.
func (s *Server) lfRun(ctx context.Context, c lfCall) (any, error) {
	from, to := mcptools.LoopFirstWindow(ctx, int(c.RangeS))
	loc := viewerLocFrom(ctx)
	if loc == nil {
		loc = time.UTC
	}
	route := c.Route
	if p := v2LoopPlanFrom(ctx); p != nil && c.Tool == mcptools.LFTopErrorsName { // v0.10.2550 — takım kapsamı sıralamaya (chat_rank_tail.go)
		route = rankScopeRoute(route, p.Scope, p.FleetAsked)
	}
	route.RedOnly = route.RedOnly || lfHealthRedOnly(v2LoopPlanFrom(ctx), c.Tool, route.Intent) // qa5 — tek ölçü sorusu
	var nearNote string
	if c.Tool == mcptools.LFServiceHealthName && route.Service != "" && len(route.Family) == 0 {
		route.Service, nearNote = nearService(route.Service, s.guidedServiceNames(ctx)) // chat_near_service.go
	}
	if c.Baseline != "" {
		route.Windows = lfCompareWindows(c.Baseline, from, to, c.RangeS, loc)
	}
	if c.PairTarget != "" {
		route.PairTo, route.PairToKind = c.PairTarget, s.lfPairKind(ctx, c.PairTarget)
	}
	if c.FanoutTarget != "" {
		route.FanoutTo, route.FanoutToKind = c.FanoutTarget, s.lfPairKind(ctx, c.FanoutTarget)
	}
	res := lfResult{Tool: c.Tool, View: c.View, Service: route.Service, Team: route.Team, Env: route.Env, WindowS: c.RangeS}
	var evidence, sources string
	var links []guidedAnswerLink
	var facts guidedSummaryFacts
	// Demetin görsel olayları (adım çipleri, kanıt / trace listesi / topoloji /
	// rapor / tablo / grafik blokları) kaydedilir; döngü onları guided yolun
	// AYNI olay türleriyle akışa yazar (lfReplay). Toplayıcı yoksa kayıt düşer.
	var rec lfRecorder
	switch c.Answer {
	case lfAnswerNone:
		var err error
		if evidence, sources, facts, err = s.guidedBundle(ctx, rec.emit, &route, "", "", "", from, to, c.RangeS, to, loc); err != nil {
			return nil, err
		}
		links = guidedAnswerLinks(route, linkWindowBetween(from, to))
	default:
		handled, err := s.lfAnswer(ctx, &rec, c, &route, from, to)
		if err != nil {
			return nil, err
		}
		if !handled {
			res.Note = lfReaderMissingTR
			if c.ProbePath != "" {
				res.Note = outboundMissNoteTR(outboundReadFn(s) != nil, c.ProbePath)
			}
		}
		evidence, links = rec.text, rec.links
	}
	if route.DirectAnswer != "" { // demet netleştirme istedi: kanıt değil, soru
		res.Ask = route.DirectAnswer
	}
	if res.Team == "" {
		res.Team = route.Team
	}
	// AnswerTail — guided cevabın sunucu yazımı eki (takım tablosu, exception
	// örnekleri, kök neden eki). v0.10.2543: modele GİTMEZ; guided'daki gibi
	// kullanıcıya sunucu yazımıyla, cevabın arkasında gider (lfTurn.appendTails).
	// Modele kısa hâli (TailBrief: olgular + kanıttaki aynı KURAL notu)
	// kanıttan ÖNCE gider — araç sonucu tavanı onu kesmez.
	text, charts := lfSplitCharts(evidence)
	if route.AnswerTail != "" && route.TailBrief != "" {
		res.ServerTail = route.TailBrief
		if route.tailEvNote != "" {
			text = strings.Replace(text, route.tailEvNote, "", 1)
		}
	}
	res.Evidence, res.Sources = strings.TrimSpace(text), sources
	if route.Service != "" && len(route.Family) == 0 && evalGuidedBundleIntent(ctx, route.Intent) != guidedEvalStub {
		res.Telemetry = s.lfServiceTelemetry(ctx, route.Service, from, to)
	}
	switch {
	case res.Telemetry == lfTelemetryNone:
		res.Note = s.lfTelemetryNoneNoteFor(ctx, route.Service, from, to)
	case res.Evidence == "" && res.Ask == "" && res.Note == "":
		res.Note = lfEmptyEvidenceNote
	}
	if nearNote != "" {
		res.Note = strings.TrimSpace(nearNote + " " + res.Note)
	}
	if c.Tool == mcptools.LFProblemsName && c.View == "open" {
		// Açık problemler anlık listedir; pencere yazılınca model "son 1 saatte
		// şu kadar problem" diyordu.
		res.WindowS = 0
		if res.Note == "" {
			res.Note = lfOpenProblemsNote
		}
	}
	if res.Telemetry == lfTelemetryNone || (res.Evidence == "" && res.Ask == "") {
		res.Returned = new(int)
	}
	if facts.REDKnown && route.Intent == guidedServiceHealth {
		res.ErrorRatePct = &facts.ErrorRatePct
	}
	links = dedupLinksByHref(links)
	if len(links) > lfMaxLinks && route.AnswerTail == "" { // v0.10.2543 — ekli rota guided'daki bütün linklerini taşır
		links = links[:lfMaxLinks]
	}
	lfTurnFrom(ctx).add(lfOut{charts: charts, links: links, events: rec.events, route: route, facts: facts, ask: res.Ask != "",
		tail: route.AnswerTail, tailKey: lfTailKey(c, route)})
	return res, nil
}

// lfHealthRedOnly — SAF (qa5): service_health genel görünümü kısa mı koşar
// (turun sorusu tek RED ölçüsü — v2LoopPlan.MetricAsk). Diğer araç ve
// görünümler (pods, report, …) ve çoklu servis aynen.
func lfHealthRedOnly(p *v2LoopPlan, tool string, intent guidedIntent) bool {
	return p != nil && p.MetricAsk && tool == mcptools.LFServiceHealthName && intent == guidedServiceHealth
}

// lfAnswer — LLM'siz rotalar: cevap işlevinin kendisi, kaydeden emit ile.
// rp: giden çağrı sondası rotayı yeniden yazar (kart ve çipler onu okur).
// Hata yalnız adlandırılmış argüman hatasıdır (exception detayında bilinmeyen ad).
func (s *Server) lfAnswer(ctx context.Context, cp *lfRecorder, c lfCall, rp *guidedRoute, from, to time.Time) (bool, error) {
	route := *rp
	defer func() { *rp = route }()
	switch c.Answer {
	case lfAnswerStatus:
		return s.lfStatusBreakdown(ctx, cp, route, to, c.RangeS), nil
	case lfAnswerExcDetail:
		return s.lfExceptionDetail(ctx, cp, route, c.Exception, from, to)
	case lfAnswerErrSearch:
		return s.lfErrorSearch(ctx, cp, route, c.Contains, from, to)
	case lfAnswerLogPatterns:
		return s.lfLogPatterns(ctx, cp, route.Service, from, to)
	case lfAnswerChart:
		return s.lfMetricChart(ctx, cp, &route, c.ChartServices, from, to, c.RangeS)
	case lfAnswerDBUsers:
		return s.lfDBUsers(ctx, cp, route, c.DBUsers, from, to)
	case lfAnswerExternalHosts:
		return s.lfExternalHosts(ctx, cp, route, from, to)
	case lfAnswerTopology:
		handled, _ := s.guidedTopologyAnswer(ctx, cp.emit, route, nil, from, to, c.RangeS)
		return handled, nil
	case lfAnswerHealthcheck:
		handled, _ := s.guidedHealthcheckAnswer(ctx, cp.emit, route, "")
		return handled, nil
	case lfAnswerPath:
		return s.lfDependencyRoute(ctx, cp, route, c.PathTarget, from, to)
	case lfAnswerOutbound:
		if c.ProbePath != "" {
			// Yol sondası guided yönlendiricisinin adımıdır: ölçen çağıranları ve tek hostu bulur.
			pctx := armOutboundSlot(ctx, route.Service, route.Env, c.RangeS, to)
			failed := false
			hit, ok := s.outboundProbe(pctx, stepFailureEmit(&failed), outboundSlotFrom(pctx), c.ProbePath, route.Service, nil)
			if !ok && failed {
				return false, errOutboundProbe
			}
			if !ok {
				return false, nil
			}
			env := route.Env
			route = hit.route()
			if route.Env == "" {
				route.Env = env
			}
		}
		handled, _ := s.guidedOutboundAnswer(ctx, cp.emit, route, nil, from, to)
		return handled, nil
	}
	return false, nil
}

// lfHandler — argüman çöz → planla → koş.
func lfHandler[A any](s *Server, tool string, plan func(A) (lfCall, error)) mcp.ToolHandler {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var a A
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, fmt.Errorf("decode args: %w", err)
			}
		}
		c, err := plan(a)
		if err != nil {
			return nil, err
		}
		c.Tool = tool
		return s.lfRun(ctx, c)
	}
}

// loopFirstNewTools — yedi yeni aracın sunucuya bağlı listesi.
func (s *Server) loopFirstNewTools() []mcp.Tool {
	return mcptools.LoopFirstNewTools(func(name string) mcp.ToolHandler {
		switch name {
		case mcptools.LFServiceHealthName:
			return lfHandler(s, name, lfPlanServiceHealth)
		case mcptools.LFTeamOverviewName:
			return lfHandler(s, name, lfPlanTeamOverview)
		case mcptools.LFProblemsName:
			return lfHandler(s, name, lfPlanProblems)
		case mcptools.LFTopErrorsName:
			return lfHandler(s, name, lfPlanTopErrors)
		case mcptools.LFMetricChartName:
			return lfHandler(s, name, lfPlanMetricChart)
		case mcptools.LFCompareWindowsName:
			return lfHandler(s, name, lfPlanCompareWindows)
		case mcptools.LFDependenciesName:
			return lfHandler(s, name, lfPlanDependencies)
		}
		return nil
	})
}

// loopFirstCatalog — döngü-önce turun yerli listesi: `chat` bugünkü v2 sohbet
// listesi (rol ve araç seti süzgeçlerinden geçmiş); beş mevcut araç oradan,
// yedi yeni araç bu sunucudan (mcptools.LoopFirstCatalog).
func (s *Server) loopFirstCatalog(chat []mcp.Tool, role string) []mcp.Tool {
	return mcptools.LoopFirstCatalog(chat, toolsForRole(s.loopFirstNewTools(), role), func(base mcp.Tool) mcp.Tool {
		return mcptools.LoopFirstExplainTrace(base, s.lfExplainTrace(base.Handler))
	})
}

// ── explain_trace: span ve istek kimliği ────────────────────────────────

// lfIDKind — yapıştırılan kimliğin türü.
type lfIDKind string

const (
	lfIDTrace   lfIDKind = "trace_id"
	lfIDSpan    lfIDKind = "span_id"
	lfIDRequest lfIDKind = "request_id"
)

// lfTraceEvidence — guided trace_by_id cevabının kanıt kartı (trace_evidence):
// guided yol kartı yalnız anlatım biçimi açıkken yayar (trace_explain_unified.go);
// aynı koşul, aynı kurucu (buildTraceExplainInput), aynı olay türü. Toplayıcı
// yoksa ya da biçim kapalıysa okuma yapılmaz.
func (s *Server) lfTraceEvidence(ctx context.Context, traceID string) {
	t := lfTurnFrom(ctx)
	if t == nil || !traceExplainNarrativeOn() {
		return
	}
	in, err := s.buildTraceExplainInput(ctx, strings.ToLower(traceID))
	if err != nil || in.View == nil {
		return
	}
	t.add(lfOut{events: []lfEvent{{blocks.TypeTraceEvidence, in.View}}})
}

// lfExplainTrace — explain_trace'in döngü-önce yürütücüsü. trace_id →
// kayıt defterindeki araç AYNEN. span_id / request_id → guided span_by_id ve
// request_id rotalarının çözüm adımı (aynı depo okuması, aynı reqid çözücüsü),
// ardından aynı araç. Bulunamayan kimlik hata değil dürüst sonuçtur.
func (s *Server) lfExplainTrace(base mcp.ToolHandler) mcp.ToolHandler {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var a mcptools.LFExplainTraceArgs
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, fmt.Errorf("decode args: %w", err)
			}
		}
		tid, sid, rid := strings.TrimSpace(a.TraceID), strings.TrimSpace(a.SpanID), strings.TrimSpace(a.RequestID)
		given := 0
		for _, v := range []string{tid, sid, rid} {
			if v != "" {
				given++
			}
		}
		if given != 1 {
			return nil, lfBadArgs("trace_id, span_id ve request_id'den tam biri gerekli", "kullanıcının verdiği kimliği türüne uygun TEK alana yaz")
		}
		if tid != "" {
			out, err := base(ctx, raw)
			if err == nil {
				s.lfTraceEvidence(ctx, tid)
			}
			return out, err
		}
		extra := map[string]any{}
		switch {
		case sid != "":
			if extractSpanID(sid) != strings.ToLower(sid) {
				return nil, lfBadArgs("span_id 16 haneli hex değil", "kimliği kullanıcının yazdığı gibi aynen ver")
			}
			rangeS := mcptools.LFRangeS(a.RangeS)
			from, to := mcptools.LoopFirstWindow(ctx, rangeS)
			if s.store == nil {
				return nil, fmt.Errorf("span okuyucusu yok")
			}
			found, err := s.store.FindTraceIDBySpan(ctx, strings.ToLower(sid), from, to)
			if err != nil {
				return nil, err
			}
			if found == "" {
				return map[string]any{"found": false, "span_id": sid, "window_s": rangeS,
					"reasons": []string{"bu pencerede bu kimlikte span yok: kimlik eksik ya da yanlış kopyalanmış, span pencerenin dışında (range_s'i genişlet) ya da saklama süresinin dışında olabilir"}}, nil
			}
			tid, extra["resolved_from"], extra["span_id"] = found, string(lfIDSpan), sid
		default:
			id, ok := reqid.Parse(rid, reqid.Location(s.reqidTZSetting(ctx)))
			if !ok {
				return nil, lfBadArgs("request_id yapılandırılmış biçime uymuyor", "kimliği kullanıcının yazdığı gibi aynen ver; trace ya da span kimliğiyse o alanı kullan")
			}
			res, err := reqid.Resolve(ctx, s.logs, id)
			if err != nil {
				return nil, err
			}
			wFrom, wTo := id.Window()
			if res.TraceID == "" {
				return map[string]any{"found": false, "request_id": rid, "matched_logs": res.MatchedLogs,
					"searched_from": reqid.FmtLocal(wFrom), "searched_to": reqid.FmtLocal(wTo),
					"reasons": []string{"bu pencerede bu kimliği taşıyan, trace bağlamı olan bir log kaydı yok: kimlik eksik olabilir, loglayan bileşen trace üretmiyor olabilir ya da kayıt saklama süresinin dışında"}}, nil
			}
			tid, extra["resolved_from"], extra["request_id"] = res.TraceID, string(lfIDRequest), rid
			extra["log_service"], extra["distinct_traces"] = res.Service, res.DistinctTraces
		}
		args, _ := json.Marshal(map[string]any{"trace_id": tid, "services": a.Services})
		out, err := base(ctx, args)
		if err != nil {
			return nil, err
		}
		s.lfTraceEvidence(ctx, tid)
		b, merr := json.Marshal(out)
		var body map[string]any
		if merr != nil || json.Unmarshal(b, &body) != nil || body == nil {
			return out, nil
		}
		for k, v := range extra {
			body[k] = v
		}
		return body, nil
	}
}
