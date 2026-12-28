package api

// endpoints_refresh.go — /endpoints listesinin yenilenmesinde tekrar okunmayan
// iki parça. Liste 30 saniyede bir yeniden hesaplanır; penceresinin (3 saat)
// neredeyse tamamı bir önceki hesaptakiyle aynıdır.
//
//   - DURUM HAPLARI (ham spans): kapanmış dakikaların sayıları Redis'te durur,
//     yalnız yeni dakikalar okunur (chstore/endpoints_status_minutes.go).
//   - ÖNCEKİ DÖNEM (compare=prior): kapanmış bir pencere. Okunan kovalar
//     dakikada bir değiştiği için sonuç o kovaların kimliğiyle saklanır;
//     listeye yeni giren rotalar aynı pencereden tamamlanır.
//
// İkisi de podlar arasında paylaşılır. Redis yoksa ya da değer okunamazsa eski
// okuma koşar: sonuç aynı, yalnız daha pahalı. Yazım yarışında son yazan
// kazanır; her değer kendi içinde tutarlıdır, kaybedilen yalnız bir okumadır.

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"time"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// endpointsStatusTTL — kimse bakmıyorken de ısıtıcı 2 dakikada bir yazar.
	endpointsStatusTTL = 10 * time.Minute
	endpointsPriorTTL  = 2 * time.Minute
	// endpointsPriorRowsMax — bundan uzun liste menüden bilerek seçilir ve
	// ısıtılmaz; saklanan değer küçük kalsın.
	endpointsPriorRowsMax = 500
	endpointsPriorKeysMax = 2000
)

// endpointsBlobGet / Set — L2'de ara değer (kendi zarfıyla; X-Cache sayaçlarına
// girmez). Set ayrık koşar: yanıt Redis'i beklemez.
func (s *Server) endpointsBlobGet(ctx context.Context, key string, v any) bool {
	raw, ok := s.l2Get(ctx, key)
	if !ok {
		return false
	}
	_, body, ok := unwrapEnvelope(raw)
	return ok && json.Unmarshal(body, v) == nil
}

func (s *Server) endpointsBlobSet(key string, v any, ttl time.Duration) {
	body, err := json.Marshal(v)
	if err != nil {
		return
	}
	env, err := wrapEnvelope(body, "")
	if err != nil {
		s.stats.oversize(key, len(body))
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := s.l2Set(ctx, key, env, ttl); err != nil {
			log.Printf("[cache] set %s: %v", key, err)
		}
	}()
}

// endpointsStatusKey — SAF: dakikaları saklanan görünümün anahtarı; ok=false →
// bu görünüm eski yan okumada kalır (tek servis, arama, uzun liste, uzun ya da
// geçmiş pencere, ham yol). Görünümün bütün girdileri anahtardadır.
func endpointsStatusKey(eq chstore.EndpointsQuery, now time.Time) (string, bool) {
	dur, live := cacheLiveWindow(eq.From, eq.To, now)
	if !live || eq.To.Sub(eq.From) > chstore.EndpointStatusMinuteWindow ||
		eq.Limit <= 0 || eq.Limit > chstore.EndpointStatusMinuteRows ||
		eq.UsesRawSpans() || eq.Entry == chstore.EntryRPC || eq.SkipStatus ||
		eq.Service != "" || eq.Search != "" || len(eq.OnlyServices) > 0 || len(eq.OnlyPaths) > 0 {
		return "", false
	}
	return "endpoints-status:v1:" + fnvStr(dur, strconv.Itoa(eq.Limit), strconv.FormatBool(eq.BySignature),
		eq.Sort, eq.Dir, string(eq.Entry)), true
}

// endpointsWithStatus — GetEndpoints + durum hapları; haplar olabildiğince
// saklanan dakikalardan.
func (s *Server) endpointsWithStatus(ctx context.Context, eq chstore.EndpointsQuery) ([]chstore.EndpointRow, error) {
	now := time.Now()
	key, ok := endpointsStatusKey(eq, now)
	if !ok || cache.IsNoop(s.cache) {
		return s.store.GetEndpoints(ctx, eq)
	}
	bare := eq
	bare.SkipStatus = true
	rows, err := s.store.GetEndpoints(ctx, bare)
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	var prev *chstore.EndpointStatusMinutes
	var stored chstore.EndpointStatusMinutes
	if s.endpointsBlobGet(ctx, key, &stored) {
		prev = &stored
	}
	// Haplar süs: okunamazsa "—" kalır, tablo düşmez (eski yan okuma kuralı).
	if next, serr := s.store.EndpointStatusIncremental(ctx, eq, rows, prev, now); serr == nil && next != nil {
		s.endpointsBlobSet(key, next, endpointsStatusTTL)
	}
	return rows, nil
}

