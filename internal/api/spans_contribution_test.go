package api

// spans_contribution_test.go — explore-ab S7: istek çözümü, önbellek anahtarı,
// sınır hataları. Okuma: internal/chstore/spans_contribution_*test.go.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func contributionReq(kv ...string) *http.Request {
	r := compareReq(kv...)
	r.URL.Path = spansContributionPath
	return r
}

func TestParseSpansContribution(t *testing.T) {
	for name, c := range map[string]struct {
		kv      []string
		measure string
	}{
		"fark: varsayılan süre":   {[]string{"aFilters", fEast, "bFilters", fWest}, "duration"},
		"fark: eşik üstü pay":     {[]string{"aFilters", fEast, "bFilters", fWest, "measure", "slow"}, "slow"},
		"B yok: hep eşik":         {[]string{"measure", "duration"}, "slow"},
		"tablonun bölmesi girmez": {[]string{"groupBy", "a,b,c,d,e"}, "slow"},
		"öncesi: varsayılan süre": {[]string{"before", "1"}, "duration"},
		"öncesi: istek sayısı":    {[]string{"before", "1", "measure", "count"}, "count"},
		"öncesi: hata sayısı":     {[]string{"before", "1", "measure", "errors"}, "errors"},
	} {
		q, bad := parseSpansContribution(contributionReq(c.kv...))
		if bad != nil || q.Measure != c.measure || len(q.Keys) != 0 || q.From.IsZero() {
			t.Errorf("%s: %+v %+v", name, q, bad)
		}
	}
	for code, kv := range map[string][]string{
		"measure": {"measure", "p95"}, "range": {"from", ""}, "sides": {"bFilters", fWest}, "filter": {"aFilters", "[{"},
	} {
		if _, bad := parseSpansContribution(contributionReq(kv...)); bad == nil || bad.Code != code {
			t.Errorf("%s: %+v", code, bad)
		}
	}
	for code, kv := range map[string][]string{
		"measure": {"before", "1", "measure", "slow"}, "sides": {"before", "1", "aFilters", fEast},
	} {
		if _, bad := parseSpansContribution(contributionReq(kv...)); bad == nil || bad.Code != code {
			t.Errorf("öncesi %s: %+v", code, bad)
		}
	}
	if _, bad := parseSpansContribution(contributionReq("measure", "count", "aFilters", fEast, "bFilters", fWest)); bad == nil || bad.Code != "measure" {
		t.Errorf("öncesi olmadan adet: %+v", bad)
	}
	w := httptest.NewRecorder()
	(&Server{}).spansContribution(w, contributionReq("measure", "p95"))
	if w.Code != 400 || !strings.Contains(w.Body.String(), `"errorTr":"Ölçü`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestSpansContributionKey(t *testing.T) {
	now, dims := time.Unix(1700100000, 0), []string{"cluster.resolved", "op_group"}
	off := chstore.SpansCompareWeight{Mode: "off"}
	parse := func(kv ...string) chstore.SpansContributionQuery {
		t.Helper()
		q, bad := parseSpansContribution(contributionReq(kv...))
		if bad != nil {
			t.Fatalf("%v: %+v", kv, bad)
		}
		return q
	}
	base := []string{"filters", fTwo, "aFilters", fEast, "bFilters", fWest}
	with := func(kv ...string) chstore.SpansContributionQuery {
		return parse(append(append([]string(nil), base...), kv...)...)
	}
	k0 := spansContributionKey(with(), off, dims, "x", now)
	if spansContributionKey(with("filters", fTwoR, "groupBy", "name", "measure", "duration"), off, dims, "x", now) != k0 {
		t.Error("aynı soru başka anahtar")
	}
	seen := map[string]string{k0: "taban", spansCompareKey(with().SpansCompareQuery, off, now): "compare ucu"}
	for name, k := range map[string]string{
		"ölçü":                spansContributionKey(with("measure", "slow"), off, dims, "x", now),
		"yer değişti":         spansContributionKey(with("aFilters", fWest, "bFilters", fEast), off, dims, "x", now),
		"hemen öncesi":        spansContributionKey(with("aFilters", "", "bFilters", "", "before", "1"), off, dims, "x", now),
		"öncesi, adet":        spansContributionKey(with("aFilters", "", "bFilters", "", "before", "1", "measure", "count"), off, dims, "x", now),
		"B yok":               spansContributionKey(with("bFilters", ""), off, dims, "x", now),
		"ortak süzgeç":        spansContributionKey(with("filters", fEast), off, dims, "x", now),
		"grup":                spansContributionKey(with("filterGroup", `{"join":"OR","filters":`+fTwo+`}`), off, dims, "x", now),
		"aralık":              spansContributionKey(with("to", "1700007200000000000"), off, dims, "x", now),
		"kip":                 spansContributionKey(with(), chstore.SpansCompareWeight{Mode: "on", Applied: true}, dims, "x", now),
		"boyut listesi":       spansContributionKey(with(), off, []string{"cluster.resolved", "name"}, "x", now),
		"bilinen cluster'lar": spansContributionKey(with(), off, dims, "y", now),
	} {
		if prev, dup := seen[k]; dup {
			t.Errorf("%s ile %s aynı anahtar", name, prev)
		}
		seen[k] = name
	}
}

// Sınır hatası bu uçta da iki dilli ve kendi cümlesiyle; "satır" demez.
func TestWriteSpansContributionErr(t *testing.T) {
	for msg, status := range map[string]int{
		"spans contribution: code: 241, message: memory limit exceeded": 413,
		"code: 159, message: Timeout exceeded: elapsed 25001 ms":        504,
	} {
		w := httptest.NewRecorder()
		if !writeSpansCompareErr(w, contributionReq(), errors.New(msg)) || w.Code != status {
			t.Fatalf("%s: %d", msg, w.Code)
		}
		if b := w.Body.String(); !strings.Contains(b, "Eksik sonuç yanıltacağı için") || !strings.Contains(b, "partial result would be misleading") || strings.Contains(b, "code: ") {
			t.Errorf("%s", b)
		}
	}
}
