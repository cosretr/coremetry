package api

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const gib, tib = uint64(1) << 30, uint64(1) << 40

func wantCheck(t *testing.T, name string, c CHCheck, state string, parts ...string) {
	t.Helper()
	if c.State != state {
		t.Errorf("%s: durum %s, beklenen %s — %s", name, c.State, state, c.Sentence)
	}
	for _, p := range parts {
		if !strings.Contains(c.Sentence, p) {
			t.Errorf("%s: cümlede %q yok: %s", name, p, c.Sentence)
		}
	}
	if (state == hcBad || state == hcWarn) && c.Todo == "" {
		t.Errorf("%s: ne yapılacağı yazmıyor", name)
	}
	t.Logf("%-34s [%s] %s", name, c.State, c.Sentence)
}

func TestHCDisk(t *testing.T) {
	d := func(h string, pct uint64, f *chstore.DiskForecast) chstore.DiskStat {
		return chstore.DiskStat{Host: h, Name: "default", TotalBytes: 100 * gib, FreeBytes: (100 - pct) * gib, Forecast: f}
	}
	ok := func(days float64) *chstore.DiskForecast { return &chstore.DiskForecast{Status: "ok", Days: days} }
	far := &chstore.DiskForecast{Status: "none", Reason: "30 günden uzak"}
	wantCheck(t, "sağlıklı", diskVerdict([]chstore.DiskStat{d("ch-01", 40, far)}, 7, nil), hcOK, "%40", "30 günden uzak")
	wantCheck(t, "18 gün kaldı", diskVerdict([]chstore.DiskStat{d("ch-01", 67, ok(20)), d("ch-02", 69, ok(18))}, 7, nil), hcWarn, "ch-02", "%69", "18 gün")
	wantCheck(t, "5 gün kaldı", diskVerdict([]chstore.DiskStat{d("ch-01", 67, ok(5))}, 7, nil), hcBad, "5 gün")
	wantCheck(t, "doluluk 85", diskVerdict([]chstore.DiskStat{d("ch-01", 85, far)}, 7, nil), hcWarn, "%85")
	wantCheck(t, "doluluk 95", diskVerdict([]chstore.DiskStat{d("ch-01", 95, far)}, 7, nil), hcBad, "%95")
	wantCheck(t, "sınırda", diskVerdict([]chstore.DiskStat{d("ch-01", 80, &chstore.DiskForecast{Status: "at_limit"})}, 7, nil), hcBad, "dolmak üzere")
	wantCheck(t, "boş", diskVerdict(nil, 7, nil), hcUnmeasured, "Ölçülemedi")
	wantCheck(t, "tahmin okunamadı", diskVerdict([]chstore.DiskStat{d("ch-01", 69, nil)}, 7, nil), hcUnmeasured, "%69", "tahmin okunamadı")
	wantCheck(t, "düzensiz artış", diskVerdict([]chstore.DiskStat{d("ch-01", 69, &chstore.DiskForecast{Status: "none", Reason: "uyum zayıf (R² 0.38)"})}, 7, nil), hcInfo, "düzensiz")
	wantCheck(t, "artmıyor", diskVerdict([]chstore.DiskStat{d("ch-01", 69, &chstore.DiskForecast{Status: "none", Reason: "düz"})}, 7, nil), hcOK, "artmıyor")
	wantCheck(t, "boyu okunamayan disk", diskVerdict([]chstore.DiskStat{{Host: "ch-01", Name: "default"}}, 7, nil), hcUnmeasured)
}

