package api

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// clickhouse_healthcheck_outlook.go — "span'ler nerede oturur": saklama süresi
// eski günleri sildiği için span tablosu sonsuza dek büyümez. Düz çizgi tahmini
// (sysstats_forecast.go) bunu bilmez; silinen gün gelen günden küçükse ya da
// saklama yeni uzatıldıysa iki yönde de yanılır. Burada yalnız parça üst verisi
// (system.parts) okunur, veri taranmaz; hesap SAFtır.
//
// Hesap: bir gün saklama süresi dolunca bütün halinde silinir (TTL gün
// sınırındadır), yani diskte en çok N gün vardır (bugün dahil). Gelecek her gün
// son 7 tam günün ortalaması kadar sayılır, bugün diskte duran günler kendi
// gerçek boylarıyla silinir.
//
// Durum kuralı (diskVerdict):
//   - yol üzerindeki en yüksek doluluk %85'i geçerse uyarı, %95'e
//     self-disk-eta eşiğinden (varsayılan 7 gün) önce varırsa sorun: doluluk
//     için geçerli olan aynı iki sınır;
//   - düz çizginin uyarısı yalnız şu üçü birden doğruysa bilgiye iner: büyüme
//     pencerenin dolmasından geliyor, düz çizgi diski pencere oturduktan SONRA
//     dolduruyor, hesaplanan en yüksek doluluk son 7 günün EN YOĞUN günü kalıcı
//     olsa bile %85'in altında. Oturmadan önce
//     dolan disk, yakın tarih (eşikten az) ve açık Problem hiç yumuşatılmaz;
//   - hacim son günlerde yeni bir düzeye çıktıysa 7 günlük ortalama düşük kalır:
//     aynı iki sınır son günlerin hızıyla da aranır.

const (
	hcOutlookDays = 7 // ortalamaya giren tam gün: bir hafta, hafta sonu dahil
	// Yeni düzey: son 2-4 günün en düşüğü, önceki günlerin en yükseğini dörtte
	// bir aşıyor. Beş gün aranmaz: hafta içi, hafta sonuna göre hep yüksektir.
	hcShiftRatio   = 1.25
	hcShiftMaxDays = 4
)

// spanDay — bir düğümde bir günlük bölümün baytı.
type spanDay struct {
	Host, Disk, Partition string // Partition: 20261226
	Today                 string // sunucunun günü, aynı biçim
	Bytes                 uint64
}

type spanOutlookIn struct {
	Why           string // dolu: hiçbir düğümde hesaplanamaz
	ThinningOn    bool
	Thinned       map[string]bool // inceltmenin dokunduğu günler
	RetentionDays int
	Hosts         []string // cevap vermesi beklenen düğümler
	Days          []spanDay
}

// hostOutlook — bir düğümün hesabı; Why doluysa ölçülemedi.
type hostOutlook struct {
	Host, Disk, Why             string
	Now, Avg, Min, Max, Settled uint64
	Peak                        uint64 // yol üzerinde span'lerin en büyük boyu
	SettledPct, PeakPct         float64
	MaxPct                      float64 // en yoğun gün kalıcı olursa oturduğu doluluk
	// Son günlerde hacim yeni bir düzeye çıktıysa (RecentDays > 0) o hızla hesap.
	RecentDays, RecentHighIn int
	Recent                   uint64
	RecentPct                float64
	SettleIn                 int // kaç gün sonra oturduğu boya bir günlük veri kadar yaklaşır; 0 = oturmuş
	HighIn, FullIn           int // %95 ve %100'e varılan gün; -1 = varmaz
	Today                    time.Time
}

type spanOutlook struct {
	Why        string
	ThinningOn bool
	Retention  int
	Hosts      []hostOutlook
}

// dir — 1 büyür, -1 küçülür, 0 oturmuş. Hoşgörü bir günlük veri: günün saatine
// göre toplam zaten bu kadar oynar.
func (h hostOutlook) dir() int {
	switch {
	case h.Settled > h.Now+h.Avg:
		return 1
	case h.Now > h.Settled+h.Avg:
		return -1
	}
	return 0
}

