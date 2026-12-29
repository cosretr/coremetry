package chstore

// messaging_env.go — 2026-12-19 (Messaging tur 4, M12): /messaging listesi
// ortama göre daraltılabilir. messaging_summary_5m ve
// messaging_caller_summary_5m'de deploy_env BOYUTU YOK; ortam seçiliyken liste
// okuması /databases'in env yolu gibi HAM SPANS'e düşer (getDatabasesRaw
// emsali, 2026-12-18 D6): sampling ağırlıklı (weighRawSQL), üst sınır yarı
// açık (`time < ?`, MV'nin `time_bucket < to`'su gibi), LIMIT + SETTINGS
// max_execution_time, zaman sınırlı WHERE. Kimlik ifadeleri MV'nin BİREBİR
// aynısı (msgClusterExpr / msgDestExpr): iki yol aynı topic'i farklı adla
// çözerse ortamı açıp kapatmak satır kimliğini değiştirirmiş gibi görünür.
//
// Ortam seçili DEĞİLKEN hiçbir şey değişmez: GetMessaging / GetMessagingRollup
// aynı MV metnini okur; bu dosya yalnız env != "" iken çağrılır.
//
// Zaman aşımı DÜRÜST: satır okuması kaynak tükenmesiyle düşerse (159 / 241 /
// iptal — isResourceExhaustion) hata yerine boş, TimedOut=true bir zarf döner
// ve sayfa "ortam süzgeçli okuma süre sınırını aştı" der; "bu ortamda topic
// yok" diye okunan boş bir liste ya da genel bir hata kutusu değil.

import (
	"context"
	"errors"
	"strconv"
	"time"
)

// msgListRawSQL — env yolunun satır okuması (SAF metin). Bağlar: from, to, env.
var msgListRawSQL = `
		SELECT msg_system,
		       ` + msgClusterExpr + ` AS cluster,
		       ` + msgDestExpr + ` AS destination,
		       count()                                        AS span_count,
		       countIf(status_code = 'error')                 AS error_count,
		       sum(duration) / 1e6 / nullIf(count(), 0)       AS avg_ms,
		       arrayElement(quantilesTDigest(0.5, 0.95, 0.99)(duration), 1) / 1e6 AS p50_ms,
		       arrayElement(quantilesTDigest(0.5, 0.95, 0.99)(duration), 2) / 1e6 AS p95_ms,
		       arrayElement(quantilesTDigest(0.5, 0.95, 0.99)(duration), 3) / 1e6 AS p99_ms
		FROM spans
		WHERE time >= ? AND time < ? AND msg_system != '' AND deploy_env = ?
		GROUP BY msg_system, cluster, destination
		ORDER BY span_count DESC
		LIMIT ` + strconv.Itoa(msgOverviewRowLimit) + `
		SETTINGS max_execution_time = 15`

// msgListRawKindSQL — üretici / tüketici ayrımı (msgKindSplitSQL'in ham
// ikizi; aynı tavan 2 × satır tavanı). Bağlar: from, to, env.
var msgListRawKindSQL = `
		SELECT msg_system,
		       ` + msgClusterExpr + ` AS cluster,
		       ` + msgDestExpr + ` AS destination,
		       kind,
		       count()                        AS c,
		       countIf(status_code = 'error') AS e,
		       arrayElement(quantilesTDigest(0.5, 0.95, 0.99)(duration), 2) / 1e6 AS p95_ms
		FROM spans
		WHERE time >= ? AND time < ? AND msg_system != '' AND deploy_env = ?
		  AND kind IN ('producer', 'consumer')
		GROUP BY msg_system, cluster, destination, kind
		ORDER BY c DESC
		LIMIT ` + strconv.Itoa(2*msgOverviewRowLimit) + `
		SETTINGS max_execution_time = 10`

// msgListRawCallersSQL — satır başına üst çağıranlar (msgTopCallersSQL'in ham
// ikizi; `LIMIT n BY`, alfabetik kesme yok). Bağlar: from, to, env.
var msgListRawCallersSQL = `
		SELECT msg_system,
		       ` + msgClusterExpr + ` AS cluster,
		       ` + msgDestExpr + ` AS destination,
		       service_name,
		       count() AS c
		FROM spans
		WHERE time >= ? AND time < ? AND msg_system != '' AND deploy_env = ?
		GROUP BY msg_system, cluster, destination, service_name
		ORDER BY c DESC
		LIMIT ` + strconv.Itoa(msgTopCallersPerDest) + ` BY msg_system, cluster, destination
		LIMIT ` + strconv.Itoa(msgOverviewRowLimit*msgTopCallersPerDest) + `
		SETTINGS max_execution_time = 10`

// MessagingSourceRaw — zarfın Source değeri: liste ham spans'ten (env yolu).
const MessagingSourceRaw = "raw"