func TestHCDiskFill(t *testing.T) {
	disks := []chstore.DiskStat{{Host: "ch-01", Name: "default", TotalBytes: 10 * tib, FreeBytes: 3 * tib},
		{Host: "ch-01", Name: "ikinci", TotalBytes: 10 * tib, FreeBytes: 3 * tib}}
	rows := []fillRow{{"ch-01", "ours", "", 3 * tib}, {"ch-01", "hidden", "", tib}, {"ch-01", "system", "trace_log", 100 * gib}}
	c := diskFillVerdict(disks, rows, nil)
	wantCheck(t, "açıklanamayan", c, hcWarn, "hiçbir tabloya ait görünmeyen", "2,9 TiB", "4,0 TiB")
	if !strings.Contains(c.Details[0], "trace_log") {
		t.Errorf("sistem tablosu adıyla yazılmalı: %v", c.Details)
	}
	wantCheck(t, "sistem tablosu", diskFillVerdict(disks, append(rows, fillRow{"ch-01", "system", "text_log", 2 * tib}), nil), hcWarn, "text_log")
	wantCheck(t, "sağlıklı", diskFillVerdict(disks, []fillRow{{"ch-01", "ours", "", 6*tib + 900*gib}}, nil), hcOK, "kendi tabloları")
	wantCheck(t, "okunamadı", diskFillVerdict(disks, nil, nil), hcUnmeasured)
	many := []fillRow{{"ch-01", "ours", "", 5 * tib}, {"ch-01", "system", "trace_log", 600 * gib}, {"ch-01", "system", "text_log", 600 * gib}, {"ch-01", "system", "query_log", 600 * gib}}
	wantCheck(t, "küçük kalemlerin toplamı", diskFillVerdict(disks, many, nil), hcWarn, "toplam 2,0 TiB")
	wantCheck(t, "göremediği tablolar", diskFillVerdict(disks, append(rows, hcUnseenRows(map[string]uint64{"ch-01": 6 * tib}, rows)...), nil), hcWarn, "göremediği tablolar", "1,9 TiB")
	if got := hcUnseenRows(map[string]uint64{"ch-01": 4*tib + 110*gib}, rows); got != nil {
		t.Errorf("sayaç gürültüsü kalem olmaz: %+v", got)
	}
	roomy := []chstore.DiskStat{{Host: "ch-01", TotalBytes: 10 * tib, FreeBytes: 9 * tib}}
	wantCheck(t, "boş diskte işletim sistemi", diskFillVerdict(roomy, []fillRow{{"ch-01", "ours", "", 200 * gib}}, nil), hcInfo, "acil değil")
	moving := []chstore.DiskStat{disks[0], {Host: "ch-01", Name: "ikinci", TotalBytes: 10 * tib, FreeBytes: 3*tib - 64<<20}}
	wantCheck(t, "aynı disk iki kez sayılmaz", diskFillVerdict(moving, []fillRow{{"ch-01", "ours", "", 6*tib + 900*gib}}, nil), hcOK)
	two := append(disks, chstore.DiskStat{Host: "ch-02", TotalBytes: 10 * tib, FreeBytes: tib})
	if c := diskFillVerdict(two, rows, nil); strings.Contains(c.Sentence, "ch-02") {
		t.Errorf("tabloları okunamayan sunucu açıklanamayan sayılmaz: %s", c.Sentence)
	}
}

func TestHCSpacePlan(t *testing.T) {
	st := chstore.ThinningStatus{Settings: chstore.DefaultThinningSettings()}
	wantCheck(t, "kapalı", spacePlanVerdict(st), hcInfo, "kapalı")
	st.Settings.Mode, st.Totals.Days, st.Totals.BytesSaved = chstore.ThinningModeShadow, 5, tib
	wantCheck(t, "ölçüyor", spacePlanVerdict(st), hcInfo, "ölçüyor", "5 gün", "1,0 TiB")
	st.Settings.Mode = chstore.ThinningModeOn
	c := spacePlanVerdict(st)
	wantCheck(t, "açık", c, hcOK, "açık")
	if c.Link != "/settings/pipeline" {
		t.Errorf("kart bağlantısı: %s", c.Link)
	}
	st.Run.LastError = "x"
	wantCheck(t, "hata", spacePlanVerdict(st), hcWarn, "hata")
}

