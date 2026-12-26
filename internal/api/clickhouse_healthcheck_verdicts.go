package api

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// clickhouse_healthcheck_verdicts.go — ClickHouse sağlık kontrolünün SAF
// hükümleri: ölçüm girer, düz Türkçe cümle çıkar. SQL yok, saat yok; tablo
// testleri clickhouse_healthcheck_test.go'da. Kurallar:
//   - ölçülemeyen "olculemedi"dir ve sebebini söyler, asla "ok" değil;
//   - her eşiğin gerekçesi yanındadır; kodda zaten olan eşik yeniden kullanılır;
//   - açılıştan beri biriken sayaç "şu an sorun" diye söylenmez.

// Durumlar; sıra = aciliyet (hcRank).
const (
	hcBad        = "bad"
	hcWarn       = "warn"
	hcUnmeasured = "unmeasured"
	hcInfo       = "info"
	hcOK         = "ok"
)

var hcRank = map[string]int{hcBad: 0, hcWarn: 1, hcUnmeasured: 2, hcInfo: 3, hcOK: 4}

// Eşikler.
const (
	// Disk doluluğu: host kutusunun disk eşiği (hostDiskWarnPct = 85) ve
	// önyüzün "kritik" sınırı (95).
	hcDiskBadPct = 95.0
	// Beklenmeyen kalem: kullanılan alanın onda biri. Altında disk planını
	// değiştirmez; gözlenen olayda açıklanmayan pay üçte birdi.
	hcFillSharePct = 10.0
	// Tek tek küçük ama toplamı büyük kalemler (beş kayıt tablosu, her biri %8)
	// "Coremetry'nin kendi tabloları" diye geçmesin: toplam beşte biri aşarsa.
	hcFillTotalPct = 20.0
	// Disk yarıdan boşsa beklenmeyen kalem yalnız bilgidir: küçük kurulumda
	// işletim sisteminin dosyaları bile oranı aşar.
	hcFillMinUsedPct = 50.0
	// Aynı dosya sistemini gösteren iki disk tanımı arasında boş alan okuması
	// bu kadar oynayabilir (yazma sürerken art arda okunur).
	hcSameDiskSlack = 256 << 20
	// Parça sayısı insert'i yavaşlatan sınırın yarısına gelince uyarı: merge
	// yetişemiyor demektir, ama daha müdahale edecek pay vardır.
	hcPartsWarnRatio = 0.5
	// Uzun merge: en az bir saattir sürüyor VE saniyede 1 MiB'ın altında. Büyük
	// parçanın saatlerce sürmesi normaldir; dönen diskler bile bunun yüz katını
	// yazar, bu hızın altı bekliyor ya da takılmış demektir.
	hcMergeLongS   = 3600.0
	hcMergeSlowBps = 1 << 20
	// Yük dengesi: en yüklü / ortalama. Koordinatör ve iş dağılımı panellerinin
	// sınırı (imbalanceTone: 1,25'e kadar dengeli). İki replikada 1,25 = yükün
	// %62'si birinde.
	hcLoadRatio = 1.25
	// En yüklü düğüm bir çekirdekten az kullanıyorsa oran gürültüdür.
	hcLoadMinCores = 1.0
	// Yavaş sorgu: sayfanın 500 ms sınırı. Son bir saatteki SELECT'lerin %5'i
	// (p95 500 ms'yi aşmış demektir); 100'den az sorguda oran anlamsız.
	hcSlowPct    = 5.0
	hcSlowMinQry = 100
	// Hata veren kuyruk işi bu kadar beklediyse, gecikme 0 görünse de takılıdır:
	// absolute_delay birleştirme ve mutasyon işlerini saymaz.
	hcQueueStuckS = 3600
	// Hata yoksa yalnız erteleme vardır; bir gün boyunca ertelenen iş de takılıdır.
	hcQueuePostponedS = 86400
	// Şema değişikliği bundan yeniyse sürüyor demektir, takılı değil
	// (distributed_ddl_task_timeout varsayılanı 180 sn).
	hcDDLFreshS = 300
)

// CHCheck — tek kontrol.
type CHCheck struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	State     string   `json:"state"`
	Sentence  string   `json:"sentence"`
	Todo      string   `json:"todo,omitempty"`
	Details   []string `json:"details,omitempty"`
	SQL       []string `json:"sql,omitempty"`
	Link      string   `json:"link,omitempty"`
	LinkLabel string   `json:"linkLabel,omitempty"`
}

// unmeasured — ölçülemeyen kontrol.
func unmeasured(why, todo string) CHCheck {
	return CHCheck{State: hcUnmeasured, Sentence: "Ölçülemedi: " + why, Todo: todo}
}

// ── Biçim ───────────────────────────────────────────────────────────

func trDec(v float64, digits int) string {
	return strings.Replace(fmt.Sprintf("%.*f", digits, v), ".", ",", 1)
}

