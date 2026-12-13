package chstore

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// v0.10.2631 — operator-reported (test ortamı): purge, retention kaydı ve
// açılış aynı ClickHouse arızasını (node'un açılış DDL işçisi başlamamış)
// tablo başına, bütün ATTACH TABLE sütun dökümüyle bastı. Bu testler tanımayı
// ve kısaltmayı pinler. Adlar uydurmadır.
const ddlDownSample = "code: 722, message: Waited job failed: Code: 696. DB::Exception: Load job 'startup ddl worker' -> " +
	"Code: 695. DB::Exception: Load job 'load table otherapp.events_full' failed: Code: 33. DB::Exception: " +
	"Too many marks in file /var/lib/clickhouse/store/abc/abc00000-0000-4000-8000-000000000001/202612_1_9_3/skp_idx_idx_text.cmrk2, " +
	"marks expected 0 (bytes size 0): Cannot attach table `otherapp`.`events_full` from metadata file " +
	"store/def/def00000-0000-4000-8000-000000000002/events_full.sql from query ATTACH TABLE otherapp.events_full UUID " +
	"'abc00000-0000-4000-8000-000000000001' (`project_id` String, `trace_id` String, `input` String CODEC(ZSTD(3))) " +
	"ENGINE = ReplicatedMergeTree ORDER BY project_id. (CANNOT_READ_ALL_DATA) (version 26.3.3.20 (official build)). " +
	"(ASYNC_LOAD_FAILED) (version 26.3.3.20 (official build)). (ASYNC_LOAD_CANCELED) (version 26.3.3.20 (official build))"

func TestDDLWorkerDown(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"düz metin hata (sürücü sarmalı)", errors.New(ddlDownSample), true},
		{"sarılmış metin", fmt.Errorf("apply TTL on spans: ddl exec: %w", errors.New(ddlDownSample)), true},
		{"tipli istisna, kod 722", &clickhouse.Exception{Code: 722, Message: "Waited job failed: Code: 696. DB::Exception: Load job 'startup ddl worker' -> Code: 695."}, true},
		{"722 ama başka bir açılış işi", errors.New("code: 722, message: Waited job failed: Code: 696. DB::Exception: Load job 'load table a.b' -> Code: 695."), false},
		{"DDL kuyruğa alındı (kod 159) bu değil", errors.New("code: 159, message: Distributed DDL task is not finished, going to execute the query in background"), false},
		{"iş adı geçiyor ama kod başka", errors.New("code: 60, message: Table startup ddl worker does not exist"), false},
	}
	for _, c := range cases {
		if got := ddlWorkerDown(c.err); got != c.want {
			t.Errorf("%s: ddlWorkerDown = %v, beklenen %v", c.name, got, c.want)
		}
	}
}

func TestShortCHError(t *testing.T) {
	got := shortCHError(ddlDownSample)
	for _, must := range []string{"code: 722", "Code: 33", "Too many marks in file", "marks expected 0 (bytes size 0)"} {
		if !strings.Contains(got, must) {
			t.Errorf("kısaltma anlamlı başı korumalı, %q yok: %s", must, got)
		}
	}
	for _, mustNot := range []string{"ATTACH TABLE", "`project_id`", "official build", "Cannot attach table"} {
		if strings.Contains(got, mustNot) {
			t.Errorf("kısaltmada %q kalmamalı: %s", mustNot, got)
		}
	}
	long := "code: 60, message: " + strings.Repeat("ş", 900)
	if r := []rune(shortCHError(long)); len(r) != chErrorMaxRunes+1 || r[len(r)-1] != '…' {
		t.Errorf("uzun mesaj %d rune + … olmalı, %d rune geldi", chErrorMaxRunes, len(r))
	}
	if got := shortCHError("code: 60, message: Table x does not exist"); got != "code: 60, message: Table x does not exist" {
		t.Errorf("kısa mesaj değişmemeli: %q", got)
	}
	if got := shortCHError("code: 1, message: boom\nStack trace:\n0. x"); got != "code: 1, message: boom" {
		t.Errorf("yığın izi atılmalı: %q", got)
	}
}

func TestDDLWorkerDownReason(t *testing.T) {
	got := ddlWorkerDownReason(errors.New(ddlDownSample))
	for _, must := range []string{
		"cannot run ON CLUSTER DDL",
		"because table otherapp.events_full failed to load",
		"Code: 33",
		"Too many marks in file",
		"retrying will not help",
	} {
		if !strings.Contains(got, must) {
			t.Errorf("neden cümlesinde %q yok: %s", must, got)
		}
	}
	if strings.Contains(got, "ATTACH TABLE") || strings.Contains(got, "code: 722") {
		t.Errorf("neden cümlesi sütun dökümünü ve sarmal kodları taşımamalı: %s", got)
	}
	// Tablo adı çıkarılamıyorsa kısaltılmış mesaj eklenir, cümle yine kurulur.
	bare := ddlWorkerDownReason(errors.New("code: 722, message: Waited job failed: Code: 696. DB::Exception: Load job 'startup ddl worker' -> Code: 695."))
	if !strings.Contains(bare, "cannot run ON CLUSTER DDL") || !strings.Contains(bare, "code: 722") {
		t.Errorf("tablo adı yokken kısaltılmış mesaj eklenmeli: %s", bare)
	}
	if ddlWorkerDownReason(nil) != "" {
		t.Error("nil hata için boş dönmeli")
	}
}

// Purge: DDL işçisi kapalıyken ilk hatada durur, kalan tabloları denemez;
// başka bir hatada sonuca dokunmaz (purge tablo tablo sürer).
func TestPurgeAbortOnDDLWorkerDown(t *testing.T) {
	res := newPurgeResult()
	rest := []string{"spans", "logs", "metric_points"}
	if !res.abortOnDDLWorkerDown(errors.New(ddlDownSample), rest) {
		t.Fatal("DDL işçisi kapalıyken purge durmalı")
	}
	if !strings.Contains(res.Aborted, "otherapp.events_full") || strings.Contains(res.Aborted, "ATTACH TABLE") {
		t.Errorf("neden okunur ve kısa olmalı: %s", res.Aborted)
	}
	if len(res.NotAttempted) != 3 || res.NotAttempted[0] != "spans" {
		t.Errorf("denenmeyen tablolar listelenmeli: %v", res.NotAttempted)
	}
	if len(res.Errors) != 0 || res.TablesPurged == nil {
		t.Errorf("tablo başına hata yazılmamalı, liste nil olmamalı: %+v", res)
	}

	other := newPurgeResult()
	if other.abortOnDDLWorkerDown(errors.New("code: 60, message: Table x does not exist"), rest) {
		t.Fatal("başka bir hatada purge durmamalı")
	}
	if other.Aborted != "" || other.NotAttempted != nil {
		t.Errorf("başka hatada sonuç değişmemeli: %+v", other)
	}
}