func TestHCReplication(t *testing.T) {
	wantCheck(t, "sağlıklı", replicationVerdict([]replRow{{Host: "ch-01", Table: "users", DelayS: 60}}), hcOK)
	row := replRow{Host: "ch-02", Table: "users", DelayS: 227, Queue: 3, HasEntry: true, OldestS: 230, EntryType: "GET_PART",
		Postpone: "Not executing fetch of part x because 8 fetches already executing, max 8."}
	c := replicationVerdict([]replRow{{Host: "ch-01", Table: "teams", DelayS: 75, Queue: 1}, row})
	wantCheck(t, "geride", c, hcWarn, "2 tablo", "ch-02", "users", "4 dk", "en eskisi", "kopyalanabilecek parça sayısı dolu")
	row.DelayS = 301
	wantCheck(t, "okumadan düşer", replicationVerdict([]replRow{row}), hcBad)
	broken := replRow{Host: "ch-01", Table: "spans", Queue: 2, HasEntry: true, OldestS: 90000, LastEx: "Memory limit (total) exceeded"}
	wantCheck(t, "gecikme 0 ama iş takılı", replicationVerdict([]replRow{broken}), hcWarn, "spans", "25,0 saat", "bellek")
	wantCheck(t, "bir gündür ertelenen iş", replicationVerdict([]replRow{{Host: "ch-01", Table: "spans", Queue: 1, HasEntry: true, OldestS: 90000, Postpone: "Not executing log entry because merges and mutations are cancelled now"}}), hcWarn, "durdurulmuş")
	broken.Executing = true
	wantCheck(t, "uzun iş çalışıyor", replicationVerdict([]replRow{broken}), hcOK)
	wantCheck(t, "kuyruk uzun", replicationVerdict([]replRow{{Host: "ch-01", Table: "spans", Queue: 1001}}), hcWarn, "1.001")
	wantCheck(t, "readonly", replicationVerdict([]replRow{{Host: "ch-01", Table: "users", ReadOnly: true}}), hcBad, "Keeper")
	for in, want := range map[string]string{
		"No active replica has part 2026_1_1_0": "çalışan bir replika yok",
		"Memory limit (total) exceeded":         "bellek",
		"bambaşka bir metin":                    "bambaşka bir metin",
	} {
		if got := queueReason(replRow{HasEntry: true, LastEx: in}); !strings.Contains(got, want) {
			t.Errorf("%s → %s", in, got)
		}
	}
}

func TestHCReplicaDiff(t *testing.T) {
	rep := func(v, hint string) *chstore.ReplicaConsistencyReport {
		return &chstore.ReplicaConsistencyReport{Tables: []chstore.ReplicaTable{{Table: "spans_local", Shards: []chstore.ReplicaShard{{Shard: 1, Verdict: v, Hint: hint, Replicas: make([]chstore.ReplicaState, 2),
			DivergentHost: "ch-01", DivergentPartition: "2026-12-20", DivergencePct: 40}}}}}
	}
	wantCheck(t, "sağlıklı", replicaDiffVerdict(rep(chstore.ReplicaOK, "")), hcOK)
	wantCheck(t, "kayıp", replicaDiffVerdict(rep(chstore.ReplicaDivergent, "ch-01 eksik.")), hcBad, "ch-01 üzerinde spans_local", "2026-12-20", "%40")
	wantCheck(t, "kopyalanmıyor", replicaDiffVerdict(rep(chstore.ReplicaMissing, "x")), hcBad, "spans_local (shard 1)")
	r := rep(chstore.ReplicaOK, "")
	r.LossUnjudged = 2
	wantCheck(t, "hüküm yok: yeşil olamaz", replicaDiffVerdict(r), hcUnmeasured, "2 yerde")
	small := rep(chstore.ReplicaOK, "")
	small.LossSmall = 1
	wantCheck(t, "küçük tabloda fark", replicaDiffVerdict(small), hcInfo, "1 yerde küçük bir fark")
	late := rep(chstore.ReplicaOK, "")
	late.Tables = append(late.Tables, rep(chstore.ReplicaLagging, "geride").Tables...)
	wantCheck(t, "geride olan kıyaslanmadı", replicaDiffVerdict(late), hcInfo, "karşılaştırma yapılmadı")
	wantCheck(t, "kıyaslanacak çift yok", replicaDiffVerdict(rep(chstore.ReplicaSingle, "")), hcUnmeasured)
	wantCheck(t, "tablo listesi boş", replicaDiffVerdict(&chstore.ReplicaConsistencyReport{}), hcUnmeasured)
	r.LossError = "zaman aşımı"
	wantCheck(t, "ölçülemedi", replicaDiffVerdict(r), hcUnmeasured, "zaman aşımı")
}

