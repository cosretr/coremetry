package api

// triage_export.go — v0.10.2692 (operatör: "Arayüzden export alabilmek"):
// Exceptions ve Problems listelerinin CSV dışa aktarımı.
//
//	GET /api/exception-groups/export.csv?<liste süzgeçleri>
//	GET /api/inbox/export.csv?<liste süzgeçleri>
//
// Ekrandaki süzgeçlerin aynısı, sayfalama hariç: Exceptions exceptionScopeServices
// + listExceptionGroupsPage'den, Problems inboxView'in derlemesinden okur; ikinci
// bir sorgu yolu yok (dosya ile ekran ayrışmasın). Rol kapısı YOK: satırlar
// listede zaten görünüyor (traces/export.csv duruşu). Değerler tam (maskeleme
// yok — operatör ilkesi). Önbelleğe girmez: açık tıklama, no-store.
//
// Tavan: Exceptions 15.000 (store okuması başına 3.000), Problems 500 (listenin
// kendi üst sınırı). Aşılırsa X-Coremetry-Truncated: 1 → arayüz bunu söyler.

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	exceptionExportChunk = 3000 // chstore.ListExceptionGroups satır tavanı
	exceptionExportMax   = 5 * exceptionExportChunk
	inboxExportMax       = 500 // inboxView'in kabul ettiği en büyük limit
)

func init() { registerRoutesExtra("triage-export", (*Server).registerTriageExportRoutes) }

func (s *Server) registerTriageExportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/exception-groups/export.csv", s.exportExceptionGroupsCSV)
	mux.HandleFunc("GET /api/inbox/export.csv", s.exportInboxCSV)
}

func (s *Server) exportExceptionGroupsCSV(w http.ResponseWriter, r *http.Request) {
	items, truncated, err := s.exceptionExportRows(r.Context(), r.URL.Query())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeTriageCSV(w, "exceptions", exceptionExportHeader, exceptionExportRecords(items), truncated)
}

// exceptionExportRows — süzgeçlere uyan grupların tamamı (tavana kadar),
// öncelikleriyle. Parça sınırında kayan satır iki kez yazılmaz (parmak izi).
func (s *Server) exceptionExportRows(ctx context.Context, q url.Values) ([]chstore.ExceptionGroup, bool, error) {
	svcs, scoped, err := s.exceptionScopeServices(ctx, q.Get("env"), q.Get("ownerTeam"), q.Get("sreTeam"))
	if err != nil || (scoped && len(svcs) == 0) {
		return nil, false, err
	}
	f := chstore.ExceptionGroupFilter{
		State: q.Get("state"), Service: q.Get("service"), Assignee: q.Get("assignee"),
		Search: strings.TrimSpace(q.Get("q")), Sort: q.Get("sort"), Dir: q.Get("dir"),
		MinOccurrences: uint64(max(parseInt(q.Get("minOccurrences"), 0), 0)),
		Services:       svcs, Limit: exceptionExportChunk,
	}
	// Öncelik sıralaması bütün küme üstünde, okumadan SONRA uygulanır.
	byPrio, prioDir := f.Sort == exceptionPrioritySortKey, f.Dir
	if byPrio {
		f.Sort, f.Dir = "firstSeen", "desc"
	}
	seen := map[string]bool{}
	var out []chstore.ExceptionGroup
	truncated := false
	for f.Offset = 0; f.Offset < exceptionExportMax; f.Offset += exceptionExportChunk {
		page, total, _, err := s.listExceptionGroupsPage(ctx, f, q)
		if err != nil {
			return nil, false, err
		}
		for _, g := range page {
			if !seen[g.Fingerprint] {
				seen[g.Fingerprint] = true
				g.Priority, g.PriorityReason, _ = exceptionPriorityMsg(g)
				out = append(out, g)
			}
		}
		truncated = total > exceptionExportMax
		if int64(f.Offset+exceptionExportChunk) >= total || len(page) == 0 {
			break
		}
	}
	if byPrio {
		sortExceptionGroupsByPriority(out, prioDir)
	}
	return out, truncated, nil
}

