// v0.9.614 — şema yerindeyken DDL boot'u BEKLETMEZ: arka plana ertelenir.
//
// Operatör (prod, dördüncü gece): "Yeni image çıksan ve direkt deploy
// etsem DDL sorunu kalmasa. Şu an hâlâ prod podları ready olmuyor."
//
// v0.9.607/608 zaten var olan nesne/kolon için DDL'i ELEDİ (prod'da
// 44/49 + 58/76). Ama elenemeyenler — gerçekten yeni tablolar, MODIFY
// COLUMN'lar, probe'ların tetiklediği onarımlar — tıkalı kuyrukta her
// biri bütçesini (20 sn) doldurup boot'u DAKİKALARCA bekletiyordu.
// Pod ölmüyordu ama ready de olmuyordu.
//
// ASIL SORU: schema aylardır yerindeyken boot neden HERHANGİ bir DDL'i
// bekliyor? API'nin servise başlamak için ihtiyacı olan her şey zaten
// duruyor. Bekletilen ifadeler ya no-op ya da "kuyruk düzelince
// uygulanacak iyileştirme" — ikisi de boot'u rehin tutmayı hak etmiyor.
//
// MEKANİZMA: migrate başında şemanın yerinde olduğu tespit edilirse
// (küme modu + spans tablosu mevcut) execDDL ifadeleri ÇALIŞTIRMAK
// yerine biriktirir; New() dönmeden önce birikenler TEK arka plan
// goroutine'ine devredilir. Boot saniyeler içinde biter; ClickHouse
// kuyruğu düzelince ertelenenler sırayla uygulanır.
//
// NE ZAMAN ERTELENMEZ:
//   - TAZE KURULUM (spans yok): API tablosuz servise başlayamaz —
//     tamamen senkron, davranış birebir eski.
//   - TEK DÜĞÜM: kuyruk hastalığı yok, DDL zaten milisaniyelik;
//     ertelemek yalnız chsmoke'u yarıştırırdı.
//
// BİLİNÇLİ SONUÇLAR (gizlenmiyor):
//   - Probe'a bağlı özellikler (hasXCol kapıları) ertelenen kolon
//     uygulanana kadar KAPALI kalır — bu, bugünkü prod gerçeğinin
//     aynısı: kolon kuyrukta beklerken de kapalılar. Kuyruk düzelince
//     bir SONRAKİ boot'ta açılırlar.
//   - registerTraceAttrMaterialized SENKRON kalır (SELECT probe, DDL
//     değil): boot-sonrası-yazım-yok sözleşmesi korunur.
package chstore

import (
	"context"
	"log"
	"time"
)

// deferMigrationDDL — SAF kapı: bu boot DDL'i ertelesin mi?
func deferMigrationDDL(clusterMode, spansExists bool) bool {
	return clusterMode && spansExists
}

// v0.9.633'ün `ddlDeferred` + `ddlAppliedOrQueued` çifti v0.10.834'te
// KALDIRILDI (kalıntı bırakmıyoruz, CLAUDE.md).
//
// Neden vardı: erteleme kipinde execDDL nil döndüğü için ingest-kurtarma
// dalı "dropped … MV" yazıyordu; halbuki DROP kuyruğa alınmıştı ve MV
// hâlâ oradaydı — boot krizinde yanlış yere baktıran bir yalan. Çift, o
// cümleyi "uygulandı / kuyruğa alındı" diye dürüstleştirmek içindi.
//
// Neden gerek kalmadı: tek tüketicisi olan iki ham `DROP VIEW` çağrısı
// v0.10.834'te dropIngestBlockingMV'ye (mv_shape_guard.go) dönüştü ve o
// yol `dropCombinedMV` üzerinden DOĞRUDAN `s.conn.Exec` koşar — hiç
// ertelenmez. Log artık koşulsuz doğru; ayırt edecek bir şey kalmadı.

// finishDeferredDDL — birikenleri devralır ve durumu TEMİZLER.
//
// Bayrağın listeden ÖNCE temizlenmesi kritik ve testli: arka plan
// yürütücüsü aynı execDDL'den geçer; bayrak açık kalsaydı yürütücünün
// her ifadesi yeniden birikir ve hiçbir şey uygulanmazdı — sessiz bir
// sonsuz erteleme.
func (s *Store) finishDeferredDDL() []string {
	s.deferDDL = false
	list := s.deferredDDL
	s.deferredDDL = nil
	return list
}