func TestHCParts(t *testing.T) {
	p := func(n, delay, throw uint64) []partRow {
		return []partRow{{"ch-01", "db", "spans_local", "2026-12-26", n, delay, throw}}
	}
	quiet := []insertEvents{{Host: "ch-01", UptimeS: 864000, HourKnown: true}}
	wantCheck(t, "sağlıklı", partsVerdict(p(120, 1000, 3000), quiet, nil), hcOK, "120 parça", "1.000", "Son bir saatte yavaşlatılan ya da reddedilen insert yok")
	wantCheck(t, "yarısı", partsVerdict(p(500, 1000, 3000), quiet, nil), hcWarn)
	wantCheck(t, "sınırda", partsVerdict(p(1000, 1000, 3000), quiet, nil), hcBad)
	old := []insertEvents{{Host: "ch-01", UptimeS: 864000, Delayed: 340}}
	wantCheck(t, "eski olay sorun değil", partsVerdict(p(120, 1000, 3000), old, nil), hcInfo, "340 insert yavaşlatıldı", "ne zaman olduğu bilinmiyor")
	wantCheck(t, "son saat yavaş", partsVerdict(p(120, 1000, 3000), []insertEvents{{HourKnown: true, HourDelayed: 7}}, nil), hcWarn, "7 insert yavaşlatıldı")
	wantCheck(t, "son saat ret", partsVerdict(p(120, 1000, 3000), []insertEvents{{HourKnown: true, HourRejected: 2}}, nil), hcBad, "2 insert reddedildi")
	wantCheck(t, "sınır yok", partsVerdict(p(120, 0, 0), quiet, nil), hcUnmeasured, "sınırı okunamadı")
	wantCheck(t, "sayaç yok", partsVerdict(p(120, 1000, 3000), nil, nil), hcUnmeasured, "okunamadı")
	wantCheck(t, "boş", partsVerdict(nil, nil, nil), hcUnmeasured)
	// Sınıra en yakın tablo, en çok parçalı tablo değildir.
	mix := append(p(400, 1000, 3000), partRow{"ch-02", "db", "kucuk", "tuple()", 90, 100, 200})
	wantCheck(t, "tablonun kendi sınırı", partsVerdict(mix, quiet, nil), hcWarn, "kucuk")
}

func TestHCPartLimits(t *testing.T) {
	l := partLimits{
		server: map[string]partLimit{"a\x00plain": {1000, 3000}, "a\x00replicated": {500, 900}},
		engine: map[string]string{"a\x00db\x00r": "ReplicatedMergeTree('/x','y') ORDER BY k",
			"a\x00db\x00own": "MergeTree ORDER BY k SETTINGS parts_to_delay_insert = 50, index_granularity = 8192"},
	}
	for tbl, want := range map[string]partLimit{"r": {500, 900}, "own": {50, 3000}, "duz": {1000, 3000}} {
		if got := l.of("a", "db", tbl); got != want {
			t.Errorf("%s: %+v, beklenen %+v", tbl, got, want)
		}
	}
	if got := l.of("b", "db", "r"); got != (partLimit{}) {
		t.Errorf("sınırı okunamayan sunucu: %+v", got)
	}
}

func TestHCMerges(t *testing.T) {
	wantCheck(t, "yok", mergesVerdict(nil, false, nil), hcOK, "birleştirme yok")
	big := mergeRow{Host: "ch-01", Table: "spans_local", ElapsedS: 7800, Progress: 0.64, Bytes: 180 * gib}
	wantCheck(t, "büyük parça normal", mergesVerdict([]mergeRow{{Host: "ch-02", Table: "logs", ElapsedS: 3, Progress: 0.5, Bytes: gib}, big}, false, nil),
		hcOK, "2 birleştirme", "spans_local", "2,2 saat", "180 GiB", "%64")
	stuck := mergeRow{Host: "ch-01", Table: "users", ElapsedS: 7200, Progress: 0.1, Bytes: gib}
	wantCheck(t, "ilerlemiyor", mergesVerdict([]mergeRow{stuck, big}, false, nil), hcWarn, "users", "neredeyse ilerlemiyor")
}

