package logstore

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// es_field_catalog_test.go — alan listesi, arama ve değerler için ES'e GİDEN
// İSTEK SAYISI pinli: karar eldeyse 1 arama, metin alanında 0, karar yoksa
// eskisi gibi en çok 2; eşleme isteği alan değerleri yüzünden hiç atılmaz.

type catalogES struct {
	mu            sync.Mutex
	mapping       string
	mappingStatus int
	buckets       map[string]bool // terms agg alanı → kova var mı
	text          map[string]bool // terms agg'i 400 dönen alanlar
	mappings      int
	other         int
	searched      []string
}

func (st *catalogES) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	st.mu.Lock()
	defer st.mu.Unlock()
	switch p := r.URL.Path; {
	case p == "/":
		_, _ = w.Write([]byte(`{"name":"n1","cluster_name":"c","version":{"number":"8.13.0"}}`))
	case strings.HasPrefix(p, "/_cat/"):
		w.WriteHeader(403)
		_, _ = w.Write([]byte(`{"error":{"type":"security_exception","reason":"denied"},"status":403}`))
	case strings.HasSuffix(p, "/_mapping"):
		st.mappings++
		if st.mappingStatus != 200 {
			w.WriteHeader(st.mappingStatus)
			_, _ = w.Write([]byte(`{"error":{"type":"security_exception","reason":"denied"},"status":403}`))
			return
		}
		_, _ = w.Write([]byte(st.mapping))
	case strings.HasSuffix(p, "/_search"):
		raw, _ := io.ReadAll(r.Body)
		var b struct {
			Aggs struct {
				Vals struct {
					Terms struct {
						Field string `json:"field"`
					} `json:"terms"`
				} `json:"vals"`
			} `json:"aggs"`
		}
		_ = json.Unmarshal(raw, &b)
		f := b.Aggs.Vals.Terms.Field
		st.searched = append(st.searched, f)
		switch {
		case st.text[f]:
			w.WriteHeader(400)
			_, _ = fmt.Fprintf(w, `{"error":{"type":"search_phase_execution_exception","reason":"all shards failed","root_cause":[{"type":"illegal_argument_exception","reason":"Fielddata is disabled on [%s] in [app-1]."}]},"status":400}`, f)
		case st.buckets[f]:
			_, _ = w.Write([]byte(`{"aggregations":{"vals":{"sum_other_doc_count":0,"buckets":[{"key":"a","doc_count":3}]}}}`))
		default:
			_, _ = w.Write([]byte(`{"aggregations":{"vals":{"sum_other_doc_count":0,"buckets":[]}}}`))
		}
	default:
		st.other++
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":{"type":"not_found","reason":"stub"},"status":404}`))
	}
}

func (st *catalogES) takeSearched() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := st.searched
	st.searched = nil
	return out
}

const catalogMapping = `{"app-1":{"mappings":{"properties":{
  "message":{"type":"text"},
  "title":{"type":"text","fields":{"keyword":{"type":"keyword"}}},
  "tier":{"type":"keyword"},
  "raw_id":{"type":"keyword","doc_values":false},
  "path":{"type":"wildcard"}, "note":{"type":"match_only_text"}, "ratio":{"type":"scaled_float"},
  "labels":{"type":"flattened"}, "where":{"type":"geo_point"}, "sev":{"type":"alias","path":"tier"},
  "empty":{"type":"object"}, "_internal":{"type":"keyword"},
  "http":{"properties":{"status":{"type":"short"}}}
}}}}`

func newCatalogES(t *testing.T, mapping string) (*ESStore, *catalogES) {
	t.Helper()
	st := &catalogES{mapping: mapping, mappingStatus: 200, buckets: map[string]bool{}, text: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(st.handler))
	t.Cleanup(srv.Close)
	es, err := NewES(ESConfig{Addresses: []string{srv.URL}, Index: "app-*"})
	if err != nil {
		t.Fatal(err)
	}
	return es, st
}

func lastMinutes(n int) Filter {
	now := time.Now()
	return Filter{From: now.Add(-time.Duration(n) * time.Minute), To: now}
}

