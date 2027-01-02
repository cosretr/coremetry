package api

// ai_evalset_lfstubs.go — v0.10.2507: döngü-önce kataloğunun (12 araç,
// mcptools.LoopFirstOrder) değerlendirme sahtelerinde eksik kalan beş aracın
// VARSAYILAN sahtesi: team_overview, top_errors, metric_chart,
// compare_windows, dependencies. loopfirst.json vakaları bu adlarla sahte
// taşımıyordu; konuşma kipinde çağrıldıklarında "kayıt yok" hatası dönüyor,
// tur çevrimdışı puanlanamıyordu.
//
// Yalnız DEĞERLENDİRME: evalConvStubHandler vakanın kendi sahtesi YOKSA buraya
// düşer (vaka sahtesi her zaman kazanır). Üretim yolu, guided kanıt paketi
// sahtesi (niyet adıyla, evalGuidedStubBundle) ve katalog değişmez.
//
// Sonuç gerçek aracın gövdesidir (lfResult): argüman gerçek yürütücünün AYNI
// SAF planlayıcısından geçer (lfPlan*), görünüm, pencere, servis ve takım
// oradan yankılanır, geçersiz argüman gerçek araçla aynı adlandırılmış hatayı
// döner. Kanıt metni deterministiktir: vaka aynı olguyu klasik adla zaten
// sahtelemişse (deploy_impact, get_topology, top_error_operations, açık
// problemler, exception grupları) o metin, yoksa aşağıdaki nötr fikstür.
// Fikstür sayıları setin ortak servis sağlığı sahtesiyle (son 1 saat) uyumludur;
// adlar nötrdür (checkout, orders, payments, inventory, takim-a).

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// evalLFStubFunc — bir döngü-önce aracının varsayılan sahtesi.
type evalLFStubFunc func(t *evalConvTurn, args json.RawMessage) (any, error)

// evalLFDefaultStubs — varsayılan sahtesi olan döngü-önce araçları.
var evalLFDefaultStubs = map[string]evalLFStubFunc{
	mcptools.LFTeamOverviewName:   evalLFStub(mcptools.LFTeamOverviewName, lfPlanTeamOverview, evalLFTeamEvidence),
	mcptools.LFTopErrorsName:      evalLFTopErrorsStub,
	mcptools.LFMetricChartName:    evalLFStub(mcptools.LFMetricChartName, lfPlanMetricChart, evalLFMetricEvidence),
	mcptools.LFCompareWindowsName: evalLFStub(mcptools.LFCompareWindowsName, lfPlanCompareWindows, evalLFCompareEvidence),
	mcptools.LFDependenciesName:   evalLFStub(mcptools.LFDependenciesName, lfPlanDependencies, evalLFDepsEvidence),
	// v0.10.2525 — service_health ve problems vakalarda guided paket METNİYLE
	// (niyet adı aracın adıyla aynı) sahteleniyordu: döngü aracı gerçek
	// lfResult gövdesi yerine çıplak JSON dizgisi dönüyordu. Metin artık
	// gövdenin kanıtıdır (evalConvStubHandler).
	mcptools.LFServiceHealthName: evalLFStub(mcptools.LFServiceHealthName, lfPlanServiceHealth, evalLFRouteEvidence),
	mcptools.LFProblemsName:      evalLFStub(mcptools.LFProblemsName, lfPlanProblems, evalLFRouteEvidence),
}

// evalLFRouteEvidence — gerçek yürütücünün konuşma kipindeki kanıtı: rotanın
// guided paketi niyet adıyla sahtelenir (evalGuidedStubBundle); aynı ad burada.
func evalLFRouteEvidence(t *evalConvTurn, c lfCall, args json.RawMessage) string {
	return evalLFReuse(t, args, string(c.Route.Intent))
}

// evalStubIsText — SAF: sahte bir JSON dizgisi mi (guided paket metni).
func evalStubIsText(raw json.RawMessage) bool {
	var s string
	return json.Unmarshal(raw, &s) == nil
}

// evalLFStub — gerçek yürütücünün (lfHandler) argüman çözümü ve planlayıcısı +
// sahte kanıt → lfResult.
func evalLFStub[A any](tool string, plan func(A) (lfCall, error), ev func(t *evalConvTurn, c lfCall, args json.RawMessage) string) evalLFStubFunc {
	return func(t *evalConvTurn, raw json.RawMessage) (any, error) {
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
		return evalLFStubResult(t, c, ev, raw), nil
	}
}

