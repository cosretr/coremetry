package chstore

// trace_absence.go — trace_id_ts ıskası "bu trace yok" kanıtıdır (2026-12-18).
//
// ÖLÇÜM (prod query_log, 3 gün): penceresi çözülen 1537 trace okuması p50
// 107 ms; çözülemeyen 49 okuma 31 günlük spans taramasına düşüyor — 530-795
// milyon satır, 21-32 GiB, 13-21 sn, 7'si 20 sn tavanında zaman aşımı. Bu 49
// okumanın 40'ı BOŞ dönüyor: hiç saklanmamış trace (örneklemede elenmiş, log
// satırından açılmış). Aynı kimlik için trace_summary_5m kademesi de 341 kez
// ~5 sn'de zaman aşımına düşmüş (259 milyon satır).
//
// trace_id_ts (2026-11-21) trace_id ile PK araması: prod'da p50 74 ms, hatasız.
// Iska bugüne dek "belki MV'den eski trace" sayılıp kademeye ve taramaya
// gidiyordu. MV kurulduğu andan beri her insert'i gördüğü için ıska, o andan
// sonrası için KESİN yokluktur:
//
//   - kademe (trace_summary_5m) yalnız MV'den eski dilime bakar; penceresi
//     tümüyle kapsanan dönemde kalan adım koşmaz;
//   - penceresiz spans okuması yalnız [saklama tabanı, MV kuruluşu + pay)
//     dilimini tarar; MV saklama tabanını kapsıyorsa o tarama hiç yapılmaz.
//
// KAPSAMA İŞARETİ = MV'nin metadata_modification_time'ı, min(time_bucket)
// DEĞİL: geç gelen eski zaman damgalı tek span ilk kovayı geriye çeker ve
// tablonun görmediği günleri "kapsanmış" gösterir; yokluk iddiasında bu yanlış
// "bulunamadı" demektir. Kuruluş anı yalnız ileri kayabilir (ALTER / yeniden
// kurulum) — yani hata yönü hep temkinlidir. Küme kipinde HER replikada MV
// olmalı (MV'siz replikaya giden insert tabloya girmez); biri eksikse ya da
// okunamıyorsa iddia yapılmaz ve davranış eskisiyle aynıdır.
//
// TÜM REPLİKALAR (bağımsız inceleme, 2026-12-18): Distributed arama shard
// başına TEK replika okur. O replikanın iç tablosu gerideyse ya da replikalar
// ayrışmışsa (aynı shard, farklı ZooKeeper yolu — replica_consistency.go
// `no_replication` sınıfı) ıska yalnız o replikanın ıskasıdır. Küme kipinde
// ıska, her replikanın yerel tablosuna tek sorguyla (clusterAllReplicas)
// yeniden sorulur; herhangi birinde satır varsa ya da bir replika cevap
// vermezse iddia yapılmaz. Bu sorgu yalnız ıskada koşar (PK nokta araması).
//
// BİLİNEN KALAN DURUMLAR (hepsinde eski tarama trace'i bulurdu; kapatma
// anahtarı bunlar için): MV DROP + CREATE ile yeniden kurulurken o host'a
// yazılan span'ler işaret yenilenene dek (≤ 1 dk) "yok" görünür; MV DETACH
// edilip ATTACH edilirse aradaki span'lerin satırı hiç oluşmaz ve işaret bunu
// göremez; trace inceltme arama satırını span'lerden önce siler, silinmeyi
// bekleyen trace o sırada "yok" görünür.
//
// TAZE KUYRUK: span'ler ile MV satırı ayrı tablolardır; replikalar arası
// çoğaltma gecikmesinde span'i görüp MV satırını henüz görmeyen bir okuma
// olabilir (saniyeler). Bu yüzden ıskada son traceFreshTail yine de aranır:
// kademede bir trace_summary_5m probu, okumada o dilimin spans okuması.
//
// Sorgu hatası, ulaşılamayan shard (skip_unavailable_shards = 0), kapsam
// kenarındaki satır ve kapsama işaretinin okunamaması asla ıska sayılmaz.
// Kapatma: COREMETRY_TRACE_ABSENCE=off.

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"
	"time"
)

