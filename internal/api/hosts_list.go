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
	// Gövdedeki `gaps` değerleri.
	hostsGapSeries = "series_cap"   // tek okuma seri tavanına çarptı: bazı host'lar hiç gelmedi
	hostsGapOlder  = "older_unread" // aralığın eski kısmı okunamadı: susmuş host'lar eksik
	hostsGapKeep   = "keep_unread"  // tavan aşıldı ve dikkat isteyenler bilinmiyordu
)

// HostList — GET /api/hosts.
type HostList struct {
	Hosts []chstore.HostRow `json:"hosts"`
	// Total — tavandan önce görülen host sayısı; Gaps'te series_cap varsa alt sınır.
	Total     int      `json:"total"`
	Truncated bool     `json:"truncated"`
	Gaps      []string `json:"gaps,omitempty"`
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

// capHostRows — SAF: rows CPU'ya göre azalan gelir ve öyle döner. Susmuş
// host'lar kalan yerin en çok yarısını alır (yayın sonrası kapanan yüzlerce pod
// çalışanları listeden atmasın); taşarsa en son susan kalır.
func capHostRows(rows []chstore.HostRow, keep *hostKeep, limit int) []chstore.HostRow {
	if len(rows) <= limit {
		return rows
	}
	var own, silent, service, rest []int
	for i, r := range rows {
		switch {
		case keep.ownProblem(r):
			own = append(own, i)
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
	for _, i := range append(service, rest...) {
		if len(picked) == limit {
			break
		}
		picked = append(picked, i)
	}
	sort.Ints(picked)
	out := make([]chstore.HostRow, len(picked))
	for n, i := range picked {
		out[n] = rows[i]
	}
	return out
}

// hostsToKeep — sayfanın "Dikkat" sütunuyla aynı iki okuma, aynı yuvalardan.
// Biri düşerse öteki yine kullanılır; ikisi de düşerse nil.
func (s *Server) hostsToKeep(ctx context.Context, src metricSource, from, to time.Time) *hostKeep {
	ctx, cancel := context.WithTimeout(ctx, hostsKeepBudget)
	defer cancel()
	att, attErr := s.hostAttentionCached(ctx, src, from, to)
	prob, probErr := s.hostProblemsCached(ctx)
	if attErr != nil || probErr != nil {
		log.Printf("[hosts] list is over its cap and attention could not be fully read: attention=%v problems=%v", attErr, probErr)
		if attErr != nil && probErr != nil {
			return nil
		}
	}
	return foldHostKeep(att, prob)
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