// evalLFStubResult — SAF: plan + kanıt → gerçek aracın gövdesi (lfRun'ın
// telemetri ve boş sonuç kuralları aynen).
func evalLFStubResult(t *evalConvTurn, c lfCall, ev func(*evalConvTurn, lfCall, json.RawMessage) string, raw json.RawMessage) lfResult {
	route := c.Route
	res := lfResult{Tool: c.Tool, View: c.View, Service: route.Service, Team: route.Team, Env: route.Env, WindowS: c.RangeS}
	if route.Service != "" && len(route.Family) == 0 {
		res.Telemetry = lfTelemetryPresent
		if !evalLFKnownService(t, route.Service) {
			res.Telemetry = lfTelemetryNone
		}
	}
	if res.Telemetry != lfTelemetryNone {
		res.Evidence = strings.TrimSpace(ev(t, c, raw))
	}
	if c.Tool == mcptools.LFTeamOverviewName && res.Team == "" {
		res.Team = evalLFOwnTeam(t)
	}
	if res.Evidence != "" {
		res.Sources = string(route.Intent) + " (değerlendirme sahtesi)"
	}
	switch {
	case res.Telemetry == lfTelemetryNone:
		res.Note = lfTelemetryNoneNote
	case res.Evidence == "":
		res.Note = lfEmptyEvidenceNote
	}
	if res.Telemetry == lfTelemetryNone || res.Evidence == "" {
		res.Returned = new(int)
	}
	return res
}

// evalLFDefaultStub — adın varsayılan sahtesi (yoksa nil).
func evalLFDefaultStub(name string) evalLFStubFunc { return evalLFDefaultStubs[name] }

// evalLFKnownService — vakanın servis kataloğunda mı (katalog yoksa setin nötr adları).
func evalLFKnownService(t *evalConvTurn, svc string) bool {
	cat := evalConvDefaultCatalog
	if t != nil && len(t.Catalog) > 0 {
		cat = t.Catalog
	}
	for _, n := range cat {
		if strings.EqualFold(n, strings.TrimSpace(svc)) {
			return true
		}
	}
	return false
}

// evalLFOwnTeam — çağıranın takımı: vakanın list_my_services sahtesindeki ad, yoksa takim-a.
func evalLFOwnTeam(t *evalConvTurn) string {
	if t != nil {
		var v struct {
			Team string `json:"team"`
		}
		if raw, ok := evalStubFor(t.Stubs["list_my_services"], nil); ok && json.Unmarshal(raw, &v) == nil && v.Team != "" {
			return v.Team
		}
	}
	return "takim-a"
}

// evalLFReuse — vakanın aynı olguyu taşıyan klasik sahtesinin metni (ilk bulunan).
func evalLFReuse(t *evalConvTurn, args json.RawMessage, names ...string) string {
	if t == nil {
		return ""
	}
	for _, n := range names {
		if raw, ok := evalStubFor(t.Stubs[n], args); ok {
			if s := strings.TrimSpace(evalStubText(raw)); s != "" {
				return s
			}
		}
	}
	return ""
}

// evalLFWindowTR — SAF: pencere (sn) → "son 1 saat".
func evalLFWindowTR(s int64) string {
	switch {
	case s >= 86400 && s%86400 == 0:
		return fmt.Sprintf("son %d gün", s/86400)
	case s >= 3600 && s%3600 == 0:
		return fmt.Sprintf("son %d saat", s/3600)
	}
	return fmt.Sprintf("son %d dakika", s/60)
}

// ── Nötr fikstür (setin ortak servis sağlığı sahtesiyle uyumlu) ─────────

type evalLFRED struct{ RPS, ErrPct, P95, P99 float64 }

