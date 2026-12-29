// v0.9.1076 regresyon testleri — Distributed batching boot geçişinin
// saf çekirdekleri.
//
// Olay (2026-08-16 prod): 31 Temmuz'daki bellek tepesinin şişirdiği
// 3,66M dosyalık spool, bellek düzeldikten sonra bile ~5 dosya/dk
// süründü — gönderici dosyaları tek tek INSERT'liyordu. Düzeltme batch
// modu; operatör konsolu salt-okunur olduğundan geçiş boot'ta otomatik.
package chstore

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

func TestHasDistributedBatching(t *testing.T) {
	cases := []struct {
		name, engineFull string
		want             bool
	}{
		{
			"yeni ad açık",
			"Distributed('c','d','t') SETTINGS background_insert_batch = 1, background_insert_split_batch_on_failure = 1",
			true,
		},
		{
			"eski ad açık",
			"Distributed('c','d','t') SETTINGS monitor_batch_inserts = 1",
			true,
		},
		{"kapalı (ayarsız)", "Distributed('c','d','t', rand())", false},
		{
			// Açıkça 0'a çekilmişse DOKUNULMAZ değil — geçiş yine açar.
			// (Operatör 0'ı bilinçli istiyorsa engine_full'da '= 1'
			// görünmez ve ALTER yeniden koşar; bilinen sınır, yorum
			// distributed_batching.go başlığında.)
			"açıkça kapatılmış",
			"Distributed('c','d','t') SETTINGS background_insert_batch = 0",
			false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := hasDistributedBatching(c.engineFull); got != c.want {
				t.Errorf("hasDistributedBatching(%q) = %v, beklenen %v", c.engineFull, got, c.want)
			}
		})
	}
}

// v0.9.1081 / 1102'nin devamı — Distributed motoru ALTER MODIFY SETTING'i her
// sürümde reddediyor (24.8 kod 36, 26.x kod 48). Boot yine de İLK tabloyu
// deneyip vazgeçiyordu: her rolün her açılışında prod'da bir kod 48 hata
// span'ı. Sahte bağlantı Exec'i taşımaz → DDL gönderilirse test paniker.
func TestDistributedBatchingNeverSendsDDL(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile uint8
		engines []string
		warn    bool
	}{
		{"profil açık", 1, []string{"Distributed('c','d','t')"}, false},
		{"profil kapalı, ayarsız tablo: uyarı", 0, []string{"Distributed('c','d','t')", "Distributed('c','d','u')"}, true},
		{"profil kapalı, her tabloda ayar", 0, []string{"Distributed('c','d','t') SETTINGS background_insert_batch = 1"}, false},
		{"tek düğüm", 0, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			log.SetOutput(&buf)
			defer log.SetOutput(os.Stderr)
			s := &Store{conn: &batchingConn{profile: tc.profile, engines: tc.engines}}
			s.ensureDistributedBatching(context.Background())
			if n := strings.Count(buf.String(), "UYARI: Distributed spool batch modu KAPALI"); (n == 1) != tc.warn || n > 1 {
				t.Errorf("%d uyarı, beklenen uyarı=%v:\n%s", n, tc.warn, buf.String())
			}
			if tc.warn && !strings.Contains(buf.String(), "distributed_background_insert_batch=1 ve distributed_background_insert_split_batch_on_failure=1") {
				t.Error("uyarı profil çaresini taşımalı")
			}
		})
	}
}

type batchingConn struct {
	driver.Conn
	profile uint8
	engines []string
}

type batchingRow struct {
	driver.Row
	v uint8
}

func (r batchingRow) Scan(d ...any) error { *(d[0].(*uint8)) = r.v; return nil }

type batchingRows struct {
	driver.Rows
	left []string
	cur  string
}

func (r *batchingRows) Next() bool {
	if len(r.left) == 0 {
		return false
	}
	r.cur, r.left = r.left[0], r.left[1:]
	return true
}
func (r *batchingRows) Scan(d ...any) error { *(d[0].(*string)) = r.cur; return nil }
func (r *batchingRows) Close() error        { return nil }