func trCount(n uint64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

func trPct(v float64) string { return "%" + fmt.Sprintf("%.0f", v) }

func trBytes(b uint64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	v, i := float64(b), 0
	for v >= 1024 && i < len(units)-1 {
		v, i = v/1024, i+1
	}
	if i == 0 || v >= 100 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return trDec(v, 1) + " " + units[i]
}

func trDur(s float64) string {
	switch {
	case s > 0 && s < 10 && s != math.Trunc(s):
		return trDec(s, 1) + " sn"
	case s < 90:
		return fmt.Sprintf("%.0f sn", s)
	case s < 5400:
		return fmt.Sprintf("%.0f dk", s/60)
	case s < 172800:
		return trDec(s/3600, 1) + " saat"
	default:
		return fmt.Sprintf("%.0f gün", s/86400)
	}
}

func trList(xs []string, n int) string {
	if len(xs) > n {
		return strings.Join(xs[:n], ", ") + fmt.Sprintf(" ve %d tane daha", len(xs)-n)
	}
	return strings.Join(xs, ", ")
}

// node — boş host adı (tek düğüm okuması) cümlede okunur kalsın.
func node(h string) string {
	if h == "" {
		return "bu sunucu"
	}
	return h
}

// ── Özet, sıra, düğüm kapsamı ───────────────────────────────────────

// hcSort — en acil önce; eşitlikte tanım sırası korunur.
func hcSort(cs []CHCheck) {
	sort.SliceStable(cs, func(i, j int) bool { return hcRank[cs[i].State] < hcRank[cs[j].State] })
}

// hcSummary — sıralı listeden tek cümle.
func hcSummary(cs []CHCheck) string {
	attention, blind := 0, 0
	for _, c := range cs {
		switch c.State {
		case hcBad, hcWarn:
			attention++
		case hcUnmeasured:
			blind++
		}
	}
	tail := ""
	if blind > 0 {
		tail = fmt.Sprintf(" %d kontrol ölçülemedi.", blind)
	}
	switch {
	case attention == 1:
		return "1 konu ilgi istiyor: " + cs[0].Title + "." + tail
	case attention > 1:
		return fmt.Sprintf("%d konu ilgi istiyor, en acili: %s.", attention, cs[0].Title) + tail
	case blind > 0:
		return "Ölçülebilen kontrollerde sorun yok." + tail
	}
	return "ClickHouse sağlıklı: ilgilenmeniz gereken bir şey yok."
}

// hcCover — cevap vermeyen düğümü hükme katar: eksik okuma "sağlıklı" olamaz.
func hcCover(c CHCheck, missing []string, rosterErr string) CHCheck {
	if c.State == hcUnmeasured {
		return c
	}
	switch {
	case len(missing) > 0:
		names := trList(missing, 4)
		if c.State == hcOK || c.State == hcInfo {
			c.State = hcUnmeasured
			c.Sentence = names + " cevap vermedi, orası ölçülemedi. Cevap verenlerde: " + c.Sentence
			c.Todo = "Cevap vermeyen sunucuya bakın, sonra yeniden kontrol edin."
		} else {
			c.Sentence += " " + names + " cevap vermedi, sayıya girmedi."
		}
	case rosterErr != "" && (c.State == hcOK || c.State == hcInfo):
		c.State = hcUnmeasured
		c.Sentence = "Sunucu listesi okunamadı, eksik sunucu olup olmadığı bilinmiyor. Cevap verenlerde: " + c.Sentence
	}
	return c
}

// ── Sunucular ───────────────────────────────────────────────────────

func nodesVerdict(h *chstore.ReplicaHealth) CHCheck {
	if h == nil || h.State == chstore.ReplicaHealthUnknown {
		why := "sunucu listesi okunamadı"
		if h != nil && h.Reason != "" {
			why += ": " + h.Reason
		}
		return unmeasured(why, "ClickHouse bağlantısını ve küme tanımını DBA ile kontrol edin.")
	}
	var down, bare, det []string
	for _, x := range h.Hosts {
		st := "cevap veriyor"
		if !x.Reachable {
			st = "cevap vermiyor"
			down = append(down, x.Host)
		}
		if x.MissingReplicas {
			st = "cevap veriyor ama kopyalanan hiçbir tablosu yok"
			bare = append(bare, x.Host)
		}
		if x.InactivePeers > 0 {
			st += fmt.Sprintf("; %d tablosunda kopyalardan biri etkin görünmüyor", x.InactivePeers)
		}
		det = append(det, fmt.Sprintf("%s (shard %d, replika %d): %s", x.Host, x.Shard, x.Replica, st))
	}
	if len(down) > 0 {
		return CHCheck{State: hcBad, Details: det,
			Sentence: fmt.Sprintf("%d sunucudan %d tanesi cevap vermiyor: %s.", len(h.Hosts), len(down), trList(down, 4)),
			Todo:     "Bu sunucuda ClickHouse servisinin çalıştığına ve ağdan ulaşıldığına bakın."}
	}
	if len(bare) > 0 {
		return CHCheck{State: hcBad, Details: det,
			Sentence: fmt.Sprintf("Sunucuların hepsi cevap veriyor ama %s üzerinde kopyalanan hiçbir tablo görünmüyor.", trList(bare, 4)),
			Todo:     "Bu sunucu yeni eklendiyse tabloları kurulmamış olabilir; DBA ile bakın."}
	}
	return CHCheck{State: hcOK, Details: det, Sentence: fmt.Sprintf("%d sunucunun hepsi cevap veriyor.", len(h.Hosts))}
}

// ── a. Disk ─────────────────────────────────────────────────────────

// diskVerdict — doluluk, düz çizgi tahmini ve span'lerin oturacağı boyut (o;
// nil = sorulmadı). Durum kuralı clickhouse_healthcheck_outlook.go başında.
func diskVerdict(disks []chstore.DiskStat, etaDays float64, o *spanOutlook) CHCheck {
	if len(disks) == 0 {
		return unmeasured("disk bilgisi boş döndü", "ClickHouse kullanıcısının system.disks okuma yetkisine bakın.")
	}
	if etaDays <= 0 {
		etaDays = chstore.DefaultSelfHealth().DiskEtaDays
	}
	c := CHCheck{State: hcOK}
	worse := func(st string) { hcWorsen(&c, st) }
	full := disks[0]
	var soon *chstore.DiskStat
	atLimit, unknown := "", ""
	blind, unsure, sized := false, false, 0
	for i := range disks {
		d := disks[i]
		if d.TotalBytes == 0 {
			// Boyu okunamayan disk "%0 dolu" değildir.
			blind = true
			c.Details = append(c.Details, node(d.Host)+" · "+d.Name+": boyu okunamadı")
			continue
		}
		sized++
		pct := d.UsedPct()
		if pct > full.UsedPct() {
			full = d
		}
		switch {
		case pct >= hcDiskBadPct:
			worse(hcBad)
		case pct >= hostDiskWarnPct:
			worse(hcWarn)
		}
		line := fmt.Sprintf("%s · %s: %s dolu, %s / %s", node(d.Host), d.Name, trPct(pct), trBytes(d.UsedBytes()), trBytes(d.TotalBytes))
		f := d.Forecast
		switch {
		case f == nil:
			unknown, blind = "tahmin okunamadı", true
			line += "; dolma tahmini okunamadı"
		case f.Status == "at_limit" || (f.ProblemID != "" && f.Days <= 0):
			atLimit = d.Host
			worse(hcBad)
			line += "; tahmine göre sınırda"
		case f.Days > 0:
			if soon == nil || f.Days < soon.Forecast.Days {
				soon = &disks[i]
			}
			// Ufuk = tahminin baktığı 30 gün: bu süre içinde dolan disk plan ister.
			switch {
			case f.Days < etaDays:
				worse(hcBad)
			case f.Days <= chstore.DiskForecastHorizonDays && o.relieves(d, etaDays):
				worse(hcInfo)
			case f.Days <= chstore.DiskForecastHorizonDays:
				worse(hcWarn)
			}
			line += "; bu hızla " + trDur(f.Days*86400) + " sonra dolar"
		default:
			why, sure := forecastReason(f.Reason)
			unsure = unsure || !sure
			if unknown == "" || !sure {
				unknown = why
			}
			line += "; dolma tahmini yok (" + why + ")"
		}
		c.Details = append(c.Details, line)
	}
	if sized == 0 {
		u := unmeasured("disklerin boyu okunamadı", "ClickHouse kullanıcısının system.disks okuma yetkisine bakın.")
		u.Details = c.Details
		return u
	}
	c.Sentence = fmt.Sprintf("En dolu disk %s üzerinde: %s.", node(full.Host), trPct(full.UsedPct()))
	switch {
	case atLimit != "":
		c.Sentence += " Tahmine göre " + node(atLimit) + " diski dolmak üzere."
	case soon != nil:
		c.Sentence += fmt.Sprintf(" Bu hızla ilk dolacak disk %s: %s sonra.", node(soon.Host), trDur(soon.Forecast.Days*86400))
	case unknown != "":
		c.Sentence += " Dolma tahmini yok: " + unknown + "."
	}
	addOutlook(&c, o, disks, soon, etaDays)
	switch {
	case c.State == hcBad || c.State == hcWarn:
		c.Todo = "Önce \"Diski ne dolduruyor\" satırına bakın. Yer Coremetry'nin verisindeyse disk ekleyin ya da saklama süresini kısaltın; süreyi kısaltmak eski trace'leri, hatalı olanlar dahil, kalıcı olarak siler."
		c.Link, c.LinkLabel = "/settings/retention", "Saklama süresi"
	case blind:
		c.State = hcUnmeasured
		c.Todo = "Kontrolü yeniden çalıştırın; sürerse ayrıntıda hangi diskin okunamadığına bakın."
	case c.State == hcUnmeasured:
		c.Todo = "Sebebi yukarıdaki cümlede yazılı; giderilince kontrolü yeniden çalıştırın."
	case unsure:
		c.State = hcInfo
	}
	return c
}

// forecastReason — SAF: tahminin neden olmadığı, düz cümleyle. sure: "yakında
// dolmaz" denebiliyor (öteki sebeplerde yalnız bilinmiyor).
func forecastReason(r string) (why string, sure bool) {
	switch {
	case r == "30 günden uzak":
		return r, true
	case r == "düz", r == "sabit seri":
		return "doluluk artmıyor", true
	case r == "azalıyor":
		return "doluluk azalıyor", true
	case strings.HasPrefix(r, "uyum zayıf"):
		return "doluluk düzensiz değişiyor, tarih verilemiyor", false
	}
	return r, false
}

// ── a2. Diski ne dolduruyor ─────────────────────────────────────────

// fillRow — bir düğümde bir sahibin baytı.
type fillRow struct {
	Host, Owner, Name string // Owner: ours | hidden | other | system | inactive | detached | spool | unseen
	Bytes             uint64
}

type fillItem struct {
	label, kind, name string
	bytes             uint64
}

var fillTodo = map[string]string{
	"unseen":   "Bu tablolar var ama Coremetry'nin ClickHouse kullanıcısının onları görme yetkisi yok; hangi veritabanı olduğuna DBA bakabilir.",
	"rest":     "Sunucuda ClickHouse veri klasörünün en büyük alt klasörlerine DBA ile bakın: silinmiş tabloların kalıntısı, sunucu log dosyası ya da başka bir program olabilir. Ne olduğu anlaşılmadan bir şey silmeyin.",
	"system":   "Bu, ClickHouse'un kendi kayıt tablosu; saklama süresi (TTL) koymak DBA'nın kararıdır.",
	"other":    "Bu veritabanını Coremetry kurmadı; sahibini DBA ile bulun.",
	"inactive": "Birleştirilmiş eski parçalar normalde dakikalar içinde silinir; silinmiyorsa uzun süren sorgu ya da takılmış silme işi olabilir, DBA ile bakın.",
	"detached": "Ayrılmış parçalar kendiliğinden silinmez; geri takılacak mı silinecek mi, DBA ile karar verin.",
	"spool":    "Shard'lara gönderilmeyi bekleyen insert'ler birikmiş; \"Insert bekleme kuyruğu\" satırına bakın.",
}

func diskFillVerdict(disks []chstore.DiskStat, rows []fillRow, notes []string) CHCheck {
	if len(rows) == 0 || len(disks) == 0 {
		return unmeasured("tablo boyutları ya da disk bilgisi boş döndü", "ClickHouse kullanıcısının system.parts ve system.disks okuma yetkisine bakın.")
	}
	used, total, hosts := hostUsage(disks)
	var c CHCheck
	var top fillItem
	var topHost string
	topPct, topRank := -1.0, -1
	var topOurs, topExtra uint64
	var topMany bool
	answered := map[string]bool{}
	for _, r := range rows {
		answered[r.Host] = true
	}
	for _, h := range hosts {
		// Tabloları okunamayan sunucuda her şey "açıklanamayan" görünürdü.
		if !answered[h] {
			continue
		}
		var ours, hidden, explained uint64
		byKind := map[string]*fillItem{}
		var items []*fillItem
		for _, r := range rows {
			if r.Host != h {
				continue
			}
			explained += r.Bytes
			switch r.Owner {
			case "ours":
				ours += r.Bytes
				continue
			case "hidden":
				hidden += r.Bytes
				continue
			}
			key, label := r.Owner, ""
			switch r.Owner {
			case "system":
				key, label = "system|"+r.Name, "ClickHouse'un kendi kayıt tablosu "+r.Name
			case "other":
				key, label = "other|"+r.Name, "başka veritabanı "+r.Name
			case "inactive":
				label = "silinmeyi bekleyen eski parçalar"
			case "detached":
				label = "ayrılmış (detached) parçalar"
			case "spool":
				label = "gönderilmeyi bekleyen insert'ler"
			case "unseen":
				label = "Coremetry'nin göremediği tablolar"
			}
			if byKind[key] == nil {
				byKind[key] = &fillItem{label: label, kind: r.Owner, name: r.Name}
				items = append(items, byKind[key])
			}
			byKind[key].bytes += r.Bytes
		}
		if used[h] > explained {
			items = append(items, &fillItem{label: "hiçbir tabloya ait görünmeyen alan", kind: "rest", bytes: used[h] - explained})
		}
		sort.SliceStable(items, func(i, j int) bool { return items[i].bytes > items[j].bytes })
		line := fmt.Sprintf("%s: kullanılan %s; Coremetry tabloları %s, Coremetry özet tabloları (gizli) %s", node(h), trBytes(used[h]), trBytes(ours), trBytes(hidden))
		for i, it := range items {
			if i >= 8 {
				line += fmt.Sprintf("; %d küçük kalem daha", len(items)-i)
				break
			}
			line += "; " + it.label + " " + trBytes(it.bytes)
		}
		if explained > used[h]+used[h]/20 {
			line += "; tabloların toplamı diskin kullanılanından büyük, verinin bir kısmı başka bir depoda (ör. nesne deposu) olabilir"
		}
		c.Details = append(c.Details, line)
		if len(items) == 0 || used[h] == 0 {
			continue
		}
		var extra uint64
		for _, it := range items {
			extra += it.bytes
		}
		pct := float64(items[0].bytes) / float64(used[h]) * 100
		many := pct < hcFillSharePct && float64(extra)/float64(used[h])*100 >= hcFillTotalPct
		rank := 0
		if pct >= hcFillSharePct || many {
			rank = 1
			if float64(used[h])/float64(total[h])*100 >= hcFillMinUsedPct {
				rank = 2
			}
		}
		if rank > topRank || (rank == topRank && pct > topPct) {
			top, topHost, topPct, topRank, topOurs, topExtra, topMany = *items[0], h, pct, rank, ours+hidden, extra, many
		}
	}
	c.Details = append(c.Details, notes...)
	if topPct < 0 {
		c.State, c.Sentence = hcOK, "Diski dolduran Coremetry'nin kendi tabloları."
		return c
	}
	size := fmt.Sprintf("%s (kullanılanın %s kadarı)", trBytes(top.bytes), trPct(topPct))
	if topRank == 0 {
		c.State = hcOK
		c.Sentence = fmt.Sprintf("Diski dolduran Coremetry'nin kendi tabloları; beklenmeyen en büyük kalem %s üzerinde %s, %s.", node(topHost), top.label, size)
		return c
	}
	c.State = hcWarn
	c.Sentence = fmt.Sprintf("%s üzerinde beklenmeyen en büyük kalem %s: %s. Coremetry'nin tabloları orada %s.", node(topHost), top.label, size, trBytes(topOurs))
	if topMany {
		c.Sentence = fmt.Sprintf("%s üzerinde Coremetry'ye ait olmayan küçük kalemler birikmiş: toplam %s (kullanılanın %s kadarı). En büyüğü %s, %s.",
			node(topHost), trBytes(topExtra), trPct(float64(topExtra)/float64(used[topHost])*100), top.label, trBytes(top.bytes))
	}
	c.Todo = fillTodo[top.kind]
	if topRank == 1 {
		c.State = hcInfo
		c.Sentence += " Disk yarıdan boş olduğu için acil değil."
	}
	return c
}

// hostUsage — SAF: düğüm başına kullanılan ve toplam alan. Aynı dosya sistemini
// gösteren iki disk tanımı bir kez sayılır.
func hostUsage(disks []chstore.DiskStat) (used, total map[string]uint64, hosts []string) {
	used, total = map[string]uint64{}, map[string]uint64{}
	kept := map[string][]chstore.DiskStat{}
	for _, d := range disks {
		if _, ok := used[d.Host]; !ok {
			hosts = append(hosts, d.Host)
		}
		if !sameDisk(kept[d.Host], d) {
			kept[d.Host] = append(kept[d.Host], d)
			used[d.Host] += d.UsedBytes()
			total[d.Host] += d.TotalBytes
		}
	}
	return used, total, hosts
}

// sameDisk — SAF: d, daha önce sayılan bir diskle aynı dosya sistemi mi.
func sameDisk(kept []chstore.DiskStat, d chstore.DiskStat) bool {
	for _, k := range kept {
		if k.TotalBytes == d.TotalBytes && max(k.FreeBytes, d.FreeBytes)-min(k.FreeBytes, d.FreeBytes) <= hcSameDiskSlack {
			return true
		}
	}
	return false
}

// ── b. Yer planı ────────────────────────────────────────────────────

func spacePlanVerdict(st chstore.ThinningStatus) CHCheck {
	c := CHCheck{State: hcInfo, Link: "/settings/pipeline", LinkLabel: "Trace inceltme kartı"}
	keep := fmt.Sprintf("ilk %d gün bütün, sonrası trace'lerin %s kadarı", st.Settings.FullDays, trPct(float64(st.Settings.KeepPercent)))
	if st.RetentionDays > 0 {
		c.Details = append(c.Details, fmt.Sprintf("Span saklama süresi: %d gün", st.RetentionDays))
	}
	switch st.Settings.Mode {
	case chstore.ThinningModeOn:
		c.State = hcOK
		c.Sentence = fmt.Sprintf("Trace inceltme açık (%s); şimdiye kadar %s yer açtı.", keep, trBytes(st.Run.BytesSaved))
	case chstore.ThinningModeShadow:
		c.Sentence = fmt.Sprintf("Trace inceltme yalnız ölçüyor, bir şey silmiyor; %d günün ölçümüne göre %s yer açardı.", st.Totals.Days, trBytes(st.Totals.BytesSaved))
		c.Todo = "Yer gerekiyorsa ölçümü kartında inceleyip açma kararını orada verin."
	default:
		c.Sentence = "Trace inceltme kapalı; span'ler saklama süresi boyunca bütün duruyor."
		c.Todo = "Yer gerekiyorsa önce kartından ölçüm kipini açın; o kip hiçbir şey silmez."
	}
	if e := firstNonBlank(st.Run.LastError, st.LastError); e != "" && st.Settings.Mode != chstore.ThinningModeOff {
		c.State = hcWarn
		c.Sentence += " Son çalışması hata verdi."
		c.Details = append(c.Details, "Son hata: "+e)
		c.Todo = "Hata metnine kartından bakın."
	}
	return c
}

func firstNonBlank(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}

// ── c. Replikasyon ──────────────────────────────────────────────────

type replRow struct {
	Host, Table                 string
	ReadOnly, SessionExpired    bool
	DelayS, Queue               uint64
	OldestS                     int64
	EntryType, Postpone, LastEx string
	Tries, Postponed            uint64
	Executing, HasEntry         bool
}

// stuck — en eski iş hata alarak (ya da bir gündür ertelenerek) bekliyor.
func (r *replRow) stuck() bool {
	return r.HasEntry && !r.Executing && ((r.LastEx != "" && r.OldestS >= hcQueueStuckS) || r.OldestS >= hcQueuePostponedS)
}

// queueReason — en eski işin neden beklediği, düz cümle. Tanınmayan metin
// kısaltılıp aynen verilir (tam hali ayrıntıda).
func queueReason(r replRow) string {
	if !r.HasEntry {
		return "kuyrukta bekleyen iş görünmüyor, sebep okunamadı"
	}
	txt := firstNonBlank(r.LastEx, r.Postpone)
	low := strings.ToLower(txt)
	has := func(xs ...string) bool {
		for _, x := range xs {
			if strings.Contains(low, x) {
				return true
			}
		}
		return false
	}
	switch {
	case txt == "" && r.Executing:
		return "en eski iş şu anda çalışıyor"
	case txt == "":
		return "sunucu sebep bildirmiyor, iş sırasını bekliyor"
	case has("no active replica has part"):
		return "gereken parçayı verebilecek çalışan bir replika yok"
	case has("merges and mutations are cancelled"):
		return "bu tabloda birleştirme durdurulmuş"
	case has("memory limit"):
		return "bellek yetmediği için iş yeniden deneniyor"
	case has("not enough space", "no space left"):
		return "diskte yer olmadığı için iş yapılamıyor"
	case has("fetches"):
		return "aynı anda kopyalanabilecek parça sayısı dolu"
	case has("is not ready yet", "covering", "covered", "being fetched", "is currently"):
		return "aynı veriyi içeren başka bir işin bitmesi bekleniyor"
	case has("max_bytes_to_merge", "source parts size", "greater than the current maximum", "too many"):
		return "birleştirme için boş iş parçacığı bekleniyor"
	}
	if rs := []rune(txt); len(rs) > 160 {
		return string(rs[:160]) + "…"
	}
	return txt
}

func replicationVerdict(rows []replRow) CHCheck {
	var c CHCheck
	c.State = hcOK
	var locked, late []string
	var worst *replRow
	var stuck []*replRow
	for i := range rows {
		r := &rows[i]
		if r.ReadOnly || r.SessionExpired {
			locked = append(locked, r.Table+" ("+r.Host+")")
		}
		if r.stuck() {
			stuck = append(stuck, r)
		}
		if r.DelayS > chstore.ReplicaDelayWarnS || r.Queue > chstore.ReplicaQueueWarn {
			late = append(late, r.Table)
			if worst == nil || r.DelayS > worst.DelayS || (r.DelayS == worst.DelayS && r.Queue > worst.Queue) {
				worst = r
			}
		}
		if i < 30 {
			line := fmt.Sprintf("%s · %s: gecikme %s, kuyrukta %s iş", r.Host, r.Table, trDur(float64(r.DelayS)), trCount(r.Queue))
			if r.HasEntry {
				line += fmt.Sprintf("; en eski iş %s, %s önce, %d deneme, %d erteleme", r.EntryType, trDur(float64(r.OldestS)), r.Tries, r.Postponed)
				if e := firstNonBlank(r.LastEx, r.Postpone); e != "" {
					line += "; sunucunun metni: " + e
				}
			}
			c.Details = append(c.Details, line)
		}
	}
	if len(rows) > 30 {
		c.Details = append(c.Details, fmt.Sprintf("%d satır daha var.", len(rows)-30))
	}
	if len(locked) > 0 {
		c.State = hcBad
		c.Sentence = fmt.Sprintf("%d tablo yazmaya kapalı ya da Keeper bağlantısı kopmuş: %s.", len(locked), trList(locked, 3))
		c.Todo = "Önce Keeper'ın çalıştığına bakın; bağlantı gelince tablolar çoğunlukla kendiliğinden açılır, açılmayanı DBA'ya gösterin."
		return c
	}
	if worst == nil && len(stuck) > 0 {
		r := stuck[0]
		c.State = hcWarn
		c.Sentence = fmt.Sprintf("Veri geride değil ama %d tablo kopyasında kuyruktaki bir iş yapılamadan bekliyor: %s üzerinde %s, iş %s önce eklenmiş. Sebep: %s.",
			len(stuck), r.Host, r.Table, trDur(float64(r.OldestS)), queueReason(*r))
		c.Todo = "Ayrıntıdaki sunucu metniyle DBA'ya gidin; bu iş kendiliğinden geçmeyebilir."
		return c
	}
	if worst == nil {
		c.Sentence = fmt.Sprintf("Hiçbir tablo %d saniyeden fazla geride değil.", chstore.ReplicaDelayWarnS)
		return c
	}
	c.State = hcWarn
	// Bu gecikmeden sonra Distributed okumalar o replikayı atlar.
	if worst.DelayS > chstore.ReplicaDelayBadS {
		c.State = hcBad
	}
	oldest := ""
	if worst.HasEntry {
		oldest = ", en eskisi " + trDur(float64(worst.OldestS)) + " önce"
	}
	c.Sentence = fmt.Sprintf("%d tablo kopyası geride. En geride olan %s üzerinde %s: %s, kuyrukta %s iş%s. Sebep: %s.",
		len(late), worst.Host, worst.Table, trDur(float64(worst.DelayS)), trCount(worst.Queue), oldest, queueReason(*worst))
	c.Todo = "Birkaç dakika sonra yeniden kontrol edin; aynı tablo geride kalıyorsa ayrıntıdaki sunucu metniyle DBA'ya gidin."
	return c
}

// ── d. Replika farkı ────────────────────────────────────────────────

func replicaDiffVerdict(rep *chstore.ReplicaConsistencyReport) CHCheck {
	var c CHCheck
	if rep == nil || len(rep.Tables) == 0 {
		return unmeasured("kopyalanan tablo listesi boş döndü", "ClickHouse kullanıcısının system.replicas okuma yetkisine bakın.")
	}
	var lost, broken, skipped, unmapped []string
	first, pairs := "", 0
	for _, t := range rep.Tables {
		for _, sh := range t.Shards {
			at := fmt.Sprintf("%s (shard %d)", t.Table, sh.Shard)
			switch sh.Verdict {
			case chstore.ReplicaDivergent:
				lost = append(lost, at)
				if first == "" {
					first = fmt.Sprintf("%s üzerinde %s tablosunun %s döneminden satırların %s kadarı yok; aynı veri öteki kopyada duruyor.",
						sh.DivergentHost, t.Table, sh.DivergentPartition, trPct(sh.DivergencePct))
				}
			case chstore.ReplicaNoReplication, chstore.ReplicaMissing, chstore.ReplicaNotReplicated:
				broken = append(broken, at)
			case chstore.ReplicaLagging, chstore.ReplicaReadOnly, chstore.ReplicaSessionExpired:
				skipped = append(skipped, at)
			case chstore.ReplicaUnmapped:
				unmapped = append(unmapped, at)
			default:
				if sh.Verdict == chstore.ReplicaOK && len(sh.Replicas) > 1 {
					pairs++
				}
				continue
			}
			c.Details = append(c.Details, at+": "+sh.Hint)
		}
	}
	c.Details = append(c.Details, rep.Notes...)
	c.Link, c.LinkLabel = "#replica-consistency", "Replika tutarlılığı kartı"
	switch {
	case len(lost) > 0:
		c.State = hcBad
		c.Sentence = fmt.Sprintf("%d yerde bir kopyada veri eksik. %s", len(lost), first)
		c.Todo = "Eksik sunucuda ayrılmış (detached) parça var mı DBA ile bakın; karttaki adımlar sırayla yazılı."
	case len(broken) > 0:
		c.State = hcBad
		c.Sentence = fmt.Sprintf("%d yerde tablo kopyalanmıyor: %s.", len(broken), trList(broken, 3))
		c.Todo = "Karttan hangi sunucuda eksik olduğunu görün; onarım sihirbazı adımları önce gösterir."
	case rep.LossError != "":
		u := unmeasured(rep.LossError, "Kontrolü yeniden çalıştırın; sürerse sebebi DBA ile paylaşın.")
		u.Details, u.Link, u.LinkLabel = c.Details, c.Link, c.LinkLabel
		return u
	case pairs == 0:
		c.State = hcUnmeasured
		c.Sentence = "Ölçülemedi: karşılaştırılabilecek iki sağlam kopya bulunamadı."
		c.Todo = "Önce \"Sunucular\" ve \"Replikasyon\" satırlarına bakın."
	default:
		c.State = hcOK
		c.Sentence = "Yazımı bitmiş dönemlerde kopyalar arasında eksik veri yok."
		if rep.LossSmall > 0 {
			c.State = hcInfo
			c.Sentence = fmt.Sprintf("Yazımı bitmiş dönemlerde büyük bir eksik yok; %d yerde küçük bir fark var, ayrıntıda yazılı.", rep.LossSmall)
		}
	}
	// Bakılamayan yer varken "eksik yok" yeşil olamaz.
	if len(skipped) > 0 {
		if c.State == hcOK {
			c.State = hcInfo
		}
		c.Sentence += fmt.Sprintf(" %d yerde kopyalardan biri geride ya da yazmaya kapalı olduğu için karşılaştırma yapılmadı.", len(skipped))
	}
	if n := rep.LossUnjudged + len(unmapped); n > 0 {
		if c.State == hcOK || c.State == hcInfo {
			c.State = hcUnmeasured
			c.Todo = "Birkaç dakika sonra yeniden kontrol edin; sürerse ayrıntıdaki yerlere DBA ile bakın."
		}
		c.Sentence += fmt.Sprintf(" %d yerde henüz karar verilemedi (iş bekliyor ya da okunamadı).", n)
	}
	return c
}

// ── e. Parça sayısı ─────────────────────────────────────────────────

type partRow struct {
	Host, Database, Table, Partition string
	Parts, Delay, Throw              uint64 // sınır 0 = okunamadı ya da kapalı
}

// insertEvents — düğüm başına insert engelleme sayaçları. HourKnown=false:
// metric_log okunamadı, "son saat" bilinmiyor.
type insertEvents struct {
	Host                      string
	UptimeS                   uint64
	Delayed, Rejected         uint64
	HourKnown                 bool
	HourDelayed, HourRejected uint64
	NowDelayed                uint64
}

func partsVerdict(rows []partRow, evs []insertEvents, notes []string) CHCheck {
	if len(rows) == 0 {
		return unmeasured("parça listesi boş döndü", "ClickHouse kullanıcısının system.parts okuma yetkisine bakın.")
	}
	ratio := func(p partRow) float64 {
		lim := p.Delay
		if lim == 0 {
			lim = p.Throw
		}
		if lim == 0 {
			return -1
		}
		return float64(p.Parts) / float64(lim)
	}
	worst := rows[0]
	known := false
	for _, r := range rows {
		known = known || ratio(r) >= 0
		if ratio(r) > ratio(worst) || (ratio(r) == ratio(worst) && r.Parts > worst.Parts) {
			worst = r
		}
	}
	c := CHCheck{State: hcOK}
	for i, r := range rows {
		if i >= 15 {
			break
		}
		c.Details = append(c.Details, fmt.Sprintf("%s · %s.%s · %s: %s parça (yavaşlatma sınırı %s, reddetme sınırı %s)", node(r.Host), r.Database, r.Table, r.Partition, trCount(r.Parts), limitText(r.Delay), limitText(r.Throw)))
	}
	where := fmt.Sprintf("%s üzerinde %s, %s bölümünde %s parça", node(worst.Host), worst.Table, worst.Partition, trCount(worst.Parts))
	if !known {
		c.State = hcUnmeasured
		c.Sentence = "Ölçülemedi: sunucunun parça sınırı okunamadı. En kalabalık yer " + where + "."
	} else {
		c.Sentence = "Tek bölümdeki en çok parça " + where + "; insert'ler "
		if worst.Delay > 0 {
			c.Sentence += trCount(worst.Delay) + " parçada yavaşlatılır."
		} else {
			c.Sentence += trCount(worst.Throw) + " parçada reddedilir."
		}
		switch r := ratio(worst); {
		case r >= 1:
			c.State = hcBad
		case r >= hcPartsWarnRatio:
			c.State = hcWarn
		}
	}
	var hourD, hourR, now, sinceD, sinceR uint64
	hour := len(evs) > 0
	for _, e := range evs {
		hour = hour && e.HourKnown
		hourD, hourR, now = hourD+e.HourDelayed, hourR+e.HourRejected, now+e.NowDelayed
		sinceD, sinceR = sinceD+e.Delayed, sinceR+e.Rejected
		c.Details = append(c.Details, fmt.Sprintf("%s: açıldığından beri (%s) %s insert yavaşlatıldı, %s insert reddedildi; şu an yavaşlatılan %s", node(e.Host), trDur(float64(e.UptimeS)), trCount(e.Delayed), trCount(e.Rejected), trCount(e.NowDelayed)))
	}
	switch {
	case hourR > 0:
		c.State = hcBad
		c.Sentence += fmt.Sprintf(" Son bir saatte %s insert reddedildi.", trCount(hourR))
	case hourD > 0 || now > 0:
		if hcRank[hcWarn] < hcRank[c.State] {
			c.State = hcWarn
		}
		if hourD > 0 {
			c.Sentence += fmt.Sprintf(" Son bir saatte %s insert yavaşlatıldı.", trCount(hourD))
		} else {
			c.Sentence += fmt.Sprintf(" Şu anda %s insert yavaşlatılıyor.", trCount(now))
		}
	case len(evs) == 0:
		c.Sentence += " Yavaşlatılan insert sayısı okunamadı."
		if c.State == hcOK {
			c.State = hcUnmeasured
		}
	case hour:
		c.Sentence += " Son bir saatte yavaşlatılan ya da reddedilen insert yok."
	case sinceD+sinceR > 0:
		c.Sentence += fmt.Sprintf(" Sunucular açıldığından beri %s insert yavaşlatıldı, %s insert reddedildi; ne zaman olduğu bilinmiyor.", trCount(sinceD), trCount(sinceR))
		if c.State == hcOK {
			c.State = hcInfo
		}
	default:
		c.Sentence += " Sunucular açıldığından beri yavaşlatılan ya da reddedilen insert yok."
	}
	c.Details = append(c.Details, notes...)
	if c.State == hcWarn || c.State == hcBad {
		c.Todo = "\"Birleştirmeler\" ve \"Disk\" satırlarına bakın; birleştirme yetişmiyorsa insert boyutunu büyütmek parça sayısını azaltır."
	} else if c.State == hcUnmeasured {
		c.Todo = "ClickHouse kullanıcısının system.merge_tree_settings ve system.events okuma yetkisine bakın."
	}
	return c
}

func limitText(n uint64) string {
	if n == 0 {
		return "bilinmiyor"
	}
	return trCount(n)
}

// ── f. Birleştirmeler ───────────────────────────────────────────────

type mergeRow struct {
	Host, Table string
	ElapsedS    float64
	Progress    float64 // 0..1
	Bytes       uint64  // kaynak parçaların sıkıştırılmış boyu
	Mutation    bool
}

func (m mergeRow) text() string {
	kind := ""
	if m.Mutation {
		kind = " (mutasyon)"
	}
	return fmt.Sprintf("%s üzerinde %s%s: süresi %s, boyu %s, %s bitti", node(m.Host), m.Table, kind, trDur(m.ElapsedS), trBytes(m.Bytes), trPct(m.Progress*100))
}

func mergesVerdict(rows []mergeRow, truncated bool, notes []string) CHCheck {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ElapsedS > rows[j].ElapsedS })
	c := CHCheck{State: hcOK}
	perHost := map[string]int{}
	var stuck []mergeRow
	for i, m := range rows {
		perHost[m.Host]++
		if m.ElapsedS >= hcMergeLongS && float64(m.Bytes)*m.Progress/m.ElapsedS < hcMergeSlowBps {
			stuck = append(stuck, m)
		}
		if i < 10 {
			c.Details = append(c.Details, m.text())
		}
	}
	hosts := make([]string, 0, len(perHost))
	for h := range perHost {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	for _, h := range hosts {
		c.Details = append(c.Details, fmt.Sprintf("%s: %d birleştirme", node(h), perHost[h]))
	}
	c.Details = append(c.Details, notes...)
	if len(rows) == 0 {
		c.Sentence = "Şu anda süren birleştirme yok."
		return c
	}
	atLeast := ""
	if truncated {
		atLeast = "en az "
	}
	if len(stuck) > 0 {
		c.State = hcWarn
		c.Sentence = fmt.Sprintf("%s%d birleştirme sürüyor, %d tanesi neredeyse ilerlemiyor. En uzunu %s.", atLeast, len(rows), len(stuck), stuck[0].text())
		c.Todo = "O sunucuda disk ve bellek durumuna bakın; yarım saat sonra ilerleme aynıysa DBA'ya gidin."
	} else {
		c.Sentence = fmt.Sprintf("%s%d birleştirme sürüyor. En uzunu %s.", atLeast, len(rows), rows[0].text())
	}
	c.Sentence = strings.ToUpper(c.Sentence[:1]) + c.Sentence[1:]
	return c
}