// evalLFNow / evalLFBefore — servis başına şimdiki ve önceki pencere RED'i.
var (
	evalLFNow = map[string]evalLFRED{
		"checkout":  {42.5, 0.8, 310, 540},
		"orders":    {18.2, 0.3, 220, 410},
		"payments":  {11.4, 2.6, 870, 1430},
		"inventory": {27.9, 0.1, 95, 180},
	}
	evalLFBefore = map[string]evalLFRED{
		"checkout":  {41.8, 0.7, 300, 525},
		"orders":    {18.0, 0.3, 215, 405},
		"payments":  {11.8, 0.9, 610, 980},
		"inventory": {27.5, 0.1, 94, 178},
	}
	// evalLFServiceOrder — hata SAYISINA göre sıra (rps × oran).
	evalLFServiceOrder = []string{"checkout", "payments", "orders", "inventory"}
	evalLFTopOps       = map[string]string{
		"checkout":  "POST /cart/submit hata %2,9 (hataların %71'i), GET /cart hata %0,3",
		"orders":    "POST /api/orders hata %0,6 (hataların %77'si), GET /api/orders/list hata %0,1",
		"payments":  "POST /payments/authorize hata %3,8 (hataların %84'ü), GET /payments/{id} hata %0,7",
		"inventory": "PUT /stock/reserve hata %0,2 (hataların %90'ı), GET /stock/{sku} hata %0,02",
	}
	evalLFExceptions = map[string]string{
		"checkout":  "UpstreamTimeout (214), BadGateway (38)",
		"orders":    "OptimisticLockException (47), ValidationException (12)",
		"payments":  "GatewayTimeoutException (612), SocketTimeoutException (88)",
		"inventory": "ReservationConflict (31)",
	}
	evalLFTopology = map[string]string{
		"checkout":  "checkout: çağırdıkları payments, inventory; çağıranı yok.",
		"orders":    "orders: çağırdıkları inventory; çağıranı yok.",
		"payments":  "payments: çağırdıkları payments-db (veritabanı), psp.example.net (dış); çağıranı checkout.",
		"inventory": "inventory: çağırdıkları inventory-db (veritabanı); çağıranları checkout, orders.",
	}
)

func evalLFNum(v float64) string {
	s := strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0")
	return strings.ReplaceAll(s, ".", ",")
}

func evalLFErrCount(svc string, rangeS int64) int {
	r := evalLFNow[svc]
	return int(r.RPS * r.ErrPct / 100 * float64(rangeS))
}

func evalLFFleetErrors(scope string, rangeS int64) string {
	parts := make([]string, 0, len(evalLFServiceOrder))
	for _, s := range evalLFServiceOrder {
		parts = append(parts, fmt.Sprintf("%s %d hata (oran %%%s)", s, evalLFErrCount(s, rangeS), evalLFNum(evalLFNow[s].ErrPct)))
	}
	return fmt.Sprintf("En çok hata veren servisler%s (%s, hata sayısına göre): %s.", scope, evalLFWindowTR(rangeS), strings.Join(parts, "; "))
}

func evalLFTeamEvidence(t *evalConvTurn, c lfCall, args json.RawMessage) string {
	team := c.Route.Team
	if team == "" {
		team = evalLFOwnTeam(t)
	}
	if team != evalLFOwnTeam(t) {
		return "" // fikstürde yalnız çağıranın takımı var
	}
	w := evalLFWindowTR(c.RangeS)
	switch c.View {
	case "problems":
		if s := evalLFReuse(t, args, "problems", "open_problems", "list_problems"); s != "" {
			return s
		}
		return "payments: 1 açık problem — gecikme artışı (p95 870 ms, eşik 500 ms), 25 dakikadır açık."
	case "exceptions":
		parts := make([]string, 0, len(evalLFServiceOrder))
		for _, s := range []string{"payments", "checkout", "orders", "inventory"} {
			parts = append(parts, s+": "+evalLFExceptions[s])
		}
		return fmt.Sprintf("%s exception grupları (%s): %s.", team, w, strings.Join(parts, "; "))
	case "top_errors":
		return evalLFFleetErrors(" — "+team, c.RangeS)
	}
	parts := make([]string, 0, len(evalLFServiceOrder))
	for _, s := range []string{"payments", "checkout", "orders", "inventory"} {
		r, open := evalLFNow[s], 0
		if s == "payments" {
			open = 1
		}
		parts = append(parts, fmt.Sprintf("%s istek hızı %s/s, hata oranı %%%s, p95 %s ms, açık problem %d", s, evalLFNum(r.RPS), evalLFNum(r.ErrPct), evalLFNum(r.P95), open))
	}
	return fmt.Sprintf("%s takımının servisleri (%s): %s.", team, w, strings.Join(parts, "; "))
}

