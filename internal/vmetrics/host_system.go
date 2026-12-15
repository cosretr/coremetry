package vmetrics

// host_system.go — Windows ajanı Faz 1, VM yarısı (operatör kararı
// 2026-12-15, seçenek 2). Prod'da ağ geçidi Collector METRİKLERİ
// VictoriaMetrics'e yazar; c3e9cf1e5'in /hosts ve host entity okumaları
// (system.cpu.utilization, system.memory.usage, system.memory.utilization)
// yalnız ClickHouse metric_points'e bakıyordu → yalnız hostmetrics basan
// Windows sunucusu VM kurulumunda hiç görünmüyordu.
//
// AD: metrik adı bu dosyada ÇÖZÜLMEZ — seam (QueryMetric / MetricExists /
// labelNames) zaten OTel adının tüm yazımlarını (noktalı, alt çizgili,
// birim ekli `_ratio` / `_bytes`) aday listesiyle sorgular (names.go).
//
// ETİKET: VM'de host kimliğinin ve durum özniteliğinin hangi etiket adında
// yaşadığı kurulumdan kuruluma değişir (OTLP alımı alt çizgili ya da
// noktalı; prometheusremotewrite'ta kaynak öznitelikleri yalnız target_info'da).
// ResolveHostSysLabels metriğin CANLI etiket kümesinden aday seçer:
//   host  : host_name → host.name → instance
//   durum : state → cpu_mode / system_memory_state (noktalı ikizleriyle)
// Noktalı ad (`host.name`) görülürse SORGULANAMAZ (MetricsQL süzgeci ve
// by() promLabel'dan geçer) — sessizce alt çizgiliye çevrilmez, not düşülür.
// Host etiketi hiç yoksa (kimlik yalnız target_info'da) metrikle target_info
// arasında job/instance birleştirmesi YAPILMAZ: depoda bu kalıp yok; tahmin
// yerine "desteklenmiyor" notu döner.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/promapi"
)

// HostLabelCandidates — host kimliği etiketi, deneme sırasıyla.
var HostLabelCandidates = []string{"host_name", "host.name", "instance"}

// hostStateCandidates — metriğin durum özniteliği adayları (semconv geçişi:
// state → cpu.mode / system.memory.state), alt çizgili hâl önce.
func hostStateCandidates(metric string) []string {
	if metric == chstore.HostSysCPUUtil {
		return []string{"state", "cpu_mode", "cpu.mode"}
	}
	return []string{"state", "system_memory_state", "system.memory.state"}
}

// HostSysMemStates — toplam belleğe giren durumlar (CH yolu ile aynı küme).
var HostSysMemStates = []string{"used", "free", "buffered", "cached"}

// HostSysLabels — bir host metriğinin VM'deki etiket çözümü.
type HostSysLabels struct {
	Metric string `json:"metric"`
	Host   string `json:"host,omitempty"`
	State  string `json:"state,omitempty"`
	Note   string `json:"note,omitempty"`
}

// OK — metrik sorgulanabilir (host ve durum etiketi çözüldü).
func (l HostSysLabels) OK() bool { return l.Host != "" && l.State != "" }

// ResolveHostSysLabels — SAF: metriğin görülen etiket adlarından host ve
// durum etiketi. Tablo testli.
func ResolveHostSysLabels(metric string, present []string) HostSysLabels {
	set := make(map[string]bool, len(present))
	for _, p := range present {
		set[p] = true
	}
	out := HostSysLabels{Metric: metric}
	var notes []string
	// pick — ilk görülen aday; noktalı aday görülürse "" + not (ondan
	// sonraki adaylara düşülmez: instance'a düşmek başka bir kimlik olurdu).
	pick := func(cands []string, what, missing string) string {
		for _, c := range cands {
			if !set[c] {
				continue
			}
			if strings.Contains(c, ".") {
				notes = append(notes, fmt.Sprintf("%s etiketi noktalı (%s) — MetricsQL'de sorgulanamıyor; "+
					"VM OTLP alımında Prometheus adlandırması (alt çizgi) gerekir", what, c))
				return ""
			}
			return c
		}
		notes = append(notes, missing)
		return ""
	}
	out.Host = pick(HostLabelCandidates, "host", "host etiketi yok (host_name / host.name / instance); "+
		"kimlik yalnız target_info'daysa metrik ↔ target_info birleştirmesi desteklenmiyor")
	if out.Host == "instance" {
		notes = append(notes, "host kimliği instance etiketinden (host_name yok)")
	}
	out.State = pick(hostStateCandidates(metric), "durum", "durum etiketi yok (state / cpu_mode / system_memory_state)")
	out.Note = strings.Join(notes, "; ")
	return out
}

