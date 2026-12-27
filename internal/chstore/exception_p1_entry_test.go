package chstore

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	p1tHour = int64(time.Hour)
	p1tDay  = 24 * p1tHour
	p1tNow  = 1000 * p1tDay
)

// p1tOld — 90 gündür damlayan, toplamı 500'ü çoktan geçmiş grup.
func p1tOld(edit func(*ExceptionGroup)) ExceptionGroup {
	g := ExceptionGroup{Fingerprint: "fp", Type: "java.io.IOException", State: ExStateNew,
		FirstSeen: p1tNow - 90*p1tDay, LastSeen: p1tNow, Occurrences: 90 * 24 * 20, HourStart: p1tNow, HourCount: 20}
	if edit != nil {
		edit(&g)
	}
	return g
}

func TestExceptionP1Entry(t *testing.T) {
	cfg := DefaultExceptionTriage()
	closed := func(ago int64, atResolve uint64) func(*ExceptionGroup) {
		return func(g *ExceptionGroup) {
			r := g.LastSeen - ago
			g.State, g.ResolvedAt, g.OccurrencesAtResolve = ExStateRegressed, &r, atResolve
		}
	}
	young := func(age int64, occ uint64) func(*ExceptionGroup) {
		return func(g *ExceptionGroup) { g.FirstSeen, g.Occurrences, g.HourCount = g.LastSeen-age, occ, 1 }
	}
	total := p1tOld(nil).Occurrences
	for _, c := range []struct {
		name string
		edit func(*ExceptionGroup)
		want string
	}{
		{"kronik damla", nil, ""},
		{"3 günde 500", young(3*p1tDay, 500), ExP1New},
		{"3 günde 499", young(3*p1tDay, 499), ""},
		{"tam 7 gün", young(7*p1tDay, 500), ExP1New},
		{"7 günü geçmiş", young(7*p1tDay+1, 500), ""},
		{"patlama", young(10*int64(time.Minute), 1000), ExP1Burst},
		{"saatte olağanın 3 katı", func(g *ExceptionGroup) { g.HourCount = 60 }, ExP1Surge},
		{"3 katın altında", func(g *ExceptionGroup) { g.HourCount = 59 }, ""},
		{"3 katı ama saatte 30'un altında", func(g *ExceptionGroup) { g.Occurrences, g.HourCount = 600, 29 }, ""},
		{"3 katı ve saatte 30", func(g *ExceptionGroup) { g.Occurrences, g.HourCount = 600, 30 }, ExP1Surge},
		{"hızlı ama toplam 500'ün altında", func(g *ExceptionGroup) { g.Occurrences, g.HourCount = 499, 200 }, ""},
		{"kapanıştan sonra 2 günde 500", closed(2*p1tDay, total-500), ExP1Returned},
		{"kapanıştan sonra 499", closed(2*p1tDay, total-499), ""},
		{"5 hafta önce kapanmış", closed(35*p1tDay, total-5000), ""},
		{"geri gelmiş, anlık görüntü yok", closed(2*p1tDay, 0), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := exceptionP1Entry(p1tOld(c.edit), cfg); got != c.want {
				t.Fatalf("neden = %q, beklenen %q", got, c.want)
			}
		})
	}
	// Eşik ayardan gelir; sıfır config varsayılandır.
	g := p1tOld(young(p1tDay, 100))
	if exceptionP1Entry(g, ExceptionTriageConfig{}) != "" {
		t.Error("sıfır config her grubu P1 yaptı")
	}
	cfg.P1MinOccurrences = 100
	if exceptionP1Entry(g, cfg) != ExP1New {
		t.Error("p1MinOccurrences okunmuyor")
	}
}

