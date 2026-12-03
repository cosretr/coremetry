package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2529 — tam oluşum listesi ucu: girdi çözümü + hash-all-inputs anahtarı.

func TestParseExcSamplePageQuery(t *testing.T) {
	in, err := parseExcSamplePageQuery("fp-1", map[string][]string{})
	if err != nil || in.Limit != chstore.ExSamplePageDefault || !in.Traced || in.Cursor.Time != 0 {
		t.Fatalf("varsayılan: %+v %v", in, err)
	}
	in, _ = parseExcSamplePageQuery("fp-1", map[string][]string{"limit": {"9999"}, "traced": {"0"}, "before": {"123"}, "beforeId": {"ab"}})
	if in.Limit != chstore.ExSamplePageDefault || in.Traced || in.Cursor.Time != 123 || in.Cursor.ID != "ab" {
		t.Fatalf("çözüm: %+v", in)
	}
	// beforeId before olmadan anlamsız → yok sayılır.
	in, _ = parseExcSamplePageQuery("fp-1", map[string][]string{"beforeId": {"ab"}})
	if in.Cursor.ID != "" {
		t.Fatalf("before'suz beforeId: %+v", in)
	}
	for _, q := range []map[string][]string{
		{"before": {"-5"}},
		{"before": {"x"}},
	} {
		if _, err := parseExcSamplePageQuery("fp-1", q); err == nil {
			t.Errorf("hata beklendi: %v", q)
		}
	}
	if _, err := parseExcSamplePageQuery(chstore.OracleGroupPrefix+"x", map[string][]string{"before": {"10"}, "beforeId": {"nope"}}); err == nil {
		t.Error("Oracle grubunda sayısal olmayan beforeId 400 olmalı")
	}
	if _, err := parseExcSamplePageQuery(" ", nil); err == nil {
		t.Error("boş fp 400 olmalı")
	}
}

func TestExcSamplePageKeyHashesAllInputs(t *testing.T) {
	base := excSamplePageQuery{FP: "fp-1", Cursor: chstore.ExceptionSampleCursor{Time: 10, ID: "a"}, Limit: 50, Traced: true}
	variants := []excSamplePageQuery{
		base,
		{FP: "fp-2", Cursor: base.Cursor, Limit: 50, Traced: true},
		{FP: "fp-1", Cursor: chstore.ExceptionSampleCursor{Time: 11, ID: "a"}, Limit: 50, Traced: true},
		{FP: "fp-1", Cursor: chstore.ExceptionSampleCursor{Time: 10, ID: "b"}, Limit: 50, Traced: true},
		{FP: "fp-1", Cursor: base.Cursor, Limit: 20, Traced: true},
		{FP: "fp-1", Cursor: base.Cursor, Limit: 50, Traced: false},
		{FP: "fp-1", Limit: 50, Traced: true},
	}
	seen := map[string]int{}
	for i, v := range variants {
		k := excSamplePageKey(v)
		if j, dup := seen[k]; dup {
			t.Fatalf("anahtar çakışması: %d ve %d (%s)", j, i, k)
		}
		seen[k] = i
	}
	same := base // ayrı değer, aynı girdi
	if excSamplePageKey(base) != excSamplePageKey(same) {
		t.Fatal("anahtar kararlı değil")
	}
	// Alan sınırı: "fp=a"+"b" ile "fp=ab" ayrışmalı.
	if excSamplePageKey(excSamplePageQuery{FP: "a", Cursor: chstore.ExceptionSampleCursor{ID: "b"}}) ==
		excSamplePageKey(excSamplePageQuery{FP: "ab"}) {
		t.Fatal("alan ayırıcısı yok")
	}
}