func (c *batchingConn) QueryRow(context.Context, string, ...any) driver.Row {
	return batchingRow{v: c.profile}
}

func (c *batchingConn) Query(context.Context, string, ...any) (driver.Rows, error) {
	return &batchingRows{left: c.engines}, nil
}

// Dış Distributed kurulum (cluster_name boş): sarmalayıcının her sürümde
// reddettiği ALTER türleri gönderilmez; kolon ALTER'ları ve yerel tablolardaki
// ttl_only_drop_parts gönderilir.
func TestWrapperRejectedAlter(t *testing.T) {
	for _, tc := range []struct{ sql, want string }{
		{"ALTER TABLE spans MODIFY SETTING ttl_only_drop_parts = 1", "spans"},
		{"ALTER TABLE logs ADD INDEX IF NOT EXISTS idx_logs_trace trace_id TYPE bloom_filter(0.01) GRANULARITY 4", "logs"},
		{"ALTER TABLE spans ADD COLUMN IF NOT EXISTS x String", ""},
		{"ALTER TABLE spans MODIFY COLUMN events String DEFAULT '[]' CODEC(ZSTD(3))", ""},
		{"ALTER TABLE trace_snapshots MODIFY TTL toDateTime(expires_at) + INTERVAL 7 DAY", ""},
		{"ALTER TABLE system_settings DELETE WHERE key = 'sampling'", ""},
		{"CREATE TABLE IF NOT EXISTS x (a Int) ENGINE = MergeTree ORDER BY a", ""},
	} {
		if got := wrapperRejectedAlter(tc.sql); got != tc.want {
			t.Errorf("%q → %q, beklenen %q", tc.sql, got, tc.want)
		}
	}
	src, err := os.ReadFile("store.go")
	if err != nil {
		t.Fatal(err)
	}
	loop := string(src)[strings.Index(string(src), "for _, q := range alterPlan {"):]
	gate, exec := strings.Index(loop, "wrapperRejectedAlter(q)"), strings.Index(loop, "s.execDDL(ctx, q)")
	if gate < 0 || gate > exec {
		t.Error("kapı alters döngüsünde execDDL'den ÖNCE koşmalı")
	}
}

// v0.10.888 (operatör: "açılış logu hatası") — hüküm saf: tablo yok → etkin;
// her tabloda ayar → etkin; profil 1 → etkin; profil 0 → KAPALI + çare
// (restart/DETACH-ATTACH, ALTER olmaz); profil okunamadı → doğrulanamıyor.
// Log cümlesi "≥24 varsayılanı 1" demez (CH 26.2 varsayılanı 0).
func TestBatchingVerdictAndLogHonesty(t *testing.T) {
	cases := []struct {
		profile, with, total int
		want                 bool
		frag                 string
	}{
		{0, 0, 0, true, "tek düğüm"}, {0, 3, 3, true, "tablo ayarı var"}, {1, 0, 3, true, "profil düzeyi"},
		{0, 1, 3, false, "KAPALI"}, {-1, 0, 3, false, "doğrulanamıyor"},
	}
	for _, c := range cases {
		ok, hint := batchingVerdict(c.profile, c.with, c.total)
		if ok != c.want || !strings.Contains(hint, c.frag) {
			t.Errorf("(%d,%d,%d) → %v %q", c.profile, c.with, c.total, ok, hint)
		}
	}
	if _, hint := batchingVerdict(0, 0, 2); !strings.Contains(hint, "yeniden başlat") || !strings.Contains(hint, "DETACH/ATTACH") {
		t.Error("KAPALI çaresi restart/attach'ı söylemeli")
	}
	b, _ := os.ReadFile("distributed_batching.go")
	if strings.Contains(string(b), "varsayılanı zaten 1") || strings.Contains(string(b), "hot-reload") {
		t.Error("log yanlış iddia taşıyor (CH 26.2 varsayılanı 0; attach anında okunur)")
	}
}

func (*batchingRows) Err() error { return nil }
