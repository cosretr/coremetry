package logstore

// v1.0.46 — operatör bildirimi (prod): yüzlerce data stream'li kümede servis
// seçilmemiş sorgular bütün backing indeks adlarını istek satırına yazıyordu;
// Elasticsearch 400 "An HTTP line is larger than 4096 bytes" dönüyordu.
// Taklit sunucu gerçek sınırı uygular (http.max_initial_line_length = 4096).

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type longLineES struct {
	mu       sync.Mutex
	tooLong  []string
	searches []string
	mappings []string
	bodies   []string
	pits     []string
	caps     []string
	names    []string
}

func (st *longLineES) handler(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	st.mu.Lock()
	defer st.mu.Unlock()
	if line := r.Method + " " + r.RequestURI + " HTTP/1.1"; len(line) > 4096 {
		st.tooLong = append(st.tooLong, r.URL.Path[len(r.URL.Path)-20:])
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":{"type":"too_long_http_line_exception","reason":"An HTTP line is larger than 4096 bytes."},"status":400}`))
		return
	}
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/_cat/indices"):
		rows := make([]string, len(st.names))
		for i, n := range st.names {
			rows[i] = fmt.Sprintf(`{"index":%q}`, n)
		}
		_, _ = w.Write([]byte("[" + strings.Join(rows, ",") + "]"))
	case strings.HasSuffix(p, "/_mapping"):
		st.mappings = append(st.mappings, p)
		parts := strings.Split(strings.Trim(strings.TrimSuffix(p, "/_mapping"), "/"), ",")
		rows := make([]string, len(parts))
		for i, n := range parts {
			rows[i] = fmt.Sprintf(`%q:{"mappings":{"properties":{"f_%s":{"type":"keyword"}}}}`, n, strings.NewReplacer(".", "_", "-", "_").Replace(n))
		}
		_, _ = w.Write([]byte("{" + strings.Join(rows, ",") + "}"))
	case strings.HasSuffix(p, "/_pit"):
		if r.Method == http.MethodPost { // DELETE kapatmadır
			st.pits = append(st.pits, p)
		}
		_, _ = w.Write([]byte(`{"id":"pit-1"}`))
	case strings.HasSuffix(p, "/_field_caps"):
		st.caps = append(st.caps, p)
		typ := "text"
		if strings.Contains(p, "service-399") {
			typ = "keyword"
		}
		_, _ = fmt.Fprintf(w, `{"indices":[],"fields":{"trace.id":{%q:{"type":%q,"searchable":true,"aggregatable":%t}}}}`, typ, typ, typ == "keyword")
	case strings.HasSuffix(p, "/_msearch"):
		st.bodies = append(st.bodies, string(raw))
		_, _ = w.Write([]byte(`{"responses":[{"hits":{"total":{"value":0}},"aggregations":{}}]}`))
	case strings.HasSuffix(p, "/_search"):
		st.searches = append(st.searches, p)
		st.bodies = append(st.bodies, string(raw))
		_, _ = w.Write([]byte(`{"hits":{"total":{"value":0,"relation":"eq"},"hits":[]},"aggregations":{}}`))
	default:
		_, _ = w.Write([]byte(`{"version":{"number":"8.15.0"},"tagline":"You Know, for Search"}`))
	}
}

func newLongLineES(t *testing.T, streams int) (*ESStore, *longLineES) {
	t.Helper()
	st := &longLineES{}
	day := time.Now().UTC().Add(-48 * time.Hour).Format("2006.01.02")
	for i := 0; i < streams; i++ {
		st.names = append(st.names, fmt.Sprintf(".ds-app-example-service-%03d-prod-%s-000003", i, day))
	}
	srv := httptest.NewServer(http.HandlerFunc(st.handler))
	t.Cleanup(srv.Close)
	es, err := NewES(ESConfig{Addresses: []string{srv.URL}, Index: "app-*"})
	if err != nil {
		t.Fatal(err)
	}
	return es, st
}