// ── g. Yük dengesi ──────────────────────────────────────────────────

type loadRow struct {
	Host  string
	Shard int
	Cores float64 // dönem boyunca ortalama kullanılan çekirdek
}

func loadVerdict(rows []loadRow, period string, extra []string) CHCheck {
	if len(rows) == 0 {
		return unmeasured("işlemci sayaçları okunamadı", "ClickHouse kullanıcısının system.metric_log ya da system.events okuma yetkisine bakın.")
	}
	byShard := map[int][]loadRow{}
	for _, r := range rows {
		byShard[r.Shard] = append(byShard[r.Shard], r)
	}
	c := CHCheck{State: hcOK, Details: []string{"Ölçüm dönemi: " + period,
		fmt.Sprintf("Sınır: aynı shard'ın kopyalarında en yüklü / ortalama %s'i aşarsa dengesiz sayılır.", trDec(hcLoadRatio, 2))}}
	shards := make([]int, 0, len(byShard))
	for sh := range byShard {
		shards = append(shards, sh)
	}
	sort.Ints(shards)
	worst, compared, alone := 0.0, 0, 0
	var hi, lo loadRow
	for _, sh := range shards {
		rs := byShard[sh]
		sort.Slice(rs, func(i, j int) bool { return rs[i].Cores > rs[j].Cores })
		sum := 0.0
		for _, r := range rs {
			sum += r.Cores
			c.Details = append(c.Details, fmt.Sprintf("shard %d · %s: ortalama %s çekirdek", sh, r.Host, trDec(r.Cores, 1)))
		}
		if sh <= 0 || len(rs) < 2 {
			alone += len(rs)
			continue
		}
		compared++
		if rs[0].Cores < hcLoadMinCores {
			continue
		}
		if r := rs[0].Cores / (sum / float64(len(rs))); r > worst {
			worst, hi, lo = r, rs[0], rs[len(rs)-1]
		}
	}
	c.Details = append(c.Details, extra...)
	if compared == 0 {
		return CHCheck{State: hcUnmeasured, Details: c.Details, Sentence: "Ölçülemedi: aynı shard'dan karşılaştırılacak iki kopya bulunamadı.", Todo: "\"Sunucular\" satırına bakın."}
	}
	if worst > hcLoadRatio {
		c.State = hcWarn
		c.Sentence = fmt.Sprintf("Kopyalar eşit çalışmıyor: shard %d'de %s ortalama %s çekirdek, %s %s çekirdek kullandı (%s).",
			hi.Shard, hi.Host, trDec(hi.Cores, 1), lo.Host, trDec(lo.Cores, 1), period)
		c.Todo = "Sorgular hep ilk kopyaya gidiyorsa COREMETRY_CH_READ_LOAD_BALANCING ayarına bakın (in_order her sorguyu ilk kopyaya yollar); \"Node iş dağılımı\" kartı yükün okuma mı yazma mı olduğunu gösterir."
		return c
	}
	c.Sentence = fmt.Sprintf("Aynı shard'ın kopyaları benzer yükte çalışıyor (%s).", period)
	if alone > 0 {
		c.State = hcInfo
		c.Sentence += fmt.Sprintf(" %d sunucu karşılaştırılamadı: aynı shard'da ikinci bir kopya görünmüyor.", alone)
	}
	return c
}

