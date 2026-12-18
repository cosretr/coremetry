package chstore

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTraceIDTsState(t *testing.T) {
	start := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Second).UnixNano()
	yes := func(time.Time) bool { return true }
	no := func(time.Time) bool { return false }
	if _, _, st := traceIDTsStateOf(start, end, nil, yes); st != idtsHit {
		t.Errorf("kapsanan satır isabet olmalı: %v", st)
	}
	if _, _, st := traceIDTsStateOf(time.Unix(0, 0), 0, nil, yes); st != idtsMiss {
		t.Errorf("başarılı sorgu + satır yok = ıska olmalı: %v", st)
	}
	// Satır var ama kapsam kenarında: ne isabet ne "yok" — bugünkü kademeli yol.
	if _, _, st := traceIDTsStateOf(start, end, nil, no); st != idtsUnknown {
		t.Errorf("kapsam dışı satır bilinmiyor olmalı: %v", st)
	}
	if _, _, st := traceIDTsStateOf(time.Unix(0, 0), 0, os.ErrDeadlineExceeded, yes); st != idtsUnknown {
		t.Errorf("sorgu hatası asla ıska sayılmaz: %v", st)
	}
}

func TestTraceIDTsSinceFrom(t *testing.T) {
	created := time.Date(2026, 11, 21, 17, 40, 40, 0, time.UTC)
	u := uint32(created.Unix())
	if got, ok := traceIDTsSinceFrom(u, 4, 4); !ok || !got.Equal(created) {
		t.Errorf("her replikada MV varken kuruluş anı: %v %v", got, ok)
	}
	if got, ok := traceIDTsSinceFrom(u, 1, 1); !ok || !got.Equal(created) {
		t.Errorf("tek düğüm: %v %v", got, ok)
	}
	for _, c := range []struct {
		name          string
		unix          uint32
		mvs, replicas uint64
	}{
		{"MV yok", 0, 0, 1},
		{"bir replikada MV eksik (o replikanın insert'leri tabloya girmez)", u, 3, 4},
		{"replika sayısı okunamadı", u, 1, 0},
		{"zaman yok", 0, 2, 2},
	} {
		if _, ok := traceIDTsSinceFrom(c.unix, c.mvs, c.replicas); ok {
			t.Errorf("%s: kapsam iddia edilmemeli", c.name)
		}
	}
}

func TestTraceAbsentBefore(t *testing.T) {
	since := time.Date(2026, 11, 21, 17, 40, 40, 0, time.UTC)
	if got := traceAbsentBeforeOf(idtsMiss, since, true); !got.Equal(since.Add(traceIDTsAbsentSlack)) {
		t.Errorf("ıska + bilinen kuruluş: kuruluş + pay bekleniyordu, %v", got)
	}
	for _, c := range []struct {
		st idtsState
		ok bool
	}{{idtsUnknown, true}, {idtsHit, true}, {idtsMiss, false}} {
		if got := traceAbsentBeforeOf(c.st, since, c.ok); !got.IsZero() {
			t.Errorf("durum %v ok=%v: sınır olmamalı (bugünkü davranış), %v", c.st, c.ok, got)
		}
	}
}

func TestTraceCascadeStep(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	older := time.Date(2026, 11, 21, 18, 40, 40, 0, time.UTC) // 27 gün önce
	if since, skip := traceCascadeStep(now, 24*time.Hour, time.Time{}); skip || !since.Equal(now.Add(-24*time.Hour)) {
		t.Errorf("sınır yokken adım aynen: %v %v", since, skip)
	}
	// 24 sa ve 7 g adımlarının penceresi tümüyle kapsanan dönemde: trace orada olamaz.
	for _, step := range []time.Duration{24 * time.Hour, 7 * 24 * time.Hour} {
		if _, skip := traceCascadeStep(now, step, older); !skip {
			t.Errorf("%s adımı atlanmalı", step)
		}
	}
	// 90 g adımı kuruluştan öncesine uzanır: koşar (üst sınırla).
	if since, skip := traceCascadeStep(now, 90*24*time.Hour, older); skip || !since.Equal(now.Add(-90*24*time.Hour)) {
		t.Errorf("90 g adımı koşmalı: %v %v", since, skip)
	}
	// Tablo 90 günden eski: hiçbir adım koşmaz.
	for _, step := range traceWindowSteps {
		if _, skip := traceCascadeStep(now, step, now.Add(-100*24*time.Hour)); !skip {
			t.Errorf("%s: kapsam tam, adım atlanmalı", step)
		}
	}
}

