package chstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"
)

// 2026-12-28 — /endpoints durum hapları dakika dakika saklanır. Ölçüt tek:
// saklananla kurulan sonuç, pencereyi baştan okumanınkiyle aynı.

type fakeSpan struct {
	key     endpointKey
	method  string
	at      time.Time
	arrived time.Time // ne zaman okunabilir oldu
	status  int
}

// fakeStatusTable — endpointStatusRead'in bellekteki eşi; okunan süreyi rota
// başına sayar.
type fakeStatusTable struct {
	spans []fakeSpan
	read  time.Duration
}

func (f *fakeStatusTable) reader(now time.Time) func([]endpointStatusRange, []endpointKey) ([]endpointStatusRow, error) {
	return func(ranges []endpointStatusRange, keys []endpointKey) ([]endpointStatusRow, error) {
		want := map[endpointKey]bool{}
		for _, k := range keys {
			want[k] = true
		}
		for _, r := range ranges {
			f.read += r.to.Sub(r.from) * time.Duration(len(keys))
		}
		type gk struct {
			endpointKey
			method string
			minute int64
		}
		agg := map[gk]*endpointStatusRow{}
		for _, sp := range f.spans {
			if !want[sp.key] || sp.arrived.After(now) {
				continue
			}
			hits := 0
			for _, r := range ranges {
				if !sp.at.Before(r.from) && (sp.at.Before(r.to) || r.inclusive && sp.at.Equal(r.to)) {
					hits++
				}
			}
			if hits == 0 {
				continue
			}
			if hits > 1 {
				return nil, errors.New("aralıklar çakışıyor")
			}
			k := gk{sp.key, sp.method, sp.at.Unix() / 60}
			row := agg[k]
			if row == nil {
				row = &endpointStatusRow{key: sp.key, method: sp.method, minute: k.minute}
				agg[k] = row
			}
			row.n++
			switch sp.status / 100 {
			case 2:
				row.h2++
			case 3:
				row.h3++
			case 4:
				row.h4++
			case 5:
				row.h5++
			}
		}
		out := make([]endpointStatusRow, 0, len(agg))
		for _, r := range agg {
			out = append(out, *r)
		}
		return out, nil
	}
}

func statusRows(sums map[endpointKey]*endpointStatusSum, keys []endpointKey) []EndpointRow {
	rows := make([]EndpointRow, len(keys))
	for i, k := range keys {
		rows[i] = EndpointRow{Service: k.svc, Path: k.path}
	}
	endpointStatusApply(rows, sums)
	return rows
}