// runDeferredDDL — ertelenen ifadeleri sırayla uygular.
//
// Sıra korunur: DROP+CREATE çiftleri (MV onarımları) sıraya bağımlı.
// Hata di̇ğerleri̇ni̇ durdurmaz — her ifade bağımsız, hepsi idempotent;
// başarısız olan bir SONRAKİ boot'ta yeniden denenir (aynı eleme/
// erteleme döngüsünden geçerek).
func (s *Store) runDeferredDDL(list []string) {
	if len(list) == 0 {
		return
	}
	log.Printf("[chstore] %d ertelenmiş DDL arka planda uygulanıyor (boot bunları BEKLEMEDİ)", len(list))
	okN, failN := 0, 0
	start := time.Now()
	for _, sql := range list {
		// İfade başına bağımsız bütçe: tıkalı kuyrukta her biri
		// sunucu bütçesini (ddlTaskTimeoutSeconds) doldurabilir;
		// üstüne istemci payı.
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		err := s.execDDL(ctx, sql)
		cancel()
		if err != nil {
			failN++
			log.Printf("[chstore] ertelenmiş DDL uygulanamadı (sonraki boot'ta yeniden denenecek): %v", err)
			continue
		}
		okN++
	}
	log.Printf("[chstore] arka plan DDL bitti: %d uygulandı, %d başarısız, süre %s",
		okN, failN, time.Since(start).Round(time.Second))
	s.reprobePromotedAttrs()
}

