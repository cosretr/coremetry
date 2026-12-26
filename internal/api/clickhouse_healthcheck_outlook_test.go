package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var outlookToday = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

// daysOf — sizes[0] = dün. Bugün yarım gün sayılır.
func daysOf(host string, todayBytes uint64, sizes ...uint64) []spanDay {
	mk := func(age int, b uint64) spanDay {
		return spanDay{Host: host, Disk: "default", Partition: outlookToday.AddDate(0, 0, -age).Format("20060102"), Today: "20261226", Bytes: b}
	}
	out := []spanDay{mk(0, todayBytes)}
	for i, b := range sizes {
		if b > 0 {
			out = append(out, mk(i+1, b))
		}
	}
	return out
}

func repDays(n int, b uint64) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		out[i] = b
	}
	return out
}

func odisk(host string, total, used uint64, f *chstore.DiskForecast) chstore.DiskStat {
	return chstore.DiskStat{Host: host, Name: "default", TotalBytes: total, FreeBytes: total - used, Forecast: f}
}

func line(days float64) *chstore.DiskForecast { return &chstore.DiskForecast{Status: "ok", Days: days} }

var calm = &chstore.DiskForecast{Status: "none", Reason: "30 günden uzak"}

func TestSpanOutlookArithmetic(t *testing.T) {
	const g = gib
	cases := []struct {
		name       string
		n          int
		days       []spanDay
		total      uint64
		other      uint64
		settled    uint64
		dir        int
		settleIn   int
		settledPct float64
		peakAbove  bool // en yüksek nokta oturduğu yerden yüksek
	}{
		// Saklama 14 → 31, hacim ortada ikiye katlandı: 10 büyük + 10 küçük gün.
		{"hacim ortada ikiye katlandı", 31, daysOf("", 50*g, append(repDays(10, 100*g), repDays(10, 50*g)...)...), 5000 * g, 900 * g, 3100 * g, 1, 18, 80, false},
		{"pencere bugünkü günlerle dolu", 10, daysOf("", 50*g, repDays(9, 100*g)...), 2000 * g, 0, 1000 * g, 0, 0, 50, false},
		{"saklama diskteki veriden kısa", 10, daysOf("", 50*g, repDays(20, 100*g)...), 4000 * g, 0, 1000 * g, -1, 0, 25, false},
		{"örnekleme azaldı, pencere küçülür", 20, daysOf("", 20*g, append(repDays(8, 40*g), repDays(11, 100*g)...)...), 2000 * g, 0, 800 * g, -1, 11, 40, true},
		{"önce büyür sonra küçülür", 20, daysOf("", 50*g, append(append(repDays(7, 100*g), repDays(5, 300*g)...), repDays(7, 10*g)...)...), 4000 * g, 0, 2000 * g, -1, 12, 50, true},
	}
	for _, c := range cases {
		var now uint64
		for _, d := range c.days {
			now += d.Bytes
		}
		o := computeSpanOutlook(spanOutlookIn{RetentionDays: c.n, Days: c.days}, []chstore.DiskStat{odisk("", c.total, now+c.other, nil)})
		if len(o.Hosts) != 1 {
			t.Fatalf("%s: %+v", c.name, o)
		}
		h := o.Hosts[0]
		if h.Why != "" || h.Now != now || h.Settled != c.settled || h.dir() != c.dir || h.SettleIn != c.settleIn ||
			int(h.SettledPct+0.5) != int(c.settledPct) || (h.PeakPct > h.SettledPct+1) != c.peakAbove {
			t.Errorf("%s: %+v dir=%d", c.name, h, h.dir())
		}
		t.Log(h.sentence(c.n))
	}
}