func (s *Server) exportInboxCSV(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("limit", strconv.Itoa(inboxExportMax))
	_, build := s.inboxView(q)
	body, err := build(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	items, truncated, err := inboxExportBody(body)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeTriageCSV(w, "problems", inboxExportHeader, inboxExportRecords(items), truncated)
}

// inboxExportBody — SAF: inboxView derlemesinin gövdesinden satırlar + tavan.
// Gövde şekli değişirse sessiz boş dosya yerine hata.
func inboxExportBody(body any) ([]InboxItem, bool, error) {
	m, ok := body.(map[string]any)
	if !ok {
		return nil, false, errors.New("problem listesi beklenmeyen biçimde döndü")
	}
	items, ok := m["items"].([]InboxItem)
	if !ok {
		return nil, false, errors.New("problem listesi satırsız döndü")
	}
	truncated, _ := m["truncated"].(bool)
	scanCapped, _ := m["scanCapped"].(bool)
	return items, truncated || scanCapped, nil
}

var exceptionExportHeader = []string{
	"fingerprint", "priority", "priority_reason", "service", "type", "message", "state",
	"first_seen", "last_seen", "resolved_at", "resolve_source",
	"occurrences", "occurrences_at_resolve", "spread_services", "assignee",
}

func exceptionExportRecords(items []chstore.ExceptionGroup) [][]string {
	out := make([][]string, 0, len(items))
	for _, g := range items {
		resolved := ""
		if g.ResolvedAt != nil {
			resolved = csvTime(*g.ResolvedAt)
		}
		out = append(out, []string{
			g.Fingerprint, g.Priority, g.PriorityReason, g.Service, g.Type, g.Message, g.State,
			csvTime(g.FirstSeen), csvTime(g.LastSeen), resolved, g.ResolveSource,
			strconv.FormatUint(g.Occurrences, 10), strconv.FormatUint(g.OccurrencesAtResolve, 10),
			strconv.Itoa(g.Spread), g.Assignee,
		})
	}
	return out
}

var inboxExportHeader = []string{
	"id", "display_id", "kind", "source", "priority", "priority_reason", "severity", "status",
	"service", "category", "title", "description", "rule_id", "metric", "value", "threshold",
	"started_at", "last_seen", "resolved_at", "event_count", "owner_team", "sre_team", "assignee", "clusters",
}

func inboxExportRecords(items []InboxItem) [][]string {
	out := make([][]string, 0, len(items))
	for _, it := range items {
		var rule, metric, value, threshold string
		if p := it.Problem; p != nil {
			rule, metric = p.RuleID, p.Metric
			value = strconv.FormatFloat(p.Value, 'g', -1, 64)
			threshold = strconv.FormatFloat(p.Threshold, 'g', -1, 64)
		}
		out = append(out, []string{
			it.ID, it.DisplayID, it.Kind, it.Source, it.Priority, it.PriorityReason, it.Severity, it.Status,
			it.Service, it.Category, it.Title, it.Description, rule, metric, value, threshold,
			csvTime(it.StartedAt), csvTime(it.LastSeen), csvTime(it.ResolvedAt), strconv.Itoa(it.EventCount),
			it.OwnerTeam, it.SRETeam, it.Assignee, strings.Join(it.Clusters, " "),
		})
	}
	return out
}

// csvTime — unix ns → RFC3339 UTC; 0 = boş (1970 yazılmaz).
func csvTime(ns int64) string {
	if ns <= 0 {
		return ""
	}
	return time.Unix(0, ns).UTC().Format(time.RFC3339)
}

// csvCell — tablo programı "=…", "+…", "-…", "@…" ile başlayan metni formül
// olarak ÇALIŞTIRIR; exception mesajı dışarıdan gelen metindir. Sayı aynen kalır.
func csvCell(v string) string {
	if v == "" || !strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return v
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return v
	}
	return "'" + v
}

func writeTriageCSV(w http.ResponseWriter, name string, header []string, records [][]string, truncated bool) {
	fname := fmt.Sprintf("coremetry-%s-%s.csv", name, time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+fname+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if truncated {
		w.Header().Set("X-Coremetry-Truncated", "1")
	}
	// BOM: Excel onsuz UTF-8'i yerel kod sayfası sanıp Türkçe harfleri bozar.
	_, _ = w.Write([]byte("\ufeff"))
	cw := csv.NewWriter(w)
	_ = cw.Write(header)
	for _, rec := range records {
		for i := range rec {
			rec[i] = csvCell(rec[i])
		}
		_ = cw.Write(rec)
	}
	cw.Flush()
}