func TestFieldListShowsEveryType(t *testing.T) {
	es, st := newCatalogES(t, catalogMapping)
	res, err := es.ListFieldsBounded(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"message": "text", "title": "text", "tier": "keyword", "raw_id": "keyword",
		"path": "wildcard", "note": "match_only_text", "ratio": "scaled_float", "labels": "flattened",
		"where": "geo_point", "sev": "keyword", "http.status": "short"}
	if !reflect.DeepEqual(res.Types, want) || res.Total != len(want) {
		t.Fatalf("types=%v total=%d", res.Types, res.Total)
	}
	if got := strings.Join(res.NoValues, ","); got != "message,note,raw_id,where" {
		t.Fatalf("noValues=%s", got)
	}
	// Liste + sıralama + arama: TEK eşleme isteği.
	if m := es.esSortMap(context.Background()); m["title"].Field != "title.keyword" {
		t.Fatalf("sıralama çözümü: %+v", m["title"])
	}
	if _, err := es.SearchFields(context.Background(), "http", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := es.ListFieldsBounded(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st.mappings != 1 || st.other != 0 || len(st.searched) != 0 {
		t.Fatalf("istekler: mapping=%d other=%d search=%v", st.mappings, st.other, st.searched)
	}
}

func TestFieldCatalogErrorIsNotRemembered(t *testing.T) {
	es, st := newCatalogES(t, catalogMapping)
	st.mappingStatus = 403
	if _, err := es.ListFieldsBounded(context.Background()); err == nil {
		t.Fatal("hata bekleniyordu")
	}
	st.mu.Lock()
	st.mappingStatus = 200
	st.mu.Unlock()
	res, err := es.ListFieldsBounded(context.Background()) // "Yeniden dene"
	if err != nil || res.Total == 0 {
		t.Fatalf("yeniden deneme: %v %+v", err, res)
	}
	if st.mappings != 2 {
		t.Fatalf("mapping=%d", st.mappings)
	}
}

func TestFieldCatalogSharesConcurrentLoad(t *testing.T) {
	es, st := newCatalogES(t, catalogMapping)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := es.fieldCatalog(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// singleflight bittikten sonra başlayan istek saklı kopyayı okur.
	if st.mappings != 1 {
		t.Fatalf("mapping=%d", st.mappings)
	}
}

func TestSearchFieldsReachesBeyondTheCap(t *testing.T) {
	props := make([]string, 0, 900)
	for i := 0; i < 700; i++ {
		props = append(props, fmt.Sprintf(`"a%04d":{"type":"keyword"}`, i))
	}
	for i := 0; i < 200; i++ {
		props = append(props, fmt.Sprintf(`"zone%03d":{"type":"text"}`, i))
	}
	es, st := newCatalogES(t, `{"app-1":{"mappings":{"properties":{`+strings.Join(props, ",")+`}}}}`)
	list, err := es.ListFieldsBounded(context.Background())
	if err != nil || len(list.Fields) != listFieldsMax || list.Total != 900 {
		t.Fatalf("liste: %d/%d %v", len(list.Fields), list.Total, err)
	}
	one, err := es.SearchFields(context.Background(), " ZONE042 ", 0)
	if err != nil || !reflect.DeepEqual(one.Fields, []string{"zone042"}) || one.Types["zone042"] != "text" || len(one.NoValues) != 1 {
		t.Fatalf("arama: %+v %v", one, err)
	}
	many, _ := es.SearchFields(context.Background(), "zone", 5000)
	if len(many.Fields) != FieldSearchMax || many.Matched != 200 {
		t.Fatalf("tavan: %d/%d", len(many.Fields), many.Matched)
	}
	if st.mappings != 1 || len(st.searched) != 0 {
		t.Fatalf("istekler: mapping=%d search=%v", st.mappings, st.searched)
	}
}

func TestSearchFieldPathsOrder(t *testing.T) {
	got := searchFieldPaths([]string{"a.repod", "k8s.pod", "k8s.pod.name", "k8s.podIP", "pod_name"}, "pod")
	want := []string{"k8s.pod", "k8s.podIP", "pod_name", "a.repod", "k8s.pod.name"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if n := len(searchFieldPaths([]string{"a"}, " ")); n != 0 {
		t.Fatalf("boş arama: %d", n)
	}
}

func TestFieldStatsRequestCount(t *testing.T) {
	cases := []struct {
		name, field string
		catalog     bool
		want        []string
		noValues    string
		values      int
	}{
		{"keyword: tek arama", "tier", true, []string{"tier"}, "", 1},
		{"keyword alt alanı: tek arama", "title", true, []string{"title.keyword"}, "", 1},
		{"sayı, değersiz pencere: tek arama", "ratio", true, []string{"ratio"}, "", 0},
		{"düz metin: istek yok", "message", true, nil, NoValuesText, 0},
		{"doc_values kapalı: istek yok", "raw_id", true, nil, NoValuesType, 0},
		{"flattened alt anahtarı", "labels.app", true, []string{"labels.app"}, "", 1},
		{"alias hedefinin yazımıyla", "sev", true, []string{"tier"}, "", 1},
		{"eşlemede yok: eski iki deneme", "ghost", true, []string{"ghost.keyword", "ghost"}, "", 0},
		{"katalog yok, .keyword dolu", "title", false, []string{"title.keyword"}, "", 1},
		{"katalog yok, düz keyword: eski tavan", "tier", false, []string{"tier.keyword", "tier"}, "", 1},
		{"katalog yok, metin: hata değil", "message", false, []string{"message.keyword", "message"}, NoValuesUnknown, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			es, st := newCatalogES(t, catalogMapping)
			st.buckets = map[string]bool{"tier": true, "title.keyword": true, "labels.app": true}
			st.text = map[string]bool{"message": true, "title": true}
			wantMappings := 0
			if c.catalog {
				wantMappings = 1
				if _, err := es.ListFieldsBounded(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			res, err := es.FieldStats(context.Background(), lastMinutes(15), c.field, 5)
			if err != nil {
				t.Fatal(err)
			}
			if got := st.takeSearched(); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("aramalar %v, beklenen %v", got, c.want)
			}
			if res.NoValues != c.noValues || len(res.Values) != c.values || res.Field != c.field {
				t.Fatalf("sonuç %+v", res)
			}
			if st.mappings != wantMappings || st.other != 0 {
				t.Fatalf("alan değerleri ek istek attı: mapping=%d other=%d", st.mappings, st.other)
			}
		})
	}
}

// Katalog yokken bulunan yazım saklanır: ikinci açılış tek arama.
func TestFieldStatsLearnsSpelling(t *testing.T) {
	es, st := newCatalogES(t, catalogMapping)
	st.buckets = map[string]bool{"tier": true}
	for i, want := range [][]string{{"tier.keyword", "tier"}, {"tier"}} {
		if _, err := es.FieldStats(context.Background(), lastMinutes(15), "tier", 5); err != nil {
			t.Fatal(err)
		}
		if got := st.takeSearched(); !reflect.DeepEqual(got, want) {
			t.Fatalf("%d. açılış: %v, beklenen %v", i+1, got, want)
		}
	}
}

// İndeksler alanı farklı eşlemişse ya da pencere eşlemenin gününden eskiyse
// tek yazıma güvenilmez; tavan yine iki arama.
func TestFieldStatsMixedAndOlderWindow(t *testing.T) {
	es, st := newCatalogES(t, `{
	  "a":{"mappings":{"properties":{"f":{"type":"text","fields":{"keyword":{"type":"keyword"}}}}}},
	  "b":{"mappings":{"properties":{"f":{"type":"keyword"},"g":{"type":"keyword"}}}}}`)
	if _, err := es.ListFieldsBounded(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.buckets = map[string]bool{"f": true, "g.keyword": true}
	st.text = map[string]bool{"g": true}
	res, err := es.FieldStats(context.Background(), lastMinutes(15), "f", 5)
	if err != nil || len(res.Values) != 1 || !reflect.DeepEqual(st.takeSearched(), []string{"f.keyword", "f"}) {
		t.Fatalf("karışık eşleme: %+v %v", res, err)
	}
	res, err = es.FieldStats(context.Background(), lastMinutes(5*24*60), "g", 5)
	if err != nil || len(res.Values) != 1 || !reflect.DeepEqual(st.takeSearched(), []string{"g", "g.keyword"}) {
		t.Fatalf("eski pencere: %+v %v", res, err)
	}
}