// "P1 olan P1 kalır": giriş nedeni ortadan kalksa da damga ve ilk neden durur,
// kapanışta silinir.
func TestExceptionP1EntryIsRemembered(t *testing.T) {
	cfg := DefaultExceptionTriage()
	step := func(prev *ExceptionGroup, at int64, inc uint64) ExceptionGroup {
		in := ExceptionGroup{Fingerprint: "fp", Type: "java.io.IOException", FirstSeen: at, LastSeen: at, Occurrences: inc}
		m := mergeExceptionGroup(in, prev)
		stampExceptionP1Entry(&m, in, prev, cfg)
		return m
	}
	// Yeni grup: 3. günde 500'ü geçer, 40 gün sonra hâlâ damlar.
	g := step(nil, p1tNow, 200)
	if g.P1EntryAt != 0 {
		t.Fatal("200 olayla girdi")
	}
	g = step(&g, p1tNow+3*p1tDay, 300)
	g = step(&g, p1tNow+40*p1tDay, 1)
	if g.P1EntryBy != ExP1New || g.P1EntryAt != p1tNow+3*p1tDay {
		t.Fatalf("yeni giriş unutuldu: %q %d", g.P1EntryBy, g.P1EntryAt)
	}
	if exceptionP1Entry(g, cfg) != "" || ExceptionP1EntryCause(g, cfg) != ExP1New {
		t.Error("neden damgadan okunmuyor")
	}

	// Hızlanan eski grup: saat bitince neden kaybolur, P1 kaybolmaz.
	old := p1tOld(nil)
	s := step(&old, p1tNow+p1tHour, 200)
	s = step(&s, p1tNow+2*p1tHour, 1)
	if s.P1EntryBy != ExP1Surge {
		t.Fatalf("hızlanma unutuldu: %q", s.P1EntryBy)
	}

	markExceptionResolved(&s, p1tNow+3*p1tHour)
	if s.P1EntryAt != 0 || s.P1EntryBy != "" {
		t.Error("kapanış damgayı silmedi")
	}

	// Kapalı, yok sayılan ve Oracle grubu damga almaz.
	for _, edit := range []func(*ExceptionGroup){
		func(g *ExceptionGroup) { g.State = ExStateResolved },
		func(g *ExceptionGroup) { g.State = ExStateIgnored },
		func(g *ExceptionGroup) { g.Fingerprint = OracleGroupPrefix + "abc" },
	} {
		x := p1tOld(func(g *ExceptionGroup) { g.HourCount = 5000 })
		edit(&x)
		if stampExceptionP1Entry(&x, x, nil, cfg); x.P1EntryAt != 0 {
			t.Errorf("damga almamalıydı: %s %s", x.Fingerprint, x.State)
		}
	}
}

// Yenileme 5 saat durup birden okuyunca damlayan grubun 5 saatlik artımı tek
// saate yazılır; bu hızlanma değildir ve kalıcı P1 bırakmaz.
func TestExceptionP1EntryIgnoresBulkHour(t *testing.T) {
	cfg := DefaultExceptionTriage()
	step := func(prev ExceptionGroup, first, last int64, n uint64) ExceptionGroup {
		in := ExceptionGroup{Fingerprint: "fp", Type: prev.Type, FirstSeen: first, LastSeen: last, Occurrences: n}
		m := mergeExceptionGroup(in, &prev)
		stampExceptionP1Entry(&m, in, &prev, cfg)
		return m
	}
	min := int64(time.Minute)
	g := step(p1tOld(nil), p1tNow+min, p1tNow+5*p1tHour, 100) // olağan: saatte 20
	g = step(g, p1tNow+5*p1tHour+min, p1tNow+5*p1tHour+2*min, 1)
	if g.HourCount != 101 || g.P1EntryAt != 0 || ExceptionP1EntryCause(g, cfg) != "" {
		t.Fatalf("toplu artım hızlanma sayıldı: %d %q", g.HourCount, ExceptionP1EntryCause(g, cfg))
	}
	// Saat dönünce ölçü yeniden geçerli.
	g = step(g, p1tNow+6*p1tHour, p1tNow+6*p1tHour+min, 90)
	if g.P1EntryBy != ExP1Surge {
		t.Fatalf("sonraki saatin hızlanması kaçtı: %q", g.P1EntryBy)
	}
}

// Kolon bayrağı: SELECT, Scan ve INSERT birlikte açılır, damga her yazımda taşınır.
func TestExceptionP1EntryColumns(t *testing.T) {
	alters := migrateDDLSlice(t, "alters")
	for _, col := range exP1EntryCols {
		if !slices.ContainsFunc(alters, func(a string) bool {
			return strings.HasPrefix(a, "ALTER TABLE exception_groups ADD COLUMN IF NOT EXISTS "+col+" ")
		}) {
			t.Errorf("alters diliminde %s yok", col)
		}
	}
	for _, on := range []bool{false, true} {
		var qs []string
		var app [][]any
		row := append(exSnapStoredRow(true), "")
		if on {
			row = append(row, 5*p1tHour, ExP1Surge)
		}
		st := &Store{conn: exSnapFakeConn{row: row, queries: &qs, appended: &app}}
		st.hasExResolveSnapCol.Store(true)
		st.hasExResolveSourceCol.Store(true)
		st.hasExP1EntryCols.Store(on)
		if err := st.AssignExceptionGroup(context.Background(), "fp", "u1"); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(qs, "\n"), "p1_entry_at") != on {
			t.Errorf("bayrak %v: sorgular %v", on, qs)
		}
		if on && (len(app) != 1 || len(app[0]) != 17 || !app[0][15].(time.Time).Equal(time.Unix(0, 5*p1tHour)) || app[0][16] != ExP1Surge) {
			t.Fatalf("damga tam satırda taşınmadı: %v", app)
		}
	}
}

