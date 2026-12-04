// v0.10.2547 — ClickHouse zaman sınırları açık UTC (ratchet).
//
// Tablolardaki DateTime / DateTime64 kolonları saat dilimsiz, bağlantı
// session_timezone ayarlamıyor. chDateTime64Arg / chDateTimeArg UTC biçimli
// METİN döndürür; metin çıplak `?`a bağlanırsa (`time >= ?`) ClickHouse onu
// SUNUCUNUN saat dilimiyle yorumlar, pencere UTC farkı kadar sessizce kayar
// (v0.10.2544 → v0.10.2545: prod sunucusu UTC değil, kısmi trace okuması 0 span).
//
// Kural (pratik, tam çözümleyici değil): bu iki yardımcıyı çağıran her
// dosyanın string literal'lerinde, zaman adlı bir kolonun (time, time_bucket,
// bucket, ts, timestamp, *_at, *_seen, *_since; tablo öneki serbest) çıplak
// `?` ile karşılaştırması (>=, <=, >, <, =, BETWEEN) sayılır ve
// utcBareTimeAllowed'daki sayıyı geçemez. Bu dosyalarda `'UTC'` argümansız
// toDateTime64(?, N) / toDateTime(?) da yasak.
//
// Yakaladığı: yeni ya da mevcut bir sorguya çıplak zaman sınırı eklenmesi
// (yardımcıyı çağıran dosyada); sarmalayıcının 'UTC' argümanının düşmesi.
// Kaçırdığı: (1) SQL'i yardımcıyı çağırmayan başka bir dosyada duran ve
// argümanı oradan alan sorgu; (2) zaman adı kalıba uymayan kolon (ör.
// `day`, `window_end`); (3) izinli sayının içinde yer değiştiren sınır
// (izinli satır kalkıp aynı dosyaya çıplak yeni sınır gelirse sayı aynı
// kalır); (4) hassasiyet uyumu (DateTime64(3) kolona 9 ile sarmalamak
// hata vermez ama kolon DDL'i okunmaz); (5) yer tutucu–argüman sırası.
// İzinli satırların hepsi time.Time bağlar: sürücü epoch'a çevirir, saat
// diliminden bağımsızdır (saniyeye yuvarlanır; ayrı iş).
package chstore

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// utcBareTimeCmp — zaman adlı kolonun çıplak `?` karşılaştırması.
var utcBareTimeCmp = regexp.MustCompile(`(?:^|[^\w.])(?:\w+\.)?(?:time|time_bucket|bucket|ts|timestamp|\w+_at|\w+_seen|\w+_since)\s*(?:>=|<=|>|<|=|(?i:between))\s*\?`)

// utcUnwrappedConv — 'UTC' argümanı olmayan dönüştürücü.
var utcUnwrappedConv = regexp.MustCompile(`toDateTime64\(\s*\?\s*,\s*\d\s*\)|toDateTime\(\s*\?\s*\)`)

// utcBareTimeAllowed — dosya → izinli çıplak karşılaştırma sayısı. Taban
// yalnız aşağı: sayı düşerse test kırılır, buradaki sayı da düşürülür.
// Her satır time.Time bağlar (yardımcı metni değil).
var utcBareTimeAllowed = map[string]int{
	"ai_feedback.go":       4,  // ai_feedback.created_at ×2 sorgu, from/to time.Time
	"outbound_calls.go":    4,  // topology_edges_5m.time_bucket ×2 sorgu, time.Time
	"problem_breakdown.go": 3,  // spans.time ×2 + ml_series.bucket, time.Time
	"repo.go":              48, // spans / trace_summary_5m okumaları, time.Time (getTraceIn sınırlı dalı dahil)
}

func utcHelperFiles(t *testing.T) map[string]*ast.File {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*ast.File{}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || n == "chtime.go" {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		calls := false
		ast.Inspect(f, func(x ast.Node) bool {
			if c, ok := x.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && (id.Name == "chDateTime64Arg" || id.Name == "chDateTimeArg") {
					calls = true
				}
			}
			return !calls
		})
		if calls {
			out[n] = f
		}
	}
	return out
}

func utcStringLits(f *ast.File) []string {
	var out []string
	ast.Inspect(f, func(x ast.Node) bool {
		if b, ok := x.(*ast.BasicLit); ok && b.Kind == token.STRING {
			if s, err := strconv.Unquote(b.Value); err == nil {
				out = append(out, s)
			}
		}
		return true
	})
	return out
}

func TestCHTimeHelperBindsAreUTCWrapped(t *testing.T) {
	files := utcHelperFiles(t)
	if len(files) < 40 {
		t.Fatalf("yalnız %d dosya yardımcıyı çağırıyor — tarama bozuldu mu?", len(files))
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		var bare []string
		for _, s := range utcStringLits(files[n]) {
			for _, m := range utcBareTimeCmp.FindAllString(s, -1) {
				bare = append(bare, strings.TrimSpace(m))
			}
			for _, m := range utcUnwrappedConv.FindAllString(s, -1) {
				t.Errorf("%s: %q — 'UTC' argümanı yok; sunucu saat dilimiyle yorumlanır", n, m)
			}
		}
		allowed := utcBareTimeAllowed[n]
		switch {
		case len(bare) > allowed:
			t.Errorf("%s: %d çıplak zaman sınırı (izin %d): %q — chDateTime64Arg / chDateTimeArg metni "+
				"toDateTime64(?, <kolon hassasiyeti>, 'UTC') / toDateTime(?, 'UTC') ile sarılır (chtime.go)", n, len(bare), allowed, bare)
		case len(bare) < allowed:
			t.Errorf("%s: %d çıplak zaman sınırı, izin %d — utcBareTimeAllowed'ı %d'e düşür (taban yalnız aşağı)", n, len(bare), allowed, len(bare))
		}
	}
	for n := range utcBareTimeAllowed {
		if _, ok := files[n]; !ok {
			t.Errorf("%s artık yardımcıyı çağırmıyor — utcBareTimeAllowed'dan sil", n)
		}
	}
}

// Kural kendini sınar: kalıp v0.10.2544 biçimini yakalar, sarılmışı geçer.
func TestCHTimeUTCRatchetPatterns(t *testing.T) {
	for _, bad := range []string{"WHERE time >= ? AND", "v.created_at <= ?", "time_bucket >= ?", "last_seen>=?", "time BETWEEN ? AND ?"} {
		if !utcBareTimeCmp.MatchString(bad) {
			t.Errorf("yakalanmalı: %q", bad)
		}
	}
	for _, ok := range []string{"time >= toDateTime64(?, 9, 'UTC')", "bucket < toDateTime(?, 'UTC')", "trace_id = ?", "HAVING c >= ?", "toHour(bucket, ?) BETWEEN ? AND ?"} {
		if utcBareTimeCmp.MatchString(ok) {
			t.Errorf("yakalanmamalı: %q", ok)
		}
	}
	if !utcUnwrappedConv.MatchString("x >= toDateTime64(?, 9)") || utcUnwrappedConv.MatchString("toDateTime64(?, 9, 'UTC')") {
		t.Error("utcUnwrappedConv kalıbı")
	}
}
