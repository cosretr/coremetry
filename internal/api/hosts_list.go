package api

// hosts_list.go — GET /api/hosts gövdesi ve satır tavanı (Host'lar planı
// dilim 4, operatör onayı 2026-12-25).
//
// Liste eskiden CPU'ya göre ilk 2000 satırda SESSİZCE kesiliyordu: ilk atılan
// en düşük CPU'lu, yani susmuş host'tu. Artık:
//   - gövde `total` ve `truncated` taşır, sayfa kesintiyi cümlede yazar;
//   - satır atılacaksa önce kendi sorunu olan, sonra susmuş, sonra servisinde
//     açık problem olan host kalır; gerisi CPU sırasıyla dolar;
//   - ek okuma (dikkat + açık problem) yalnız tavan aşılınca, listenin zaten
//     kullandığı önbellek yuvalarından yapılır.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	hostsKeepBudget = 3 * time.Second
	// hostsKeepReadTimeout — okumanın kendi süresi; listenin beklemesinden bağımsız.
	hostsKeepReadTimeout = 15 * time.Second
	// Gövdedeki `gaps` değerleri.
	hostsGapSeries = "series_cap"   // tek okuma seri tavanına çarptı: bazı host'lar hiç gelmedi
	hostsGapOlder  = "older_unread" // aralığın eski kısmı okunamadı: susmuş host'lar eksik
	hostsGapKeep   = "keep_unread"  // tavan aşıldı ve dikkat isteyenler bilinmiyordu
	// v0.10.2720 — düşen okuma sayfayı boşaltmaz, eksik bölüm adıyla söylenir.
	hostsGapCPU     = "cpu_unread"
	hostsGapMemory  = "memory_unread"
	hostsGapLimit   = "limit_unread"  // bellek yüzdesi
	hostsGapSystem  = "system_unread" // system.*: sunucunun kendi değerleri
	hostsGapSeen    = "seen_unread"   // son ölçüm zamanı
	hostsGapPartial = "partial"       // kaynak kendisi "eksik yanıt" dedi
)

// HostList — GET /api/hosts.
type HostList struct {
	Hosts []chstore.HostRow `json:"hosts"`
	// Total — tavandan önce görülen host sayısı; Gaps'te series_cap varsa alt sınır.
	Total     int      `json:"total"`
	Truncated bool     `json:"truncated"`
	Gaps      []string `json:"gaps,omitempty"`
	// Stale — yeni okuma tam değildi, bu eldeki son tam liste (hosts_list_last.go).
	Stale *HostListStale `json:"stale,omitempty"`
}

// hostKeep — satır atılırken korunacaklar. nil = bilinmiyor.
type hostKeep struct {
	own      map[string]bool // host ya da pod adı: kendi sorunu
	services map[string]bool // açık servis problemi
}

func (k *hostKeep) ownProblem(r chstore.HostRow) bool { return k != nil && k.own[r.Host] }

func (k *hostKeep) serviceProblem(r chstore.HostRow) bool {
	return k != nil && slices.ContainsFunc(r.Services, func(s string) bool { return k.services[s] })
}

// markBatchHosts — SAF. Batch işi bitince pod'u kapanır ve verisi kesilir: bu
// bir arıza değildir (operatör 2026-12-26). Üstünde batch olmayan bir servis de
// koşan host ve makinenin kendisi (system.*) işaretlenmez.
func markBatchHosts(rows []chstore.HostRow, isBatch func(string) bool) {
	for i := range rows {
		r := &rows[i]
		machine := r.HostLevel && r.App == nil
		r.Batch = !machine && len(r.Services) > 0 &&
			!slices.ContainsFunc(r.Services, func(s string) bool { return !isBatch(s) })
	}
}

// newHostList — SAF: tavan + dürüst sayım. keep yalnız satır atılacaksa çağrılır.
func newHostList(rows []chstore.HostRow, gaps []string, limit int, keep func() *hostKeep) *HostList {
	out := &HostList{Hosts: rows, Total: len(rows), Gaps: gaps}
	if len(rows) > limit {
		k := keep()
		if k == nil {
			out.Gaps = append(slices.Clone(gaps), hostsGapKeep)
		}
		out.Hosts = capHostRows(rows, k, limit)
	}
	out.Truncated = len(out.Hosts) < out.Total || slices.Contains(gaps, hostsGapSeries)
	return out
}

// hostRowTier — SAF: satırların yer alma sırası. Önce üstünde enstrümante süreç
// olmayan sunucular, sonra kendi problemi olanlar, sonra makinenin kendi
// değerini taşıyan öbür satırlar (system.* basan pod'lar da böyledir; binlercesi
// problemli bir pod'u listeden atmasın), en sonda kalan pod'lar.
func hostRowTier(r chstore.HostRow, keep *hostKeep) int {
	switch {
	case r.HostLevel && r.App == nil:
		return 0
	case keep.ownProblem(r):
		return 1
	case r.HostLevel:
		return 2
	}
	return 3
}

// capHostRows — SAF: rows CPU'ya göre azalan gelir ve öyle döner.
func capHostRows(rows []chstore.HostRow, keep *hostKeep, limit int) []chstore.HostRow {
	if len(rows) <= limit {
		return rows
	}
	var tiers [4][]int
	for i, r := range rows {
		t := hostRowTier(r, keep)
		tiers[t] = append(tiers[t], i)
	}
	var picked []int
	for _, idx := range tiers {
		picked = append(picked, pickHostRows(rows, idx, keep, limit-len(picked))...)
	}
	sort.Ints(picked)
	out := make([]chstore.HostRow, len(picked))
	for n, i := range picked {
		out[n] = rows[i]
	}
	return out
}

