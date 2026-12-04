package chstore

// trace_groups.go — v0.10.2549 (operatör önerisi ve onayı 2026-12-04): dev
// trace'te bütün trace için SUNUCU TARAFI gruplu şelale ("×N grupla"nın tam
// trace hali). Tarayıcıdaki ×N gruplama yalnız yüklenmiş dilim (5.000 span)
// üzerinde sayıyordu; kısmi trace'te sayılar yanıltıcıydı.
//
// Grup = aynı ebeveyn GRUBUNUN altında aynı (servis, span adı). Grup kimliği
// kökten itibaren (servis, ad) yolu. Genişletme tembel: bir grubun çocuk
// grupları istenince hesaplanır.
//
// YÖNTEM — yol tabanlı KESİN okuma (seçenek i). Yol P = [g1 … gk] için
// grubun span kümesi iç içe dar okumalarla bulunur:
//
//	set(1) = span_id | parent_id = ''        ve (servis, ad) = g1
//	set(j) = span_id | parent_id ∈ set(j−1)  ve (servis, ad) = gj
//
// ve çocuk grupları `parent_id GLOBAL IN set(k)` ile gruplanır: derinlik k
// için k+2 dar tarama (k küme + gruplama + "çocuğu var mı" kümesi). Ölçüm
// (1 M span'lik sentetik trace, rapor): her tarama ~10–40 ms; kesinlik
// bedava değil ama ucuz. Seçenek (ii) — tek geçişte ebeveyn-adı → çocuk-adı
// kenarları — aynı ad farklı ataların altında tekrar edince sayıları
// birleştirir (yaklaşık); operatör "×91" sayısına güveniyor, kesin olan seçildi.
//
// Sayım mantığı adım özetiyle ORTAK: traceStepAggCols + scanTraceStep
// (trace_nav.go). Aynı (servis, ad) için ağacın bütün düğümlerinin toplamı =
// adım özetinin satırı (yetim span'ler — ebeveyni trace'te olmayanlar —
// ağaçta görünmez; trace tam ise eşit, sentetik ölçümle doğrulandı).
//
// Tavanlar: düzey başına traceGroupsMax (200) grup + toplam grup sayısı
// ("+N grup daha"); GROUP BY hash tablosu traceStepsGroupCap'te kesilir
// (group_by_overflow_mode='any', `groupsCapped` söyler); yol derinliği
// TraceGroupsMaxDepth (16) — daha derini 400 ile reddedilir.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cilcenk/coremetry/internal/servertiming"
)

const (
	// traceGroupsMax — düzey başına gösterilen grup (toplam süreye göre azalan).
	traceGroupsMax = 200
	// TraceGroupsMaxDepth — yol uzunluğu tavanı (iç içe dar tarama sayısı).
	TraceGroupsMaxDepth = 16
	// TraceTimingGroups — Server-Timing adı.
	TraceTimingGroups = "groups"
)

// TraceGroupKey — yolun bir halkası.
type TraceGroupKey struct {
	Service string `json:"service"`
	Name    string `json:"name"`
	// Orphan — v0.10.2553: yalnız yolun İLK halkasında; "yetimler" dalı
	// (ebeveyni trace'te olmayan span'ler). Servis / ad boş.
	Orphan bool `json:"orphan,omitempty"`
}

// TraceGroup — bir grup: adım özetinin satırı + çubuk aralığı + genişletilebilirlik.
type TraceGroup struct {
	TraceStep
	FirstNs     int64 `json:"firstNs"`     // grubun ilk span başlangıcı
	LastEndNs   int64 `json:"lastEndNs"`   // grubun son span bitişi
	HasChildren bool  `json:"hasChildren"` // en az bir span'in çocuğu var
	// Orphan — v0.10.2553: kök düzeyin "yetimler" düğümü (servis / ad boş).
	Orphan bool `json:"orphan,omitempty"`
}