// traceIDTsAbsentSlack — kuruluş anına eklenen pay: saati ileride bir
// göndericinin, MV'den hemen önce yazılmış "gelecek" damgalı span'i.
const traceIDTsAbsentSlack = time.Hour

// traceFreshTail — ıskaya rağmen aranan son dilim (çoğaltma gecikmesi payı).
const traceFreshTail = 5 * time.Minute

// İşaret 1 dk önbelleklenir: MV yeniden kurulduysa (kuruluş anı ileri kayar)
// eski işarete en çok bu kadar güvenilir.
const traceIDTsSinceTTL = time.Minute

var traceAbsenceOff = os.Getenv("COREMETRY_TRACE_ABSENCE") == "off"

// idtsState — nokta aramasının üç sonucu.
type idtsState uint8

const (
	idtsUnknown idtsState = iota // sorgu hatası ya da kapsam kenarındaki satır: bugünkü yol
	idtsHit                      // pencere bulundu
	idtsMiss                     // sorgu başarılı, satır yok
)

// traceIDTsStateOf — SAF: aramanın ham sonucu → durum (+ isabette pencere).
func traceIDTsStateOf(start time.Time, endNanos int64, err error, covered func(time.Time) bool) (lo, hi time.Time, st idtsState) {
	if err != nil {
		return time.Time{}, time.Time{}, idtsUnknown
	}
	if endNanos <= 0 { // GROUP'suz arama: ıskada maxMerge 0
		return time.Time{}, time.Time{}, idtsMiss
	}
	if lo, hi, ok := traceIDTsBound(start, endNanos, covered); ok {
		return lo, hi, idtsHit
	}
	return time.Time{}, time.Time{}, idtsUnknown
}

// traceIDTsSinceSQL — SAF: MV'nin kuruluş anı (replikaların en geçi), MV
// taşıyan AYRI host sayısı (bir host'taki iki MV başka host'un eksiğini
// örtmesin) ve toplam replika sayısı. skip_unavailable_shards = 0:
// ulaşılamayan replika sessizce atlanmaz, sorgu hata verir (iddia yapılmaz).
func traceIDTsSinceSQL(cluster string) string {
	tables, one := "system.tables", "system.one"
	if cluster != "" {
		tables = fmt.Sprintf("clusterAllReplicas('%s', system.tables)", cluster)
		one = fmt.Sprintf("clusterAllReplicas('%s', system.one)", cluster)
	}
	return `
		SELECT toUnixTimestamp(max(metadata_modification_time)), uniqExact(hostName()), (SELECT count() FROM ` + one + `)
		FROM ` + tables + `
		WHERE database = ? AND name IN ('` + traceIDTsMV + `', '` + traceIDTsMV + `_local') AND engine = 'MaterializedView'
		SETTINGS max_execution_time = 5, skip_unavailable_shards = 0`
}

// traceIDTsSinceFrom — SAF: prob satırı → kuruluş anı. Her replikada MV yoksa
// ya da sayılar okunamadıysa ok=false.
func traceIDTsSinceFrom(unix uint32, mvs, replicas uint64) (time.Time, bool) {
	if unix == 0 || replicas == 0 || mvs < replicas {
		return time.Time{}, false
	}
	return time.Unix(int64(unix), 0).UTC(), true
}

// idtsSinceProbe — kuruluş anının önbelleği (traceIDTsSinceTTL).
type idtsSinceProbe struct {
	mu    sync.Mutex
	at    time.Time
	since time.Time
	ok    bool
}