func (h hostOutlook) state(etaDays float64) string {
	switch {
	case h.Why != "":
		return hcUnmeasured
	case h.HighIn >= 0 && float64(h.HighIn) < etaDays,
		h.RecentDays > 0 && h.RecentHighIn >= 0 && float64(h.RecentHighIn) < etaDays:
		return hcBad
	case h.PeakPct >= hostDiskWarnPct, h.RecentPct >= hostDiskWarnPct:
		return hcWarn
	}
	return hcOK
}

// computeSpanOutlook — SAF: bütün düğümler.
func computeSpanOutlook(in spanOutlookIn, disks []chstore.DiskStat) *spanOutlook {
	o := &spanOutlook{Why: in.Why, ThinningOn: in.ThinningOn, Retention: in.RetentionDays}
	if o.Why != "" || o.ThinningOn {
		return o
	}
	if in.RetentionDays <= 0 {
		o.Why = "span'ler için saklama süresi tanımlı değil, eski günler silinmiyor"
		return o
	}
	byHost := map[string][]spanDay{}
	for _, d := range in.Days {
		byHost[d.Host] = append(byHost[d.Host], d)
	}
	seen := map[string]bool{}
	hosts := append([]string(nil), in.Hosts...)
	for _, d := range disks {
		hosts = append(hosts, d.Host)
	}
	for _, h := range hosts {
		if !seen[h] {
			seen[h] = true
			o.Hosts = append(o.Hosts, spanHostOutlook(h, byHost[h], in, disks))
		}
	}
	return o
}

func spanHostOutlook(host string, days []spanDay, in spanOutlookIn, disks []chstore.DiskStat) hostOutlook {
	o := hostOutlook{Host: host, HighIn: -1, FullIn: -1}
	fail := func(why string) hostOutlook { o.Why = why; return o }
	if len(days) == 0 {
		return fail("span tablosunun boyu okunamadı")
	}
	today, err := time.Parse("20060102", days[0].Today)
	if err != nil {
		return fail("sunucunun tarihi okunamadı")
	}
	o.Today, o.Disk = today, days[0].Disk
	n := in.RetentionDays
	byAge := map[int]uint64{} // 1 = dün
	full, oldest := 0, 0
	for _, d := range days {
		o.Now += d.Bytes
		if d.Disk != o.Disk {
			return fail("span'ler birden çok diske dağılmış")
		}
		p, err := time.Parse("20060102", d.Partition)
		if err != nil {
			return fail("span tablosu günlük bölünmemiş")
		}
		// Gelecek tarihli (saati bozuk) günler hacim sayılmaz.
		if age := int(today.Sub(p).Hours() / 24); age >= 1 && d.Bytes > 0 {
			if byAge[age] == 0 {
				full++
			}
			oldest = max(oldest, age)
			byAge[age] += d.Bytes
		}
	}
	if n <= hcOutlookDays {
		return fail(fmt.Sprintf("saklama süresi %d gün, ortalama için gereken %d tam gün birikmiyor", n, hcOutlookDays))
	}
	// En eski gün ortalamaya giriyorsa ve onu saklama süresi kesmediyse yazma o
	// gün başlamıştır: yarım olabilir, tam gün sayılmaz.
	if oldest == hcOutlookDays && n > hcOutlookDays+1 {
		full--
	}
	if full < hcOutlookDays {
		return fail(fmt.Sprintf("diskte yalnız %d tam gün var, en az %d gerekiyor", full, hcOutlookDays))
	}
	var sum uint64
	gaps := 0
	o.Min = math.MaxUint64
	for a := 1; a <= hcOutlookDays; a++ {
		b := byAge[a]
		if in.Thinned[today.AddDate(0, 0, -a).Format("20060102")] {
			return fail("son günlerin trace'leri inceltilmiş, günlük gerçek hacim bilinmiyor")
		}
		if b == 0 {
			gaps++
		}
		sum, o.Min, o.Max = sum+b, min(o.Min, b), max(o.Max, b)
	}
	if gaps > 0 {
		return fail(fmt.Sprintf("son %d günün %d gününde span yok, ortalama yanıltır", hcOutlookDays, gaps))
	}
	o.Avg = sum / hcOutlookDays
	o.Settled = o.Avg * uint64(n)

	var disk *chstore.DiskStat
	for i := range disks {
		if disks[i].Host == host && disks[i].Name == o.Disk {
			disk = &disks[i]
		}
	}
	if disk == nil || disk.TotalBytes == 0 {
		return fail("span'lerin durduğu diskin boyu okunamadı")
	}
	used := disk.UsedBytes()
	// İki okuma arasında yazma sürer; %5'ten büyük fark ise bu diskin
	// kullanılan alanı span'leri saymıyor demektir.
	if o.Now > used+used/20 {
		return fail("diskin kullanılan alanı span'lerden küçük görünüyor; veri nesne deposunda olabilir")
	}
	rest := used - min(o.Now, used)
	pct := func(b uint64) float64 { return float64(rest+b) / float64(disk.TotalBytes) * 100 }
	o.SettledPct = pct(o.Settled)

	o.MaxPct = pct(o.Max * uint64(n))

	// Gün gün: k gün sonra gün biterken diskte k+1 yeni gün ile yaşı
	// N-1-k'yı aşmayan eski günler durur. k = N-1'de hepsi yenidir.
	walk := func(daily uint64) (peak uint64, highIn, fullIn, settleIn int) {
		highIn, fullIn = -1, -1
		settled := daily * uint64(n)
		for k := 0; k < n; k++ {
			size := daily * uint64(k+1)
			for a, b := range byAge {
				if a <= n-1-k {
					size += b
				}
			}
			peak = max(peak, size)
			if highIn < 0 && pct(size) >= hcDiskBadPct {
				highIn = k
			}
			if fullIn < 0 && pct(size) >= 100 {
				fullIn = k
			}
			if max(size, settled)-min(size, settled) > daily {
				settleIn = k + 1
			}
		}
		return peak, highIn, fullIn, settleIn
	}
	o.Peak, o.HighIn, o.FullIn, o.SettleIn = walk(o.Avg)
	o.PeakPct = pct(o.Peak)
	if o.RecentDays, o.Recent = volumeShift(byAge); o.RecentDays > 0 {
		var peak uint64
		peak, o.RecentHighIn, _, _ = walk(o.Recent)
		o.RecentPct = pct(peak)
	}
	return o
}