// hostEq — host süzgeci (boş host = süzgeç yok).
func hostEq(l HostSysLabels, host string) []chstore.FilterExpr {
	if host == "" {
		return nil
	}
	return []chstore.FilterExpr{{Key: l.Host, Op: "=", Values: []string{host}}}
}

// HostSysCPUFilter — SAF: host başına ortalama idle (CPU'lar üzerinde):
// avg by (<host>) ({system.cpu.utilization…, <state>="idle"}). host ""
// değilse tek host. groupBy=false → tek seri (çekmece trendi).
func HostSysCPUFilter(l HostSysLabels, host string, groupBy bool, from, to time.Time, step, maxPoints int) chstore.MetricQueryFilter {
	f := chstore.MetricQueryFilter{
		Name: chstore.HostSysCPUUtil, Aggregation: "avg", PlainSeries: true,
		Filters: append([]chstore.FilterExpr{{Key: l.State, Op: "=", Values: []string{"idle"}}}, hostEq(l, host)...),
		From:    from, To: to, StepSeconds: step, MaxDataPoints: maxPoints,
	}
	if groupBy {
		f.GroupBy = []string{l.Host}
	}
	return f
}

// HostSysMemFilter — SAF: system.memory.usage son değeri, (host, durum)
// başına; durumlar HostSysMemStates. usedOnly → yalnız used (trend).
func HostSysMemFilter(l HostSysLabels, host string, usedOnly bool, from, to time.Time, step, maxPoints int) chstore.MetricQueryFilter {
	states := HostSysMemStates
	gb := []string{l.Host, l.State}
	if usedOnly {
		states, gb = []string{"used"}, nil
	}
	return chstore.MetricQueryFilter{
		Name: chstore.HostSysMemUse, Aggregation: "last", PlainSeries: true, GroupBy: gb,
		Filters: append([]chstore.FilterExpr{{Key: l.State, Op: "IN", Values: states}}, hostEq(l, host)...),
		From:    from, To: to, StepSeconds: step, MaxDataPoints: maxPoints,
	}
}

// HostSysUtilFilter — SAF: system.memory.utilization{state=used}, host başına.
func HostSysUtilFilter(l HostSysLabels, from, to time.Time, step, maxPoints int) chstore.MetricQueryFilter {
	return chstore.MetricQueryFilter{
		Name: chstore.HostSysMemUtil, Aggregation: "last", PlainSeries: true, GroupBy: []string{l.Host},
		Filters: []chstore.FilterExpr{{Key: l.State, Op: "=", Values: []string{"used"}}},
		From:    from, To: to, StepSeconds: step, MaxDataPoints: maxPoints,
	}
}

// ── entity.SystemHostReader (host entity'sinin metrik kolu) ─────────────

// SystemHostsPrimary — system.* ailesinin okuma kaynağı VM mi. Kural
// metricsrc.Decide'ınki: system.* = FamilyOTelInfra → VM yapılandırılmışsa
// VM (metricsrc'nin testleri vmetrics'i içe aktardığı için burada çağrılamaz;
// eşitlik metricsrc/hosts_system_test.go'da pinli). entity syncer bu doğruysa
// ClickHouse okuyucusu yerine bu servisi kullanır; iki kaynak BİRLEŞTİRİLMEZ.
func (s *Service) SystemHostsPrimary() bool { return s.Configured() }

// systemHostLabels — system.memory.usage'ın etiket çözümü (since..until).
func (s *Service) systemHostLabels(ctx context.Context, cfg Settings, since, until time.Time) (HostSysLabels, error) {
	keys, _, err := s.labelNamesBetween(ctx, cfg, chstore.HostSysMemUse, "", since, until)
	if err != nil {
		return HostSysLabels{}, err
	}
	l := ResolveHostSysLabels(chstore.HostSysMemUse, keys)
	if len(keys) == 0 {
		l.Note = ""
	}
	return l, nil
}

