package api

// host_logs.go — tek sunucunun son logları (spec §5).
//
//	GET /api/hosts/logs?host=&service=&from=&to=&severity=&limit=
//
// Rol kapısı yok (salt okunur drill-down). Yanıt /api/logs biçiminde +
// `source`: "server_logs" (ayrı tablo) ya da "logs" (ana log deposu).
//
//	anahtar kapalı / tablo yok         → s.logs, sunucu sayfasının bugünkü süzgeci
//	açık, satır var                    → server_logs
//	açık, boş, tablo pencereyi örtüyor → server_logs, boş liste ("olay yok")
//	açık, boş, tablo örtmüyor          → s.logs (cevap orada olabilir)
//	açık, host pencerede hiç yazmamış  → s.logs (işaretsiz, eski ajan)
//	açık, ClickHouse hatası            → degraded; log deposuna DÜŞMEZ
//
// Liste tabloyu ve ana depoyu BİRLEŞTİRMEZ. Tablo pencerenin başını örtmüyorsa
// satırların yanında `completeFrom` döner: o andan eski olaylar listede eksik
// olabilir (hostLogsCompleteFrom).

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
	// hostLogsCoverSlack — pencere başı ile kapsam başı arasındaki bu kadarlık
	// fark eksik sayılmaz (saklama ufku istek sürerken de ilerler).
	hostLogsCoverSlack = time.Minute

	hostLogsSourceTable = chstore.ServerLogsTable
	hostLogsSourceStore = "logs"
)

// hostLogsReader — store dikişi (testler sahte geçirir).
type hostLogsReader interface {
	ServerLogs(ctx context.Context, q chstore.ServerLogQuery) ([]chstore.LogRow, error)
	ServerLogsHostFirst(ctx context.Context, host string, from, to time.Time) (time.Time, bool, error)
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
	if n > 24 {
		return 24
	}
	return uint8(n) //nolint:gosec // 1..24
}

// hostLogsKey — SAF: cevabı değiştiren BÜTÜN girdiler (v0.5.187). Host ve
// servis uzunluk önekli: "a:b"+"c" ile "a"+"b:c" aynı anahtara düşmez.
func hostLogsKey(host string, f logstore.Filter, from, to, backend string, st chstore.ServerLogsState) string {
	return fmt.Sprintf("host-logs:h=%d.%s:svc=%d.%s:sev=%d:lim=%d:from=%s:to=%s:be=%s:on=%t:since=%d:ret=%s:ready=%t:unconf=%d",
		len(host), host, len(f.Service), f.Service, f.SeverityMin, f.Limit, from, to, backend,
		st.Settings.Enabled, st.Settings.EnabledSince.Unix(), st.Retention, st.TableReady, st.UnconfirmedAt.Unix())
}

// hostLogsCompleteFrom — SAF: tablo bu andan sonrası için bu sunucunun BÜTÜN
// loglarını taşır; öncesi için "burada yoksa yoktur" denemez:
//   - saklama ufku (öncesi silindi, okunmaz),
//   - anahtarın son açılışı (öncesi ana depoda; önceki açık dönemin satırları
//     tabloda durur, liste onları gösterir),
//   - tablonun hazır olduğunun doğrulanamadığı son an (yazım `logs`'a dönmüş
//     olabilir); şu an hazır değilse şimdi,
//   - sunucunun tablodaki ilk satırı (ajan işaretli sürüme o an geçti).
func hostLogsCompleteFrom(st chstore.ServerLogsState, first, now time.Time) time.Time {
	if !st.TableReady {
		return now
	}
	out := now.Add(-st.Retention)
	for _, t := range []time.Time{st.Settings.EnabledSince, st.UnconfirmedAt, first} {
		if t.After(out) {
			out = t
		}
	}
	return out.UTC()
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
			out, neverSeen, err := s.hostLogsFromTable(ctx, rd, host, f, st)
			if out != nil || err != nil {
				return out, err
			}
			out, err = s.hostLogsFromStore(ctx, f)
			if err != nil {
				return nil, err
			}
			if neverSeen {
				out["neverSeen"] = true
			}
			return out, nil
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

// hostLogsFromTable — out nil: cevap bu tabloda değil, ana depoya bakılır.
// neverSeen: tablo hazır, ama bu sunucunun saklama boyunca hiç satırı yok.
func (s *Server) hostLogsFromTable(ctx context.Context, rd hostLogsReader, host string, f logstore.Filter, st chstore.ServerLogsState) (out map[string]any, neverSeen bool, err error) {
	now := time.Now()
	horizon := now.Add(-st.Retention)
	from := f.From
	if from.Before(horizon) {
		from = horizon
	}
	if !f.To.After(from) {
		return nil, false, nil // pencere bütünüyle saklama dışında
	}
	out, neverSeen, err = s.readHostLogsTable(ctx, rd, host, f, st, from, now)
	switch {
	case err == nil:
		return out, neverSeen, nil
	case chstore.IsServerLogsTableMissing(err):
		return nil, false, nil // yazım da `logs`'a dönmüş durumda
	case errors.Is(err, context.Canceled):
		return nil, false, err
	}
	log.Printf("[server-logs] sunucu logları okunamadı (host=%q): %v", host, err)
	return s.hostLogsDegraded(hostLogsSourceTable, "server log table slow/unreachable"), false, nil
}

func (s *Server) readHostLogsTable(ctx context.Context, rd hostLogsReader, host string, f logstore.Filter, st chstore.ServerLogsState, from, now time.Time) (map[string]any, bool, error) {
	rows, err := rd.ServerLogs(ctx, chstore.ServerLogQuery{
		Host: host, Service: f.Service, From: from, To: f.To, SeverityMin: f.SeverityMin, Limit: f.Limit,
	})
	if err != nil {
		return nil, false, err
	}
	first, ever, err := rd.ServerLogsHostFirst(ctx, host, now.Add(-st.Retention), f.To)
	if err != nil || (!ever && len(rows) == 0) {
		return nil, err == nil && st.TableReady, err
	}
	completeFrom := hostLogsCompleteFrom(st, first, now)
	partial := completeFrom.Sub(f.From) > hostLogsCoverSlack
	if len(rows) == 0 {
		if partial {
			return nil, false, nil
		}
		// Süzgece uyan satır yok: sunucu bu pencerede başka bir şey yazmış mı?
		if _, inWindow, err := rd.ServerLogsHostFirst(ctx, host, from, f.To); err != nil || !inWindow {
			return nil, false, err
		}
	}
	out := s.hostLogsPayload(logstore.PageFromRows(rows), hostLogsSourceTable)
	if partial {
		out["completeFrom"] = completeFrom
	}
	return out, false, nil
}

// hostLogsFromStore — ana log deposu; /api/logs'un pencere dalıyla aynı bütçe
// ve bozulma davranışı.
func (s *Server) hostLogsFromStore(ctx context.Context, f logstore.Filter) (map[string]any, error) {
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