func TestHCLoad(t *testing.T) {
	r := func(a, b float64) []loadRow { return []loadRow{{"ch-01", 1, a}, {"ch-02", 1, b}} }
	wantCheck(t, "dengeli", loadVerdict(r(11, 9), "son bir saat", nil), hcOK)
	wantCheck(t, "dengesiz", loadVerdict(r(20, 6), "son bir saat", nil), hcWarn, "ch-01", "20,0", "ch-02", "6,0", "son bir saat")
	wantCheck(t, "yük çok az", loadVerdict(r(0.5, 0.05), "son bir saat", nil), hcOK)
	wantCheck(t, "shard'lar kendi içinde", loadVerdict([]loadRow{{"a", 1, 20}, {"b", 1, 20}, {"c", 2, 5}, {"d", 2, 5}}, "son bir saat", nil), hcOK)
	wantCheck(t, "biri eşlenemedi", loadVerdict(append(r(11, 9), loadRow{"ch-03", 0, 30}), "son bir saat", nil), hcInfo, "1 sunucu karşılaştırılamadı")
	wantCheck(t, "tek kopya", loadVerdict(r(1, 1)[:1], "son bir saat", nil), hcUnmeasured)
	wantCheck(t, "boş", loadVerdict(nil, "", nil), hcUnmeasured)
}

func TestHCMVDDLSpool(t *testing.T) {
	no := false
	mv := func(state string, res *bool) chstore.MVAdminReport {
		return chstore.MVAdminReport{Coverage: chstore.MVCoverageReport{Rows: []chstore.MVHostState{{Host: "ch-01", View: "service_summary_5m", State: state, TargetResolves: res}}}}
	}
	wantCheck(t, "mv sağlıklı", mvVerdict(mv(chstore.MVStateOK, nil)), hcOK, "1 özet tablo")
	wantCheck(t, "mv eksik", mvVerdict(mv(chstore.MVStateMissing, nil)), hcBad, "service_summary_5m (ch-01)")
	wantCheck(t, "mv hedefini bulamıyor", mvVerdict(mv(chstore.MVStateOK, &no)), hcBad)
	wantCheck(t, "mv okunamadı", mvVerdict(chstore.MVAdminReport{CoverageErr: errors.New("zaman aşımı")}), hcUnmeasured, "zaman aşımı")
	wantCheck(t, "mv boş", mvVerdict(chstore.MVAdminReport{}), hcUnmeasured)

	wantCheck(t, "ddl sağlıklı", ddlVerdict(chstore.DDLQueueHealth{Verdict: "healthy"}), hcOK)
	wantCheck(t, "ddl yeni verilmiş", ddlVerdict(chstore.DDLQueueHealth{Verdict: "worker_stuck", StuckCount: 1, OldestAgeSeconds: 5}), hcOK, "1 iş sürüyor")
	wantCheck(t, "ddl takılı", ddlVerdict(chstore.DDLQueueHealth{Verdict: "worker_stuck", StuckCount: 12, OldestAgeSeconds: 7200}), hcBad, "12", "2,0 saat")
	wantCheck(t, "ddl okunamadı", ddlVerdict(chstore.DDLQueueHealth{Verdict: "probe_failed", Detail: "okunamadı"}), hcUnmeasured)

	wantCheck(t, "spool boş", spoolVerdict(&chstore.DistributionQueue{Measured: true}), hcOK, "0 dosya")
	wantCheck(t, "spool çok", spoolVerdict(&chstore.DistributionQueue{Measured: true, Files: 100}), hcWarn)
	wantCheck(t, "spool alarm", spoolVerdict(&chstore.DistributionQueue{Measured: true, Files: 2000}), hcBad, "2.000")
	wantCheck(t, "spool bozuk", spoolVerdict(&chstore.DistributionQueue{Measured: true, BrokenFiles: 3}), hcWarn, "3 dosya")
	wantCheck(t, "spool durmuş", spoolVerdict(&chstore.DistributionQueue{Measured: true, Tables: []chstore.DistributionQueueEntry{{Table: "spans", Blocked: true}}}), hcBad, "durdurulmuş")
	wantCheck(t, "spool kısmi", spoolVerdict(&chstore.DistributionQueue{Measured: true, Partial: true}), hcUnmeasured)
	wantCheck(t, "spool okunamadı", spoolVerdict(nil), hcUnmeasured)
}