func evalLFTopErrorsEvidence(t *evalConvTurn, c lfCall, args json.RawMessage) string {
	svc := strings.ToLower(c.Route.Service)
	w := evalLFWindowTR(c.RangeS)
	switch c.View {
	case "operations":
		if s := evalLFReuse(t, args, "top_error_operations"); s != "" {
			return s
		}
		return fmt.Sprintf("%s en çok hata veren operasyonlar (%s): %s.", svc, w, evalLFTopOps[svc])
	case "exceptions":
		if s := evalLFReuse(t, args, "service_exceptions", "list_exception_groups"); s != "" {
			return s
		}
		return fmt.Sprintf("%s exception grupları (%s): %s.", svc, w, evalLFExceptions[svc])
	case lfExcDetailView:
		if s := evalLFReuse(t, args, "get_exception_samples"); s != "" {
			return s
		}
		if i := excMatchGroup(evalLFExcGroups(svc), c.Exception); i >= 0 {
			return renderExceptionDetailTR(evalLFExcDetail(svc, evalLFExcGroups(svc)[i]), c.RangeS)
		}
		return ""
	case lfErrSearchView:
		return evalLFErrSearchEvidence(svc, c)
	case dbUsersView, logPatternsViewName:
		return "" // nötr fikstür yok; vaka kendi sahtesini taşır
	}
	return evalLFFleetErrors("", c.RangeS)
}

// evalLFErrMessages — servis başına nötr span hata mesajı fikstürü (contains).
var evalLFErrMessages = map[string][]chstore.ErrorMessageGroup{
	"checkout": {
		{Span: "POST /cart/submit", Kind: "server", Message: "upstream timeout after 3000 ms", Count: 180, SampleTraceID: "6d1f0a9e3b2c4d5e8f7a6b5c4d3e2f11"},
		{Span: "payments/authorize", Kind: "client", Peer: "payments", Message: "context deadline exceeded (timeout)", Count: 34},
	},
	"payments": {
		{Span: "POST /payments/authorize", Kind: "server", Message: "psp gateway timeout", Count: 510, SampleTraceID: "6d1f0a9e3b2c4d5e8f7a6b5c4d3e2f12"},
		{Span: "psp.example.net POST", Kind: "client", Peer: "psp.example.net", Message: "read timeout after 10000 ms", Count: 88},
	},
	"orders":    {{Span: "POST /api/orders", Kind: "server", Message: "optimistic lock conflict on order row", Count: 47}},
	"inventory": {{Span: "PUT /stock/reserve", Kind: "server", Message: "reservation conflict: sku locked", Count: 31}},
}

// evalLFErrSearchEvidence — SAF: contains sahtesi; gerçek yürütücünün AYNI
// render'ı (eşleşme yoksa aynı "aranıp bulunamadı" metni). Mutlak saat yok.
func evalLFErrSearchEvidence(svc string, c lfCall) string {
	services, scope := []string{svc}, svc
	if svc == "" {
		services, scope = evalLFServiceOrder, "filo"
	}
	q := strings.ToLower(c.Contains)
	res := chstore.ErrorMessageResult{}
	for _, sv := range services {
		for _, g := range evalLFErrMessages[sv] {
			if strings.Contains(strings.ToLower(g.Message), q) {
				g.Service = sv
				res.Groups = append(res.Groups, g)
				res.Total += g.Count
				res.GroupCount++
			}
		}
	}
	errSearchGroupsSorted(res.Groups)
	v := errSearchView{Text: c.Contains, Scope: scope, Res: res, WindowS: c.RangeS}
	lim := int64(chstore.ErrorSearchScopedMax.Seconds())
	if svc == "" {
		lim = int64(chstore.ErrorSearchFleetMax.Seconds())
	}
	if c.RangeS > lim {
		v.ClampedToS = lim
	}
	if svc != "" && res.Total > 0 {
		if n := evalLFErrCount(svc, c.RangeS); n > 0 && uint64(n) >= res.Total {
			v.ServiceErrors = uint64(n)
		}
	}
	return renderErrorSearchTR(v)
}

