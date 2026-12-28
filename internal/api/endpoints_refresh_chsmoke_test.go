//go:build chsmoke

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cache/cachetest"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/config"
)

// TestCHSmokeEndpointsRefresh — GET /api/endpoints'in art arda hesapları
// GERÇEK ClickHouse'ta: saklanan dakikalar ve önceki dönemle kurulan satırlar,
// hiçbir şey saklamayan eski okumalarınkiyle aynı.
func TestCHSmokeEndpointsRefresh(t *testing.T) {
	addr := os.Getenv("CH_SMOKE_ADDR")
	if addr == "" {
		t.Skip("CH_SMOKE_ADDR verilmedi — gerçek CH testi atlanıyor")
	}
	st, err := chstore.New(config.CHConfig{Addr: addr, Database: "default", DialTimeout: "10s"}, config.RetentionConfig{})
	if err != nil {
		t.Fatalf("şema kurulamadı: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	stamp := fmt.Sprintf("er%d", time.Now().UnixNano())
	conn := st.Conn()
	// 7 saat: pencere (3 sa) ile önceki dönem dolu. Hacim, aynı veritabanındaki
	// başka duman testlerinin rotalarını ilk sıralardan indirecek kadar.
	if err := conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code, http_route, http_method, http_status)
		SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)), 'x', concat('%[1]s-', toString(number %% 4)), 'server',
		       now64(9) - toIntervalSecond(420 + cityHash64(number) %% 25200), 5000000, if(number %% 13 = 0, 'error', 'ok'),
		       concat('/r/', toString(toUInt32(sqrt(cityHash64(number, 1) %% 900)))), 'GET', if(number %% 13 = 0, 500, 200)
		FROM numbers(600000)`, stamp)); err != nil {
		t.Fatal(err)
	}
	s := &Server{store: st, cache: cachetest.NewMem(), l1: newL1Cache(8), stats: newCacheStats()}
	for round := 0; round < 3; round++ {
		now := time.Now()
		eq := endpointsDefaultQuery(now)
		eq.Limit = 40 + 10*round // ilk turdan sonra yeni rotalar girer
		got, err := s.endpointsWithStatus(ctx, eq)
		if err != nil {
			t.Fatal(err)
		}
		want, err := st.GetEndpoints(ctx, eq)
		if err != nil {
			t.Fatal(err)
		}
		// Aynı veritabanında başka testlerin rotaları da olabilir: dolu hap ve
		// method kendi satırlarımızda aranır.
		own := 0
		for _, r := range got {
			if strings.HasPrefix(r.Service, stamp) && r.Http2xx > 0 && r.Method == "GET" {
				own++
			}
		}
		if len(got) != eq.Limit || own < 20 {
			t.Fatalf("tur %d: %d satır, %d kendi dolu satırımız", round, len(got), own)
		}
		for i := range got {
			g, w := got[i], want[i]
			if g.Service != w.Service || g.Path != w.Path || g.Calls != w.Calls || g.Http2xx != w.Http2xx || g.Http5xx != w.Http5xx ||
				!reflect.DeepEqual(g.Methods, w.Methods) || !reflect.DeepEqual(g.Sparkline, w.Sparkline) {
				t.Fatalf("tur %d satır %d:\n yeni %+v\n eski %+v", round, i, g, w)
			}
		}
		prior, err := s.endpointsPriorRows(ctx, eq, got)
		if err != nil {
			t.Fatal(err)
		}
		old, err := st.GetEndpoints(ctx, endpointsPriorQuery(eq, got))
		if err != nil {
			t.Fatal(err)
		}
		type val struct {
			calls, errors uint64
			avg           float64
		}
		// Yalnız listedeki satırlar kıyaslanır: birleştirme anahtarladır.
		pick := func(rows []chstore.EndpointRow) map[string]val {
			all := map[string]val{}
			for _, r := range rows {
				all[r.Service+r.Path] = val{r.Calls, r.Errors, r.AvgMs}
			}
			out := map[string]val{}
			for _, r := range got {
				out[r.Service+r.Path] = all[r.Service+r.Path]
			}
			return out
		}
		if g, w := pick(prior), pick(old); !reflect.DeepEqual(g, w) {
			t.Fatalf("tur %d önceki dönem:\n yeni %v\n eski %v", round, g, w)
		}
		if b, _ := json.Marshal(prior); round == 0 && len(b) < 1000 {
			t.Fatalf("önceki dönem boş: %s", b)
		}
		time.Sleep(50 * time.Millisecond) // ara değerler ayrık yazılır
	}
	mem := s.cache.(*cachetest.Mem)
	for _, p := range []string{"endpoints-status:", "endpoints-prior:"} {
		if raw, _ := mem.ScanPrefix(ctx, p); len(raw) == 0 {
			t.Errorf("%s hiç saklanmadı: test yeni yolu koşmuyor", p)
		}
	}
}
