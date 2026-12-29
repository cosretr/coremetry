package chstore

import (
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func mustRule(t *testing.T, raw string) Recurrence {
	t.Helper()
	r, err := ParseRecurrence([]byte(raw))
	if err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return r
}

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func TestOccurrencesTable(t *testing.T) {
	for _, c := range []struct {
		name, rule, after string
		want              []string // "başlangıç/bitiş", UTC
	}{
		{"haftalık gece yarısını aşar",
			`{"freq":"weekly","days":[1],"from":"23:00","to":"02:00","tz":"UTC","since":"2027-01-04"}`,
			"2027-01-01T00:00:00Z", []string{"2027-01-04T23:00:00Z/2027-01-05T02:00:00Z", "2027-01-11T23:00:00Z/2027-01-12T02:00:00Z"}},
		{"aylık 31, Şubat 2027",
			`{"freq":"monthly","day":31,"from":"01:00","to":"02:00","tz":"UTC","since":"2027-02-01"}`,
			"2027-02-01T00:00:00Z", []string{"2027-02-28T01:00:00Z/2027-02-28T02:00:00Z", "2027-03-31T01:00:00Z/2027-03-31T02:00:00Z", "2027-04-30T01:00:00Z/2027-04-30T02:00:00Z"}},
		{"aylık 31, artık yıl",
			`{"freq":"monthly","day":31,"from":"01:00","to":"02:00","tz":"UTC","since":"2028-02-01"}`,
			"2028-02-01T00:00:00Z", []string{"2028-02-29T01:00:00Z/2028-02-29T02:00:00Z"}},
		{"ayın son günü",
			`{"freq":"monthly","day":"last","from":"01:00","to":"02:00","tz":"UTC","since":"2027-02-01"}`,
			"2027-02-01T00:00:00Z", []string{"2027-02-28T01:00:00Z/2027-02-28T02:00:00Z", "2027-03-31T01:00:00Z/2027-03-31T02:00:00Z"}},
		{"Berlin yaz saati, başlangıç boşlukta: 03:00-04:00",
			`{"freq":"daily","from":"02:15","to":"04:00","tz":"Europe/Berlin","since":"2027-03-28","until":"2027-03-28"}`,
			"2027-03-01T00:00:00Z", []string{"2027-03-28T01:00:00Z/2027-03-28T02:00:00Z"}},
		{"Berlin yaz saati, iki uç boşlukta: açılış yok, ertesi gün var",
			`{"freq":"daily","from":"02:15","to":"02:45","tz":"Europe/Berlin","since":"2027-03-28"}`,
			"2027-03-01T00:00:00Z", []string{"2027-03-29T00:15:00Z/2027-03-29T00:45:00Z"}},
		{"Berlin yaz saati, bitiş boşlukta",
			`{"freq":"daily","from":"01:00","to":"02:30","tz":"Europe/Berlin","since":"2027-03-28","until":"2027-03-28"}`,
			"2027-03-01T00:00:00Z", []string{"2027-03-28T00:00:00Z/2027-03-28T01:00:00Z"}},
		{"Berlin kış saati: ilk 02:00'den ikinci 02:30'a",
			`{"freq":"daily","from":"02:00","to":"02:30","tz":"Europe/Berlin","since":"2027-10-31","until":"2027-10-31"}`,
			"2027-10-01T00:00:00Z", []string{"2027-10-31T00:00:00Z/2027-10-31T01:30:00Z"}},
		{"İstanbul 02:00",
			`{"freq":"daily","from":"02:00","to":"04:00","tz":"Europe/Istanbul","since":"2027-01-05","until":"2027-01-05"}`,
			"2027-01-01T00:00:00Z", []string{"2027-01-04T23:00:00Z/2027-01-05T01:00:00Z"}},
		{"from = to tam gün, geçiş gününde 23 saat",
			`{"freq":"daily","from":"00:00","to":"00:00","tz":"Europe/Berlin","since":"2027-03-28","until":"2027-03-28"}`,
			"2027-03-01T00:00:00Z", []string{"2027-03-27T23:00:00Z/2027-03-28T22:00:00Z"}},
		{"süren açılış ilk eleman",
			`{"freq":"daily","from":"23:00","to":"02:00","tz":"UTC","since":"2027-01-01"}`,
			"2027-01-05T01:00:00Z", []string{"2027-01-04T23:00:00Z/2027-01-05T02:00:00Z", "2027-01-05T23:00:00Z/2027-01-06T02:00:00Z"}},
		{"until günü başlayan açılış son",
			`{"freq":"daily","from":"23:00","to":"02:00","tz":"UTC","since":"2027-01-01","until":"2027-01-05"}`,
			"2027-01-05T12:00:00Z", []string{"2027-01-05T23:00:00Z/2027-01-06T02:00:00Z"}},
		{"until geçmişte", `{"freq":"daily","from":"23:00","to":"02:00","tz":"UTC","since":"2027-01-01","until":"2027-01-05"}`,
			"2027-02-01T00:00:00Z", nil},
	} {
		got := Occurrences(mustRule(t, c.rule), utc(c.after), 50)
		if len(c.want) == 0 && len(got) != 0 {
			t.Errorf("%s: %v, açılış beklenmiyordu", c.name, got)
		}
		if strings.Contains(c.rule, "until") && len(got) != len(c.want) {
			t.Errorf("%s: %d açılış, want %d", c.name, len(got), len(c.want))
		}
		for i, w := range c.want {
			if i >= len(got) {
				t.Errorf("%s: %d. açılış yok", c.name, i)
				break
			}
			if g := got[i].Start.UTC().Format(time.RFC3339) + "/" + got[i].End.UTC().Format(time.RFC3339); g != w {
				t.Errorf("%s [%d]: %s, want %s", c.name, i, g, w)
			}
		}
	}
	if n := len(Occurrences(mustRule(t, `{"freq":"monthly","day":31,"from":"01:00","to":"02:00","tz":"UTC","since":"2027-01-01"}`), utc("2027-06-01T00:00:00Z"), 3)); n != 3 {
		t.Errorf("aylık kuraldan 3 açılış istendi, %d geldi", n)
	}
}

func TestActiveAtTable(t *testing.T) {
	weekly := `{"freq":"weekly","days":[1],"from":"23:00","to":"02:00","tz":"UTC","since":"2027-01-04"}`
	ending := `{"freq":"daily","from":"23:00","to":"02:00","tz":"UTC","since":"2027-01-04","until":"2027-01-05"}`
	istanbul := `{"freq":"daily","from":"02:00","to":"04:00","tz":"Europe/Istanbul","since":"2027-01-01"}`
	for _, c := range []struct {
		name, rule, at string
		want           bool
	}{
		{"Salı 01:59", weekly, "2027-01-12T01:59:00Z", true},
		{"Salı 02:01", weekly, "2027-01-12T02:01:00Z", false},
		{"Pazartesi 01:00", weekly, "2027-01-11T01:00:00Z", false},
		{"Pazartesi 23:00", weekly, "2027-01-11T23:00:00Z", true},
		{"since öncesi", weekly, "2026-12-28T23:30:00Z", false},
		{"until günü başlayan, ertesi gün 02:00'ye kadar", ending, "2027-01-06T01:59:00Z", true},
		{"until sonrası", ending, "2027-01-06T23:30:00Z", false},
		{"İstanbul, 22:59 UTC", istanbul, "2027-01-04T22:59:00Z", false},
		{"İstanbul, 23:00 UTC", istanbul, "2027-01-04T23:00:00Z", true},
	} {
		if got := ActiveAt(mustRule(t, c.rule), utc(c.at)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if ActiveAt(Recurrence{Freq: "hourly"}, utc("2027-01-01T00:00:00Z")) {
		t.Error("geçersiz kural susturdu")
	}
}

// TestRecurrenceProperty — rastgele 1.000 kural × an. İki bağımsız denetim:
//  1. ActiveAt(t) ⇔ t, kuralın başından itibaren listelenen bir açılışın içinde
//     (ActiveAt'in "iki gün geriye bak" kısayolunu denetler);
//  2. yakınında saat geçişi olmayan anlarda ActiveAt, yalnız yerel duvar
//     saatine bakan ayrı bir hesapla aynı.
func TestRecurrenceProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(20270104))
	zones := []string{"UTC", "Europe/Istanbul", "Europe/Berlin", "America/New_York",
		"Australia/Lord_Howe", "America/Sao_Paulo", "Pacific/Apia", "Asia/Kathmandu"}
	clock := func() string {
		if rng.Intn(2) == 0 { // geçiş saatlerine yoğunlaş
			return time.Date(2000, 1, 1, rng.Intn(4), rng.Intn(60), 0, 0, time.UTC).Format("15:04")
		}
		return time.Date(2000, 1, 1, rng.Intn(24), rng.Intn(60), 0, 0, time.UTC).Format("15:04")
	}
	oracleChecks, actives := 0, 0
	for i := range 1000 {
		since := time.Date(2010+rng.Intn(19), time.Month(1+rng.Intn(12)), 1+rng.Intn(28), 0, 0, 0, 0, time.UTC)
		if i%50 == 0 { // Apia 2011-12-30'u hiç yaşamadı
			since = time.Date(2011, 12, 25, 0, 0, 0, 0, time.UTC)
		}
		r := Recurrence{From: clock(), To: clock(), TZ: zones[rng.Intn(len(zones))], Since: since.Format(time.DateOnly)}
		if i%50 == 0 {
			r.TZ = "Pacific/Apia"
		}
		if rng.Intn(10) == 0 {
			r.To = r.From
		}
		if rng.Intn(3) == 0 {
			r.Until = since.AddDate(0, 0, rng.Intn(80)).Format(time.DateOnly)
		}
		switch rng.Intn(3) {
		case 0:
			r.Freq = RecurrenceDaily
		case 1:
			r.Freq = RecurrenceWeekly
			r.Days = rng.Perm(7)[:1+rng.Intn(7)]
			for k := range r.Days {
				r.Days[k]++
			}
		default:
			r.Freq = RecurrenceMonthly
			r.Day = MonthDay(1 + rng.Intn(31))
			if rng.Intn(4) == 0 {
				r.Day = MonthDayLast
			}
		}
		if err := r.Validate(); err != nil {
			t.Fatalf("%+v: %v", r, err)
		}
		all := Occurrences(r, since.AddDate(0, 0, -3), 110)
		var ats []time.Time
		for range 8 {
			ats = append(ats, since.Add(time.Duration(rng.Int63n(int64(100*24*time.Hour)))-3*24*time.Hour))
		}
		for _, o := range all {
			if o.Start.Before(since.AddDate(0, 0, 100)) {
				ats = append(ats, o.Start.Add(-1), o.Start, o.End, o.End.Add(1), o.Start.Add(o.End.Sub(o.Start)/2))
			}
		}
		loc, err := time.LoadLocation(r.TZ)
		if err != nil {
			t.Fatal(err)
		}
		for _, at := range ats {
			listed := false
			for _, o := range all {
				listed = listed || o.Contains(at)
			}
			got := ActiveAt(r, at)
			if got != listed {
				t.Fatalf("%+v @ %s: ActiveAt=%v, listede=%v", r, at, got, listed)
			}
			if got {
				actives++
			}
			_, a := at.Add(-72 * time.Hour).In(loc).Zone()
			_, b := at.Add(72 * time.Hour).In(loc).Zone()
			if a == b {
				oracleChecks++
				if want := wallOracle(r, at.In(loc)); got != want {
					t.Fatalf("%+v @ %s: ActiveAt=%v, duvar saati hesabı=%v", r, at, got, want)
				}
			}
		}
	}
	if oracleChecks < 1000 || actives < 1000 {
		t.Fatalf("denetim zayıf: %d duvar saati, %d aktif an", oracleChecks, actives)
	}
}

// wallOracle — geçişsiz bölgede yalnız yerel saat metniyle: bugün ya da dün
// başlayan açılış. Üründeki hesabın hiçbir parçasını kullanmaz.
func wallOracle(r Recurrence, local time.Time) bool {
	const layout = "2006-01-02T15:04"
	now := local.Format("2006-01-02T15:04:05.000000000")
	for back := range 2 {
		d := time.Date(local.Year(), local.Month(), local.Day()-back, 0, 0, 0, 0, time.UTC)
		ds := d.Format(time.DateOnly)
		if ds < r.Since || (r.Until != "" && ds > r.Until) {
			continue
		}
		ok := r.Freq == RecurrenceDaily
		for _, wd := range r.Days {
			ok = ok || time.Weekday(wd%7) == d.Weekday()
		}
		if r.Freq == RecurrenceMonthly {
			lastDay := d.AddDate(0, 0, 1).Day() == 1
			ok = MonthDay(d.Day()) == r.Day || (lastDay && (r.Day == MonthDayLast || int(r.Day) > d.Day()))
		}
		if !ok {
			continue
		}
		end := ds + "T" + r.To
		if r.To <= r.From {
			end = d.AddDate(0, 0, 1).Format(time.DateOnly) + "T" + r.To
		}
		if _, err := time.Parse(layout, end); err != nil {
			panic(err)
		}
		if now >= ds+"T"+r.From+":00.000000000" && now <= end+":00.000000000" {
			return true
		}
	}
	return false
}

func TestParseRecurrenceRejects(t *testing.T) {
	const ok = `{"freq":"weekly","days":[1,3],"from":"23:00","to":"02:00","tz":"Europe/Istanbul","since":"2027-01-04","until":"2027-06-30"}`
	r := mustRule(t, ok)
	if b, _ := json.Marshal(r); string(b) != ok {
		t.Errorf("gidiş dönüş: %s", b)
	}
	last := `{"freq":"monthly","day":"last","from":"01:00","to":"02:00","tz":"UTC","since":"2027-01-01"}`
	if b, _ := json.Marshal(mustRule(t, last)); string(b) != last {
		t.Errorf("gidiş dönüş: %s", b)
	}
	for _, c := range []struct{ name, old, new string }{
		{"bilinmeyen alan", `"freq"`, `"interval":2,"freq"`},
		{"bilinmeyen sıklık", `"weekly"`, `"hourly"`},
		{"günsüz haftalık", `[1,3]`, `[]`},
		{"gün 0", `[1,3]`, `[0]`},
		{"gün 8", `[1,3]`, `[8]`},
		{"yinelenen gün", `[1,3]`, `[1,1]`},
		{"günlükte days", `"weekly"`, `"daily"`},
		{"haftalıkta day", `"freq"`, `"day":3,"freq"`},
		{"aylık gün 32", `"weekly","days":[1,3]`, `"monthly","day":32`},
		{"aylık gün 0", `"weekly","days":[1,3]`, `"monthly","day":0`},
		{"aylık gün metin", `"weekly","days":[1,3]`, `"monthly","day":"first"`},
		{"aylık günsüz", `"weekly","days":[1,3]`, `"monthly"`},
		{"24:00", `"23:00"`, `"24:00"`},
		{"tek haneli saat", `"02:00"`, `"2:00"`},
		{"saniyeli", `"02:00"`, `"02:00:00"`},
		{"boş dilim", `"Europe/Istanbul"`, `""`},
		{"Local", `"Europe/Istanbul"`, `"Local"`},
		{"bilinmeyen dilim", `"Europe/Istanbul"`, `"Mars/Base"`},
		{"boşluklu dilim", `"Europe/Istanbul"`, `" Europe/Istanbul"`},
		{"olmayan tarih", `"2027-01-04"`, `"2027-02-30"`},
		{"since yok", `"since":"2027-01-04",`, ``},
		{"until önce", `"2027-06-30"`, `"2027-01-01"`},
		{"aralık dışı yıl", `"2027-06-30"`, `"9999-01-01"`},
		{"fazladan veri", `"2027-06-30"}`, `"2027-06-30"}{}`},
	} {
		raw := strings.Replace(ok, c.old, c.new, 1)
		if raw == ok {
			t.Fatalf("%s: değişiklik uygulanmadı", c.name)
		}
		if _, err := ParseRecurrence([]byte(raw)); err == nil {
			t.Errorf("%s kabul edildi: %s", c.name, raw)
		}
	}
	for _, raw := range []string{"", "null", "[]", "{", "weekly"} {
		if _, err := ParseRecurrence([]byte(raw)); err == nil {
			t.Errorf("%q kabul edildi", raw)
		}
	}
}
