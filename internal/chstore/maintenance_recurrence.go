package chstore

// maintenance_recurrence.go — tekrarlayan bakım penceresinin kuralı ve hesabı.
// Bütün dosya SAFTIR: saat, veritabanı ve sunucunun yerel dilimi okunmaz.
//
// Açılışları önceden satır olarak üreten bir arka plan işi BİLEREK yok: iş
// durursa pencere açılmaz ve gece herkes uyanırdı. Bir anın pencere içinde
// olup olmadığı kuraldan, o anda hesaplanır.
//
// Sınır kuralları:
//   - Bitiş ≤ başlangıç ise bitiş ertesi gündür; açılış BAŞLADIĞI güne
//     aittir. Eşitlik tam bir gündür.
//   - Ayda olmayan gün o ayın son günüdür.
//   - Yaz saatine geçişte var olmayan saat, atlamadan sonraki ilk ana kayar;
//     iki uç da boşluktaysa o gün açılış yoktur.
//   - Kış saatine geçişte iki kez yaşanan saatte başlangıç İLK, bitiş İKİNCİ
//     geçiştir.
//   - Açılışın iki ucu da dahildir (tek seferlik pencerenin kuralı).
//
// Go'nun time.Date'i atlanan ve yinelenen saatte hangi yöne gideceğini garanti
// etmez; bu yüzden duvar saati resolveWall ile açıkça çözülür.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

const (
	RecurrenceDaily   = "daily"
	RecurrenceWeekly  = "weekly"
	RecurrenceMonthly = "monthly"
)

// MonthDay — aylık kuralın günü: 1-31 ya da MonthDayLast. JSON'da sayı ya da
// "last"; 0 = alan yok.
type MonthDay int

const MonthDayLast MonthDay = -1

func (d MonthDay) MarshalJSON() ([]byte, error) {
	if d == MonthDayLast {
		return []byte(`"last"`), nil
	}
	return json.Marshal(int(d))
}