// volumeShift — SAF: son günlerde hacim yeni bir düzeye çıktıysa o gün sayısı
// ve ortalaması; yoksa 0.
func volumeShift(byAge map[int]uint64) (days int, avg uint64) {
	for k := 2; k <= hcShiftMaxDays; k++ {
		low, before, sum := uint64(math.MaxUint64), uint64(0), uint64(0)
		for a := 1; a <= hcOutlookDays; a++ {
			if a <= k {
				low, sum = min(low, byAge[a]), sum+byAge[a]
			} else {
				before = max(before, byAge[a])
			}
		}
		if float64(low) > float64(before)*hcShiftRatio {
			return k, sum / uint64(k)
		}
	}
	return 0, 0
}

// relieves — düz çizginin uyarısı bu hesapla açıklanıyor mu (kural: dosya başı).
func (o *spanOutlook) relieves(d chstore.DiskStat, etaDays float64) bool {
	h := o.host(d.Host)
	f := d.Forecast
	return h != nil && h.Why == "" && h.Disk == d.Name && f != nil && f.ProblemID == "" &&
		f.Days >= etaDays && h.dir() > 0 && f.Days >= float64(h.SettleIn) && h.PeakPct < hostDiskWarnPct && h.MaxPct < hostDiskWarnPct
}

func (o *spanOutlook) host(name string) *hostOutlook {
	if o == nil {
		return nil
	}
	for i := range o.Hosts {
		if o.Hosts[i].Host == name {
			return &o.Hosts[i]
		}
	}
	return nil
}