func TestSpanOutlookUnmeasured(t *testing.T) {
	good := daysOf("ch-01", gib, repDays(12, 10*gib)...)
	disks := []chstore.DiskStat{odisk("ch-01", tib, 300*gib, calm)}
	split := append([]spanDay(nil), good...)
	split[3].Disk = "cold"
	for _, c := range []struct {
		name string
		in   spanOutlookIn
		want string
	}{
		{"az gün", spanOutlookIn{RetentionDays: 30, Days: daysOf("ch-01", gib, repDays(6, 10*gib)...)}, "yalnız 6 tam gün"},
		{"yedinci gün yarım olabilir", spanOutlookIn{RetentionDays: 30, Days: daysOf("ch-01", gib, repDays(7, 10*gib)...)}, "yalnız 6 tam gün"},
		{"eksik gün", spanOutlookIn{RetentionDays: 30, Days: daysOf("ch-01", gib, append([]uint64{gib, 0, 0}, repDays(9, gib)...)...)}, "2 gününde span yok"},
		{"kısa saklama", spanOutlookIn{RetentionDays: 2, Days: good}, "saklama süresi 2 gün"},
		{"saklama yok", spanOutlookIn{Days: good}, "tanımlı değil"},
		{"okuma hatası", spanOutlookIn{Why: "span tablosunun günleri okunamadı: zaman aşımı", RetentionDays: 30}, "zaman aşımı"},
		{"sunucu sustu", spanOutlookIn{RetentionDays: 12, Days: good, Hosts: []string{"ch-01", "ch-02"}}, "ch-02"},
		{"iki disk", spanOutlookIn{RetentionDays: 12, Days: split}, "birden çok diske"},
		{"yeni inceltilmiş gün", spanOutlookIn{RetentionDays: 12, Days: good, Thinned: map[string]bool{"20261224": true}}, "inceltilmiş"},
	} {
		wantCheck(t, c.name, diskVerdict(disks, 7, computeSpanOutlook(c.in, disks)), hcUnmeasured, "ölçülemedi", c.want)
	}
	if o := computeSpanOutlook(spanOutlookIn{RetentionDays: 8, Days: daysOf("ch-01", gib, repDays(7, 10*gib)...)}, disks); o.Hosts[0].Why != "" {
		t.Errorf("8 günlük saklamada 7 tam gün yeter: %s", o.Hosts[0].Why)
	}
	on := diskVerdict(disks, 7, computeSpanOutlook(spanOutlookIn{ThinningOn: true, RetentionDays: 12, Days: good}, disks))
	wantCheck(t, "inceltme açık", on, hcInfo, "Trace inceltme açık", "hesaplanamaz")
	if strings.Contains(on.Sentence, "oturur") {
		t.Errorf("inceltme açıkken boyut yazılmaz: %s", on.Sentence)
	}
}

func TestDiskVerdictWithOutlook(t *testing.T) {
	// 10 × 100 GiB + 10 × 50 GiB + bugün 50 GiB = 1550 GiB; 31 günde 3100 GiB.
	days := daysOf("ch-01", 50*gib, append(repDays(10, 100*gib), repDays(10, 50*gib)...)...)
	run := func(total, other uint64, f *chstore.DiskForecast) CHCheck {
		d := []chstore.DiskStat{odisk("ch-01", total, 1550*gib+other, f)}
		return diskVerdict(d, 7, computeSpanOutlook(spanOutlookIn{RetentionDays: 31, Days: days, Hosts: []string{"ch-01"}}, d))
	}
	wantCheck(t, "iki hesap da sakin", run(8000*gib, 900*gib, calm), hcOK,
		"Span'ler 31 günlük saklamayla ch-01 üzerinde 3,0 TiB'ta oturur (bugün 1,5 TiB)", "disk %50 dolar", "daha büyür", "13.01.2027", "aynı kaldığını varsayar")
	wantCheck(t, "düz çizgi sakin, pencere sığmıyor", run(3900*gib, 900*gib, calm), hcWarn, "diske sığmaz", "Bugünkünden 1,5 TiB fazla yer ister", "İki hesap ayrışıyor", "geçmiş artışa bakar")
	wantCheck(t, "düz çizgi oturduktan sonra dolduruyor", run(5000*gib, 900*gib, line(29.5)), hcInfo, "Bu hızla ilk dolacak disk ch-01", "disk %80 dolar", "büyüme durur")
	wantCheck(t, "oturmadan önce dolar: uyarı kalır", run(5000*gib, 900*gib, line(15)), hcWarn, "oturmadan dolar", "uyarı kalıyor")
	wantCheck(t, "yakın tarih yumuşamaz", run(5000*gib, 900*gib, line(5)), hcBad, "5 gün")
	wantCheck(t, "açık problem yumuşamaz", run(5000*gib, 900*gib, &chstore.DiskForecast{Days: 29.5, ProblemID: "p1"}), hcWarn, "uyarı yine de kalıyor")
	c := run(2700*gib, 900*gib, calm)
	wantCheck(t, "günler içinde dolar", c, hcBad, "diske sığmaz")
	if !strings.Contains(c.Todo, "hatalı olanlar dahil, kalıcı olarak siler") {
		t.Errorf("saklama öğüdü silinecek veriyi söylemeli: %s", c.Todo)
	}

	// Oturmuş pencere: düz çizgideki artış span'den gelmiyor, uyarı kalır.
	flat := []chstore.DiskStat{odisk("ch-01", 2000*gib, 1100*gib, line(20))}
	wantCheck(t, "span oturmuş, başka tablo büyüyor", diskVerdict(flat, 7, computeSpanOutlook(spanOutlookIn{RetentionDays: 10, Days: daysOf("ch-01", 50*gib, repDays(9, 100*gib)...)}, flat)),
		hcWarn, "oturmuş durumda", "artık büyümüyor")

	// Bir sunucu susarken ötekindeki tehlike gizlenmez.
	d := []chstore.DiskStat{odisk("ch-01", 3900*gib, 2450*gib, calm)}
	wantCheck(t, "biri sustu, öteki sığmıyor", diskVerdict(d, 7, computeSpanOutlook(spanOutlookIn{RetentionDays: 31, Days: days, Hosts: []string{"ch-01", "ch-02"}}, d)),
		hcWarn, "diske sığmaz", "ölçülemedi: ch-02")
}