// pickHostRows — SAF: idx'ten en çok limit satır. Susmuş
// host'lar kalan yerin en çok yarısını alır (yayın sonrası kapanan yüzlerce pod
// çalışanları listeden atmasın); taşarsa en son susan kalır.
func pickHostRows(rows []chstore.HostRow, idx []int, keep *hostKeep, limit int) []int {
	if len(idx) <= limit {
		return idx
	}
	var own, silent, service, rest, ended []int
	for _, i := range idx {
		switch r := rows[i]; {
		case keep.ownProblem(r):
			own = append(own, i)
		case !r.Up && r.Batch: // biten iş: yer kalırsa
			ended = append(ended, i)
		case !r.Up:
			silent = append(silent, i)
		case keep.serviceProblem(r):
			service = append(service, i)
		default:
			rest = append(rest, i)
		}
	}
	sort.SliceStable(silent, func(a, b int) bool { return rows[silent[a]].LastSeen > rows[silent[b]].LastSeen })
	picked := own[:min(len(own), limit)]
	room := limit - len(picked)
	nSilent := min(len(silent), max((room+1)/2, room-len(service)-len(rest)))
	picked = append(slices.Clone(picked), silent[:nSilent]...)
	for _, i := range slices.Concat(service, rest, ended) {
		if len(picked) == limit {
			break
		}
		picked = append(picked, i)
	}
	return picked
}

// hostsToKeep — sayfanın "Dikkat" sütunuyla aynı iki okuma, aynı yuvalardan.
// Biri düşerse öteki yine kullanılır; ikisi de düşerse nil.
func (s *Server) hostsToKeep(ctx context.Context, src metricSource, from, to time.Time) *hostKeep {
	return keepWithin(ctx, hostsKeepBudget,
		func(ctx context.Context) ([]HostAttention, error) { return s.hostAttentionCached(ctx, src, from, to) },
		s.hostProblemsCached)
}

// keepWithin — iki okuma birlikte başlar, liste en çok budget kadar bekler.
// Okumalar sayfanın kendi uçlarıyla aynı uçuşu (singleflight) ve yuvayı paylaşır:
// kısa süre onlara VERİLMEZ, yoksa listenin sabırsızlığı o uçları da düşürür ve
// hatayı önbelleğe yazardı. Geç kalan okuma arkada biter, yuvayı doldurur.
func keepWithin(ctx context.Context, budget time.Duration,
	attention func(context.Context) ([]HostAttention, error), problems func(context.Context) (*HostProblems, error)) *hostKeep {
	attCh := detached(ctx, attention)
	probCh := detached(ctx, problems)
	timer := time.NewTimer(budget)
	defer timer.Stop()
	late := fmt.Errorf("not ready in %s", budget)
	att, prob := readResult[[]HostAttention]{err: late}, readResult[*HostProblems]{err: late}
	for wait := 2; wait > 0; wait-- {
		select {
		case att = <-attCh:
		case prob = <-probCh:
		case <-timer.C:
			wait = 0
		}
	}
	if att.err != nil || prob.err != nil {
		log.Printf("[hosts] list is over its cap and attention could not be fully read: attention=%v problems=%v", att.err, prob.err)
		if att.err != nil && prob.err != nil {
			return nil
		}
	}
	return foldHostKeep(att.v, prob.v)
}

type readResult[T any] struct {
	v   T
	err error
}

// detached — okumayı isteğin iptalinden bağımsız, kendi süresiyle başlatır.
func detached[T any](ctx context.Context, read func(context.Context) (T, error)) <-chan readResult[T] {
	ch := make(chan readResult[T], 1)
	go func() {
		var out readResult[T]
		defer func() {
			if p := recover(); p != nil { // istek dışı goroutine: panik süreci düşürürdü
				out.err = fmt.Errorf("panic: %v", p)
			}
			ch <- out
		}()
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hostsKeepReadTimeout)
		defer cancel()
		out.v, out.err = read(rctx)
	}()
	return ch
}

// foldHostKeep — SAF.
func foldHostKeep(att []HostAttention, prob *HostProblems) *hostKeep {
	k := &hostKeep{own: map[string]bool{}, services: map[string]bool{}}
	for _, a := range att {
		if len(a.Items) > 0 {
			k.own[a.Host] = true
		}
	}
	if prob != nil {
		for _, p := range prob.Items {
			if p.Pod != "" {
				k.own[p.Pod], k.own[podHostname(p.Pod)] = true, true
			} else {
				k.services[p.Service] = true
			}
		}
	}
	return k
}

// hostAttentionCached — /api/hosts/attention'ın yuvası.
func (s *Server) hostAttentionCached(ctx context.Context, src metricSource, from, to time.Time) ([]HostAttention, error) {
	body, _, err := s.cachedJSON(ctx, hostAttentionKey(src, from, to), hostAttentionTTL, false, func(ctx context.Context) (any, error) {
		return buildHostAttention(ctx, src, to)
	})
	if err != nil {
		return nil, err
	}
	var out []HostAttention
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("host attention: %w", err)
	}
	return out, nil
}