// GetMessagingEnv — /messaging listesinin ortam süzgeçli okuması. env boşsa
// MV yoluna (GetMessaging) düşer; çağıran env'i zaten ayırıyor, bu dal yalnız
// güvenlik ağı.
func (s *Store) GetMessagingEnv(ctx context.Context, from, to time.Time, env string) (*MessagingOverview, error) {
	if env == "" {
		return s.GetMessaging(ctx, from, to)
	}
	return s.getMessagingRaw(ctx, from, to, env, true)
}

// GetMessagingEnvRollup — compare=prior'un env ikizi (çağıran turu yok).
func (s *Store) GetMessagingEnvRollup(ctx context.Context, from, to time.Time, env string) ([]MessagingInstance, error) {
	ov, err := s.getMessagingRaw(ctx, from, to, env, false)
	if err != nil {
		return nil, err
	}
	if ov.TimedOut {
		return nil, errMsgRawTimedOut
	}
	return ov.Rows, nil
}

var errMsgRawTimedOut = errors.New("messaging env read timed out")

// MessagingRawPriorReadable — env yolunun prior kapısı: saklama ufku (ham
// span saklaması) + spans'in pFrom'dan önce canlı olması (DBListPriorReadable
// raw dalıyla aynı iki kapı).
func (s *Store) MessagingRawPriorReadable(ctx context.Context, pFrom, pTo, now time.Time, horizonDays int) bool {
	return PriorReadable(pFrom, pTo, now, horizonDays) && s.spansLiveBefore(ctx, pFrom)
}

func (s *Store) getMessagingRaw(ctx context.Context, from, to time.Time, env string, includeCallers bool) (*MessagingOverview, error) {
	ov := &MessagingOverview{
		Rows:            []MessagingInstance{},
		RowLimit:        msgOverviewRowLimit,
		Source:          MessagingSourceRaw,
		SpanHorizonDays: s.spanHorizonDays(ctx, true),
	}
	rows, err := s.telemetryReadConn().Query(ctx, s.weighRawSQL(msgListRawSQL), from, to, env)
	if err != nil {
		if isResourceExhaustion(err) && ctx.Err() == nil {
			ov.TimedOut = true
			return ov, nil
		}
		return nil, err
	}
	out := []MessagingInstance{}
	type key struct{ system, cluster, destination string }
	idx := map[key]int{}
	for rows.Next() {
		var r MessagingInstance
		var avgMs, p50Ms, p95Ms, p99Ms *float64
		if err := rows.Scan(&r.System, &r.Cluster, &r.Destination,
			&r.SpanCount, &r.ErrorCount, &avgMs, &p50Ms, &p95Ms, &p99Ms); err != nil {
			rows.Close()
			return nil, err
		}
		r.AvgMs, r.P50Ms, r.P95Ms, r.P99Ms = safeF(avgMs), safeF(p50Ms), safeF(p95Ms), safeF(p99Ms)
		if r.SpanCount > 0 {
			r.ErrorRate = float64(r.ErrorCount) / float64(r.SpanCount) * 100
		}
		r.Callers = []string{}
		out = append(out, r)
		idx[key{r.System, r.Cluster, r.Destination}] = len(out) - 1
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		if isResourceExhaustion(err) && ctx.Err() == nil {
			ov.TimedOut = true
			return ov, nil
		}
		return nil, err
	}
	ov.Rows = out
	ov.RowsCapped = msgOverviewCapped(len(out))
	if len(out) == 0 {
		return ov, nil
	}
	// Üretici / tüketici ayrımı — hata ölümcül değil (MV yolu gibi: kolonlar 0).
	if kRows, err := s.telemetryReadConn().Query(ctx, s.weighRawSQL(msgListRawKindSQL), from, to, env); err == nil {
		for kRows.Next() {
			var system, cluster, destination, kind string
			var c, e uint64
			var p95 *float64
			if err := kRows.Scan(&system, &cluster, &destination, &kind, &c, &e, &p95); err != nil {
				continue
			}
			if i, ok := idx[key{system, cluster, destination}]; ok {
				applyMsgKindSplit(&out[i], kind, c, e, safeF(p95))
			}
		}
		kRows.Close()
		LogCutRows("messaging (ham): üretici/tüketici ayrımı", kRows.Err())
	}
	if !includeCallers {
		return ov, nil
	}
	cRows, err := s.telemetryReadConn().Query(ctx, s.weighRawSQL(msgListRawCallersSQL), from, to, env)
	if err != nil {
		return ov, nil // çağıranlar opsiyonel
	}
	defer cRows.Close()
	for cRows.Next() {
		var system, cluster, destination, svc string
		var c uint64
		if err := cRows.Scan(&system, &cluster, &destination, &svc, &c); err != nil {
			continue
		}
		i, ok := idx[key{system, cluster, destination}]
		if !ok || svc == "" || len(out[i].Callers) >= msgTopCallersPerDest {
			continue
		}
		out[i].Callers = append(out[i].Callers, svc)
	}
	LogCutRows("messaging (ham): çağıranlar", cRows.Err())
	return ov, nil
}