// traceIDTsSince — trace_id_ts ne zamandan beri her insert'i görüyor.
func (s *Store) traceIDTsSince(ctx context.Context) (time.Time, bool) {
	if s == nil || traceAbsenceOff {
		return time.Time{}, false
	}
	p := &s.idtsSince
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.at.IsZero() || time.Since(p.at) > traceIDTsSinceTTL {
		var unix uint32
		var mvs, replicas uint64
		err := s.conn.QueryRow(ctx, traceIDTsSinceSQL(s.cfg.ClusterName), s.cfg.Database).Scan(&unix, &mvs, &replicas)
		if err != nil && ctx.Err() != nil {
			return time.Time{}, false // isteğin hâli, kaynağın değil: önbelleklenmez
		}
		was := p.ok
		p.since, p.ok = time.Time{}, false
		if err == nil {
			p.since, p.ok = traceIDTsSinceFrom(unix, mvs, replicas)
		}
		p.at = time.Now()
		if p.ok != was || err != nil {
			log.Printf("[trace] trace_id_ts kapsama işareti: ok=%v kuruluş=%s mv=%d replika=%d hata=%v",
				p.ok, p.since.Format(time.RFC3339), mvs, replicas, err)
		}
	}
	return p.since, p.ok
}

// traceAbsentBeforeOf — SAF: ıska + bilinen kuruluş → "trace varsa bütünüyle
// bu andan ÖNCEDİR". Sıfır zaman = sınır yok (bugünkü davranış).
func traceAbsentBeforeOf(st idtsState, since time.Time, sinceOK bool) time.Time {
	if st != idtsMiss || !sinceOK || since.IsZero() {
		return time.Time{}
	}
	return since.Add(traceIDTsAbsentSlack)
}

// traceIDTsAllReplicasSQL — SAF: trace'in arama satırı HERHANGİ bir replikanın
// yerel tablosunda var mı (satır sayısı). table = yerel MV adı
// (trace_id_ts_local). Ulaşılamayan replika hata verir (skip = 0).
func traceIDTsAllReplicasSQL(cluster, database, table string) string {
	return fmt.Sprintf("SELECT count() FROM clusterAllReplicas('%s', `%s`.`%s`) WHERE trace_id = ?"+
		" SETTINGS max_execution_time = 3, skip_unavailable_shards = 0", cluster, database, table)
}

// traceIDTsMissEverywhere — ıskayı tüm replikalarda doğrular. Tek düğümde
// doğrulanacak başka replika yok → true. Hata ya da herhangi bir replikada
// satır → false (iddia yok, eski yol).
func (s *Store) traceIDTsMissEverywhere(ctx context.Context, traceID string) bool {
	if !s.clusterMode() {
		return true
	}
	if !chObjRe.MatchString(s.cfg.ClusterName) || !chObjRe.MatchString(s.cfg.Database) {
		return false
	}
	var n uint64
	err := s.conn.QueryRow(ctx, traceIDTsAllReplicasSQL(s.cfg.ClusterName, s.cfg.Database, s.mvStorageName(traceIDTsMV)), traceID).Scan(&n)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[trace] %s arama ıskası tüm replikalarda doğrulanamadı — eski yol: %v", traceID, err)
		}
		return false
	}
	if n > 0 {
		log.Printf("[trace] %s arama tablosunda okunan replikada yok, başka replikada var (replika geride ya da ayrışmış) — eski yol", traceID)
	}
	return n == 0
}

// traceAbsentBefore — aramanın sonucuna göre üst sınır. Yalnız ıskada: önce
// kapsama işareti (önbellekli), sonra ıskanın tüm replikalarda doğrulanması.
func (s *Store) traceAbsentBefore(ctx context.Context, st idtsState, traceID string) time.Time {
	if st != idtsMiss {
		return time.Time{}
	}
	since, ok := s.traceIDTsSince(ctx)
	olderThan := traceAbsentBeforeOf(st, since, ok)
	if olderThan.IsZero() || !s.traceIDTsMissEverywhere(ctx, traceID) {
		return time.Time{}
	}
	return olderThan
}