// evalLFTopErrorsStub — top_errors varsayılan sahtesi. exception=<ad> fikstürde
// yoksa gerçek yürütücünün AYNI adlandırılmış hatası (yakın adlarla) döner.
func evalLFTopErrorsStub(t *evalConvTurn, raw json.RawMessage) (any, error) {
	var a mcptools.LFTopErrorsArgs
	if len(strings.TrimSpace(string(raw))) > 0 && json.Unmarshal(raw, &a) == nil && strings.TrimSpace(a.Exception) != "" {
		svc := strings.ToLower(strings.TrimSpace(a.Service))
		if gs := evalLFExcGroups(svc); len(gs) > 0 && excMatchGroup(gs, a.Exception) < 0 && evalLFReuse(t, raw, "get_exception_samples") == "" {
			if _, err := lfPlanTopErrors(a); err != nil {
				return nil, err
			}
			return nil, lfBadArgs(fmt.Sprintf("exception=%q %s servisinde bu pencerede yok", a.Exception, svc),
				"yakın adlar: "+strings.Join(excCloseNames(gs, a.Exception, excDetailCloseNames), ", ")+
					" — adı breakdown=exceptions çıktısından aynen kopyala ya da range_s'i genişlet")
		}
	}
	return evalLFStub(mcptools.LFTopErrorsName, lfPlanTopErrors, evalLFTopErrorsEvidence)(t, raw)
}

// evalLFExcGroups — SAF: servisin fikstür exception grupları (evalLFExceptions
// metninden: "Ad (sayı), Ad (sayı)"), sayıya göre azalan.
func evalLFExcGroups(svc string) []chstore.ExceptionRow {
	var out []chstore.ExceptionRow
	for _, part := range strings.Split(evalLFExceptions[svc], ", ") {
		name, rest, ok := strings.Cut(part, " (")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSuffix(rest, ")"), 10, 64)
		if err != nil {
			continue
		}
		out = append(out, chstore.ExceptionRow{Type: name, Service: svc, Count: n})
	}
	return out
}

// evalLFExcDetail — SAF: fikstür grubunun detayı (nötr operasyon, pod, stack;
// mutlak saat yok — sahte deterministik kalır).
func evalLFExcDetail(svc string, g chstore.ExceptionRow) excDetail {
	gs := evalLFExcGroups(svc)
	d := excDetail{Service: svc, Type: g.Type, Count: g.Count, Prev: g.Count / 4, PrevKnown: true,
		Message: g.Type + ": downstream call did not complete within 5000 ms"}
	for _, e := range gs {
		d.ServiceTotal += e.Count
	}
	op := strings.SplitN(evalLFTopOps[svc], " hata", 2)[0]
	top := g.Count * 4 / 5
	d.Ops = []excNamedCount{{op, top}, {"GET /health/deep", g.Count - top}}
	d.Pods = []excNamedCount{{svc + "-7f9c4-2", g.Count - g.Count/2}, {svc + "-7f9c4-0", g.Count / 2}}
	d.Frames = []string{
		"com.example." + svc + ".client.DownstreamClient.call(DownstreamClient.java:88)",
		"com.example." + svc + ".service.RequestService.handle(RequestService.java:142)",
		"com.example." + svc + ".api.RequestController.post(RequestController.java:57)",
	}
	d.Traces = []string{"6d1f0a9e3b2c4d5e8f7a6b5c4d3e2f10"}
	return d
}

// evalLFMetricFixed — HTTP dışı aileler: şimdi, önce, birim (servisten bağımsız).
var evalLFMetricFixed = map[string][3]string{
	"jvm_heap":  {"1,42", "1,38", " GiB"},
	"jvm_gc":    {"38", "35", " ms/dk GC duraklaması"},
	"cpu":       {"0,62", "0,58", " çekirdek"},
	"memory":    {"1,9", "1,9", " GiB"},
	"threads":   {"212", "208", " iş parçacığı"},
	"db_pool":   {"14", "9", " aktif bağlantı (havuz 20)"},
	"kafka_lag": {"1240", "310", " mesaj gecikmesi"},
}