// endpointsPriorValue — bir rotanın önceki dönemi; Calls 0 = trafiği yoktu
// (yeniden sorulmaz).
type endpointsPriorValue struct {
	Service string  `json:"s"`
	Path    string  `json:"p"`
	Calls   uint64  `json:"c,omitempty"`
	Errors  uint64  `json:"e,omitempty"`
	AvgMs   float64 `json:"a,omitempty"`
	P99Ms   float64 `json:"q,omitempty"`
}

// endpointsPriorKey — SAF: önceki dönem okumasının anahtarı. Sıra ve sınır
// sonucu değiştirmez (okuma rota anahtarıyla), o yüzden yok; görünümler
// paylaşır. ok=false → her seferinde okunur.
func endpointsPriorKey(prior chstore.EndpointsQuery, rows int, now time.Time) (string, bool) {
	if prior.UsesRawSpans() || rows > endpointsPriorRowsMax {
		return "", false
	}
	return "endpoints-prior:v1:" + fnvStr(chstore.EndpointsWindowID(prior.From, prior.To, now),
		prior.Service, prior.Search, strconv.FormatBool(prior.BySignature), string(prior.Entry)), true
}

// endpointsPriorRows — bu satırların önceki dönemi (calls / errors / avg / p99).
func (s *Server) endpointsPriorRows(ctx context.Context, eq chstore.EndpointsQuery, rows []chstore.EndpointRow) ([]chstore.EndpointRow, error) {
	prior := endpointsPriorQuery(eq, rows)
	key, ok := endpointsPriorKey(prior, len(rows), time.Now())
	if !ok || cache.IsNoop(s.cache) {
		return s.store.GetEndpoints(ctx, prior)
	}
	var stored []endpointsPriorValue
	s.endpointsBlobGet(ctx, key, &stored)
	missing := endpointsPriorMissing(stored, rows)
	if len(missing) > 0 {
		got, err := s.store.GetEndpoints(ctx, endpointsPriorQuery(eq, missing))
		if err != nil {
			return nil, err
		}
		stored = endpointsPriorMerge(stored, missing, got)
		if len(stored) <= endpointsPriorKeysMax {
			s.endpointsBlobSet(key, stored, endpointsPriorTTL)
		}
	}
	out := make([]chstore.EndpointRow, 0, len(stored))
	for _, v := range stored {
		if v.Calls > 0 {
			out = append(out, chstore.EndpointRow{Service: v.Service, Path: v.Path,
				Calls: v.Calls, Errors: v.Errors, AvgMs: v.AvgMs, P99Ms: v.P99Ms})
		}
	}
	return out, nil
}

// endpointsPriorMissing — SAF: önceki dönemi saklanmamış satırlar.
func endpointsPriorMissing(stored []endpointsPriorValue, rows []chstore.EndpointRow) []chstore.EndpointRow {
	have := make(map[[2]string]struct{}, len(stored))
	for _, v := range stored {
		have[[2]string{v.Service, v.Path}] = struct{}{}
	}
	var out []chstore.EndpointRow
	for _, r := range rows {
		if _, ok := have[[2]string{r.Service, r.Path}]; !ok {
			out = append(out, r)
		}
	}
	return out
}

// endpointsPriorMerge — SAF: sorulan her satır bir değer alır; trafiği olmayan
// da (Calls 0). Okumanın süzgeci servis × rota çarpımıdır, sorulmayan çift atılır.
func endpointsPriorMerge(stored []endpointsPriorValue, asked, got []chstore.EndpointRow) []endpointsPriorValue {
	idx := make(map[[2]string]chstore.EndpointRow, len(got))
	for _, r := range got {
		idx[[2]string{r.Service, r.Path}] = r
	}
	out := append(make([]endpointsPriorValue, 0, len(stored)+len(asked)), stored...)
	for _, a := range asked {
		r := idx[[2]string{a.Service, a.Path}]
		out = append(out, endpointsPriorValue{a.Service, a.Path, r.Calls, r.Errors, r.AvgMs, r.P99Ms})
	}
	return out
}
