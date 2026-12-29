package chstore

import (
	"context"
	"log"
	"strings"
)

// distributed_batching.go — v0.9.1076 (operatör isteği, 2026-08-16 prod
// olayı): Distributed motorlu tabloların arka plan göndericisinde batch
// modu. Boot DENETLER ve uyarır; ayarı uygulama açamaz (aşağıdaki
// gerçeklik düzeltmesi), çare ClickHouse profilinde.
//
// Olayın kendisi: prod'da 31 Temmuz'daki bir bellek tepesi (kod 241)
// spool'u 3,66M dosya / 1.2 TiB'a şişirdi. Bellek günler önce düzeldiği
// hâlde drenaj ~5 dosya/dk'da süründü, ETA "14+ gün" gösterdi. Neden:
// gönderici varsayılanda spool dosyalarını TEK TEK INSERT'ler —
// milyonlarca küçük dosyada tur maliyeti + backoff toplamı drenajı
// öldürür. batch modu dosyaları tek INSERT'te birleştirir;
// split_batch_on_failure da bozuk tek batch'te dosya-başına moda geri
// düşen sigortadır (241 tekrarında veri kenara atılmaz).
//
// v0.9.1081 GERÇEKLİK DÜZELTMESİ (canlı doğrulama, lokal CH 24.8):
//   - Distributed motoru ALTER MODIFY SETTING'i TOPYEKÛN reddediyor
//     (Code 36) — 1076'nın 4 fallback'i de çalışmıyordu.
//   - AMA kullanıcı-düzeyi distributed_background_insert_batch 24.8'de
//     varsayılan 1: gönderici tablo ayarı olmadan da batch'liyor. Geçiş
//     yalnız ETKİN durumu okur; kapalıysa tek özet + profil çaresi
//     loglar, ALTER göndermez. Wrapper CREATE şablonlarına SETTINGS
//     gömmek bilinçli YAPILMADI: dört kritik onarım hattını (repair/
//     promote/adaptDDL) riske atar, modern CH'de değeri sıfır.
//
// Güvenlik sınırları:
//   - Soft-fail: hiçbir dal boot'u düşürmez (go-dep dersi v0.9.görünümü:
//     prod crashloop'un en pahalı sınıfı boot-yolu sürprizi).
//   - Salt okunur: iki system okuması, DDL yok.

// hasDistributedBatching — ayar zaten açık mı? (saf). CH, tablo-düzeyi
// ayarları SHOW CREATE / engine_full sonundaki SETTINGS ekinde
// `ad = 1` biçiminde basar; iki sürüm adı da kontrol edilir.
func hasDistributedBatching(engineFull string) bool {
	return strings.Contains(engineFull, "background_insert_batch = 1") ||
		strings.Contains(engineFull, "monitor_batch_inserts = 1")
}

// effectiveBatchingSQL — kullanıcı-düzeyi (profil) batch ayarı. CH'nin
// Distributed göndericisi, tablo ayarı YOKSA bu değere düşer; 24.8'de
// varsayılan zaten 1 (canlı doğrulama 2026-08-16, chc-0). İki ad da
// okunur: yenisi 23.3+, eskisi alias olarak yaşıyor.
const effectiveBatchingSQL = `SELECT max(toUInt8(value))
	FROM system.settings
	WHERE name IN ('distributed_background_insert_batch',
	               'distributed_directory_monitor_batch_inserts')
	SETTINGS max_execution_time = 3`