func TestHCSlow(t *testing.T) {
	wantCheck(t, "hiç yok", slowVerdict([]slowRow{{"ch-01", 4000, 0, 210}}), hcOK, "4.000", "hiçbiri")
	wantCheck(t, "sorgu yok", slowVerdict([]slowRow{{"ch-01", 0, 0, 0}}), hcOK, "sorgu gelmemiş")
	wantCheck(t, "az", slowVerdict([]slowRow{{"ch-01", 4000, 40, 2100}}), hcOK, "40", "1,0")
	wantCheck(t, "çok", slowVerdict([]slowRow{{"ch-01", 3000, 300, 21000}, {"ch-02", 1000, 0, 0}}), hcWarn, "4.000", "300", "ch-01")
	wantCheck(t, "az sorguda oran yok", slowVerdict([]slowRow{{"ch-01", 99, 50, 900}}), hcOK)
	c := slowVerdict(nil)
	wantCheck(t, "kayıt kapalı", c, hcUnmeasured, "query_log")
	if !strings.Contains(c.Todo, "DBA") {
		t.Error("açma kararı DBA'nın")
	}
}

func TestHCShardKey(t *testing.T) {
	def := map[string]string{"spans": "cityHash64(service_name)", "logs": "cityHash64(service_name)"}
	real := func(e string) map[string]map[string]string {
		return map[string]map[string]string{"ch-01": {"spans": e, "logs": "cityHash64(service_name)"}}
	}
	wantCheck(t, "varsayılan", shardKeyVerdict(def, def, real("cityHash64(`service_name`)")), hcOK, "bütün shard'lara sorar")
	c := shardKeyVerdict(def, def, real("rand()"))
	wantCheck(t, "tanım farklı", c, hcInfo, "rand()", "farklı: spans")
	env := map[string]string{"spans": "cityHash64(trace_id)", "logs": "cityHash64(service_name)"}
	wantCheck(t, "ayarla değişmiş", shardKeyVerdict(env, def, real("cityHash64(trace_id)")), hcInfo, "tek shard")
	split := real("cityHash64(service_name)")
	split["ch-02"] = map[string]string{"spans": "rand()"}
	wantCheck(t, "sunucular farklı", shardKeyVerdict(def, def, split), hcInfo, "sunucular farklı ifade")
	wantCheck(t, "okunamadı", shardKeyVerdict(def, def, nil), hcUnmeasured)
}

func TestHCNodesAndCover(t *testing.T) {
	h := &chstore.ReplicaHealth{State: "attention", Hosts: []chstore.ReplicaHealthHost{{Host: "ch-01", Shard: 1, Reachable: true}, {Host: "ch-02", Shard: 1}, {Host: "ch-03", Shard: 2, Reachable: true}}}
	wantCheck(t, "sunucu düştü", nodesVerdict(h), hcBad, "ch-02")
	wantCheck(t, "tablosuz replika", nodesVerdict(&chstore.ReplicaHealth{State: "attention", Hosts: []chstore.ReplicaHealthHost{{Host: "ch-04", Shard: 2, Reachable: true, MissingReplicas: true}}}), hcBad, "ch-04")
	wantCheck(t, "liste okunamadı", nodesVerdict(&chstore.ReplicaHealth{State: "unknown", Reason: "zaman aşımı"}), hcUnmeasured, "zaman aşımı")
	miss := hcMissing([]string{"ch-02"}, h, map[string]bool{"ch-01": true})
	if strings.Join(miss, ",") != "ch-02,ch-03" {
		t.Errorf("eksikler: %v", miss)
	}
	ok := CHCheck{State: hcOK, Sentence: "Sorun yok."}
	wantCheck(t, "eksik düğümle yeşil olmaz", hcCover(ok, miss, ""), hcUnmeasured, "ch-02, ch-03 cevap vermedi")
	wantCheck(t, "liste yokken yeşil olmaz", hcCover(ok, nil, "x"), hcUnmeasured)
	wantCheck(t, "sorun sorun kalır", hcCover(CHCheck{State: hcBad, Sentence: "Dolu.", Todo: "x"}, miss, ""), hcBad, "sayıya girmedi")
	wantCheck(t, "tam", hcCover(ok, nil, ""), hcOK)
}