// ── h. MV'ler, DDL kuyruğu, insert bekleme kuyruğu ──────────────────

func mvVerdict(r chstore.MVAdminReport) CHCheck {
	c := CHCheck{Link: "#dangling-mvs", LinkLabel: "Materialized view kartı"}
	views := map[string]bool{}
	var bad []string
	unread := 0
	for _, x := range r.Coverage.Rows {
		views[x.View] = true
		broken := x.State != chstore.MVStateOK || (x.TargetResolves != nil && !*x.TargetResolves)
		if broken {
			bad = append(bad, x.View+" ("+x.Host+")")
			c.Details = append(c.Details, fmt.Sprintf("%s · %s: %s", x.Host, x.View, firstNonBlank(x.TargetNote, mvStateText[x.State], x.State)))
		} else if x.Target == "unmeasured" {
			unread++
		}
	}
	for _, d := range r.Dangling {
		if at := d.View + " (" + d.Host + ")"; !containsStr(bad, at) {
			bad = append(bad, at)
			c.Details = append(c.Details, d.Host+" · "+d.View+": hedef tablosu yok")
		}
	}
	if n := len(r.Leftovers); n > 0 {
		c.Details = append(c.Details, fmt.Sprintf("%d eski kurulum kalıntısı var; çalışmayı bozmaz, kartında listeli.", n))
	}
	switch {
	case len(bad) > 0:
		c.State = hcBad
		c.Sentence = fmt.Sprintf("%d yerde özet tablo (materialized view) bozuk ya da eksik: %s. O sunucuda bu özetler eksik kalır.", len(bad), trList(bad, 3))
		c.Todo = "Kartında hangi sunucuda ne eksik yazıyor; onarım düğmeleri de orada."
	case r.CoverageErr != nil:
		u := unmeasured(r.CoverageErr.Error(), "Kontrolü yeniden çalıştırın; sürerse kartındaki hataya bakın.")
		u.Details, u.Link, u.LinkLabel = c.Details, c.Link, c.LinkLabel
		return u
	case len(views) == 0:
		return unmeasured("özet tablo listesi boş döndü", "ClickHouse kullanıcısının system.tables okuma yetkisine bakın.")
	default:
		c.State = hcOK
		c.Sentence = fmt.Sprintf("%d özet tablonun (materialized view) hepsi her sunucuda yerinde.", len(views))
		if r.Coverage.TargetError != "" || unread > 0 {
			c.Sentence += " Hedef tabloya bağlantı ayrıca doğrulanamadı."
			c.Details = append(c.Details, firstNonBlank(r.Coverage.TargetError, fmt.Sprintf("%d satırda hedef ölçülmedi", unread)))
		}
	}
	return c
}

