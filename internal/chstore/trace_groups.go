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
}

// TraceGroup — bir grup: adım özetinin satırı + çubuk aralığı + genişletilebilirlik.
type TraceGroup struct {
	TraceStep
	FirstNs     int64 `json:"firstNs"`     // grubun ilk span başlangıcı
	LastEndNs   int64 `json:"lastEndNs"`   // grubun son span bitişi
	HasChildren bool  `json:"hasChildren"` // en az bir span'in çocuğu var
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

// traceGroupSetSQL — SAF: yolun j. halkasına kadar span_id kümesi (iç içe;
// her düzey iki uçlu açık UTC zaman sınırlı, dar kolon). `GLOBAL IN (` ve
// SELECT ayrı satırlarda (audit CHECK 5; Distributed'da parça-yerel IN tuzağı).
func traceGroupSetSQL(j int) string {
	parent := "parent_id = ''"
	if j > 1 {
		parent = "parent_id GLOBAL IN (\n" + traceGroupSetSQL(j-1) + ")"
	}
	return `SELECT span_id FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND service_name = ? AND name = ? AND ` + parent
}

// traceGroupsSQL — SAF: yol uzunluğu k için çocuk grupları (k = 0: kökler).
// Argümanlar traceGroupsArgs sırasıyla.
func (s *Store) traceGroupsSQL(k int) string {
	parent := "parent_id = ''"
	if k > 0 {
		parent = "parent_id GLOBAL IN (\n" + traceGroupSetSQL(k) + ")"
	}
	return `SELECT service_name, name, ` + traceStepAggCols + `,
		       toUnixTimestamp64Nano(min(time)) AS first_ns, max(toUnixTimestamp64Nano(time) + duration) AS last_end_ns,
		       max(span_id GLOBAL IN (
		           SELECT parent_id FROM spans
		           WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC'))) AS has_children,
		       count() OVER () AS groups
		FROM spans
		WHERE trace_id = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND ` + parent + `
		GROUP BY service_name, name
		ORDER BY total_ns DESC, service_name ASC, name ASC
		LIMIT ` + fmt.Sprint(traceGroupsMax) + `
		SETTINGS max_execution_time = 15, max_rows_to_group_by = ` + fmt.Sprint(traceStepsGroupCap) + `,
		         group_by_overflow_mode = 'any', ` + s.queryMemSetting(defaultQueryMemory)
}

// traceGroupsArgs — SAF: metindeki ? sırası: "çocuğu var" kümesi (id, lo,
// hi), dış WHERE (id, lo, hi), sonra yolun EN DERİN halkasından köke doğru
// (id, lo, hi, servis, ad) — iç içe metin derinden sığa açılır.
func traceGroupsArgs(id string, lo, hi time.Time, path []TraceGroupKey) []any {
	l, h := chDateTime64Arg(lo), chDateTime64Arg(hi)
	args := []any{id, l, h, id, l, h}
	for j := len(path); j >= 1; j-- {
		g := path[j-1]
		args = append(args, id, l, h, g.Service, g.Name)
	}
	return args
}

// TraceGroupsFor — yolun çocuk grupları.
func (s *Store) TraceGroupsFor(ctx context.Context, id string, path []TraceGroupKey) (TraceGroups, error) {
	if len(path) > TraceGroupsMaxDepth {
		return TraceGroups{}, ErrTraceGroupsDepth
	}
	ctx = withTraceTimer(ctx)
	lo, hi, tot, err := s.traceNavWindow(ctx, id)
	if err != nil {
		return TraceGroups{}, err
	}
	t0 := time.Now()
	rows, err := s.telemetryReadConn().Query(ctx, s.traceGroupsSQL(len(path)), traceGroupsArgs(id, lo, hi, path)...)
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
	servertiming.Add(ctx, TraceTimingGroups, time.Since(t0))
	log.Printf("[trace] %s gruplar: derinlik=%d grup=%d %s", id, len(path), out.Total, servertiming.FormatMs(servertiming.From(ctx).Durations()))
	return out, nil
}

// sortTraceGroups — SAF: adım özetiyle aynı sıra (toplam süre azalan, servis,
// ad) ve tavan.
func sortTraceGroups(in []TraceGroup, max int) []TraceGroup {
	steps := make([]TraceStep, len(in))
	idx := make(map[TraceGroupKey]TraceGroup, len(in))
	for i, g := range in {
		steps[i] = g.TraceStep
		idx[TraceGroupKey{g.Service, g.Name}] = g
	}
	sorted := sortTraceSteps(steps, max)
	out := make([]TraceGroup, len(sorted))
	for i, st := range sorted {
		out[i] = idx[TraceGroupKey{st.Service, st.Name}]
	}
	return out
}