// Damgadan önceki satırlar: kural açıldığında P1 görünen gerçek grup, damga yok
// diye Kronik'e düşmez; ilk yenilemede de saat döndü diye kaybolmaz.
func TestExceptionP1EntryUpgrade(t *testing.T) {
	cfg := DefaultExceptionTriage()
	step := func(prev ExceptionGroup, at int64) ExceptionGroup {
		in := ExceptionGroup{Fingerprint: "fp", Type: prev.Type, FirstSeen: at, LastSeen: at, Occurrences: 1}
		m := mergeExceptionGroup(in, &prev)
		stampExceptionP1Entry(&m, in, &prev, cfg)
		return m
	}
	aged := func(days int64, occ uint64) ExceptionGroup {
		return p1tOld(func(g *ExceptionGroup) { g.FirstSeen, g.Occurrences, g.HourCount = p1tNow-days*p1tDay, occ, 1 })
	}
	for _, c := range []struct {
		name string
		g    ExceptionGroup
		want string
	}{
		{"10 günlük, haftada 700", aged(10, 1000), ExP1New},
		{"10 günlük, haftada 350", aged(10, 500), ""},
		{"30 günlük, haftada 700", aged(30, 3000), ExP1New},
		{"31 günlük: ortalama ilk haftayı anlatmaz", aged(31, 31000), ""},
		{"son saati hızlanmış", p1tOld(func(g *ExceptionGroup) { g.HourCount = 300 }), ExP1Surge},
		{"kronik", p1tOld(nil), ""},
	} {
		if got := ExceptionP1EntryCause(c.g, cfg); got != c.want {
			t.Errorf("%s: ekranda %q, beklenen %q", c.name, got, c.want)
		}
		// İlk yazım iki saat sonra gelir: saat sayacı sıfırdan başlar.
		first := step(c.g, p1tNow+2*p1tHour)
		if got := ExceptionP1EntryCause(first, cfg); got != c.want {
			t.Errorf("%s: ilk yenilemede %q, beklenen %q", c.name, got, c.want)
		}
		if again := step(first, p1tNow+4*p1tHour); ExceptionP1EntryCause(again, cfg) != c.want {
			t.Errorf("%s: ikinci yenilemede değişti", c.name)
		}
	}
	// Bakılmış satırda tahmin yapılmaz: ilk haftası izlenen yavaş grup sonradan
	// ortalaması yükselse de "yeni" sayılmaz.
	g := aged(10, 1000)
	g.P1EntryBy = exP1Seen
	if got := ExceptionP1EntryCause(g, cfg); got != "" {
		t.Errorf("bakılmış satır tahminle girdi: %q", got)
	}
	// Uzun süren yükseltmede ilk yazım toplu artımdır; P1 yine düşmez.
	prev := aged(10, 1000)
	in := ExceptionGroup{Fingerprint: "fp", Type: prev.Type, FirstSeen: p1tNow + 1, LastSeen: p1tNow + 5*p1tHour, Occurrences: 9}
	m := mergeExceptionGroup(in, &prev)
	if stampExceptionP1Entry(&m, in, &prev, cfg); m.P1EntryBy != ExP1New {
		t.Errorf("toplu ilk yazımda düştü: %q", m.P1EntryBy)
	}
	// Kapalı satırın ömür toplamı geri gelişte giriş sayılmaz.
	closed := aged(10, 1000)
	closed.State = ExStateResolved
	r := p1tNow
	closed.ResolvedAt, closed.OccurrencesAtResolve = &r, 1000
	if back := step(closed, p1tNow+p1tHour); back.P1EntryAt != 0 {
		t.Errorf("geri gelen grup eski toplamıyla girdi: %q", back.P1EntryBy)
	}
}

// Alanı bilmeyen kayıtlı ayar yeni kuralı alır; kapatma saklanır.
func TestExceptionP1OldRuleDefault(t *testing.T) {
	var c ExceptionTriageConfig
	if err := json.Unmarshal([]byte(`{"p1FreshHours":4,"p1MinOccurrences":500}`), &c); err != nil || NormalizeExceptionTriage(c).P1OldRule {
		t.Fatalf("eski ayar yeni kuralı almadı: %v", err)
	}
	c.P1OldRule = true
	if !NormalizeExceptionTriage(c).P1OldRule {
		t.Error("kapatma normalize'da kayboldu")
	}
}