var mvStateText = map[string]string{
	chstore.MVStatePlain:    "tablo var ama kopyalanmıyor (Replicated değil)",
	chstore.MVStateDangling: "hedef tablosu yok",
	chstore.MVStateMissing:  "bu sunucuda hiç kurulmamış",
}

func ddlVerdict(h chstore.DDLQueueHealth) CHCheck {
	c := CHCheck{Link: "#ddl-queue", LinkLabel: "DDL kuyruğu kartı"}
	if h.Detail != "" {
		c.Details = append(c.Details, h.Detail)
	}
	c.Details = append(c.Details, h.ProbeErrors...)
	switch h.Verdict {
	case "healthy":
		c.State = hcOK
		c.Sentence = "Şema değişikliği kuyruğu akıyor."
		if h.StuckCount > 0 {
			c.Sentence = fmt.Sprintf("Şema değişikliği kuyruğu akıyor; %s iş sırada.", trCount(h.StuckCount))
		}
	case "worker_stuck", "worker_skipping", "unreachable":
		if h.OldestAgeSeconds < hcDDLFreshS && h.Verdict != "unreachable" {
			c.State = hcOK
			c.Sentence = fmt.Sprintf("Şema değişikliği kuyruğu akıyor; %s iş sürüyor, en eskisi %s önce verilmiş.", trCount(h.StuckCount), trDur(float64(h.OldestAgeSeconds)))
			return c
		}
		c.State = hcBad
		c.Sentence = fmt.Sprintf("Şema değişikliği kuyruğu ilerlemiyor: %s iş bekliyor, en eskisi %s önce verilmiş.", trCount(h.StuckCount), trDur(float64(h.OldestAgeSeconds)))
		if h.Verdict == "unreachable" {
			c.Sentence = fmt.Sprintf("Şema değişikliği kuyruğu bir sunucuya ulaşamıyor: %s.", trList(h.UnreachableHosts, 3))
		}
		c.Todo = "Kuyruk açılmadan sürüm yükseltmeyin; kartında kuyruğun başındaki iş ve hangi sunucuda beklediği yazılı."
	default:
		u := unmeasured(firstNonBlank(h.Detail, "kuyruk okunamadı"), "ClickHouse kullanıcısının system.distributed_ddl_queue okuma yetkisine bakın.")
		u.Details = c.Details
		return u
	}
	return c
}