func TestHCSummaryAndOrder(t *testing.T) {
	mk := func(states ...string) []CHCheck {
		var out []CHCheck
		for i, s := range states {
			out = append(out, CHCheck{ID: string(rune('a' + i)), Title: "T" + string(rune('a'+i)), State: s})
		}
		return out
	}
	cases := []struct {
		in   []CHCheck
		want string
	}{
		{mk(hcOK, hcInfo), "ClickHouse sağlıklı: ilgilenmeniz gereken bir şey yok."},
		{mk(hcOK, hcUnmeasured), "Ölçülebilen kontrollerde sorun yok. 1 kontrol ölçülemedi."},
		{mk(hcOK, hcWarn), "1 konu ilgi istiyor: Tb."},
		{mk(hcWarn, hcUnmeasured, hcBad, hcWarn), "3 konu ilgi istiyor, en acili: Tc. 1 kontrol ölçülemedi."},
	}
	for _, c := range cases {
		if got := hcAssemble(c.in, true, time.Unix(0, 0)).Summary; got != c.want {
			t.Errorf("%q, beklenen %q", got, c.want)
		}
	}
	single := map[string]bool{}
	for _, sp := range hcSpecsFor(false) {
		single[sp.id] = true
	}
	for _, id := range []string{"replication", "replica-diff", "load", "ddl", "spool", "shard-key"} {
		if single[id] {
			t.Errorf("%s tek düğümde gösterilmez", id)
		}
	}
	if !single["disk"] || !single["parts"] {
		t.Error("disk ve parça tek düğümde de ölçülür")
	}
}

// hcQueries — her sorgu, ad → metin.
func hcQueries(cluster string) map[string]string {
	return map[string]string{
		"spanDays": hcSpanDaysSQL(cluster), "fillTables": hcFillTablesSQL(cluster), "all": hcAllTablesSQL(cluster), "fill": hcFillPartsSQL(cluster), "detached": hcDetachedSQL(cluster), "spool": hcSpoolBytesSQL(cluster),
		"replicas": hcReplicasSQL(cluster), "queue": hcQueueSQL(cluster), "parts": hcPartsSQL(cluster),
		"limits": hcLimitsSQL(cluster, "system.merge_tree_settings"), "limitsRepl": hcLimitsSQL(cluster, "system.replicated_merge_tree_settings"),
		"engines": hcEnginesSQL(cluster), "hour": hcInsertHourSQL(cluster), "now": hcInsertNowSQL(cluster),
		"merges": hcMergesSQL(cluster), "pool": hcPoolSQL(cluster), "cpu": hcCPUSQL(cluster), "slow": hcSlowSQL(cluster), "dist": hcDistributedSQL(cluster),
	}
}

func TestHCQueriesAreBoundedReadsOverAllReplicas(t *testing.T) {
	for name, q := range hcQueries("c1") {
		for _, want := range []string{"clusterAllReplicas('c1', system.", "LIMIT", "max_execution_time", "hostName()"} {
			if !strings.Contains(q, want) {
				t.Errorf("%s: %q yok", name, want)
			}
		}
	}
	files, _ := filepath.Glob("clickhouse_healthcheck*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{".Exec(", "ALTER ", "SYSTEM ", "INSERT INTO", "PutSetting", "notify", "UpsertProblem"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s salt okuma olmalı, %q var", f, bad)
			}
		}
	}
}
