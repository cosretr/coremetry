package api

// tempo_tags.go — Tempo uyumlu uçların (tempo.go) etiket adı / etiket değeri
// kaynakları ve arama penceresi.
//
// v0.10.2633 — operator-reported: Coremetry Grafana'ya Tempo datasource
// olarak eklenince yavaş.
//
// ÖLÇÜM (yerel, 24 sa = 1,02 M span, tablo = 27,4 M): her etiket çağrısı son
// 24 saatin TÜM ham span'lerini okuyordu (read_rows 0,72 M – 2,04 M; v1 adlar
// iki kez), önbelleksiz, 5 sn tavanlı. Prod'da 24 sa ≈ 2,3 milyar span: her
// açılır liste tavana kadar bekleyip hata dönerdi. Zaman aralığı verilmeyen
// arama hiçbir zaman sınırı koymuyor, tablonun tamamını okuyordu (27,4 M
// satır, 2,36 GiB, 5,9–8,2 sn).
//
// KAYNAKLAR (hepsi 60 sn serveCached):
//   - etiket adları: Traces sütun seçicisinin örneklemeli sorgusu
//     (attributeKeysSQL — O(örnek), O(pencere) değil), son 1 sa.
//   - service.name: otomatik tamamlama önbelleği; ıskada service_summary_5m
//     (son 24 sa, partisyon budar); MV boşsa (degrade kurulum) yerel seçicinin
//     okuması (kendi ham-span geri düşüşüyle).
//   - name: operation_summary_5m (son 24 sa); MV boşsa yerel seçicinin okuması.
//   - kind / status: sabit küme — sorgu yok.
//   - diğer anahtar: otomatik tamamlama önbelleği; ıskada örneklemeli ham
//     okuma, son 1 sa (önce 24 sa) ve YALNIZ istenen kapsamın bacağı
//     (span.* / resource.*). Önce her çağrı iki bacağı da tarıyordu; anahtarı
//     hiç taşımayan bacak örneği dolduramadığı için pencerenin tamamını okurdu.
//
// ARAMA PENCERESİ: start / end yoksa son 1 saat (Tempo'nun aralıksız araması
// da yalnız yakın veriye bakar); tek uç verilmişse diğeri ondan türetilir.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	tempoTagTTL         = 60 * time.Second
	tempoTagNameMax     = 1000
	tempoTagValueMax    = 500
	tempoTagAttrWindow  = time.Hour
	tempoSearchDefault  = time.Hour
	tempoSearchLimitMax = 1000
)

var (
	tempoWellKnownTags = []string{"service.name", "name", "kind", "status", "http.method", "http.route", "http.status_code"}
	tempoKindValues    = []string{"client", "consumer", "internal", "producer", "server"}
	tempoStatusValues  = []string{"error", "ok", "unset"}
)

// tempoSearchWindow — SAF: Tempo start / end (unix sn; 0 = verilmedi) → sorgu
// penceresi. İkisi de yoksa son tempoSearchDefault.
func tempoSearchWindow(startSec, endSec int64, now time.Time) (from, to time.Time) {
	switch {
	case startSec > 0 && endSec > 0:
		return time.Unix(startSec, 0), time.Unix(endSec, 0)
	case startSec > 0:
		return time.Unix(startSec, 0), now
	case endSec > 0:
		to = time.Unix(endSec, 0)
		return to.Add(-tempoSearchDefault), to
	}
	return now.Add(-tempoSearchDefault), now
}

// tempoSearchLimit — SAF: limit kıskacı (1..tempoSearchLimitMax; 0 → 20).
func tempoSearchLimit(n int) int {
	if n <= 0 {
		return 20
	}
	return min(n, tempoSearchLimitMax)
}

// tempoTagPlan — bir etiketin değerlerinin nereden okunacağı.
type tempoTagPlan struct {
	Kind     string // "service" | "name" | "kind" | "status" | "attr"
	Key      string // attr: kapsam öneki atılmış anahtar
	Span     bool   // attr: span öznitelikleri taranır
	Resource bool   // attr: resource öznitelikleri taranır
}

// tempoTagValuePlan — SAF.
func tempoTagValuePlan(key string) tempoTagPlan {
	switch key {
	case "service.name", "service", "resource.service.name", ".service.name":
		return tempoTagPlan{Kind: "service"}
	case "name":
		return tempoTagPlan{Kind: "name"}
	case "kind":
		return tempoTagPlan{Kind: "kind"}
	case "status":
		return tempoTagPlan{Kind: "status"}
	}
	switch {
	case strings.HasPrefix(key, "span."):
		return tempoTagPlan{Kind: "attr", Key: strings.TrimPrefix(key, "span."), Span: true}
	case strings.HasPrefix(key, "resource."):
		return tempoTagPlan{Kind: "attr", Key: strings.TrimPrefix(key, "resource."), Resource: true}
	}
	return tempoTagPlan{Kind: "attr", Key: strings.TrimPrefix(key, "."), Span: true, Resource: true}
}