func TestAddFillTables(t *testing.T) {
	disks := []chstore.DiskStat{{Host: "ch-01", TotalBytes: 10 * tib, FreeBytes: 2 * tib}, {Host: "ch-02", TotalBytes: 10 * tib, FreeBytes: 5 * tib}}
	inner := func(n string) string { return ".inner_id." + n }
	mk := func(h, name string, b uint64) fillTable {
		return fillTable{Host: h, Table: name, Bytes: b, Rows: 1234, Oldest: "2026-11-25", Newest: "2026-12-26"}
	}
	tables := []fillTable{mk("ch-01", "spans_local", 4*tib), mk("ch-01", inner("aaa"), 2*tib), mk("ch-01", inner("bbb"), tib), mk("ch-02", inner("aaa"), tib), mk("ch-02", "spans_local", 4*tib)}
	for _, n := range []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9"} {
		tables = append(tables, mk("ch-01", n, gib))
	}
	owners := innerOwners{"ch-01": {inner("aaa"): "db_summary_5m"}, "ch-02": {inner("aaa"): "service_summary_5m"}}
	base := CHCheck{State: hcOK, Sentence: "Diski dolduran Coremetry'nin kendi tabloları."}
	c := addFillTables(base, disks, tables, owners)
	wantCheck(t, "özet tabloların payı", c, hcOK, "ch-01 üzerindeki 7,0 TiB", "4,0 TiB kadarı span", "3,0 TiB kadarı özet tablo")
	all := strings.Join(c.Details, "\n")
	for _, want := range []string{"ch-01 · özet tablo db_summary_5m: 2,0 TiB, 1.234 satır, en eski bölüm 2026-11-25, en yeni 2026-12-26",
		"ch-01 · sahipsiz özet tablo .inner_id.bbb", "silinebilir demek değildir", "ch-02 · özet tablo service_summary_5m", "ch-01 · diğer 2 Coremetry tablosu: toplam 2,0 GiB"} {
		if !strings.Contains(all, want) {
			t.Errorf("ayrıntıda %q yok:\n%s", want, all)
		}
	}
	if s := strings.Join(addFillTables(base, disks, tables, nil).Details, "\n"); strings.Contains(s, "sahipsiz") {
		t.Error("view listesi okunamadıysa tablo sahipsiz sayılmaz")
	}
	log := func(b uint64, age int64) fillTable {
		return fillTable{Host: "ch-01", Table: "query_log", System: true, Bytes: b, OldestDay: "2026-03-01", AgeDays: age}
	}
	// ch-01'de kullanılan 8 TiB; sınır %5 = 409,6 GiB.
	c = addFillTables(base, disks, []fillTable{mk("ch-01", "spans", tib), log(500*gib, 300)}, owners)
	wantCheck(t, "sınırsız kayıt tablosu", c, hcInfo, "query_log", "300 günlük", "trace'leri bunun içinde değil", "DBA")
	if !strings.Contains(strings.Join(c.Details, "\n"), "query_log 500 GiB (en eski gün 2026-03-01)") {
		t.Errorf("kayıt tablosunun günü yok: %v", c.Details)
	}
	for _, l := range []fillTable{log(400*gib, 300), log(500*gib, 30)} {
		wantCheck(t, "sınırın altında", addFillTables(base, disks, []fillTable{l}, owners), hcOK)
	}
}

// Uzak ama büyük taşma, günler içindeki tehlikeyi gizlemez.
func TestOutlookNearestDangerWins(t *testing.T) {
	// İkisi de günde 100 GiB, 10 gün dolu (1050 GiB), 31 günde 3100 GiB.
	days := append(daysOf("ch-01", 50*gib, repDays(10, 100*gib)...), daysOf("ch-02", 50*gib, repDays(10, 100*gib)...)...)
	// ch-01: 2000 GiB diskte 1050 + 0; %95 = 1900 GiB, 9 gün sonra, sonunda %155.
	// ch-02: 10000 GiB diskte 8000 GiB başka veri; %95 = span 1500, 5. günde aşılır, sonunda %111.
	disks := []chstore.DiskStat{odisk("ch-01", 2000*gib, 1050*gib, calm), odisk("ch-02", 10000*gib, 9050*gib, calm)}
	c := diskVerdict(disks, 7, computeSpanOutlook(spanOutlookIn{RetentionDays: 31, Days: days}, disks))
	wantCheck(t, "yakın tehlike", c, hcBad, "ch-02 üzerinde 3,0 TiB'ta oturur")
}