// worst — durumu en kötü, eşitlikte en çok dolacak ölçülebilen düğüm ve
// ölçülemeyenler. Yalnız doluluğa bakılsaydı haftalar sonra dolacak bir sunucu,
// günler içinde dolacak olanı gizlerdi.
func (o *spanOutlook) worst(etaDays float64) (w *hostOutlook, blind []string) {
	for i := range o.Hosts {
		h := &o.Hosts[i]
		if h.Why != "" {
			blind = append(blind, node(h.Host)+" ("+h.Why+")")
			continue
		}
		if w == nil {
			w = h
			continue
		}
		a, b := hcRank[h.state(etaDays)], hcRank[w.state(etaDays)]
		if a < b || (a == b && max(h.PeakPct, h.RecentPct) > max(w.PeakPct, w.RecentPct)) {
			w = h
		}
	}
	return w, blind
}

func trDay(t time.Time) string { return t.Format("02.01.2006") }

// line — ayrıntı satırı.
func (h hostOutlook) line(retention int) string {
	if h.Why != "" {
		return node(h.Host) + " · span'lerin oturacağı boyut ölçülemedi: " + h.Why
	}
	s := fmt.Sprintf("%s · span'ler: bugün %s; son %d tam günün ortalaması günde %s (en az %s, en çok %s); %d gün × ortalama = %s, disk %s dolar",
		node(h.Host), trBytes(h.Now), hcOutlookDays, trBytes(h.Avg), trBytes(h.Min), trBytes(h.Max), retention, trBytes(h.Settled), trPct(h.SettledPct))
	if h.PeakPct >= h.SettledPct+1 {
		s += "; yol üzerinde en çok " + trPct(h.PeakPct)
	}
	if h.SettleIn > 0 {
		s += "; yaklaşık " + trDay(h.Today.AddDate(0, 0, h.SettleIn)) + " günü oturur"
	} else {
		s += "; pencere şimdiden bu boydaki günlerle dolu"
	}
	return s
}

// sentence — sayfadaki cümle.
func (h hostOutlook) sentence(retention int) string {
	verb := "oturur"
	if h.dir() == 0 && h.SettleIn == 0 {
		verb = "oturmuş durumda"
	}
	s := fmt.Sprintf(" Span'ler %d günlük saklamayla %s üzerinde %s'ta %s (bugün %s); diğer tablolar değişmezse ",
		retention, node(h.Host), trBytes(h.Settled), verb, trBytes(h.Now))
	switch {
	case h.FullIn >= 0:
		s += fmt.Sprintf("diske sığmaz, disk yaklaşık %s günü dolar.", trDay(h.Today.AddDate(0, 0, h.FullIn)))
	case h.PeakPct >= h.SettledPct+1:
		s += fmt.Sprintf("disk %s dolar, arada en çok %s olur.", trPct(h.SettledPct), trPct(h.PeakPct))
	default:
		s += "disk " + trPct(h.SettledPct) + " dolar."
	}
	by := " Yaklaşık " + trDay(h.Today.AddDate(0, 0, h.SettleIn)) + " gününe kadar "
	if h.SettleIn == 0 {
		by = " Süresi dolan günler silinince "
		if h.dir() > 0 {
			by = " Birkaç gün içinde "
		}
	}
	switch dir := h.dir(); {
	case dir > 0 && h.FullIn >= 0:
		s += " Bugünkünden " + trBytes(h.Settled-h.Now) + " fazla yer ister"
	case dir > 0:
		s += by + trBytes(h.Settled-h.Now) + " daha büyür"
	case dir < 0:
		s += by + trBytes(h.Now-h.Settled) + " küçülür"
	default:
		s += " Bugünkü boyuna yakın kalır"
	}
	s += "; hesap günlük hacmin aynı kaldığını varsayar."
	if h.RecentDays > 0 {
		s += fmt.Sprintf(" Ama son %d günde hacim belirgin arttı (günde %s); böyle sürerse span'ler %s ister ve ",
			h.RecentDays, trBytes(h.Recent), trBytes(h.Recent*uint64(retention)))
		if h.RecentPct >= 100 {
			s += "diske sığmaz."
		} else {
			s += "disk en çok " + trPct(h.RecentPct) + " dolar."
		}
	}
	return s
}