// TraceGroups — /api/traces/{id}/groups gövdesi.
type TraceGroups struct {
	Path         []TraceGroupKey `json:"path"`
	Groups       []TraceGroup    `json:"groups"`
	Total        uint64          `json:"total"`        // bu düzeydeki grup sayısı (tavanlıysa alt sınır)
	GroupsCapped bool            `json:"groupsCapped"` // hash tablosu tavanı
	TraceTotal   uint64          `json:"traceTotal"`   // MV toplamı (0 = bilinmiyor)
}

// ErrTraceGroupsDepth — yol derinlik tavanını aştı.
var ErrTraceGroupsDepth = errors.New("grup yolu çok derin")

// traceGroupRootCond — SAF: yolun köküne bağlanan span'ler. Normal ağaç:
// kök span'ler (parent_id = ”). Yetim dalı (v0.10.2553): ebeveyni trace'te
// OLMAYAN span'ler — trace'in span_id kümesine karşı dar NOT IN; argümanları
// (id, lo, hi) metnin EN SONUNDA (iç içe açılımın en içi).
func traceGroupRootCond(orphan bool) string {
	if !orphan {
		return "parent_id = ''"
	}
	return `parent_id != '' AND parent_id GLOBAL NOT IN (
		SELECT span_id FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC'))`
}

// traceGroupSetSQL — SAF: yolun j. halkasına kadar span_id kümesi (iç içe;
// her düzey iki uçlu açık UTC zaman sınırlı, dar kolon). `GLOBAL IN (` ve
// SELECT ayrı satırlarda (audit CHECK 5; Distributed'da parça-yerel IN tuzağı).
func traceGroupSetSQL(j int, orphan bool) string {
	parent := traceGroupRootCond(orphan)
	if j > 1 {
		parent = "parent_id GLOBAL IN (\n" + traceGroupSetSQL(j-1, orphan) + ")"
	}
	return `SELECT span_id FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND service_name = ? AND name = ? AND ` + parent
}

// traceGroupParentCond — SAF: k halkalı yolun çocuklarının ebeveyn koşulu.
func traceGroupParentCond(k int, orphan bool) string {
	if k == 0 {
		return traceGroupRootCond(orphan)
	}
	return "parent_id GLOBAL IN (\n" + traceGroupSetSQL(k, orphan) + ")"
}

// traceGroupsSQL — SAF: yol uzunluğu k için çocuk grupları (k = 0: kökler;
// orphan: yetim dalı). Argümanlar traceGroupsArgs sırasıyla.
func (s *Store) traceGroupsSQL(k int, orphan bool) string {
	return `SELECT service_name, name, ` + traceStepAggCols + `,
		       toUnixTimestamp64Nano(min(time)) AS first_ns, max(toUnixTimestamp64Nano(time) + duration) AS last_end_ns,
		       max(span_id GLOBAL IN (
		           SELECT parent_id FROM spans
		           WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC'))) AS has_children,
		       count() OVER () AS groups
		FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND ` + traceGroupParentCond(k, orphan) + `
		GROUP BY service_name, name
		ORDER BY total_ns DESC, service_name ASC, name ASC
		LIMIT ` + fmt.Sprint(traceGroupsMax) + `
		SETTINGS max_execution_time = 15, max_rows_to_group_by = ` + fmt.Sprint(traceStepsGroupCap) + `,
		         group_by_overflow_mode = 'any', ` + s.queryMemSetting(defaultQueryMemory)
}

// traceOrphansSQL — SAF: kök düzeyin "yetimler" düğümü: ebeveyni trace'te
// olmayan span'lerin toplamı (adım özetiyle ORTAK kolonlar). Argümanlar:
// id, lo, hi, (yetim koşulu) id, lo, hi.
func (s *Store) traceOrphansSQL() string {
	return `SELECT ` + traceStepAggCols + `,
		       toUnixTimestamp64Nano(min(time)) AS first_ns, max(toUnixTimestamp64Nano(time) + duration) AS last_end_ns
		FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND ` + traceGroupRootCond(true) + `
		LIMIT 1
		SETTINGS max_execution_time = 15, ` + s.queryMemSetting(defaultQueryMemory)
}