// reprobePromotedAttrs — ertelenen DDL indikten sonra terfi kolonlarını
// YENİDEN dener.
//
// v0.9.625 — bu olmadan v0.9.621/623 küme kipinde İKİ RESTART istiyordu:
//
//	boot: repairPromotedAttrCols → execDDL → ERTELENDİ (koşmadı)
//	boot: probePromotedAttrs     → kolon hâlâ bozuk → KAYDEDİLMEDİ
//	arka plan: onarım uygulandı  → ama haritayı kimse güncellemiyor
//	→ hızlanma bir sonraki restart'a kadar KAPALI
//
// Operatör deploy'u çeker, hiçbir şey değişmemiş görür. Kabul edilemez.
//
// Neden bir kez değil de geri çekilmeli birkaç deneme: dağıtık DDL
// "kuyruğa alındı" (kod 159) BAŞARI sayılıyor (v0.9.604) — yani execDDL
// döndüğünde ifade henüz UYGULANMAMIŞ olabilir. Denemeler bunu kapatıyor;
// hiçbiri tutmazsa davranış bugünküyle aynı kalır (dizi yolu, doğru ama
// yavaş) ve bir sonraki boot yeniden dener.
//
// Kayıt kopyala-ve-değiştir + atomic pointer üzerinden (repo.go), yani
// bu goroutine okuyucularla yarışmıyor.
func (s *Store) reprobePromotedAttrs() {
	attrsDone := false
	for _, wait := range []time.Duration{0, time.Minute, 5 * time.Minute, 15 * time.Minute} {
		if wait > 0 {
			time.Sleep(wait)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if !attrsDone {
			if found := s.probePromotedAttrs(ctx); len(found) > 0 {
				registerTraceAttrMaterialized(found)
				log.Printf("[chstore] terfi kolonları ertelenen DDL sonrası devreye girdi (%d yazım) — restart gerekmedi", len(found))
				attrsDone = true
			}
		}
		// v0.10.299 — attribute hash indeksi de ertelenen DDL ile iner; kolonlar
		// görünür görünmez derleyici bloom yoluna geçer (restart gerekmez).
		if attrIndexMode.Load() != attrIndexV2 {
			if m := s.probeAttrIndex(ctx); m != attrIndexMode.Load() {
				registerAttrIndex(m)
			}
		}
		// v0.10.2430 — spans.sample_weight ertelenen ALTER ile iner.
		if !s.hasSampleWeightCol.Load() {
			s.reprobeSampleWeightCol(ctx)
		}
		// Ertelenen spanmetrics recreate'i inince exemplar okuma şekli tazelenir.
		s.probeSpanmetricsExemplarShape(ctx)
		if !s.hasTopoWeightCols.Load() { // v0.10.2435
			s.probeTopoWeightCols(ctx)
		}
		// v0.10.409 — ai_calls genişletilmiş kolonları da ertelenen DDL ile
		// iner; görünür görünmez INSERT yeni listeye geçer (ikinci boot
		// gerekmez — gerekirse hâlâ güvenli).
		if !AICallsExtended() {
			s.probeAICallsColumns(ctx)
		}
		if !AICallsCachedCol() { // v0.10.807
			s.probeAICallsCachedColumn(ctx)
		}
		if !AICallsTraceCol() { // v0.10.1463
			s.probeAICallsTraceColumn(ctx)
		}
		if !AICallsRoundsCol() { // v0.10.2297
			s.probeAICallsRoundsColumns(ctx)
		}
		if !AICallsTimingCol() { // v0.10.2318
			s.probeAICallsTimingColumns(ctx)
		}
		if !AICallsRetryCol() { // v0.10.2321
			s.probeAICallsRetryColumn(ctx)
		}
		if !callersClusterCol.Load() { // v0.10.2584
			s.probeCallersClusterColumn(ctx)
		}
		if !AICallsCompactCol() { // v0.10.2340
			s.probeAICallsCompactColumn(ctx)
		}
		if !AICallsResearchCol() { // v0.10.2365
			s.probeAICallsResearchColumn(ctx)
		}
		if !AICallsShownCol() { // v0.10.2492
			s.probeAICallsShownColumns(ctx)
		}
		if !AIFeedbackCallCols() { // v0.10.1280
			s.probeAIFeedbackCallColumns(ctx)
		}
		if !CosreInteractionsEvidenceCol() || !CosreInteractionsToolsetCol() || !CosreInteractionsBlocksCol() || !CosreInteractionsVerifyCol() || !CosreInteractionsScopeCol() { // v0.10.1280; v0.10.1302 + toolset; v0.10.1444 + blocks; v0.10.2327 + verify; replay dilim 1 + env/range
			s.probeCosreInteractionsColumns(ctx)
		}
		// v0.10.1049 — anomaly_events bölüm kolonları (episode_count,
		// first_started_at). ai_calls'tan farkı: sayaç BİRİKİMLİ, bayrak false
		// kaldıkça bu pod'un her yazımı onu DEFAULT'a geri yazar — o yüzden
		// terfi kolonları bulunsa bile bu doğrulanana dek denemeye devam edilir.
		episodeDone := s.reprobeAnomalyEpisodeCols(ctx)
		// v0.10.1072 — exception_groups.occurrences_at_resolve: bayrak false
		// kaldıkça resolve anlık görüntüsü yazılmaz (regressed P2'de kalır).
		snapDone := s.reprobeExResolveSnapCol(ctx)
		// v0.10.2432 — exception_groups.resolve_source: bayrak false kaldıkça
		// kaynak yazılmaz (süpürme kanıtı resolved_at == last_seen'e düşer).
		srcDone := s.reprobeExResolveSourceCol(ctx)
		// exception_groups saatlik sayacı: bayrak false kaldıkça yazılmaz
		// (açılış görünümü yoğunluğu ortalamadan okur).
		focusDone := s.reprobeExFocusCols(ctx)
		// exception_groups P1 giriş damgası: bayrak false kaldıkça yazılmaz
		// (önerilen kuralın sayımı yalnız şu anki hâli görür).
		p1EntryDone := s.reprobeExP1EntryCols(ctx)
		// v0.10.1080 — anomaly_events.verified_ratio: bayrak false kaldıkça
		// desen doğrulama oranı yazılmaz (grafik notu yok).
		verifiedDone := s.reprobeAnomalyVerifiedCol(ctx)
		// v0.10.1789 — anomaly_events FAZ 1 kolonları: bayrak false kaldıkça
		// yön/taban/özne yazılmaz (DEFAULT: bilinmiyor / service).
		subjectDone := s.reprobeAnomalySubjectCols(ctx)
		// v0.10.1797 — anomaly_events.promotion: bayrak false kaldıkça terfi
		// izi yazılmaz (gölge rozeti / sayacı boş).
		promotionDone := s.reprobeAnomalyPromotionCol(ctx)
		// v0.10.1741 — users.directory: bayrak false kaldıkça UpsertUser dizin
		// özniteliklerini düşürür (kullanıcı detayı kartları "—").
		dirDone := s.reprobeUserDirectoryCol(ctx)
		// v0.10.2106 — ai_eval_runs.path: bayrak false kaldıkça koşu yolu
		// yazılmaz (kolon inince DEFAULT 'v1' okunur).
		evalPathDone := s.reprobeEvalRunsPathCol(ctx)
		// v0.10.2199 — ml_events olay-kaydı kolonları (anomali kartı H1):
		// bayrak false kaldıkça dört kolon yazılmaz/okunmaz (eski biçim).
		mlRecordDone := s.reprobeMLRecordCols(ctx)
		// v0.10.2256 — anomaly_verdicts.reason: bayrak false kaldıkça "Sorun
		// değil" nedeni yazılmaz/okunmaz (karar yine kaydedilir).
		reasonDone := s.reprobeVerdictReasonCol(ctx)
		// v0.10.2484 — anomaly_verdicts.origin: bayrak false kaldıkça kuyruk
		// işareti yazılmaz (oy organik sayılır).
		originDone := s.reprobeVerdictOriginCol(ctx)
		// maintenance_windows.recurrence: bayrak false kaldıkça tekrarlayan
		// pencere yalnız ilk açılışında susturur, yenisi kaydedilmez.
		maintRecurDone := s.reprobeMaintenanceRecurrenceCol(ctx)
		cancel()
		if attrsDone && episodeDone && snapDone && srcDone && focusDone && p1EntryDone && verifiedDone && subjectDone && promotionDone && dirDone && evalPathDone && mlRecordDone && reasonDone && originDone && maintRecurDone {
			return
		}
	}
	if !attrsDone {
		log.Printf("[chstore] terfi kolonları hâlâ doğrulanamadı — dizi yolunda kalınıyor, sonraki boot yeniden deneyecek")
	}
	if !s.hasAnomalyEpisodeCols.Load() {
		log.Printf("[chstore] anomaly_events bölüm kolonları hâlâ doğrulanamadı — sayaç yazılmıyor (yazımlar DEFAULT'a sıfırlar), sonraki boot yeniden deneyecek")
	}
	if !s.hasAnomalyVerifiedCol.Load() {
		log.Printf("[chstore] anomaly_events.verified_ratio hâlâ doğrulanamadı — desen doğrulama oranı yazılmıyor, sonraki boot yeniden deneyecek")
	}
	if !s.hasAnomalySubjectCols.Load() {
		log.Printf("[chstore] anomaly_events direction/baseline_*/subject_* hâlâ doğrulanamadı — yön/taban/özne yazılmıyor, sonraki boot yeniden deneyecek")
	}
	if !s.hasAnomalyPromotionCol.Load() {
		log.Printf("[chstore] anomaly_events.promotion hâlâ doğrulanamadı — terfi izi yazılmıyor, sonraki boot yeniden deneyecek")
	}
	if !s.hasDirectoryCol.Load() {
		log.Printf("[chstore] users.directory hâlâ doğrulanamadı — dizin öznitelikleri yazılmıyor, istek üzerine / sonraki boot yeniden denenecek")
	}
	if !s.hasExResolveSnapCol.Load() {
		log.Printf("[chstore] exception_groups.occurrences_at_resolve hâlâ doğrulanamadı — resolve anlık görüntüsü yazılmıyor (regressed P2'de kalır), sonraki boot yeniden deneyecek")
	}
	if !s.hasExResolveSourceCol.Load() {
		log.Printf("[chstore] exception_groups.resolve_source hâlâ doğrulanamadı — resolve kaynağı yazılmıyor (resolved_at == last_seen kanıtı), sonraki boot yeniden deneyecek")
	}
	if !s.hasExFocusCols.Load() {
		log.Printf("[chstore] exception_groups saatlik sayaç kolonları hâlâ doğrulanamadı — sayaç yazılmıyor, sonraki boot yeniden deneyecek")
	}
	if !s.hasExP1EntryCols.Load() {
		log.Printf("[chstore] exception_groups P1 giriş kolonları hâlâ doğrulanamadı — giriş damgası yazılmıyor, sonraki boot yeniden deneyecek")
	}
	if !s.hasMaintenanceRecurrenceCol.Load() {
		log.Printf("[chstore] maintenance_windows.recurrence hâlâ doğrulanamadı — tekrarlayan pencere kaydedilemiyor, okuma ve kayıt anında yeniden denenecek")
	}
	if !s.hasEvalRunsPathCol.Load() {
		log.Printf("[chstore] ai_eval_runs.path hâlâ doğrulanamadı — koşu yolu yazılmıyor ('v1' okunur), sonraki boot yeniden deneyecek")
	}
}
