package api

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestParseSpanREDQuery(t *testing.T) {
	parse := func(qs string) error {
		_, err := parseSpanREDQuery(httptest.NewRequest("GET", "/api/metrics/span-red?"+qs, nil))
		return err
	}
	q, err := parseSpanREDQuery(httptest.NewRequest("GET", "/api/metrics/span-red?service=+orders-api+&limit=500&step=-3", nil))
	if err != nil || q.Service != "orders-api" || q.By != "service" || q.Rank != "rate" || q.Limit != 20 || q.Step != 0 {
		t.Fatalf("varsayılanlar: %+v %v", q, err)
	}
	for _, bad := range []string{"by=pod", "rank=avg"} {
		if err := parse(bad); !errors.Is(err, errBadRequest) {
			t.Errorf("%s: 400 olmalı, %v", bad, err)
		}
	}
	// Anahtar her girdiyle değişir (v0.5.187).
	base, seen := q, map[string]bool{spanREDKey(q, 20): true}
	for name, m := range map[string]func(){
		"service": func() { q.Service = "x" }, "by": func() { q.By = "route" }, "rank": func() { q.Rank = "p95" },
		"from": func() { q.From = q.From.Add(1) }, "to": func() { q.To = q.To.Add(1) }, "step": func() { q.Step = 7 }, "limit": func() { q.Limit = 3 },
	} {
		q = base
		m()
		if k := spanREDKey(q, 20); seen[k] {
			t.Errorf("%s anahtara girmiyor", name)
		} else {
			seen[k] = true
		}
	}
	if seen[spanREDKey(base, 21)] {
		t.Error("eşik anahtara girmiyor")
	}
}