// traceGroupSamplesSQL — SAF (v0.10.2553): yolun SON halkasının (grubun)
// span'leri içinden en yavaşlar ya da hatalılar — dala özel örnekler.
// Argümanlar: id, lo, hi, sonra yol kümesi (traceGroupPathArgs).
func (s *Store) traceGroupSamplesSQL(k int, orphan, errorsOnly bool) string {
	cond, order := "", "duration DESC, time ASC"
	if errorsOnly {
		cond, order = " AND status_code = 'error'", "time ASC"
	}
	return `SELECT span_id, time, duration, status_code
		FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND span_id GLOBAL IN (
` + traceGroupSetSQL(k, orphan) + `)` + cond + `
		ORDER BY ` + order + `
		LIMIT ` + fmt.Sprint(TraceStepSamplesMax) + `
		SETTINGS max_execution_time = 10, ` + s.queryMemSetting(defaultQueryMemory)
}

// splitOrphanPath — SAF: yolun başındaki yetim işaretini ayırır.
func splitOrphanPath(path []TraceGroupKey) ([]TraceGroupKey, bool) {
	if len(path) > 0 && path[0].Orphan {
		return path[1:], true
	}
	return path, false
}

// traceGroupPathArgs — SAF: iç içe yol kümesinin argümanları — derin halkadan
// köke (id, lo, hi, servis, ad); yetim dalında en sona yetim koşulu (id, lo, hi).
func traceGroupPathArgs(id, l, h string, path []TraceGroupKey, orphan bool) []any {
	var args []any
	for j := len(path); j >= 1; j-- {
		g := path[j-1]
		args = append(args, id, l, h, g.Service, g.Name)
	}
	if orphan {
		args = append(args, id, l, h)
	}
	return args
}

// traceGroupsArgs — SAF: metindeki ? sırası: "çocuğu var" kümesi (id, lo,
// hi), dış WHERE (id, lo, hi), sonra yol kümesi (traceGroupPathArgs).
func traceGroupsArgs(id string, lo, hi time.Time, path []TraceGroupKey, orphan bool) []any {
	l, h := chDateTime64Arg(lo), chDateTime64Arg(hi)
	return append([]any{id, l, h, id, l, h}, traceGroupPathArgs(id, l, h, path, orphan)...)
}

// TraceGroupsFor — yolun çocuk grupları. Kök düzeyde (boş yol) yetim span
// varsa ayrı bir "yetimler" düğümü eklenir (Orphan); yolun başındaki yetim
// işareti o dalın altını açar. Böylece ağacın toplamı adım özetine eşittir.
func (s *Store) TraceGroupsFor(ctx context.Context, id string, path []TraceGroupKey) (TraceGroups, error) {
	if len(path) > TraceGroupsMaxDepth {
		return TraceGroups{}, ErrTraceGroupsDepth
	}
	rest, orphan := splitOrphanPath(path)
	ctx = withTraceTimer(ctx)
	lo, hi, tot, err := s.traceNavWindow(ctx, id)
	if err != nil {
		return TraceGroups{}, err
	}
	t0 := time.Now()
	rows, err := s.telemetryReadConn().Query(ctx, s.traceGroupsSQL(len(rest), orphan), traceGroupsArgs(id, lo, hi, rest, orphan)...)
	if err != nil {
		return TraceGroups{}, err
	}
	defer rows.Close()
	out := TraceGroups{Path: path, Groups: []TraceGroup{}, TraceTotal: tot.Spans}
	if out.Path == nil {
		out.Path = []TraceGroupKey{}
	}
	for rows.Next() {
		var g TraceGroup
		var has uint8
		if err := rows.Scan(&g.Service, &g.Name, &g.Calls, &g.TotalNs, &g.P95Ns, &g.MaxNs, &g.Errors,
			&g.FirstNs, &g.LastEndNs, &has, &out.Total); err != nil {
			return TraceGroups{}, err
		}
		finishTraceStep(&g.TraceStep)
		g.HasChildren = has == 1
		out.Groups = append(out.Groups, g)
	}
	if err := rows.Err(); err != nil {
		return TraceGroups{}, err
	}
	out.Groups = sortTraceGroups(out.Groups, traceGroupsMax)
	out.GroupsCapped = out.Total >= traceStepsGroupCap
	if len(path) == 0 {
		if og, ok := s.traceOrphanGroup(ctx, id, lo, hi); ok {
			out.Groups = append(out.Groups, og)
			out.Total++
		}
	}
	servertiming.Add(ctx, TraceTimingGroups, time.Since(t0))
	log.Printf("[trace] %s gruplar: derinlik=%d yetim=%v grup=%d %s", id, len(path), orphan, out.Total, servertiming.FormatMs(servertiming.From(ctx).Durations()))
	return out, nil
}