func spoolVerdict(q *chstore.DistributionQueue) CHCheck {
	if q == nil || !q.Measured {
		why := "bekleme kuyruğu okunamadı"
		if q != nil && q.ProbeError != "" {
			why += ": " + q.ProbeError
		}
		return unmeasured(why, "Kontrolü yeniden çalıştırın; sürerse ClickHouse yük altında olabilir.")
	}
	c := CHCheck{State: hcOK}
	blocked := []string{}
	for _, t := range q.Tables {
		if t.Files == 0 && t.BrokenFiles == 0 && !t.Blocked {
			continue
		}
		line := fmt.Sprintf("%s: %s dosya, %s", t.Table, trCount(t.Files), trBytes(t.Bytes))
		if t.BrokenFiles > 0 {
			line += fmt.Sprintf(", %s bozuk dosya", trCount(t.BrokenFiles))
		}
		if t.LastError != "" {
			line += "; son hata"
			if t.LastErrorAtNs > 0 {
				line += " (" + time.Unix(0, t.LastErrorAtNs).UTC().Format("2006-01-02 15:04") + " UTC)"
			}
			line += ": " + t.LastError
		}
		for _, h := range t.Hosts {
			if h.Files > 0 || h.Blocked {
				line += fmt.Sprintf(" · %s %s dosya", h.Host, trCount(h.Files))
			}
		}
		c.Details = append(c.Details, line)
		if t.Blocked {
			blocked = append(blocked, t.Table)
		}
	}
	size := fmt.Sprintf("%s dosya (%s)", trCount(q.Files), trBytes(q.Bytes))
	switch {
	case len(blocked) > 0:
		c.State = hcBad
		c.Sentence = fmt.Sprintf("Shard'lara insert gönderimi durdurulmuş: %s. Bekleyen %s.", trList(blocked, 3), size)
		c.Todo = "Gönderimi kimin durdurduğunu DBA ile bulun; yeniden başlatılmadan veri shard'lara ulaşmaz."
	case q.Files >= chstore.DistributedBacklogAlarm:
		c.State = hcBad
		c.Sentence = "Shard'lara gönderilmeyi bekleyen insert birikmiş: " + size + "."
		c.Todo = "Ayrıntıdaki son hataya ve alıcı sunucunun yüküne bakın."
	case q.Files >= chstore.DistributedBacklogFloor:
		c.State = hcWarn
		c.Sentence = "Shard'lara gönderilmeyi bekleyen insert normalden çok: " + size + "."
		c.Todo = "Birkaç dakika sonra yeniden kontrol edin; sayı büyüyorsa ayrıntıdaki son hataya bakın."
	default:
		c.Sentence = "Insert bekleme kuyruğu normal: " + size + "."
	}
	if q.BrokenFiles > 0 {
		if c.State == hcOK {
			c.State = hcWarn
			c.Todo = "Bozuk dosyalar yeniden denenmez; içindeki veri shard'lara ulaşmadı. Ne yapılacağına DBA ile karar verin."
		}
		c.Sentence += fmt.Sprintf(" %s dosya gönderilemeyip kenara konmuş.", trCount(q.BrokenFiles))
	}
	if q.Partial {
		c.Sentence += " Yalnız bağlı olunan sunucu okunabildi."
		if c.State == hcOK {
			c.State = hcUnmeasured
			c.Todo = "Kontrolü yeniden çalıştırın."
		}
	}
	return c
}