// addOutlook — SAF: hesabı disk hükmüne katar. soon: düz çizgiye göre ilk
// dolacak disk (yoksa nil).
func addOutlook(c *CHCheck, o *spanOutlook, disks []chstore.DiskStat, soon *chstore.DiskStat, etaDays float64) {
	switch {
	case o == nil:
		return
	case o.ThinningOn:
		c.Sentence += " Trace inceltme açık olduğu için span'lerin hangi boyda oturacağı bu yolla hesaplanamaz: eski günler sonradan küçülüyor."
		hcWorsen(c, hcInfo)
		return
	case o.Why != "":
		c.Sentence += " Span'lerin hangi boyda oturacağı ölçülemedi: " + o.Why + "."
		hcWorsen(c, hcUnmeasured)
		return
	}
	for _, h := range o.Hosts {
		c.Details = append(c.Details, h.line(o.Retention))
	}
	c.Details = append(c.Details, "Varsayım: günlük hacim son 7 tam günün ortalamasında kalır, diğer tablolar bugünkü boyunda kalır, süresi dolan gün bütün halinde silinir.")
	w, blind := o.worst(etaDays)
	risky := w != nil && hcRank[w.state(etaDays)] < hcRank[hcUnmeasured]
	if w != nil && (risky || len(blind) == 0) {
		c.Sentence += w.sentence(o.Retention)
		hcWorsen(c, w.state(etaDays))
	}
	if len(blind) > 0 {
		c.Sentence += " Span'lerin hangi boyda oturacağı şurada ölçülemedi: " + trList(blind, 3) + "."
		hcWorsen(c, hcUnmeasured)
	}
	c.Sentence += o.disagreement(w, disks, soon, risky, etaDays)
}

// disagreement — iki hesap ayrışıyorsa tek cümlelik sebep.
func (o *spanOutlook) disagreement(w *hostOutlook, disks []chstore.DiskStat, soon *chstore.DiskStat, risky bool, etaDays float64) string {
	if soon != nil && soon.Forecast.Days <= chstore.DiskForecastHorizonDays {
		// Uyarıyı süren disk anlatılır: ilk dolacak disk yumuşadıysa ama başka
		// biri yumuşamadıysa durum ondan gelir.
		if o.relieves(*soon, etaDays) {
			var other *chstore.DiskStat
			for i := range disks {
				f := disks[i].Forecast
				if disks[i].TotalBytes > 0 && f != nil && f.Days > 0 && f.Days <= chstore.DiskForecastHorizonDays &&
					!o.relieves(disks[i], etaDays) && (other == nil || f.Days < other.Forecast.Days) {
					other = &disks[i]
				}
			}
			if other != nil {
				soon = other
			}
		}
		h := o.host(soon.Host)
		// İkisi de "dolar" diyorsa ayrışma yok.
		if h == nil || h.Why != "" || h.Disk != soon.Name || h.FullIn >= 0 {
			return ""
		}
		at := node(soon.Host)
		switch {
		case h.dir() <= 0 && h.Peak <= h.Now+h.Avg:
			return fmt.Sprintf(" İki hesap ayrışıyor: %s üzerinde span'ler artık büyümüyor, düz çizgideki artış başka bir tablodan ya da geçmişteki büyümeden geliyor.", at)
		case soon.Forecast.Days < float64(h.SettleIn):
			return fmt.Sprintf(" İki hesap ayrışıyor: düz çizgiye göre %s diski span'ler oturmadan dolar, öteki hesap ise diğer tabloların hiç büyümediğini varsayar; bu yüzden uyarı kalıyor.", at)
		}
		s := fmt.Sprintf(" İki hesap ayrışıyor: düz çizgi bugünkü artışın hep süreceğini sayar, oysa %s üzerinde saklama süresi dolunca eski günler silinir ve büyüme durur", at)
		switch {
		case o.relieves(*soon, etaDays):
		case h.PeakPct >= hostDiskWarnPct:
			s += "; disk o zaman da " + trPct(h.PeakPct) + " dolacağı için uyarı kalıyor"
		case h.MaxPct >= hostDiskWarnPct:
			most := trPct(h.MaxPct) + " dolacağı"
			if h.MaxPct >= 100 {
				most = "tamamen dolacağı"
			}
			s += "; son 7 günün en yoğun günü kalıcı olursa disk " + most + " için uyarı kalıyor"
		default:
			s += "; tarih yakın ya da açık bir Problem olduğu için uyarı yine de kalıyor"
		}
		return s + "."
	}
	if !risky || w.dir() <= 0 {
		return ""
	}
	for _, d := range disks {
		if f := d.Forecast; d.Host == w.Host && d.Name == w.Disk && f != nil && f.ProblemID == "" {
			// "Tahmin yok" ayrışma değildir; yalnız "yakında dolmaz" diyebilen sayılır.
			_, calm := forecastReason(f.Reason)
			if f.Days > chstore.DiskForecastHorizonDays || (f.Status == "none" && calm) {
				return " İki hesap ayrışıyor: düz çizgi yalnız geçmiş artışa bakar, saklama süresinin bugünkü boydaki günlerle dolacağını bilmez."
			}
		}
	}
	return ""
}