func TestLongIndexListFitsRequestLine(t *testing.T) {
	es, st := newLongLineES(t, 400)
	ctx := context.Background()
	f := lastMinutes(15)

	if _, err := es.Search(ctx, f); err != nil {
		t.Fatalf("arama: %v", err)
	}
	fc := f
	fc.WantCursor = true
	if _, err := es.Search(ctx, fc); err != nil {
		t.Fatalf("sayfalı arama: %v", err)
	}
	if _, err := es.FieldStats(ctx, f, "level", 5); err != nil {
		t.Fatalf("alan dağılımı: %v", err)
	}
	rep, err := es.TraceContextDiagnostics(ctx)
	if err != nil || !rep.Available {
		t.Fatalf("trace bağlamı: %v %+v", err, rep)
	}
	if _, err := es.VerifyPatterns(ctx, []PatternSpec{{Tokens: []string{"timeout"}}}, f.From, f.To); err != nil {
		t.Fatalf("kalıp doğrulama: %v", err)
	}
	res, err := es.ListFieldsBounded(ctx)
	if err != nil {
		t.Fatalf("alan listesi: %v", err)
	}
	if res.Total != 400 {
		t.Fatalf("mapping parçaları eksik birleşti: %d alan, 400 beklenir", res.Total)
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.tooLong) > 0 {
		t.Fatalf("istek satırı 4096 baytı aşan çağrılar: %v", st.tooLong)
	}
	if len(st.searches) == 0 || !strings.HasPrefix(st.searches[0], "/app-*/") {
		t.Fatalf("sığmayan liste desene düşmeli: %.120v", st.searches)
	}
	// Desene düşünce pencereyi yalnız gövde sınırlar.
	if !strings.Contains(st.bodies[0], `"range"`) {
		t.Fatalf("arama gövdesinde zaman aralığı yok: %.300s", st.bodies[0])
	}
	if len(st.mappings) < 2 {
		t.Fatalf("mapping parçalı istenmeli, desenle değil: %.200v", st.mappings)
	}
	if len(st.pits) != 0 {
		t.Fatalf("desene düşen aramada PIT açılmamalı: %v", st.pits)
	}
	if len(st.caps) < 2 || strings.Contains(strings.Join(st.caps, " "), "app-*") {
		t.Fatalf("field_caps dar listeyle parça parça sorulmalı: %.200v", st.caps)
	}
	if rep.EffectiveField != "trace.id" || !rep.PivotReady {
		t.Fatalf("son parçadaki keyword eşlemesi birleşimde kayboldu: %+v", rep)
	}
	narrowed := false
	for _, b := range st.bodies {
		narrowed = narrowed || strings.Contains(b, ".ds-app-example-service-399-prod")
	}
	if !narrowed {
		t.Fatal("_msearch gövdesi dar listeyi korumalı")
	}
}

func TestShortIndexListStaysNarrow(t *testing.T) {
	es, st := newLongLineES(t, 3)
	f := lastMinutes(15)
	if _, err := es.Search(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	f.WantCursor = true
	if _, err := es.Search(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	if len(st.pits) != 1 {
		t.Fatalf("sığan listede sayfalama PIT ile sürmeli: %v", st.pits)
	}
	if !strings.Contains(st.searches[0], ".ds-app-example-service-002-prod") {
		t.Fatalf("sığan liste dar kalmalı: %v", st.searches)
	}
}

func TestChunkIndexPath(t *testing.T) {
	long := strings.Repeat("x", 1400)
	for _, c := range []struct {
		in   []string
		want []int
	}{
		{nil, nil},
		{[]string{"a", "b"}, []int{2}},
		{[]string{long, long, long}, []int{2, 1}},
		{[]string{strings.Repeat("y", esMaxIndexPath+1), "a"}, []int{1, 1}},
	} {
		got := chunkIndexPath(c.in, esMaxIndexPath)
		if len(got) != len(c.want) {
			t.Fatalf("%d parça, %v beklenir", len(got), c.want)
		}
		for i, g := range got {
			if len(g) != c.want[i] {
				t.Fatalf("parça %d: %d ad, %d beklenir", i, len(g), c.want[i])
			}
		}
	}
}