// traceCascadeStep — SAF: kademe adımının alt sınırı. skip=true: adımın
// penceresi [now-step, …) tümüyle olderThan'den sonra, trace orada olamaz.
func traceCascadeStep(now time.Time, step time.Duration, olderThan time.Time) (since time.Time, skip bool) {
	since = now.Add(-step)
	return since, !olderThan.IsZero() && !since.Before(olderThan)
}

// traceHintWorthProbing — SAF: ipucunun ±traceHintHalfSpan penceresi trace'in
// olabileceği bir dilime (tablodan eski ya da taze kuyruk) değiyor mu.
func traceHintWorthProbing(now, hint, olderThan time.Time) bool {
	if olderThan.IsZero() {
		return true
	}
	return hint.Add(-traceHintHalfSpan).Before(olderThan) || !hint.Add(traceHintHalfSpan).Before(now.Add(-traceFreshTail))
}

// traceUnknownPlan — penceresi çözülemeyen okumanın yolu.
type traceUnknownPlan uint8

const (
	tracePlanScanFloor traceUnknownPlan = iota // sınır yok: saklama tabanına kadar tarama (eski davranış)
	tracePlanScanOlder                         // taze kuyruk + [taban, olderThan) dilimi
	tracePlanFreshOnly                         // tablo tabanı kapsıyor: yalnız taze kuyruk
)

// traceUnknownWindowPlan — SAF. [lo, hi) = taranacak ESKİ dilim (yalnız
// tracePlanScanOlder'da dolu). Sınır taze kuyruğun içindeyse iki dilim zaten
// bitişiktir → eski davranış.
func traceUnknownWindowPlan(now, olderThan time.Time) (lo, hi time.Time, plan traceUnknownPlan) {
	if olderThan.IsZero() || !olderThan.Before(now.Add(-traceFreshTail)) {
		return time.Time{}, time.Time{}, tracePlanScanFloor
	}
	floor := now.Add(-traceScanFloor)
	if !olderThan.After(floor) {
		return time.Time{}, time.Time{}, tracePlanFreshOnly
	}
	return floor, olderThan, tracePlanScanOlder
}

// readTraceUnknown — penceresi çözülemeyen trace'in okuması (GetTraceRead /
// GetTraceNearRead / GetTracePage ortak). olderThan sıfırsa bugünkü yol.
func (s *Store) readTraceUnknown(ctx context.Context, id string, olderThan time.Time) (TraceRead, error) {
	now := time.Now()
	lo, hi, plan := traceUnknownWindowPlan(now, olderThan)
	if plan == tracePlanScanFloor {
		return s.readTrace(ctx, id, time.Time{}, time.Time{}, false)
	}
	// Toplam probu yok: trace büyük olasılıkla hiç yok. Tam okuma kaynak
	// tükenmesiyle düşerse kısmi kip aynı dilimde dener.
	deps := traceReadDeps{
		Full: s.getTraceIn,
		Partial: func(ctx context.Context, id string, lo, hi time.Time) ([]SpanRow, *TracePage, error) {
			return s.readTracePartial(ctx, s.spansSource(), id, lo, hi)
		},
	}
	// Taze kuyruk: üst uç ileri saatli göndericiye pay bırakır (orada veri yok, bedelsiz).
	r, err := readTraceWith(ctx, deps, id, now.Add(-traceFreshTail), now.Add(traceIDTsAbsentSlack), true)
	if err != nil || len(r.Spans) > 0 || plan == tracePlanFreshOnly {
		if err == nil && len(r.Spans) == 0 {
			log.Printf("[trace] %s arama tablosunda yok — yalnız son %s tarandı (tablo saklama tabanını kapsıyor)", id, traceFreshTail)
		}
		return r, err
	}
	log.Printf("[trace] %s arama tablosunda yok — yalnız tablodan eski dilim taranıyor (%s → %s UTC)",
		id, lo.UTC().Format(time.RFC3339), hi.UTC().Format(time.RFC3339))
	return readTraceWith(ctx, deps, id, lo, hi, true)
}