func throughJSON(t *testing.T, v *EndpointStatusMinutes) *EndpointStatusMinutes {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	out := &EndpointStatusMinutes{}
	if err := json.Unmarshal(b, out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestEndpointStatusStepMatchesFullRead — 40 dakika boyunca düzensiz aralıkla
// yenileme; liste her seferinde değişir, span'ler 4 dakikaya kadar geç gelir,
// podların saati 65 sn geride ile 30 sn ileride arasında oynar. Her adımda sonuç baştan okumayla aynı olmalı ve
// okunan süre baştan okumanın küçük bir parçası kalmalı.
func TestEndpointStatusStepMatchesFullRead(t *testing.T) {
	for _, window := range []time.Duration{3 * time.Hour, 30 * time.Minute, 7*time.Minute + 13*time.Second} {
		t.Run(window.String(), func(t *testing.T) {
			rng := rand.New(rand.NewSource(int64(window)))
			start := time.Date(2026, 12, 28, 9, 17, 41, 0, time.UTC)
			pool := make([]endpointKey, 40)
			for i := range pool {
				pool[i] = endpointKey{fmt.Sprintf("svc-%d", i%7), fmt.Sprintf("/r/%d", i%11)}
			}
			table, oracle := &fakeStatusTable{}, &fakeStatusTable{}
			span := window + 45*time.Minute
			for i := 0; i < 30_000; i++ {
				at := start.Add(-window - 2*time.Minute).Add(time.Duration(rng.Int63n(int64(span/time.Second))) * time.Second)
				table.spans = append(table.spans, fakeSpan{
					key: pool[rng.Intn(len(pool))], method: []string{"GET", "GET", "GET", "POST", ""}[rng.Intn(5)],
					at: at, arrived: at.Add(time.Duration(rng.Intn(240)) * time.Second),
					status: []int{0, 200, 201, 304, 404, 500}[rng.Intn(6)],
				})
			}
			oracle.spans = table.spans
			var stored *EndpointStatusMinutes
			clock := start
			for step := 0; clock.Before(start.Add(40 * time.Minute)); step++ {
				now := clock.Add([]time.Duration{-65, -4, -1, 0, 0, 2, 30}[rng.Intn(7)] * time.Second)
				from, to := now.Add(-window), now
				rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
				seen := map[endpointKey]bool{}
				var wanted []endpointKey
				for _, k := range pool[:25] {
					if !seen[k] {
						seen[k] = true
						wanted = append(wanted, k)
					}
				}
				sums, next, err := endpointStatusStep(stored, wanted, from, to, now, false, table.reader(clock))
				if err != nil {
					t.Fatal(err)
				}
				full, _, err := endpointStatusStep(nil, wanted, from, to, now, false, oracle.reader(clock))
				if err != nil {
					t.Fatal(err)
				}
				got, want := statusRows(sums, wanted), statusRows(full, wanted)
				if !reflect.DeepEqual(got, want) {
					for i := range got {
						if !reflect.DeepEqual(got[i], want[i]) {
							t.Fatalf("adım %d, %s %s:\n saklanandan %+v\n baştan      %+v", step, got[i].Service, got[i].Path, got[i], want[i])
						}
					}
				}
				stored = throughJSON(t, next)
				clock = clock.Add([]time.Duration{25 * time.Second, 50 * time.Second, 2 * time.Minute}[rng.Intn(3)])
			}
			if window == 3*time.Hour && table.read > oracle.read/3 {
				t.Errorf("okunan süre %v, baştan okumada %v: kazanç yok", table.read, oracle.read)
			}
		})
	}
}

// Çok geç gelen span kaybolmaz: pencere endpointStatusFullEvery'de bir baştan okunur.
func TestEndpointStatusLateSpanIsCountedEventually(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 0, 30, 0, time.UTC)
	k := endpointKey{"orders-api", "/orders"}
	late := now.Add(time.Minute)
	table := &fakeStatusTable{spans: []fakeSpan{
		{k, "GET", now.Add(-time.Hour), now.Add(-time.Hour), 200},
		{k, "GET", now.Add(-50 * time.Minute), late, 500}, // 51 dakika gecikti
	}}
	read := func(prev *EndpointStatusMinutes, at time.Time) (EndpointRow, *EndpointStatusMinutes) {
		sums, next, err := endpointStatusStep(prev, []endpointKey{k}, at.Add(-3*time.Hour), at, at, false, table.reader(at))
		if err != nil {
			t.Fatal(err)
		}
		return statusRows(sums, []endpointKey{k})[0], next
	}
	_, st := read(nil, now)
	row, st := read(st, now.Add(2*time.Minute))
	if row.Http2xx != 1 || row.Http5xx != 0 {
		t.Fatalf("ön koşul: %+v", row)
	}
	row, _ = read(st, now.Add(endpointStatusFullEvery))
	if row.Http5xx != 1 {
		t.Errorf("geç gelen span baştan okumada sayılmalı: %+v", row)
	}
}

func TestEndpointStatusPlanReadsWholeWindowWhenUnsure(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 20, 0, time.UTC)
	from := now.Add(-3 * time.Hour)
	min := func(d time.Duration) int64 { return now.Add(d).Unix() / 60 }
	good := EndpointStatusMinutes{FullAt: now.Add(-time.Minute).Unix(), From: min(-3 * time.Hour), To: min(-6 * time.Minute)}
	with := func(f func(*EndpointStatusMinutes)) *EndpointStatusMinutes { v := good; f(&v); return &v }
	cases := []struct {
		name     string
		prev     *EndpointStatusMinutes
		weighted bool
		full     bool
	}{
		{"saklanan yok", nil, false, true},
		{"uygun", &good, false, false},
		{"ağırlık açıldı", &good, true, true},
		{"boş aralık", with(func(v *EndpointStatusMinutes) { v.To = v.From }), false, true},
		{"eskidi", with(func(v *EndpointStatusMinutes) { v.FullAt = now.Add(-endpointStatusFullEvery).Unix() }), false, true},
		{"baş tarafı eksik", with(func(v *EndpointStatusMinutes) { v.From += 20 }), false, true},
		{"pencerenin gerisinde", with(func(v *EndpointStatusMinutes) { v.From -= 400; v.To -= 300 }), false, true},
		{"pencerenin ilerisinde", with(func(v *EndpointStatusMinutes) { v.To = min(3 * time.Minute) }), false, true},
	}
	for _, c := range cases {
		ranges, _, full := endpointStatusPlan(c.prev, from, now, now, c.weighted)
		if full != c.full || full != (ranges == nil) {
			t.Errorf("%s: full=%v (%v beklendi) aralık=%v", c.name, full, c.full, ranges)
		}
	}
}