// ── i. Yavaş sorgular ───────────────────────────────────────────────

type slowRow struct {
	Host          string
	Selects, Slow uint64
	MaxMs         float64
}

const slowLogTodo = "Sorgu kaydını (query_log) açmak DBA'nın kararıdır: diskte yer tutar, karşılığında yavaş sorgular görünür."

func slowVerdict(rows []slowRow) CHCheck {
	if len(rows) == 0 {
		return unmeasured("son bir saatte sorgu kaydı yok; query_log kapalı görünüyor", slowLogTodo)
	}
	var total, slow uint64
	maxMs, maxHost := 0.0, ""
	c := CHCheck{State: hcOK}
	for _, r := range rows {
		total, slow = total+r.Selects, slow+r.Slow
		if r.MaxMs > maxMs {
			maxMs, maxHost = r.MaxMs, r.Host
		}
		c.Details = append(c.Details, fmt.Sprintf("%s: %s sorgu, %s tanesi 500 ms'den uzun, en uzunu %s", node(r.Host), trCount(r.Selects), trCount(r.Slow), trDur(r.MaxMs/1000)))
	}
	if total == 0 {
		c.Sentence = "Son bir saatte ClickHouse'a sorgu gelmemiş."
		return c
	}
	if slow == 0 {
		c.Sentence = fmt.Sprintf("Son bir saatte %s sorgunun hiçbiri 500 ms'yi aşmadı.", trCount(total))
		return c
	}
	pct := float64(slow) / float64(total) * 100
	c.Sentence = fmt.Sprintf("Son bir saatte %s sorgunun %s tanesi (%%%s) 500 ms'den uzun sürdü; en uzunu %s üzerinde %s.",
		trCount(total), trCount(slow), trDec(pct, 1), node(maxHost), trDur(maxMs/1000))
	if total >= hcSlowMinQry && pct >= hcSlowPct {
		c.State = hcWarn
		c.Todo = "Aşağıdaki \"Slow queries\" tablosunda en uzun sorgulara bakın; aynı anda disk ve birleştirme satırları da sorunluysa önce onlar."
	}
	return c
}