// EntitySystemHostQueries — SAF: pencerede system.memory.usage basan
// (host, servis) çiftlerinin ilk / son görülme zamanı (MetricsQL
// tfirst_over_time / tlast_over_time, topk ile seri tavanı).
func EntitySystemHostQueries(l HostSysLabels, svcLabel string, window time.Duration, maxSeries int) (firstQ, lastQ string) {
	sel := nameMatcher(discoveryNameCandidates(chstore.HostSysMemUse))
	vec := "{" + sel + ", " + l.Host + `!=""}[` + strconv.Itoa(int(window/time.Second)) + "s]"
	by := l.Host + ", " + svcLabel
	firstQ = fmt.Sprintf("topk(%d, min by (%s) (tfirst_over_time(%s)))", maxSeries, by, vec)
	lastQ = fmt.Sprintf("topk(%d, max by (%s) (tlast_over_time(%s)))", maxSeries, by, vec)
	return firstQ, lastQ
}

// entitySystemHostsMax — EntitySystemHosts seri tavanı (CH yolunun LIMIT'i).
const entitySystemHostsMax = 20_000

// EntitySystemHosts — entity.SystemHostReader, VM yarısı.
func (s *Service) EntitySystemHosts(ctx context.Context, since, until time.Time) ([]entity.SystemHostRow, error) {
	cfg, err := s.ready()
	if err != nil {
		return nil, err
	}
	l, err := s.systemHostLabels(ctx, cfg, since, until)
	if err != nil {
		return nil, fmt.Errorf("vm system hosts etiketleri: %w", err)
	}
	if !l.OK() {
		if l.Note != "" {
			return nil, fmt.Errorf("vm system hosts: %s", l.Note)
		}
		return nil, nil // metrik yok
	}
	svc := cfg.LabelMap.Normalized().Get(RoleService)
	if svc == "" || !ValidLabelName(svc) {
		svc = serviceLabel()
	}
	firstQ, lastQ := EntitySystemHostQueries(l, svc, until.Sub(since), entitySystemHostsMax)
	firsts, err := s.vectorSamples(ctx, cfg, firstQ, until)
	if err != nil {
		return nil, fmt.Errorf("vm system hosts: %w", err)
	}
	lasts, err := s.vectorSamples(ctx, cfg, lastQ, until)
	if err != nil {
		return nil, fmt.Errorf("vm system hosts: %w", err)
	}
	return MergeSystemHostSamples(l.Host, svc, firsts, lasts), nil
}

// hostSample — anlık vektörün bir serisi: etiketler + değer.
type hostSample struct {
	Labels map[string]string
	Value  float64
}

// MergeSystemHostSamples — SAF: ilk / son görülme vektörleri → satırlar
// (değer = unix saniye). Yalnız son görülmesi olan çift de satır olur.
func MergeSystemHostSamples(hostLabel, svcLabel string, firsts, lasts []hostSample) []entity.SystemHostRow {
	type key struct{ h, s string }
	first := map[key]float64{}
	for _, f := range firsts {
		first[key{f.Labels[hostLabel], f.Labels[svcLabel]}] = f.Value
	}
	out := make([]entity.SystemHostRow, 0, len(lasts))
	for _, x := range lasts {
		k := key{x.Labels[hostLabel], x.Labels[svcLabel]}
		if k.h == "" {
			continue
		}
		r := entity.SystemHostRow{Name: k.h, Service: k.s, Last: unixSec(x.Value)}
		r.First = r.Last
		if v, ok := first[k]; ok {
			r.First = unixSec(v)
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Service < out[j].Service
	})
	return out
}

func unixSec(v float64) time.Time { return time.Unix(0, int64(v*1e9)).UTC() }

// SystemHostProofQueries — SAF: terfi kanıtı. first / last anlık
// (since..now penceresi), hours = saatlik adımlı aralık sorgusunda dolu
// adım sayısı (CH yolunun uniqExactIf(toStartOfHour) karşılığı). Ad
// listesi regex alternation; çağıran entity.MaxHostProofNames ile sınırlar.
// Servis süzgeci YOK: hostmetrics'te servis çoğunlukla boş, VM'de ORDER BY
// öneki kavramı yok — host adı yeterince dar.
func SystemHostProofQueries(l HostSysLabels, names []string, window time.Duration) (firstQ, lastQ, hoursQ string) {
	sel := "{" + nameMatcher(discoveryNameCandidates(chstore.HostSysMemUse)) + ", " +
		l.Host + "=~" + quotePromString(regexAlternation(names)) + "}"
	w := strconv.Itoa(int(window/time.Second)) + "s"
	firstQ = "min by (" + l.Host + ") (tfirst_over_time(" + sel + "[" + w + "]))"
	lastQ = "max by (" + l.Host + ") (tlast_over_time(" + sel + "[" + w + "]))"
	hoursQ = "max by (" + l.Host + ") (count_over_time(" + sel + "[1h]))"
	return firstQ, lastQ, hoursQ
}