func TestTraceUnknownWindowPlan(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	floor := now.Add(-traceScanFloor)
	if _, _, p := traceUnknownWindowPlan(now, time.Time{}); p != tracePlanScanFloor {
		t.Errorf("sınır yok: bugünkü tarama, %v", p)
	}
	// Tablo az önce kuruldu: sınır taze kuyruğun içinde/ilerisinde → bugünkü tarama.
	for _, o := range []time.Time{now.Add(time.Hour), now.Add(-traceFreshTail)} {
		if _, _, p := traceUnknownWindowPlan(now, o); p != tracePlanScanFloor {
			t.Errorf("olderThan=%v: bugünkü tarama bekleniyordu, %v", o, p)
		}
	}
	older := time.Date(2026, 11, 21, 18, 40, 40, 0, time.UTC)
	lo, hi, p := traceUnknownWindowPlan(now, older)
	if p != tracePlanScanOlder || !lo.Equal(floor) || !hi.Equal(older) {
		t.Errorf("taze kuyruk + tablodan eski dilim bekleniyordu: %v %v %v", lo, hi, p)
	}
	// Tablo saklama tabanını kapsıyor: 31 günlük tarama yok, yalnız taze kuyruk.
	for _, o := range []time.Time{floor, floor.Add(-time.Hour), now.Add(-60 * 24 * time.Hour)} {
		if _, _, p := traceUnknownWindowPlan(now, o); p != tracePlanFreshOnly {
			t.Errorf("olderThan=%v: yalnız taze kuyruk bekleniyordu, %v", o, p)
		}
	}
}

func TestTraceHintWorthProbing(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	older := time.Date(2026, 11, 21, 18, 40, 40, 0, time.UTC)
	for _, c := range []struct {
		name string
		hint time.Time
		old  time.Time
		want bool
	}{
		{"sınır yok", now.Add(-48 * time.Hour), time.Time{}, true},
		{"ipucu tablodan eski", older.Add(-24 * time.Hour), older, true},
		{"ipucu penceresi sınıra değiyor", older.Add(30 * time.Minute), older, true},
		{"ipucu kapsanan dönemin ortasında", now.Add(-48 * time.Hour), older, false},
		{"ipucu taze kuyrukta", now.Add(-10 * time.Minute), older, true},
	} {
		if got := traceHintWorthProbing(now, c.hint, c.old); got != c.want {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}

func TestTraceIDTsAllReplicasSQL(t *testing.T) {
	q := traceIDTsAllReplicasSQL("main", "obs", "trace_id_ts_local")
	for _, want := range []string{"clusterAllReplicas('main', `obs`.`trace_id_ts_local`)", "WHERE trace_id = ?", "max_execution_time = 3", "skip_unavailable_shards = 0"} {
		if !strings.Contains(q, want) {
			t.Errorf("tüm replika sorgusu %q taşımalı:\n%s", want, q)
		}
	}
}

// Tek düğümde doğrulanacak başka replika yok; sorgu atılmaz.
func TestTraceIDTsMissEverywhereSingleNode(t *testing.T) {
	if !(&Store{}).traceIDTsMissEverywhere(context.Background(), "t") {
		t.Error("tek düğümde ıska kesin sayılmalı")
	}
}

func TestTraceIDTsSinceSQL(t *testing.T) {
	one := traceIDTsSinceSQL("")
	for _, want := range []string{"FROM system.tables", "FROM system.one", "database = ?", "'trace_id_ts'", "'trace_id_ts_local'",
		"engine = 'MaterializedView'", "max(metadata_modification_time)", "uniqExact(hostName())", "max_execution_time", "skip_unavailable_shards = 0"} {
		if !strings.Contains(one, want) {
			t.Errorf("tek düğüm SQL'i %q taşımalı:\n%s", want, one)
		}
	}
	cl := traceIDTsSinceSQL("main")
	for _, want := range []string{"clusterAllReplicas('main', system.tables)", "clusterAllReplicas('main', system.one)"} {
		if !strings.Contains(cl, want) {
			t.Errorf("küme SQL'i %q taşımalı:\n%s", want, cl)
		}
	}
}

// Iska "yok" kanıtıysa eksik sonuç ıska görünmemeli: ulaşılamayan shard hata verir.
func TestTraceIDTsLookupFailsOnMissingShard(t *testing.T) {
	if !strings.Contains(traceIDTsLookupSQL, "skip_unavailable_shards = 0") {
		t.Error("trace_id_ts araması skip_unavailable_shards = 0 taşımalı")
	}
}

// Kaynak pinleri: penceresi çözülemeyen her okuma ortak plana gider; hiçbir
// çağıran 31 günlük taramayı kendi başına başlatmaz.
func TestUnknownWindowReadsGoThroughPlan(t *testing.T) {
	for file, funcs := range map[string][]string{
		"repo.go":      {"func (s *Store) GetTraceRead(", "func (s *Store) GetTraceNearRead("},
		"trace_nav.go": {"func (s *Store) GetTracePage("},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, fn := range funcs {
			i := strings.Index(src, fn)
			if i < 0 {
				t.Fatalf("%s bulunamadı", fn)
			}
			body := src[i : i+strings.Index(src[i:], "\n}\n")]
			if !strings.Contains(body, "s.readTraceUnknown(ctx, ") {
				t.Errorf("%s penceresiz okumayı readTraceUnknown'a vermeli", fn)
			}
			if strings.Contains(body, ", false)") {
				t.Errorf("%s sınırsız okumayı (bounded=false) kendi çağırmamalı", fn)
			}
		}
	}
}