// hcWorsen — durumu yalnız kötüleştirir.
func hcWorsen(c *CHCheck, st string) {
	if hcRank[st] < hcRank[c.State] {
		c.State = st
	}
}

// ── Okuma ───────────────────────────────────────────────────────────

// hcSpanDaysSQL — düğüm × gün bayt; yalnız parça üst verisi. partition_id
// kullanılır: bazı sürümlerde min_date 1970 kalır.
func hcSpanDaysSQL(cluster string) string {
	return `
		SELECT hostName() AS host, disk_name, partition_id,
		       toString(toYYYYMMDD(today())) AS today_id, sum(bytes_on_disk) AS bytes
		FROM ` + chMeasureSource(cluster, "system.parts") + `
		WHERE active AND database = ? AND table = ?
		GROUP BY host, disk_name, partition_id, today_id
		ORDER BY host, partition_id
		LIMIT 50000
		SETTINGS max_execution_time = 8`
}

// readSpanOutlook — girdileri toplar; okunamayan girdi sebep olur, sayı değil.
func (s *Server) readSpanOutlook(ctx context.Context, e hcEnv) (in spanOutlookIn, sql string) {
	st, err := s.store.ThinningStatus(ctx)
	if err != nil {
		in.Why = "trace inceltme ayarı okunamadı: " + shortErr(err)
		return in, ""
	}
	if st.Settings.Mode == chstore.ThinningModeOn || st.Run.Active != "" {
		in.ThinningOn = true
		return in, ""
	}
	in.Thinned = map[string]bool{}
	for _, d := range st.Run.Days {
		in.Thinned[d.Partition] = true
	}
	if in.RetentionDays, err = s.store.SpansRetentionInForce(ctx); err != nil {
		in.Why = "saklama süresi okunamadı: " + shortErr(err)
		return in, ""
	}
	table, err := s.store.SpansStorageTable(ctx)
	if err != nil {
		in.Why = "span tablosunun adı okunamadı: " + shortErr(err)
		return in, ""
	}
	if e.health != nil {
		for _, h := range e.health.Hosts {
			in.Hosts = append(in.Hosts, h.Host)
		}
	}
	q := hcSpanDaysSQL(e.cluster)
	if err := s.scanRows(ctx, q, []any{e.db, table}, func(scan func(...any) error) error {
		var d spanDay
		if err := scan(&d.Host, &d.Disk, &d.Partition, &d.Today, &d.Bytes); err != nil {
			return err
		}
		// Tek düğümde DiskStats host adı vermez.
		if strings.TrimSpace(e.cluster) == "" {
			d.Host = ""
		}
		in.Days = append(in.Days, d)
		return nil
	}); err != nil {
		in.Why = "span tablosunun günleri okunamadı: " + shortErr(err)
	}
	return in, hcSQL(q)
}
