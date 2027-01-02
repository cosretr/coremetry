package api

// service_backtrace.go — servisin çağıranları (Backtrace sekmesi ve /service/backtrace).
//
// api.go'dan taşındı. Yanıt iki okumadan kurulur: `callers` en çok çağrı yapan
// `limit` kırılım satırı, `services` + `totals` ise çağıran servis başına ve genel
// toplamlar. Toplamları önyüz kırılımdan TOPLAMAZ: kırılım LIMIT'li, liste kesildiğinde
// servis değeri eksik kalır ve az çağıran servis hiç görünmez. `truncated` kesilmeyi
// söyler; sessiz eksik liste yok.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("service-backtrace", (*Server).registerServiceBacktraceRoutes) }

func (s *Server) registerServiceBacktraceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/services/{name}/backtrace", s.getServiceBacktrace)
}

type serviceBacktraceResponse struct {
	Service string `json:"service"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	// Callers — kırılım satırları: servis × host / instance × istemci IP × user-agent.
	Callers []chstore.CallerRow `json:"callers"`
	// Services / Totals — kırılımın LIMIT'inden bağımsız toplamlar.
	Services []chstore.CallerServiceSummary `json:"services"`
	Totals   chstore.CallerTotals           `json:"totals"`
	// Truncated — Callers listesi kesildi (Totals.Rows satırın bir kısmı geldi).
	Truncated bool `json:"truncated"`
}

// backtraceTruncated — SAF. İki okuma arasında yeni kova yazılabilir; tavana
// değmemiş bir liste yalnız bu yüzden "kesildi" sayılmaz.
func backtraceTruncated(rows, limit int, total uint64) bool {
	return rows >= limit && total > uint64(rows)
}

// getServiceBacktrace — 60 sn önbellek: çağıran kimlikleri oturum ölçeğinde sabit,
// bir dakikalık bayatlık "kim çağırıyor" sorusunu değiştirmez.
func (s *Server) getServiceBacktrace(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		http.Error(w, "service name required", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	since := parseDuration(q.Get("since"), time.Hour)
	from, to := parseTime(q.Get("from")), parseTime(q.Get("to"))
	if from.IsZero() {
		from = time.Now().Add(-since)
	}
	if to.IsZero() {
		to = time.Now()
	}
	limit := parseInt(q.Get("limit"), 100)
	if limit <= 0 || limit > 500 {
		limit = 100 // ReadServiceCallersAgg ile aynı kelepçe
	}

	// v3 — services / totals / truncated eklendi; eski biçimli önbellek gövdesi yeni sayfaya gitmez.
	key := fmt.Sprintf("service-backtrace:v3:svc=%s:since=%s:from=%s:to=%s:limit=%d",
		name, q.Get("since"), q.Get("from"), q.Get("to"), limit)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		res := serviceBacktraceResponse{Service: name, From: from.UnixNano(), To: to.UnixNano()}
		g, gctx := errgroup.WithContext(ctx)
		g.Go(func() (err error) {
			res.Callers, err = s.store.ReadServiceCallersAgg(gctx, name, from, to, limit)
			return err
		})
		g.Go(func() (err error) {
			res.Services, res.Totals, err = s.store.ReadServiceCallerSummary(gctx, name, from, to)
			return err
		})
		if err := g.Wait(); err != nil {
			return nil, err
		}
		res.Truncated = backtraceTruncated(len(res.Callers), limit, res.Totals.Rows)
		return res, nil
	})
}
