package chstore

// outbound_group_paths.go — v0.10.2689: bir /external grubunun bütün
// hedeflerindeki yollar tek tabloda (/external/group; operatör onayı
// 2026-12-24, docs/DECISIONS.md "External grubu: ortak yol tablosu").
//
// Grubun tanımı burada YENİDEN yazılmaz: üyelik outboundMembers +
// classifyOutboundHosts (outbound_groups.go) — %1 eşiği ve gruplu servisler
// oradan gelir; SQL aynı kuralı outboundSingleCallerHostsSQL alt sorgusuyla
// ifade eder. Host listesi SQL'e gömülmez (binlerce IP max_query_size'ı aşar).
//
// Maliyet (clickhouse local 26.3, 6 sa × 1 dk, 3,85 M satır, 10.300 hedef, 4
// iş parçacığı): yol sorgusu ~0,2 sn + üyelik ~0,2 sn. Prod'da ölçülmedi.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

// ExternalGroupPathsPage — /api/external/group/paths yanıtı. Targets == 0:
// grup bu pencerede yok. GroupIgnored: kaynak grup kuramıyor (MV pencereyi
// kapsamıyor), satır okunmadı.
type ExternalGroupPathsPage struct {
	Key     string `json:"key"`
	Caller  string `json:"caller,omitempty"` // "rest"te boş
	Targets int    `json:"targets"`
	// MethodOptions — grubun bütün metotları (süzgeç seçenekleri).
	MethodOptions []string                `json:"methodOptions,omitempty"`
	Source        string                  `json:"source"`
	BucketSec     int                     `json:"bucketSec"`
	Scope         OutboundScope           `json:"scope"`
	GroupIgnored  bool                    `json:"groupIgnored,omitempty"`
	Sort          string                  `json:"sort"`
	Order         string                  `json:"order"`
	Limit         int                     `json:"limit"`
	Offset        int                     `json:"offset"`
	Total         uint64                  `json:"total"`
	Rows          []ExternalPathRow       `json:"rows"`
	Focus         *ExternalGroupPathFocus `json:"focus,omitempty"`
}

// ExternalGroupPathFocus — ?path=: yolu çağrılan hedefler (en çok
// outboundHostsLimit; Total hepsi).
type ExternalGroupPathFocus struct {
	Path  string              `json:"path"`
	Total uint64              `json:"total"`
	Hosts []ExternalGroupHost `json:"hosts"`
}

// ExternalGroupHost — tek hedefin YALNIZ odak yolundaki RED'i.
type ExternalGroupHost struct {
	Host      string  `json:"host"`
	Caller    string  `json:"caller"` // grup kuralı gereği tek
	Calls     uint64  `json:"calls"`
	Errors    uint64  `json:"errors"`
	ErrorRate float64 `json:"errorRate"`
	AvgMs     float64 `json:"avgMs"`
	P50Ms     float64 `json:"p50Ms"`
	P95Ms     float64 `json:"p95Ms"`
	P99Ms     float64 `json:"p99Ms"`
}

// ParseOutboundGroupPathsSort — SAF: yol sıralaması + "targets" (hedef sayısı).
func ParseOutboundGroupPathsSort(key, order string) OutboundPathsSort {
	if key == "targets" {
		return OutboundPathsSort{Key: key, Desc: order != "asc"}
	}
	return ParseOutboundPathsSort(key, order)
}

// outboundGroupKeyWhere — tek grubun kaynağı. Bind: bucketStart, to, [env],
// [q], bucketStart, to, [env], [kapsam ×4], maxCalls, servis | gruplu
// servisler, [yol], [metot] (outboundGroupKeyArgs sırası).
func outboundGroupKeyWhere(table string, rest, hasEnv, hasQ, hasPath, hasMethod bool, scopeSQL string) string {
	out := `
		FROM ` + outboundTableOf(table) + `
		WHERE time_bucket >= ? AND time_bucket < ?` + outboundEnvQ("path", hasEnv, hasQ) + `
		  AND host GLOBAL IN (` + outboundSingleCallerHostsSQL(table, hasEnv, scopeSQL) + `
		  )`
	if rest {
		out += "\n\t\t  AND service_name NOT IN ? AND match(host, '" + outboundIPHostRegex + "')"
	} else {
		out += "\n\t\t  AND service_name = ?"
	}
	if hasPath {
		out += "\n\t\t  AND path = ?"
	}
	if hasMethod {
		out += "\n\t\t  AND method = ?"
	}
	return out
}

