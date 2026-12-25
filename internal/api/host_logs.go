package api

// host_logs.go — tek sunucunun son logları (spec §5).
//
//	GET /api/hosts/logs?host=&service=&from=&to=&severity=&limit=
//
// Rol kapısı yok (salt okunur drill-down). Yanıt /api/logs biçiminde +
// `source`: "server_logs" (ayrı tablo) ya da "logs" (ana log deposu).
//
//	anahtar kapalı / tablo yok      → s.logs, sunucu sayfasının bugünkü süzgeci
//	açık, satır var                 → server_logs
//	açık, sonuç boş, host görülmüş  → server_logs, boş liste ("olay yok")
//	açık, host bu tabloda hiç yok   → s.logs (işaretsiz, eski ajan)
//	açık, ClickHouse hatası         → degraded; log deposuna DÜŞMEZ

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
)

func init() { registerRoutesExtra("host-logs", (*Server).registerHostLogsRoutes) }

func (s *Server) registerHostLogsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hosts/logs", s.getHostLogs)
}

const (
	hostLogsTTL          = 15 * time.Second
	hostLogsDefaultLimit = 10

	hostLogsSourceTable = chstore.ServerLogsTable
	hostLogsSourceStore = "logs"
)

// hostLogsReader — store dikişi (testler sahte geçirir).
type hostLogsReader interface {
	ServerLogs(ctx context.Context, q chstore.ServerLogQuery) ([]chstore.LogRow, error)
	ServerLogsHostSeen(ctx context.Context, host string, from, to time.Time) (bool, error)
}

var hostLogsReaderOf = func(s *Server) hostLogsReader {
	if s.store == nil {
		return nil
	}
	return s.store
}

// hostLogsFilter — SAF: sunucu sayfasının süzgeci (hostStackView.ts eventScope
// ile AYNI kural). Ajan kendi servis adıyla yazar, verilmezse bilgisayar
// adıyla; ad host adından farklıysa onu birden çok sunucu kullanabilir →
// host araması eklenir.
func hostLogsFilter(host, service string) logstore.Filter {
	if service == "" || service == host {
		return logstore.Filter{Service: host, SkipTotal: true}
	}
	return logstore.Filter{Service: service, Search: `host:"` + strings.ReplaceAll(host, `"`, "") + `"`, SkipTotal: true}
}

// hostLogsLimit — SAF: varsayılan 10, tavan ServerLogsMaxLimit.
func hostLogsLimit(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return hostLogsDefaultLimit
	}
	return min(n, chstore.ServerLogsMaxLimit)
}

// hostLogsSeverity — SAF: OTel SeverityNumber 0..24.
func hostLogsSeverity(raw string) uint8 {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	return uint8(min(n, 24)) //nolint:gosec // 1..24
}

// hostLogsKey — SAF: cevabı değiştiren BÜTÜN girdiler (v0.5.187). Host ve
// servis uzunluk önekli: "a:b"+"c" ile "a"+"b:c" aynı anahtara düşmez.
func hostLogsKey(host string, f logstore.Filter, from, to, backend string, st chstore.ServerLogsState) string {
	return fmt.Sprintf("host-logs:h=%d.%s:svc=%d.%s:sev=%d:lim=%d:from=%s:to=%s:be=%s:on=%t:since=%d:ret=%s",
		len(host), host, len(f.Service), f.Service, f.SeverityMin, f.Limit, from, to, backend,
		st.Settings.Enabled, st.Settings.EnabledSince.Unix(), st.Retention)
}