// tempoAttrValuesSQL — SAF: örneklemeli değer okuması; yalnız planın istediği
// bacaklar, pencere tempoTagAttrWindow. services verilmişse (v0.10.2635,
// tempo_tag_scope.go) yalnız o servislerin span'leri.
func tempoAttrValuesSQL(p tempoTagPlan, services ...string) (string, []any) {
	win := int64(tempoTagAttrWindow / time.Second)
	var legs []string
	var args []any
	svcWhere, svcArgs := "", []any(nil)
	if len(services) > 0 {
		in, a := tempoServiceIn(services)
		svcWhere, svcArgs = " AND "+in, a
	}
	leg := func(keys, values string) {
		legs = append(legs, fmt.Sprintf(`
			    SELECT %[2]s[indexOf(%[1]s, ?)] AS v FROM spans
			    WHERE time > now() - toIntervalSecond(?)%[4]s AND has(%[1]s, ?)
			    LIMIT %[3]d`, keys, values, attrValuesSampleRows, svcWhere))
		args = append(args, p.Key, win)
		args = append(args, svcArgs...)
		args = append(args, p.Key)
	}
	if p.Span {
		leg("attr_keys", "attr_values")
	}
	if p.Resource {
		leg("res_keys", "res_values")
	}
	return fmt.Sprintf(`
			SELECT DISTINCT v FROM (%s
			) WHERE v != '' ORDER BY v LIMIT %d
			SETTINGS max_execution_time = 5`, strings.Join(legs, "\n\t\t\t    UNION ALL"), tempoTagValueMax), args
}

// tempoSortedCopy — SAF: boş olmayan, tekil, sıralı kopya (nil yerine boş dilim:
// Grafana `null` listeyi hata sayar).
func tempoSortedCopy(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, v := range in {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// tempoTagNames — span / resource kapsamlı öznitelik anahtarları (örneklemeli).
func (s *Server) tempoTagNames(ctx context.Context) (span, res []string, err error) {
	win := int64(tempoTagAttrWindow / time.Second)
	rows, err := s.store.Conn().Query(ctx, attributeKeysSQL("", attrKeysSampleRows, false), win, win, tempoTagNameMax)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var scope, k string
		var c uint64
		if err := rows.Scan(&scope, &k, &c); err != nil {
			return nil, nil, err
		}
		if scope == "resource" {
			res = append(res, k)
		} else {
			span = append(span, k)
		}
	}
	return tempoSortedCopy(span), tempoSortedCopy(res), rows.Err()
}

// tempoDistinct — tek sütunlu DISTINCT okuması.
func (s *Server) tempoDistinct(ctx context.Context, sql string, args ...any) ([]string, error) {
	rows, err := s.store.Conn().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// tempoTagValueList — bir etiketin değerleri (dosya başındaki kaynak sırası).
// services doluysa span adı ve öznitelik değerleri o servislere daraltılır.
func (s *Server) tempoTagValueList(ctx context.Context, key string, services []string) ([]string, error) {
	p := tempoTagValuePlan(key)
	switch p.Kind {
	case "kind":
		return tempoKindValues, nil
	case "status":
		return tempoStatusValues, nil
	case "service":
		if names, _, hit := s.autocomplete.GetServices(ctx, "", tempoTagValueMax); hit && len(names) > 0 {
			return tempoSortedCopy(names), nil
		}
		names, err := s.tempoDistinct(ctx, fmt.Sprintf(`SELECT DISTINCT service_name FROM service_summary_5m
			WHERE time_bucket >= now() - INTERVAL 24 HOUR
			ORDER BY service_name LIMIT %d SETTINGS max_execution_time = 5`, tempoTagValueMax))
		if err == nil && len(names) == 0 {
			names, _, err = s.store.ListServiceNames(ctx, "", tempoTagValueMax, 0)
		}
		return tempoSortedCopy(names), err
	case "name":
		if len(services) > 0 {
			sql, args := tempoScopedNamesSQL(services)
			names, err := s.tempoDistinct(ctx, sql, args...)
			if err == nil && len(names) == 0 && len(services) == 1 {
				names, _, err = s.store.ListOperationNames(ctx, services[0], "", tempoTagValueMax, 0)
			}
			return tempoSortedCopy(names), err
		}
		names, err := s.tempoDistinct(ctx, fmt.Sprintf(`SELECT DISTINCT name FROM operation_summary_5m
			WHERE time_bucket >= now() - INTERVAL 24 HOUR
			ORDER BY name LIMIT %d SETTINGS max_execution_time = 5`, tempoTagValueMax))
		if err == nil && len(names) == 0 {
			names, _, err = s.store.ListOperationNames(ctx, "", "", tempoTagValueMax, 0)
		}
		return tempoSortedCopy(names), err
	}
	if len(services) > 0 { // önbellek servis kapsamlı değil
		sql, args := tempoAttrValuesSQL(p, services...)
		vals, err := s.tempoDistinct(ctx, sql, args...)
		return tempoSortedCopy(vals), err
	}
	if vals, _, freeText, hit := s.autocomplete.GetAttributeValues(ctx, p.Key, "", tempoTagValueMax); hit && !freeText && len(vals) > 0 {
		out := make([]string, 0, len(vals))
		for _, v := range vals {
			out = append(out, v.Value)
		}
		return tempoSortedCopy(out), nil
	}
	sql, args := tempoAttrValuesSQL(p)
	vals, err := s.tempoDistinct(ctx, sql, args...)
	return tempoSortedCopy(vals), err
}
