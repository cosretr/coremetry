package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2622 — prod 2026-12-10: "UPDATE db0p.<tablo> operasyonuna bak" çipi
// dört kez "51 operasyonla eşleşti" sorusunu geri getirdi.
func TestPhraseOperation(t *testing.T) {
	names := []string{"UPDATE shopdb.ORDER_LOG", "SELECT shopdb.ORDER_LOG", "UPDATE shopdb.ORDER_LOG_ARCHIVE", "checkout"}
	cases := []struct {
		text, want string
		ok         bool
	}{
		{"UPDATE shopdb.ORDER_LOG operasyonuna bak", "UPDATE shopdb.ORDER_LOG", true},
		{"update shopdb.order_log operasyonuna bak", "UPDATE shopdb.ORDER_LOG", true},
		{"UPDATE shopdb.ORDER_LOG_ARCHIVE operasyonuna bak", "UPDATE shopdb.ORDER_LOG_ARCHIVE", true},
		{"shopdb.ORDER_LOG tablosu yavaş mı", "", false}, // fiilsiz: iki operasyon da aday kalır
		{"checkout operasyonuna bak", "", false},         // tek belirteçli ad bu aşamanın işi değil
		{"XUPDATE shopdb.ORDER_LOGS", "", false},         // sınır yok
	}
	for _, c := range cases {
		got, ok := phraseOperation(c.text, names)
		if got != c.want || ok != c.ok {
			t.Errorf("%q → %q %v, beklenen %q %v", c.text, got, ok, c.want, c.ok)
		}
	}
	if _, ok := phraseOperation("GET /a b ve GET /a c", []string{"GET /a b", "GET /a c"}); ok {
		t.Error("eşit boyda iki farklı ad: karar verilmemeli")
	}
}

func TestMatchOperationsInPrefersFullName(t *testing.T) {
	cands := []chstore.CatalogOperation{
		{Operation: "UPDATE shopdb.ORDER_LOG", CallCount: 5},
		{Operation: "SELECT shopdb.ORDER_LOG", CallCount: 90},
		{Operation: "UPDATE shopdb.CART", CallCount: 70},
	}
	text := "UPDATE shopdb.ORDER_LOG operasyonuna bak"
	m := matchOperationsIn(text, opTokens(text), cands)
	if m.Kind != "exact" || len(m.Ops) != 1 || m.Ops[0] != "UPDATE shopdb.ORDER_LOG" {
		t.Fatalf("tam ad seçilmeli: %+v", m)
	}
	// Tam ad yoksa bugünkü belirteç aşamaları: tablo adı iki operasyonla eşleşir.
	if m := matchOperationsIn("shopdb.ORDER_LOG yavaş", opTokens("shopdb.ORDER_LOG yavaş"), cands); len(m.Ops) != 2 {
		t.Fatalf("belirteç yolu değişmemeli: %+v", m)
	}
}

func TestOpTokensDropSQLVerbs(t *testing.T) {
	for _, tok := range opTokens("UPDATE shopdb.ORDER_LOG select Insert") {
		if opSQLVerbs[tok] || tok == "UPDATE" || tok == "select" || tok == "Insert" {
			t.Fatalf("SQL fiili belirteç olmamalı: %q", tok)
		}
	}
}