// Listeden düşen rota bir süre daha tazelenir, sonra bırakılır; sayı tavanlı.
func TestEndpointStatusKeysRetention(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	prev := &EndpointStatusMinutes{Keys: []EndpointStatusKey{
		{"a", "/listede", now.Unix()}, {"a", "/yeni-dustu", now.Unix() - 60}, {"a", "/cok-eski", now.Unix() - endpointStatusKeepSec},
	}}
	known, missing := endpointStatusKeys(prev, []endpointKey{{"a", "/listede"}, {"b", "/ilk-kez"}}, now)
	if !reflect.DeepEqual(known, []endpointKey{{"a", "/listede"}, {"a", "/yeni-dustu"}}) || !reflect.DeepEqual(missing, []endpointKey{{"b", "/ilk-kez"}}) {
		t.Errorf("known=%v missing=%v", known, missing)
	}
	for i := 0; i < 3*endpointStatusKeysMax; i++ {
		prev.Keys = append(prev.Keys, EndpointStatusKey{"c", fmt.Sprintf("/%d", i), now.Unix()})
	}
	if known, _ = endpointStatusKeys(prev, nil, now); len(known) != endpointStatusKeysMax {
		t.Errorf("tavan %d, tutulan %d", endpointStatusKeysMax, len(known))
	}
}

func TestEndpointStatusMinutesSQLShape(t *testing.T) {
	for _, n := range []int{1, 2} {
		for _, w := range []bool{false, true} {
			sql := endpointStatusMinutesSQL("http_route", w, n)
			for _, must := range []string{"FROM spans", endpointKindPred, "LIMIT ?", "max_execution_time = 10", "time >= ?"} {
				if !strings.Contains(sql, must) {
					t.Errorf("aralık=%d ağırlık=%v: %q yok", n, w, must)
				}
			}
			if got := strings.Count(sql, "?"); got != 2*n+3 {
				t.Errorf("aralık=%d: %d bağ (%d beklendi)", n, got, 2*n+3)
			}
			if strings.Contains(sql, "sample_weight") != w || strings.Contains(sql, "round(") {
				t.Errorf("ağırlık=%v: yuvarlama Go'da, pencere toplandıktan sonra\n%s", w, sql)
			}
		}
	}
}

// Yeni rotanın penceresi, onu ilk okuyan pod'un penceresinden başlar. Sonraki
// okumayı saati geride bir pod yaparsa baştaki dakika eksik kalmamalı.
func TestEndpointStatusNewRouteThenPodBehind(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 0, 30, 0, time.UTC)
	a, b := endpointKey{"a", "/"}, endpointKey{"b", "/"}
	table := &fakeStatusTable{}
	for _, k := range []endpointKey{a, b} {
		for m := 0; m < 190; m++ {
			at := now.Add(-time.Duration(m) * time.Minute)
			table.spans = append(table.spans, fakeSpan{k, "GET", at, at, 200})
		}
	}
	var stored *EndpointStatusMinutes
	for i, step := range []struct {
		at   time.Time
		keys []endpointKey
	}{{now, []endpointKey{a}}, {now.Add(2 * time.Minute), []endpointKey{a, b}}, {now.Add(50 * time.Second), []endpointKey{a, b}}} {
		from := step.at.Add(-3 * time.Hour)
		sums, next, err := endpointStatusStep(stored, step.keys, from, step.at, step.at, false, table.reader(now))
		if err != nil {
			t.Fatal(err)
		}
		full, _, _ := endpointStatusStep(nil, step.keys, from, step.at, step.at, false, table.reader(now))
		if got, want := statusRows(sums, step.keys), statusRows(full, step.keys); !reflect.DeepEqual(got, want) {
			t.Fatalf("adım %d: %+v, baştan %+v", i, got, want)
		}
		stored = next
	}
}
