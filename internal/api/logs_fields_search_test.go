package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

type fieldsLogStore struct {
	logstore.Store
	err      error
	lists    int
	searches []string
}

func (s *fieldsLogStore) Backend() string { return "elasticsearch" }
func (s *fieldsLogStore) ListFieldsBounded(context.Context) (logstore.ListFieldsResult, error) {
	s.lists++
	if s.err != nil {
		return logstore.ListFieldsResult{}, s.err
	}
	return logstore.ListFieldsResult{Fields: []string{"message"}, Total: 1, Types: map[string]string{"message": "text"}, NoValues: []string{"message"}}, nil
}
func (s *fieldsLogStore) SearchFields(_ context.Context, q string, limit int) (logstore.FieldSearchResult, error) {
	s.searches = append(s.searches, fmt.Sprintf("%s/%d", q, limit))
	if s.err != nil {
		return logstore.FieldSearchResult{}, s.err
	}
	return logstore.FieldSearchResult{Fields: []string{"zone"}, Matched: 1, Types: map[string]string{"zone": "keyword"}}, nil
}

func fieldsServer(st logstore.Store) *Server {
	return &Server{logs: st, cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}
}

type fieldsBody struct {
	Fields   []string         `json:"fields"`
	NoValues []string         `json:"noValues"`
	Error    *logsFieldsError `json:"error"`
}

func callFields(t *testing.T, h http.HandlerFunc, url string) fieldsBody {
	t.Helper()
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest("GET", url, nil))
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
	}
	var b fieldsBody
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

// Hata sebebiyle döner ve saklanmaz: bir sonraki istek ("Yeniden dene") sorar.
func TestLogsFieldsErrorSaysWhyAndIsNotCached(t *testing.T) {
	for _, c := range []struct {
		err  error
		kind string
	}{
		{fmt.Errorf("denied: %w", sourcestate.ErrUnauthorized), "unauthorized"},
		{context.DeadlineExceeded, "timeout"},
		{dialRefused(), "unreachable"},
		{fmt.Errorf("index missing"), "error"},
	} {
		st := &fieldsLogStore{err: c.err}
		s := fieldsServer(st)
		b := callFields(t, s.getLogsFields, "/api/logs/fields")
		if b.Error == nil || b.Error.Kind != c.kind || b.Error.Message == "" || b.Fields == nil {
			t.Fatalf("%v: %+v", c.err, b)
		}
		st.err = nil
		b = callFields(t, s.getLogsFields, "/api/logs/fields")
		if b.Error != nil || len(b.Fields) != 1 || len(b.NoValues) != 1 || st.lists != 2 {
			t.Fatalf("yeniden deneme: %+v (istek %d)", b, st.lists)
		}
		callFields(t, s.getLogsFields, "/api/logs/fields")
		if st.lists != 2 {
			t.Fatalf("başarılı liste saklanmalıydı: %d", st.lists)
		}
	}
}

func TestLogsFieldsSearch(t *testing.T) {
	st := &fieldsLogStore{}
	s := fieldsServer(st)
	callFields(t, s.getLogsFieldsSearch, "/api/logs/fields/search?q=Zone")
	callFields(t, s.getLogsFieldsSearch, "/api/logs/fields/search?q=%20zone") // aynı arama
	callFields(t, s.getLogsFieldsSearch, "/api/logs/fields/search?q=zon")     // başka arama
	if got := strings.Join(st.searches, " "); got != "zone/100 zon/100" {
		t.Fatalf("aramalar: %s", got)
	}
	w := httptest.NewRecorder()
	s.getLogsFieldsSearch(w, httptest.NewRequest("GET", "/api/logs/fields/search?q=%20", nil))
	if w.Code != 400 {
		t.Fatalf("boş q: %d", w.Code)
	}
	bad := &fieldsLogStore{err: context.DeadlineExceeded}
	if b := callFields(t, fieldsServer(bad).getLogsFieldsSearch, "/api/logs/fields/search?q=a"); b.Error == nil || b.Error.Kind != "timeout" {
		t.Fatalf("hata: %+v", b)
	}
	// Yeteneği olmayan backend: boş sonuç, hata değil.
	if b := callFields(t, fieldsServer(&degradeLogStore{}).getLogsFieldsSearch, "/api/logs/fields/search?q=a"); b.Error != nil || len(b.Fields) != 0 {
		t.Fatalf("yeteneksiz: %+v", b)
	}
}