func outboundGroupKeyArgs(key string, cl outboundGrouping, bucketStart time.Time, q OutboundReadQuery, scopeArgs []any, path *string) []any {
	args := []any{bucketStart, q.To}
	if q.Env != "" {
		args = append(args, q.Env)
	}
	if path == nil && q.Q != "" {
		args = append(args, q.Q)
	}
	args = append(args, bucketStart, q.To)
	if q.Env != "" {
		args = append(args, q.Env)
	}
	args = append(append(args, scopeArgs...), cl.MaxCalls)
	if key == OutboundGroupRest {
		callers := cl.Callers
		if len(callers) == 0 {
			callers = []string{""} // boş IN listesi sözdizimi hatası olurdu
		}
		args = append(args, callers)
	} else {
		args = append(args, strings.TrimPrefix(key, outboundGroupCallerPrefix))
	}
	if path != nil {
		args = append(args, *path)
	}
	if q.Method != "" {
		args = append(args, q.Method)
	}
	return args
}

// outboundGroupPathsSQL — SAF: grubun yol sayfası (outboundPathsSQL'in grup
// ikizi + yolun görüldüğü hedef sayısı). Sondaki bind'ler limit, offset.
func outboundGroupPathsSQL(table string, sort OutboundPathsSort, rest, hasMethod, hasEnv, hasQ bool, scopeSQL string) string {
	col, ok := outboundPathSortCols[sort.Key]
	if sort.Key == "targets" {
		col = "targets"
	} else if !ok {
		col = "calls"
	}
	dir := "ASC"
	if sort.Desc {
		dir = "DESC"
	}
	return `
		SELECT path,
		       arraySort(groupUniqArray(5)(toString(method)))                  AS methods,
		       ` + outboundREDCols + `,
		       errors / nullIf(calls, 0)                                        AS err_rate,
		       uniqExact(host)                                                  AS targets,
		       count() OVER ()                                                  AS total` +
		outboundGroupKeyWhere(table, rest, hasEnv, hasQ, false, hasMethod, scopeSQL) + `
		GROUP BY path
		ORDER BY ` + col + ` ` + dir + `, path ASC
		LIMIT ? OFFSET ?
		` + outboundSettings()
}

// outboundGroupPathHostsSQL — SAF: odak yolunun hedefleri.
func outboundGroupPathHostsSQL(table string, rest, hasMethod, hasEnv bool, scopeSQL string) string {
	return `
		SELECT host,
		       toString(any(service_name))                                      AS caller,
		       ` + outboundREDCols + `,
		       count() OVER ()                                                  AS total` +
		outboundGroupKeyWhere(table, rest, hasEnv, false, true, hasMethod, scopeSQL) + `
		GROUP BY host
		ORDER BY calls DESC, host ASC
		LIMIT ` + fmt.Sprint(outboundHostsLimit) + `
		` + outboundSettings()
}

func outboundGroupMethodsSQL(table string, rest, hasEnv bool, scopeSQL string) string {
	return outboundMethodOptionsSelect(outboundGroupKeyWhere(table, rest, hasEnv, false, false, false, scopeSQL))
}

