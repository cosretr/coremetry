package api

// cosre_inbox_open.go — CoSRE Login Briefing Faz 1 (operatör kararı 2026-10-31):
// open_problems aracı, list_my_services açık-konu sayısı ve briefing kalem 6
// Service sayfası şeridinin (ServiceAttentionStrip → GET /api/inbox) AYNI
// çekirdeğini okur: inboxView (problems + exception/httperror grupları +
// anomaliler, aynı süzgeç / oluşum tabanı / öncelik). İkinci bir okuma
// yazılmaz — burada yalnız sorgu parametresi kurulur ve satır araç şekline
// çevrilir. Rota yok (HTTP'siz dikiş, mcptools.Deps.InboxOpen).
//
// Bilinen fark: şerit ayrıca istemci tarafında "problem değil" kararlı
// imzaları (problemVerdict.ts filterByVerdictView) gizler; o süzgeç sunucuda
// değil, burada da uygulanmaz.

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// inboxOpenValues — mcptools sorgusu → /api/inbox parametreleri (status=open).
// v0.10.2482 — türler Problems listesinin / rozetinin varsayılanı (Incidents
// ana anahtarına göre); q.AllKinds eski kümeyi (kind yok = tüm sözlük) okur.
func inboxOpenValues(q mcptools.InboxOpenQuery) url.Values {
	return inboxOpenValuesFor(q, chstore.IncidentsEnabled())
}

// cosreInboxKinds — v0.10.2598: CoSRE "açık problemler" kümesi Problems
// sayfasının varsayılanından AYRILDI. Sayfa tüm türleri varsayılan açtı
// (operatör 2026-12-06); sohbetin "açık problemler" cevabı v0.10.2482'deki
// gibi Problem (+ Incidents açıkken incident) okur — exception / anomali
// satırları AllKinds ile gelir.
func cosreInboxKinds(incidentsOn bool) []string {
	if incidentsOn {
		return []string{"problem", "incident"}
	}
	return []string{"problem"}
}

// inboxOpenValuesFor — SAF.
func inboxOpenValuesFor(q mcptools.InboxOpenQuery, incidentsOn bool) url.Values {
	v := url.Values{}
	v.Set("status", "open")
	if !q.AllKinds {
		v.Set("kind", strings.Join(cosreInboxKinds(incidentsOn), ","))
	}
	limit := q.Limit
	if limit <= 0 || limit > mcptools.InboxOpenScan {
		limit = mcptools.InboxOpenScan
	}
	v.Set("limit", strconv.Itoa(limit))
	if q.Team != "" {
		v.Set("team", q.Team)
	}
	if q.Service != "" {
		v.Set("service", q.Service)
	}
	if q.Env != "" {
		v.Set("env", q.Env)
	}
	return v
}

// inboxRowHref — SAF: frontend/src/lib/inboxHref.ts inboxItemHref'in Go eşi.
func inboxRowHref(it InboxItem) string {
	switch {
	case it.Kind == "problem" && it.Problem != nil:
		return "/problems?problem=" + url.QueryEscape(it.Problem.ID)
	case (it.Kind == "exception" || it.Kind == "httperror") && it.Exception != nil:
		return "/problems?exc=" + url.QueryEscape(it.Exception.Fingerprint)
	case it.Kind == "anomaly" && it.Anomaly != nil:
		return "/inbox?anomaly=" + url.QueryEscape(it.Anomaly.ID)
	case it.Kind == "incident" && it.Incident != nil:
		return "/incident?id=" + url.QueryEscape(it.Incident.ID)
	}
	return ""
}

// inboxRowsFrom — SAF: InboxItem → araç satırı.
func inboxRowsFrom(items []InboxItem) []mcptools.InboxRow {
	out := make([]mcptools.InboxRow, 0, len(items))
	for _, it := range items {
		out = append(out, mcptools.InboxRow{
			ID: it.ID, Kind: it.Kind, Priority: it.Priority, Severity: it.Severity, Service: it.Service,
			Title: it.Title, Reason: mcptools.InboxReason(it.PriorityReason, it.Title),
			Status: it.Status, StartedAtNs: it.StartedAt, SinceUnix: it.StartedAt / 1e9, PageURL: inboxRowHref(it),
			Linked: inboxLinkedEntities(it),
		})
	}
	return out
}

// inboxLinkedEntities — SAF (v0.10.2473): katlanan kümede satırın kendi
// Problem'i dışındaki üyelerin FARKLI varlık adları (üye sırası). Küme yoksa nil.
func inboxLinkedEntities(it InboxItem) []string {
	if it.Cluster == nil || it.Problem == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range it.Cluster.Members {
		if m.ProblemID == it.Problem.ID || m.Name == "" || seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		out = append(out, m.Name)
	}
	return out
}

// inboxOpen — mcptools.InboxOpenReader: inbox çekirdeğini önbelleksiz koşar
// (araç kendi Memo'sunu, worker kendi tikini taşır).
//
// v0.10.1694 (operator-reported) — q.Attention: servis sayfası şeridinin
// kümesi. Okuma şeridin /api/inbox isteğiyle AYNI önbellek girdisinden
// (cachedJSON, aynı anahtar → aynı gövde) ve şeridin istemci süzgeci
// (serviceAttentionItems) sunucuda uygulanır; Total = şeridin "N açık konu"su.
func (s *Server) inboxOpen(ctx context.Context, q mcptools.InboxOpenQuery) (mcptools.InboxOpenResult, error) {
	if q.Attention {
		return s.inboxOpenAttention(ctx, q)
	}
	_, build := s.inboxView(inboxOpenValues(q))
	raw, err := build(ctx)
	if err != nil {
		return mcptools.InboxOpenResult{}, err
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return mcptools.InboxOpenResult{}, fmt.Errorf("inbox: beklenmeyen gövde %T", raw)
	}
	items, _ := m["items"].([]InboxItem)
	total, _ := m["total"].(int)
	capped, _ := m["scanCapped"].(bool)
	truncated, _ := m["truncated"].(bool)
	counts, _ := m["counts"].(map[string]int)
	return mcptools.InboxOpenResult{Rows: inboxRowsFrom(items), Total: total, ScanCapped: capped, Truncated: truncated,
		Signals: counts["anomaly"]}, nil
}