func (d *MonthDay) UnmarshalJSON(b []byte) error {
	if string(b) == `"last"` {
		*d = MonthDayLast
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil || n < 1 || n > 31 {
		return errors.New(`day must be 1-31 or "last"`)
	}
	*d = MonthDay(n)
	return nil
}

// Recurrence — operatörün yazdığı kural (maintenance_windows.recurrence).
type Recurrence struct {
	Freq  string   `json:"freq"`            // daily | weekly | monthly
	Days  []int    `json:"days,omitempty"`  // weekly: 1 Pazartesi … 7 Pazar
	Day   MonthDay `json:"day,omitzero"`    // monthly
	From  string   `json:"from"`            // SS:DD, TZ diliminde
	To    string   `json:"to"`              // SS:DD; ≤ From ise ertesi gün
	TZ    string   `json:"tz"`              // IANA adı
	Since string   `json:"since"`           // YYYY-AA-GG, ilk gün
	Until string   `json:"until,omitempty"` // son gün (dahil); boş = süresiz
}

// Occurrence — tek açılış; iki uç da dahil.
type Occurrence struct {
	Start, End time.Time
}

// Contains — t açılışın içinde mi.
func (o Occurrence) Contains(t time.Time) bool {
	return !t.Before(o.Start) && !t.After(o.End)
}

// ParseRecurrence — katı okuma: bilinmeyen alan, fazladan veri ya da bozuk
// değer hatadır, sessizce düzeltilmez. Hem istek hem saklı metin buradan geçer.
func ParseRecurrence(raw []byte) (Recurrence, error) {
	var r Recurrence
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return Recurrence{}, fmt.Errorf("recurrence: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Recurrence{}, errors.New("recurrence: unexpected data after the rule")
	}
	if err := r.Validate(); err != nil {
		return Recurrence{}, err
	}
	return r, nil
}

// Validate — kuralın hesaplanabilir olup olmadığı.
func (r Recurrence) Validate() error {
	_, err := r.compile()
	return err
}

// compiledRecurrence — doğrulanmış kural; günler "yerel takvim günü" olarak
// UTC gece yarısıyla temsil edilir (dilimden bağımsız takvim aritmetiği).
type compiledRecurrence struct {
	freq         string
	weekdays     [8]bool // 1..7
	day          MonthDay
	from, to     time.Duration
	loc          *time.Location
	since, until time.Time // until sıfır = süresiz
}

func (r Recurrence) compile() (compiledRecurrence, error) {
	c := compiledRecurrence{freq: r.Freq, day: r.Day}
	fail := func(format string, a ...any) (compiledRecurrence, error) {
		return compiledRecurrence{}, fmt.Errorf("recurrence: "+format, a...)
	}
	if r.Freq != RecurrenceWeekly && len(r.Days) > 0 {
		return fail("days is only valid for weekly")
	}
	if r.Freq != RecurrenceMonthly && r.Day != 0 {
		return fail("day is only valid for monthly")
	}
	switch r.Freq {
	case RecurrenceDaily:
	case RecurrenceWeekly:
		if len(r.Days) == 0 {
			return fail("weekly needs at least one day")
		}
		for _, d := range r.Days {
			if d < 1 || d > 7 {
				return fail("days must be 1 (Monday) to 7 (Sunday), got %d", d)
			}
			if c.weekdays[d] {
				return fail("day %d is listed twice", d)
			}
			c.weekdays[d] = true
		}
	case RecurrenceMonthly:
		if r.Day != MonthDayLast && (r.Day < 1 || r.Day > 31) {
			return fail(`monthly needs day 1-31 or "last"`)
		}
	default:
		return fail("freq must be daily, weekly or monthly")
	}

	var err error
	if c.from, err = parseWallClock(r.From); err != nil {
		return fail("from: %w", err)
	}
	if c.to, err = parseWallClock(r.To); err != nil {
		return fail("to: %w", err)
	}
	if c.loc, err = recurrenceLocation(r.TZ); err != nil {
		return fail("%w", err)
	}
	if c.since, err = parseRecurrenceDate(r.Since); err != nil {
		return fail("since: %w", err)
	}
	if r.Until != "" {
		if c.until, err = parseRecurrenceDate(r.Until); err != nil {
			return fail("until: %w", err)
		}
		if c.until.Before(c.since) {
			return fail("until is before since")
		}
	}
	return c, nil
}

func parseWallClock(s string) (time.Duration, error) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != len("15:04") {
		return 0, fmt.Errorf("%q is not a HH:MM time", s)
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
}

// parseRecurrenceDate — yıl sınırı DateTime64(9) aralığını (2262) korur.
func parseRecurrenceDate(s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil || t.Year() < 2000 || t.Year() > 2200 {
		return time.Time{}, fmt.Errorf("%q is not a YYYY-MM-DD date", s)
	}
	return t, nil
}

// recurrenceLocs — ad → *time.Location. calendarLocCache KULLANILMAZ: o,
// çözülemeyen adı UTC diye saklar; burada bilinmeyen dilim hatadır.
var recurrenceLocs sync.Map

func recurrenceLocation(name string) (*time.Location, error) {
	if name == "" || name != strings.TrimSpace(name) {
		return nil, errors.New("tz: an IANA name such as Europe/Istanbul is required")
	}
	if v, ok := recurrenceLocs.Load(name); ok {
		return v.(*time.Location), nil
	}
	if err := ValidateCalendarTimezone(name); err != nil {
		return nil, fmt.Errorf("tz: unknown or server-dependent time zone %q", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("tz: %w", err)
	}
	recurrenceLocs.Store(name, loc)
	return loc, nil
}

// matches — kural bu takvim gününde açılıyor mu.
func (c compiledRecurrence) matches(day time.Time) bool {
	if day.Before(c.since) || (!c.until.IsZero() && day.After(c.until)) {
		return false
	}
	switch c.freq {
	case RecurrenceDaily:
		return true
	case RecurrenceWeekly:
		wd := int(day.Weekday())
		if wd == 0 {
			wd = 7
		}
		return c.weekdays[wd]
	default: // monthly
		last := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		want := int(c.day)
		if c.day == MonthDayLast || want > last {
			want = last
		}
		return day.Day() == want
	}
}

// occurrenceOn — o gün başlayan açılış; yoksa ok=false.
func (c compiledRecurrence) occurrenceOn(day time.Time) (Occurrence, bool) {
	if !c.matches(day) {
		return Occurrence{}, false
	}
	endWall := day.Add(c.to)
	if c.to <= c.from {
		endWall = endWall.AddDate(0, 0, 1)
	}
	o := Occurrence{
		Start: resolveWall(day.Add(c.from), c.loc, false),
		End:   resolveWall(endWall, c.loc, true),
	}
	return o, o.Start.Before(o.End) // iki uç da boşlukta → aynı an → açılış yok
}

// localDay — t'nin loc'taki takvim günü (UTC gece yarısı olarak).
func localDay(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// resolveWall — duvar saatini (UTC alanlarında taşınır) loc'taki ana çevirir.
// Yinelenen saatte last ikinci geçişi, değilse ilkini seçer; var olmayan
// saatte atlamanın anını döner.
func resolveWall(wall time.Time, loc *time.Location, last bool) time.Time {
	const reach = 36 * time.Hour // en büyük UTC farkından (±14 sa) geniş
	offset := func(t time.Time) time.Duration {
		_, sec := t.Zone()
		return time.Duration(sec) * time.Second
	}
	var found time.Time
	seg := wall.Add(-reach).In(loc)
	for {
		off := offset(seg)
		start, end := seg.ZoneBounds()
		at := wall.Add(-off)
		if (start.IsZero() || !at.Before(start)) && (end.IsZero() || at.Before(end)) {
			found = at
			if !last {
				break
			}
		}
		if end.IsZero() || end.After(wall.Add(reach)) {
			break
		}
		next := end.In(loc)
		// Boşluk: saat end+off'tan end+offset(next)'e atlar.
		if gapFrom, gapTo := end.Add(off), end.Add(offset(next)); !wall.Before(gapFrom.UTC()) && wall.Before(gapTo.UTC()) {
			return end.In(loc)
		}
		seg = next
	}
	return found.In(loc)
}

// Occurrences — bitişi after'dan önce olmayan ilk n açılış, sırayla (after o
// an süren bir açılışın içindeyse ilk eleman odur). Geçersiz kural nil döner.
func Occurrences(r Recurrence, after time.Time, n int) []Occurrence {
	c, err := r.compile()
	if err != nil || n <= 0 {
		return nil
	}
	day := localDay(after, c.loc).AddDate(0, 0, -2)
	if day.Before(c.since) {
		day = c.since
	}
	// En seyrek kural aylıktır; bir ay saat geçişine denk gelip düşebilir.
	limit := day.AddDate(0, 0, 62*(n+1))
	if !c.until.IsZero() && c.until.Before(limit) {
		limit = c.until
	}
	var out []Occurrence
	for ; !day.After(limit) && len(out) < n; day = day.AddDate(0, 0, 1) {
		if o, ok := c.occurrenceOn(day); ok && !o.End.Before(after) {
			out = append(out, o)
		}
	}
	return out
}

// ActiveAt — t bir açılışın içinde mi. Yalnız t'nin yerel gününe ve önceki iki
// güne bakar (en uzun açılış ertesi güne, saat atlaması bir sonrakine sarkar).
// Geçersiz kural SUSTURMAZ: kaçan alarm fazladan bildirimden kötüdür.
func ActiveAt(r Recurrence, t time.Time) bool {
	c, err := r.compile()
	if err != nil {
		return false
	}
	today := localDay(t, c.loc)
	for back := 0; back <= 2; back++ {
		if o, ok := c.occurrenceOn(today.AddDate(0, 0, -back)); ok && o.Contains(t) {
			return true
		}
	}
	return false
}