func evalLFMetricEvidence(_ *evalConvTurn, c lfCall, _ json.RawMessage) string {
	svc := strings.ToLower(c.Route.Service)
	w := evalLFWindowTR(c.RangeS)
	if c.View == "promql" {
		return fmt.Sprintf("PromQL sonucu (%s): şimdi 0,42, önce 0,40, fark +0,02.", w)
	}
	label := c.View
	if svc != "" {
		label = svc + " · " + c.View
	}
	var now, before, unit string
	if f, ok := evalLFMetricFixed[c.View]; ok {
		now, before, unit = f[0], f[1], f[2]
	} else {
		ref := svc
		if _, ok := evalLFNow[ref]; !ok {
			ref = "checkout"
		}
		n, b := evalLFNow[ref], evalLFBefore[ref]
		switch c.View {
		case mcErrorRate:
			now, before, unit = "%"+evalLFNum(n.ErrPct), "%"+evalLFNum(b.ErrPct), " hatalı span payı"
		case "http_5xx":
			now, before, unit = "%"+evalLFNum(n.ErrPct), "%"+evalLFNum(b.ErrPct), " 5xx oranı"
		case "http_rps":
			now, before, unit = evalLFNum(n.RPS), evalLFNum(b.RPS), " istek/s"
		case "http_p99":
			now, before, unit = evalLFNum(n.P99), evalLFNum(b.P99), " ms"
		default: // http_p95
			now, before, unit = evalLFNum(n.P95), evalLFNum(b.P95), " ms"
		}
	}
	out := fmt.Sprintf("%s (%s): şimdi %s%s, önce %s%s.", label, w, now, unit, before, unit)
	if c.Route.ChartGroupBy == "pod" && svc != "" {
		out += fmt.Sprintf(" Kırılım pod: en yüksek %s-7f9c4-2, en düşük %s-7f9c4-0.", svc, svc)
	}
	return out
}

func evalLFCompareEvidence(t *evalConvTurn, c lfCall, args json.RawMessage) string {
	svc := strings.ToLower(c.Route.Service)
	if c.View == "deploy" {
		if s := evalLFReuse(t, args, "deploy_impact"); s != "" {
			return s
		}
		return "Pencerede deploy kaydı yok."
	}
	n, b := evalLFNow[svc], evalLFBefore[svc]
	label := map[string]string{"previous": "hemen önceki pencere", "yesterday": "dün aynı saatler", "last_week": "geçen hafta aynı saatler"}[c.View]
	return fmt.Sprintf("%s, %s — %s ile kıyas: istek hızı %s/s (önce %s/s), hata oranı %%%s (önce %%%s), p95 %s ms (önce %s ms), p99 %s ms (önce %s ms).",
		svc, evalLFWindowTR(c.RangeS), label, evalLFNum(n.RPS), evalLFNum(b.RPS), evalLFNum(n.ErrPct), evalLFNum(b.ErrPct),
		evalLFNum(n.P95), evalLFNum(b.P95), evalLFNum(n.P99), evalLFNum(b.P99))
}

func evalLFDepsEvidence(t *evalConvTurn, c lfCall, args json.RawMessage) string {
	svc := strings.ToLower(c.Route.Service)
	w := evalLFWindowTR(c.RangeS)
	switch c.View {
	case "outbound":
		target := c.Route.OutboundPeer
		if target == "" {
			target = c.ProbePath
		}
		return fmt.Sprintf("%s → %s (%s): 1380 çağrı, hata %%1,2, p95 640 ms.", svc, target, w)
	case "fanout":
		return fmt.Sprintf("%s → %s → %s (%s): %s→%s 2150 çağrı, %s→%s 1940 çağrı; zincirin p95'i 520 ms.",
			svc, c.PairTarget, c.FanoutTarget, w, svc, c.PairTarget, c.PairTarget, c.FanoutTarget)
	case "call_period":
		if c.PairTarget == "" {
			return fmt.Sprintf("%s çağrı periyotları (%s): payments dakikada 36, inventory dakikada 58 çağrı.", svc, w)
		}
		return fmt.Sprintf("%s → %s (%s): dakikada ortalama 36 çağrı, en uzun boşluk 9 sn.", svc, c.PairTarget, w)
	case "trace_topology":
		return fmt.Sprintf("%s örnek trace 6d1f0a9e3b2c4d5e8f7a6b5c4d3e2f10: %s → payments → payments-db, 7 span, 412 ms.", svc, svc)
	}
	if s := evalLFReuse(t, args, "get_topology"); s != "" {
		return s
	}
	return evalLFTopology[svc]
}