// GetOutboundGroupPaths — grubun yol sayfası (+ isteğe bağlı odak yolu).
func (s *Store) GetOutboundGroupPaths(ctx context.Context, plan OutboundPlan, key string, q OutboundReadQuery,
	srt OutboundPathsSort, limit, offset int, focusPath *string) (*ExternalGroupPathsPage, error) {
	limit, offset = ClampOutboundPaging(limit, offset, 50)
	order := "asc"
	if srt.Desc {
		order = "desc"
	}
	page := &ExternalGroupPathsPage{Key: key, Source: plan.Source(OutboundSourceTopology), BucketSec: plan.BucketSec, Scope: q.Scope,
		Sort: srt.Key, Order: order, Limit: limit, Offset: offset, Rows: []ExternalPathRow{}}
	if key != OutboundGroupRest {
		page.Caller = strings.TrimPrefix(key, outboundGroupCallerPrefix)
	}
	if !plan.MV {
		page.GroupIgnored = true
		return page, nil
	}
	ms, _, err := s.outboundMembers(ctx, plan, q)
	if err != nil {
		return nil, err
	}
	cl := classifyOutboundHosts(ms)
	if page.Targets = len(cl.Members[key]); page.Targets == 0 {
		return page, nil
	}
	eg, ectx := errgroup.WithContext(ctx)
	eg.Go(func() (e error) {
		page.Rows, page.Total, e = s.outboundGroupPathRows(ectx, plan, key, cl, q, srt, limit, offset)
		return e
	})
	eg.Go(func() (e error) {
		all := q
		all.Method, all.Q = "", ""
		start := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
		scopeSQL, scopeArgs := outboundScopeFilter(q.Scope, q.From, q.To)
		page.MethodOptions, e = s.outboundMethodOptions(ectx,
			outboundGroupMethodsSQL(outboundTableOf(plan.Table), key == OutboundGroupRest, q.Env != "", scopeSQL),
			outboundGroupKeyArgs(key, cl, start, all, scopeArgs, nil))
		return e
	})
	if focusPath != nil {
		eg.Go(func() (e error) {
			page.Focus, e = s.outboundGroupPathHosts(ectx, plan, key, cl, q, *focusPath)
			return e
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	return page, nil
}

func (s *Store) outboundGroupPathRows(ctx context.Context, plan OutboundPlan, key string, cl outboundGrouping, q OutboundReadQuery,
	srt OutboundPathsSort, limit, offset int) ([]ExternalPathRow, uint64, error) {
	table := outboundTableOf(plan.Table)
	bucketStart := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
	scopeSQL, scopeArgs := outboundScopeFilter(q.Scope, q.From, q.To)
	args := append(outboundGroupKeyArgs(key, cl, bucketStart, q, scopeArgs, nil), limit, offset)
	rows, err := s.telemetryReadConn().Query(ctx, s.weighSQL(
		outboundGroupPathsSQL(table, srt, key == OutboundGroupRest, q.Method != "", q.Env != "", q.Q != "", scopeSQL), bucketStart, table), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("external grup yolları (%s): %w", table, err)
	}
	defer rows.Close()
	out, total := []ExternalPathRow{}, uint64(0)
	for rows.Next() {
		var r ExternalPathRow
		var avg, errRate *float64
		if err := rows.Scan(&r.Path, &r.Methods, &r.Calls, &r.Errors, &avg, &r.P50Ms, &r.P95Ms, &r.P99Ms, &errRate, &r.Targets, &total); err != nil {
			return nil, 0, err
		}
		r.AvgMs, r.ErrorRate = safeF(avg), safeF(errRate)*100
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Store) outboundGroupPathHosts(ctx context.Context, plan OutboundPlan, key string, cl outboundGrouping, q OutboundReadQuery, path string) (*ExternalGroupPathFocus, error) {
	table := outboundTableOf(plan.Table)
	bucketStart := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
	scopeSQL, scopeArgs := outboundScopeFilter(q.Scope, q.From, q.To)
	rows, err := s.telemetryReadConn().Query(ctx, s.weighSQL(
		outboundGroupPathHostsSQL(table, key == OutboundGroupRest, q.Method != "", q.Env != "", scopeSQL), bucketStart, table),
		outboundGroupKeyArgs(key, cl, bucketStart, q, scopeArgs, &path)...)
	if err != nil {
		return nil, fmt.Errorf("external grup yolunun hedefleri (%s): %w", table, err)
	}
	defer rows.Close()
	f := &ExternalGroupPathFocus{Path: path, Hosts: []ExternalGroupHost{}}
	for rows.Next() {
		var h ExternalGroupHost
		var avg *float64
		if err := rows.Scan(&h.Host, &h.Caller, &h.Calls, &h.Errors, &avg, &h.P50Ms, &h.P95Ms, &h.P99Ms, &f.Total); err != nil {
			return nil, err
		}
		h.AvgMs = safeF(avg)
		if h.Calls > 0 {
			h.ErrorRate = float64(h.Errors) * 100 / float64(h.Calls)
		}
		f.Hosts = append(f.Hosts, h)
	}
	return f, rows.Err()
}