// Hacim üç gün önce ikiye katlandıysa 7 günlük ortalama gerçeği küçük gösterir.
func TestOutlookVolumeShift(t *testing.T) {
	// Ortalama (3×200 + 4×100)/7 = 142 GiB → 20 günde 2,8 TiB; son 3 günün hızıyla 4000 GiB.
	run := func(total uint64, sizes ...uint64) CHCheck {
		days := daysOf("ch-01", 100*gib, sizes...)
		var now uint64
		for _, d := range days {
			now += d.Bytes
		}
		d := []chstore.DiskStat{odisk("ch-01", total, now, calm)}
		return diskVerdict(d, 7, computeSpanOutlook(spanOutlookIn{RetentionDays: 20, Days: days}, d))
	}
	doubled := append(repDays(3, 200*gib), repDays(16, 100*gib)...)
	wantCheck(t, "yeni düzey sığmıyor", run(3950*gib, doubled...), hcWarn, "son 3 günde hacim belirgin arttı (günde 200 GiB)", "3,9 TiB ister", "diske sığmaz")
	wantCheck(t, "yeni düzey sığıyor", run(8000*gib, doubled...), hcOK, "disk en çok %50 dolar")
	// Hafta sonu düşüşü yeni düzey değildir.
	week := append(append(repDays(3, 200*gib), repDays(2, 100*gib)...), append(repDays(5, 200*gib), repDays(9, 180*gib)...)...)
	if c := run(8000*gib, week...); c.State != hcOK || strings.Contains(c.Sentence, "belirgin arttı") {
		t.Errorf("hafta sonu düzey değişimi sayıldı: %s", c.Sentence)
	}
}

func TestOutlookDisagreementReasons(t *testing.T) {
	days := daysOf("ch-01", 50*gib, append(repDays(10, 100*gib), repDays(10, 50*gib)...)...)
	in := spanOutlookIn{RetentionDays: 31, Days: days}
	d := []chstore.DiskStat{odisk("ch-01", 4500*gib, 2450*gib, line(25))}
	wantCheck(t, "çizgi doldurur, hesap %89'da durur", diskVerdict(d, 7, computeSpanOutlook(in, d)), hcWarn, "İki hesap ayrışıyor", "o zaman da %89 dolacağı")

	// Tek yoğun gün (200 GiB): ortalama 114 → %78, en yoğun gün kalıcı olursa %125.
	in.Days = daysOf("ch-01", 50*gib, append([]uint64{200 * gib}, append(repDays(9, 100*gib), repDays(10, 50*gib)...)...)...)
	d = []chstore.DiskStat{odisk("ch-01", 5700*gib, 2550*gib, line(29.5))}
	wantCheck(t, "yoğun gün kalıcı olabilir", diskVerdict(d, 7, computeSpanOutlook(in, d)), hcWarn, "en yoğun günü kalıcı olursa disk tamamen dolacağı", "uyarı kalıyor")

	// İlk dolacak disk yumuşadı, öteki yumuşamadı: sebep ötekini anlatır.
	in.Days = append(append([]spanDay(nil), days...), daysOf("ch-02", 50*gib, repDays(30, 100*gib)...)...)
	d = []chstore.DiskStat{odisk("ch-01", 5000*gib, 2450*gib, line(28)), odisk("ch-02", 6000*gib, 3950*gib, line(29.5))}
	wantCheck(t, "uyarıyı süren disk", diskVerdict(d, 7, computeSpanOutlook(in, d)), hcWarn, "ilk dolacak disk ch-01", "ch-02 üzerinde span'ler artık büyümüyor")
}

// Birkaç günü kalan pencerede cümle "silinince büyür" demez.
func TestOutlookNearlyFullSentence(t *testing.T) {
	d := []chstore.DiskStat{odisk("ch-01", 8000*gib, 1801*gib, calm)}
	c := diskVerdict(d, 7, computeSpanOutlook(spanOutlookIn{RetentionDays: 20, Days: daysOf("ch-01", gib, repDays(18, 100*gib)...)}, d))
	wantCheck(t, "neredeyse dolu", c, hcOK, "Birkaç gün içinde", "daha büyür")
}