func (s *Server) getHostLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	host := strings.TrimSpace(q.Get("host"))
	if host == "" {
		writeJSONError(w, http.StatusBadRequest, "host is required")
		return
	}
	f := hostLogsFilter(host, strings.TrimSpace(q.Get("service")))
	f.SeverityMin = hostLogsSeverity(q.Get("severity"))
	f.Limit = hostLogsLimit(q.Get("limit"))
	f.From, f.To = parseFromTo(r, time.Hour)
	if !f.To.After(f.From) {
		writeJSONError(w, http.StatusBadRequest, "to must be after from")
		return
	}
	keyFrom, keyTo := snapLogsWindow(&f, q.Get("from"), q.Get("to"), hostLogsTTL)

	st := chstore.CurrentServerLogs()
	rd := hostLogsReaderOf(s)
	useTable := st.Settings.Enabled && rd != nil
	if !useTable && s.rejectLogQuerySyntax(w, f.Search, "") {
		return
	}
	key := hostLogsKey(host, f, keyFrom, keyTo, s.logs.Backend(), st)
	s.serveCached(w, r, key, hostLogsTTL, func(ctx context.Context) (any, error) {
		if useTable {
			out, done, err := s.hostLogsFromTable(ctx, rd, host, f, st)
			if done || err != nil {
				return out, err
			}
		}
		return s.hostLogsFromStore(ctx, f)
	})
}

// hostLogsPayload — /api/logs biçimi + kaynak alanları.
func (s *Server) hostLogsPayload(page *logstore.Page, source string) map[string]any {
	out := logsSearchPayload(page)
	out["source"] = source
	out["logsBackend"] = s.logs.Backend()
	return out
}

func (s *Server) hostLogsDegraded(source, reason string) map[string]any {
	out := s.hostLogsPayload(&logstore.Page{Logs: []*logstore.LogRecord{}}, source)
	out["degraded"], out["reason"] = true, reason
	return out
}

// hostLogsFromTable — done=false: cevap bu tabloda değil, ana depoya bakılır.
func (s *Server) hostLogsFromTable(ctx context.Context, rd hostLogsReader, host string, f logstore.Filter, st chstore.ServerLogsState) (map[string]any, bool, error) {
	from := f.From
	if horizon := time.Now().Add(-st.Retention); from.Before(horizon) {
		from = horizon
	}
	if !f.To.After(from) {
		return nil, false, nil // pencere bütünüyle saklama dışında
	}
	rows, err := rd.ServerLogs(ctx, chstore.ServerLogQuery{
		Host: host, Service: f.Service, From: from, To: f.To, SeverityMin: f.SeverityMin, Limit: f.Limit,
	})
	if err == nil && len(rows) == 0 {
		var seen bool
		if seen, err = rd.ServerLogsHostSeen(ctx, host, from, f.To); err == nil && !seen {
			return nil, false, nil
		}
	}
	switch {
	case err == nil:
		out := s.hostLogsPayload(logstore.PageFromRows(rows), hostLogsSourceTable)
		if since := st.Settings.EnabledSince; !since.IsZero() {
			out["enabledSince"] = since
		}
		return out, true, nil
	case chstore.IsServerLogsTableMissing(err):
		return nil, false, nil // yazım da `logs`'a dönmüş durumda
	case errors.Is(err, context.Canceled):
		return nil, true, err
	}
	log.Printf("[server-logs] sunucu logları okunamadı (host=%q): %v", host, err)
	return s.hostLogsDegraded(hostLogsSourceTable, "server log table slow/unreachable"), true, nil
}

// hostLogsFromStore — ana log deposu; /api/logs'un pencere dalıyla aynı bütçe
// ve bozulma davranışı.
func (s *Server) hostLogsFromStore(ctx context.Context, f logstore.Filter) (any, error) {
	page, err := logstore.SearchWithTimeout(ctx, s.logs, f, logsSearchBudget)
	if err != nil {
		if errors.Is(err, logstore.ErrBackendSlow) {
			log.Printf("[logs] host logs degraded (backend=%s, service=%q): %v", s.logs.Backend(), f.Service, err)
			return s.hostLogsDegraded(hostLogsSourceStore, "log backend slow/unreachable"), nil
		}
		return nil, logsQueryErr(err, f.Search)
	}
	s.attachLogExceptions(page)
	return s.hostLogsPayload(page, hostLogsSourceStore), nil
}
