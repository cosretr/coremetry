package vmetrics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Kısmi cevap yalnız işçi ctx'inde hatadır; ekranlar veriyi almaya devam eder.
func TestStrictPartial(t *testing.T) {
	from := time.Unix(1_700_000_000, 0)
	partial := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		typ, val := "matrix", `"values":[[1700003600,"1"]]`
		if r.URL.Path == "/api/v1/query" {
			typ, val = "vector", `"value":[1700003600,"1"]`
		}
		fmt.Fprintf(w, `{"status":"success","isPartial":%v,"data":{"resultType":%q,"result":[{"metric":{"le":"+Inf"},%s}]}}`, partial, typ, val)
	}))
	defer srv.Close()
	s := New()
	s.Configure(Settings{BaseURL: srv.URL})
	f := chstore.MetricQueryFilter{Name: "m", Service: "orders-api", Aggregation: "avg", From: from, To: from.Add(time.Hour)}
	reads := map[string]func(context.Context) error{
		"range": func(c context.Context) error {
			_, err := s.QueryPromQLRange(c, "up", from, from.Add(time.Hour), 60, 0)
			return err
		},
		"instant":   func(c context.Context) error { _, err := s.QueryPromQLInstant(c, "up", from); return err },
		"metric":    func(c context.Context) error { _, err := s.QueryMetric(c, f); return err },
		"histogram": func(c context.Context) error { _, err := s.QueryMetricHistogram(c, f); return err },
	}
	for name, read := range reads {
		partial = true
		if err := read(WithStrictPartial(context.Background())); !errors.Is(err, ErrPartial) {
			t.Errorf("%s işçi, kısmi: %v", name, err)
		}
		if err := read(context.Background()); err != nil {
			t.Errorf("%s ekran, kısmi: %v", name, err)
		}
		partial = false
		if err := read(WithStrictPartial(context.Background())); err != nil {
			t.Errorf("%s işçi, tam: %v", name, err)
		}
	}
}