// traceOrphanGroup — kök düzeyin yetim düğümü; yetim yoksa / okuma düşerse
// ok=false (best-effort: ağaç yine açılır, log söyler).
func (s *Store) traceOrphanGroup(ctx context.Context, id string, lo, hi time.Time) (TraceGroup, bool) {
	l, h := chDateTime64Arg(lo), chDateTime64Arg(hi)
	g := TraceGroup{Orphan: true, HasChildren: true}
	if err := s.telemetryReadConn().QueryRow(ctx, s.traceOrphansSQL(), id, l, h, id, l, h).
		Scan(&g.Calls, &g.TotalNs, &g.P95Ns, &g.MaxNs, &g.Errors, &g.FirstNs, &g.LastEndNs); err != nil {
		log.Printf("[trace] %s yetim span okuması başarısız: %v", id, err)
		return TraceGroup{}, false
	}
	if g.Calls == 0 {
		return TraceGroup{}, false
	}
	finishTraceStep(&g.TraceStep)
	return g, true
}

// TraceGroupSamples — v0.10.2553: grubun (yolun son halkası) dala özel
// örnekleri: en yavaş + hatalı (ayrı listeler).
func (s *Store) TraceGroupSamples(ctx context.Context, id string, path []TraceGroupKey) (TraceStepSamples, error) {
	rest, orphan := splitOrphanPath(path)
	if len(rest) == 0 {
		return TraceStepSamples{}, ErrTraceGroupsPathEmpty
	}
	if len(path) > TraceGroupsMaxDepth {
		return TraceStepSamples{}, ErrTraceGroupsDepth
	}
	ctx = withTraceTimer(ctx)
	lo, hi, _, err := s.traceNavWindow(ctx, id)
	if err != nil {
		return TraceStepSamples{}, err
	}
	l, h := chDateTime64Arg(lo), chDateTime64Arg(hi)
	args := append([]any{id, l, h}, traceGroupPathArgs(id, l, h, rest, orphan)...)
	t0 := time.Now()
	read := func(errorsOnly bool) ([]TraceStepSample, error) {
		rows, err := s.telemetryReadConn().Query(ctx, s.traceGroupSamplesSQL(len(rest), orphan, errorsOnly), args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return scanStepSamples(rows)
	}
	slow, err := read(false)
	if err != nil {
		return TraceStepSamples{}, err
	}
	errs, err := read(true)
	if err != nil {
		return TraceStepSamples{}, err
	}
	servertiming.Add(ctx, TraceTimingSamples, time.Since(t0))
	return TraceStepSamples{Slowest: slow, Errors: errs}, nil
}

// ErrTraceGroupsPathEmpty — örnek için grup yolu gerekli.
var ErrTraceGroupsPathEmpty = errors.New("grup yolu gerekli")

// sortTraceGroups — SAF: adım özetiyle aynı sıra (toplam süre azalan, servis,
// ad) ve tavan.
func sortTraceGroups(in []TraceGroup, max int) []TraceGroup {
	steps := make([]TraceStep, len(in))
	idx := make(map[TraceGroupKey]TraceGroup, len(in))
	for i, g := range in {
		steps[i] = g.TraceStep
		idx[TraceGroupKey{Service: g.Service, Name: g.Name}] = g
	}
	sorted := sortTraceSteps(steps, max)
	out := make([]TraceGroup, len(sorted))
	for i, st := range sorted {
		out[i] = idx[TraceGroupKey{Service: st.Service, Name: st.Name}]
	}
	return out
}