// EntitySystemHostProof — entity.SystemHostReader, VM yarısı.
func (s *Service) EntitySystemHostProof(ctx context.Context, keys []entity.HostKey, since, hoursFrom time.Time) ([]entity.HostProof, error) {
	cfg, err := s.ready()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var names []string
	for _, k := range keys {
		if k.Name != "" && !seen[k.Name] && len(names) < entity.MaxHostProofNames {
			seen[k.Name] = true
			names = append(names, k.Name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	now := time.Now()
	l, err := s.systemHostLabels(ctx, cfg, since, now)
	if err != nil || !l.OK() {
		return nil, err
	}
	sort.Strings(names)
	firstQ, lastQ, hoursQ := SystemHostProofQueries(l, names, now.Sub(since))
	firsts, err := s.vectorSamples(ctx, cfg, firstQ, now)
	if err != nil {
		return nil, fmt.Errorf("vm system host proof: %w", err)
	}
	lasts, err := s.vectorSamples(ctx, cfg, lastQ, now)
	if err != nil {
		return nil, fmt.Errorf("vm system host proof: %w", err)
	}
	// Adım sonu damgalı: hoursFrom+1h → ilk adım [hoursFrom, hoursFrom+1h].
	data, _, err := promapi.QueryData(ctx, s.request("/api/v1/query_range", url.Values{
		"query": {hoursQ}, "start": {promTime(hoursFrom.Add(time.Hour))}, "end": {promTime(now)}, "step": {"3600"},
	}, cfg))
	if err != nil {
		return nil, fmt.Errorf("vm system host proof: %w", err)
	}
	hours, err := decodeHourCounts(l.Host, data)
	if err != nil {
		return nil, err
	}
	first := map[string]float64{}
	for _, f := range firsts {
		first[f.Labels[l.Host]] = f.Value
	}
	var out []entity.HostProof
	for _, x := range lasts {
		h := x.Labels[l.Host]
		if h == "" {
			continue
		}
		p := entity.HostProof{Name: h, LastSeen: unixSec(x.Value), Hours: hours[h]}
		p.FirstSeen = p.LastSeen
		if v, ok := first[h]; ok {
			p.FirstSeen = unixSec(v)
		}
		out = append(out, p)
	}
	return out, nil
}

// decodeHourCounts — SAF: matrix → host başına değeri > 0 olan adım sayısı.
func decodeHourCounts(hostLabel string, data json.RawMessage) (map[string]int, error) {
	out := map[string]int{}
	if len(data) == 0 {
		return out, nil
	}
	var d struct {
		Result []promapi.Series `json:"result"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("vm system host proof decode: %w", err)
	}
	for _, ser := range d.Result {
		h := ser.Metric[hostLabel]
		for _, raw := range ser.Values {
			if _, v, ok := promapi.Sample(raw); ok && v > 0 {
				out[h]++
			}
		}
	}
	return out, nil
}

// vectorSamples — anlık sorgu → etiket + değer.
func (s *Service) vectorSamples(ctx context.Context, cfg Settings, q string, at time.Time) ([]hostSample, error) {
	data, _, err := promapi.QueryData(ctx, s.request("/api/v1/query", url.Values{"query": {q}, "time": {promTime(at)}}, cfg))
	if err != nil {
		return nil, err
	}
	return decodeVectorSamples(data)
}

// decodeVectorSamples — SAF: vector `data` → etiket + değer.
func decodeVectorSamples(data json.RawMessage) ([]hostSample, error) {
	if len(data) == 0 {
		return nil, nil
	}
	var d struct {
		Result []promapi.Series `json:"result"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("vm vector decode: %w", err)
	}
	out := make([]hostSample, 0, len(d.Result))
	for _, r := range d.Result {
		if _, v, ok := promapi.Sample(r.Value); ok {
			out = append(out, hostSample{Labels: r.Metric, Value: v})
		}
	}
	return out, nil
}