// ── j. Shard anahtarı ───────────────────────────────────────────────

func normExpr(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("`", "", "(", " ( ", ")", " ) ", ",", " , ").Replace(s)), "")
}

// shardKeyVerdict — real: host → tablo → gerçek ifade.
func shardKeyVerdict(resolved, def map[string]string, real map[string]map[string]string) CHCheck {
	seen := map[string]map[string][]string{} // tablo → ifade → host'lar
	for h, ts := range real {
		for t, e := range ts {
			if seen[t] == nil {
				seen[t] = map[string][]string{}
			}
			seen[t][normExpr(e)] = append(seen[t][normExpr(e)], h)
		}
	}
	if len(seen["spans"]) == 0 {
		return unmeasured("spans tablosunun Distributed tanımı okunamadı", "ClickHouse kullanıcısının system.tables okuma yetkisine bakın.")
	}
	c := CHCheck{State: hcOK}
	names := make([]string, 0, len(resolved))
	for t := range resolved {
		names = append(names, t)
	}
	sort.Strings(names)
	var drift, custom, split []string
	for _, t := range names {
		if len(seen[t]) == 0 {
			continue
		}
		want, base := normExpr(resolved[t]), normExpr(def[t])
		if base == "" {
			base = want
		}
		var got []string
		for e, hs := range seen[t] {
			sort.Strings(hs)
			got = append(got, e+" ("+strings.Join(hs, ", ")+")")
		}
		sort.Strings(got)
		_, same := seen[t][want]
		switch {
		case len(seen[t]) > 1:
			split = append(split, t)
		case !same:
			drift = append(drift, t)
		case want != base:
			custom = append(custom, t)
		default:
			continue
		}
		c.Details = append(c.Details, fmt.Sprintf("%s: tabloda %s; ayara göre %s; varsayılan %s", t, strings.Join(got, " / "), want, base))
	}
	keys := make([]string, 0, 2)
	oneShard := true
	for e := range seen["spans"] {
		keys = append(keys, e)
		oneShard = oneShard && e == "cityHash64(trace_id)"
	}
	sort.Strings(keys)
	cost := "bir trace'i açmak bütün shard'lara sorar, çünkü span'leri shard'lara dağılmış durur"
	if oneShard {
		cost = "bir trace'in bütün span'leri tek shard'dadır, ama bir servisi okumak bütün shard'lara sorar"
	}
	c.Sentence = fmt.Sprintf("Span'ler shard'lara %s ile dağılıyor: %s.", strings.Join(keys, " / "), cost)
	switch {
	case len(split) > 0:
		c.State = hcInfo
		c.Sentence += fmt.Sprintf(" %d tabloda sunucular farklı ifade kullanıyor: %s.", len(split), trList(split, 3))
	case len(drift) > 0:
		c.State = hcInfo
		c.Sentence += fmt.Sprintf(" %d tablonun gerçek tanımı Coremetry'nin ayarından farklı: %s.", len(drift), trList(drift, 3))
	case len(custom) > 0:
		c.State = hcInfo
		c.Sentence += fmt.Sprintf(" %d tabloda varsayılan yerine ayarda verilen ifade kullanılıyor.", len(custom))
	}
	if c.State == hcInfo {
		c.Todo = "Yalnız bilgi. Dolu bir tabloda anahtarı değiştirmek eski veriyi taşımaz; plan yapmadan dokunmayın."
	}
	return c
}

// finite — ClickHouse avg/quantile boş kümede NaN döner.
func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}