// ensureDistributedBatching — boot denetimi, DDL GÖNDERMEZ. Profil düzeyi
// ayar 1 ise tamam. Değilse batch ayarı taşımayan bir Distributed tablo varsa
// operatör uyarısı + çare loglanır. Tümü soft-fail.
//
// Eskiden tabloya ALTER MODIFY SETTING denenirdi; Distributed motoru bunu her
// sürümde reddediyor (24.8 kod 36, 26.x kod 48), yani deneme yalnız her
// rolün her açılışında bir hata span'ı üretiyordu.
func (s *Store) ensureDistributedBatching(ctx context.Context) {
	var effective uint8
	if err := s.conn.QueryRow(ctx, effectiveBatchingSQL).Scan(&effective); err == nil && effective >= 1 {
		log.Printf("[chstore] distributed batching profil düzeyinde ZATEN ETKİN (distributed_background_insert_batch=1) — yapılacak bir şey yok")
		return
	} else if err != nil {
		// v0.10.888 — okunamadı ile 0 ayrı cümle: operatör hangisine baktığını bilsin.
		log.Printf("[chstore] profil düzeyi distributed_background_insert_batch OKUNAMADI (%v) — tablo ayarlarına bakılıyor", err)
	} else {
		log.Printf("[chstore] profil düzeyi distributed_background_insert_batch=%d (CH varsayılanı 0: spool dosyaları TEK TEK gönderilir) — tablo ayarlarına bakılıyor", effective)
	}
	rows, err := s.conn.Query(ctx, `SELECT engine_full FROM system.tables
		WHERE database = currentDatabase() AND engine = 'Distributed'
		SETTINGS max_execution_time = 5`)
	if err != nil {
		log.Printf("[chstore] distributed batching keşfi düştü (boot sürüyor): %v", err)
		return
	}
	var engines []string
	for rows.Next() {
		var ef string
		if err := rows.Scan(&ef); err != nil {
			rows.Close()
			log.Printf("[chstore] distributed batching keşfi okunamadı (boot sürüyor): %v", err)
			return
		}
		engines = append(engines, ef)
	}
	rows.Close()
	LogCutRows("distributed batching keşfi", rows.Err())
	for _, ef := range engines {
		if hasDistributedBatching(ef) {
			continue
		}
		// v0.10.888 (operatör: "açılış logu hatası") — cümle düzeltildi: CH 26.2
		// varsayılanı 0 (canlı doğrulama clickhouse-local 26.2, system.settings),
		// "≥24 varsayılanı 1" yanlıştı; Distributed tablo ayarı ATTACH anında
		// profil değerinden türer → users.xml değişikliği tek başına yetmez,
		// CH yeniden başlatılmalı ya da Distributed tablolar DETACH/ATTACH
		// edilmeli. Aynı durum Admin › ClickHouse › spool panelinde de görünür.
		log.Printf("[chstore] UYARI: Distributed spool batch modu KAPALI — motor ALTER MODIFY SETTING desteklemiyor (Code 36/48; tablo ayarı yalnız CREATE'te), ALTER denenmedi. Kalıcı çare CH tarafında: users.xml default profile'a distributed_background_insert_batch=1 ve distributed_background_insert_split_batch_on_failure=1, ardından CH yeniden başlat (ya da Distributed tabloları DETACH/ATTACH — ayar attach anında okunur). Etkisi: spool dosyaları tek tek gönderilir; derin spool'da drenaj sürünür (2026-07-31 olayı)")
		return
	}
}

// BatchingState — v0.10.888: Admin › ClickHouse › spool paneli için batch
// modunun GERÇEK durumu (boot logu kaybolur; panel kalır). Profil değeri
// system.settings'ten (bağlı kullanıcının etkin değeri — göndericinin
// default profile'ından farklı olabilir, o yüzden "büyük ihtimalle" değil,
// okunan değer aynen yazılır), tablo başına engine_full'daki SETTINGS.
type BatchingState struct {
	ProfileValue      int    `json:"profileValue"` // -1 = okunamadı
	ProfileError      string `json:"profileError,omitempty"`
	TablesTotal       int    `json:"tablesTotal"`
	TablesWithSetting int    `json:"tablesWithSetting"`
	Effective         bool   `json:"effective"`
	Hint              string `json:"hint"`
}

// batchingVerdict — SAF: etkin mi + operatör cümlesi.
func batchingVerdict(profile, withSetting, total int) (bool, string) {
	switch {
	case total == 0:
		return true, "Distributed tablo yok (tek düğüm) — spool kavramı yok"
	case withSetting == total:
		return true, "her Distributed tabloda background_insert_batch tablo ayarı var"
	case profile >= 1:
		return true, "profil düzeyi distributed_background_insert_batch=1 — tablo ayarı gerekmez"
	case profile < 0:
		return false, "profil değeri okunamadı; tablolarda ayar yok — batch modu doğrulanamıyor. users.xml default profile: distributed_background_insert_batch=1 + split_batch_on_failure=1, sonra CH yeniden başlat (ya da DETACH/ATTACH)"
	default:
		return false, "KAPALI: spool dosyaları tek tek gönderilir (derin spool'da drenaj sürünür). users.xml default profile: distributed_background_insert_batch=1 + distributed_background_insert_split_batch_on_failure=1, sonra CH yeniden başlat (ya da Distributed tabloları DETACH/ATTACH — ayar attach anında okunur); motor ALTER MODIFY SETTING kabul etmez"
	}
}

// DistributedBatchingState — spool paneli için; hiçbir dal hata döndürmez,
// okunamayan parça cümleye yazılır.
func (s *Store) DistributedBatchingState(ctx context.Context) BatchingState {
	st := BatchingState{ProfileValue: -1}
	var effective uint8
	if err := s.conn.QueryRow(ctx, effectiveBatchingSQL).Scan(&effective); err != nil {
		st.ProfileError = err.Error()
	} else {
		st.ProfileValue = int(effective)
	}
	rows, err := s.conn.Query(ctx, `SELECT engine_full FROM system.tables
		WHERE database = currentDatabase() AND engine = 'Distributed'
		SETTINGS max_execution_time = 5`)
	if err != nil {
		st.Hint = "Distributed tablo listesi okunamadı: " + err.Error()
		return st
	}
	defer rows.Close()
	for rows.Next() {
		var ef string
		if err := rows.Scan(&ef); err != nil {
			break
		}
		st.TablesTotal++
		if hasDistributedBatching(ef) {
			st.TablesWithSetting++
		}
	}
	if err := rows.Err(); err != nil {
		st.Hint = "Distributed tablo listesi yarıda kesildi: " + err.Error()
		return st
	}
	st.Effective, st.Hint = batchingVerdict(st.ProfileValue, st.TablesWithSetting, st.TablesTotal)
	return st
}
