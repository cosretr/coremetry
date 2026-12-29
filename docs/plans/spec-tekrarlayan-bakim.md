# Spec: tekrarlayan bakım penceresi

Tarih 2026-12-29 · Taban `845b0c76b` (v1.0.13 dalı) · Durum: **ONAY BEKLİYOR**. Yalnız belge, kod değişmedi, hiçbir şey çalıştırılmadı.
Plan: `docs/plans/dynatrace-eksikleri.md` §3.7.

## 1. Özet

Bugün pencere tek başlangıç ve tek bitiştir (`internal/chstore/maintenance.go:28-38`); her gece yapılan iş için her gün yeniden
yazılır. İstenen: günlük, haftalık, aylık kural; saat dilimi; sonraki üç açılışın önizlemesi. Eski pencereler aynen çalışır.
**Öneri:** `maintenance_windows` tablosuna tek kolon (`recurrence`, JSON metin). Şema değişikliğidir, onaysız yazılmaz.

## 2. Bugünkü davranış ve bütün okuyucular

Pencere yalnız **dış bildirimi** susturur. Problem açılır, kapanır, arayüze canlı düşer (`internal/notify/notify.go:507-524`).

| Yer | Ne yapar | Bu işte |
|---|---|---|
| `notify.go:295-308` `maintenanceSilenced` | listeyi 30 sn saklar, eşleşmeye bakar | değişmez; süzgecin içi değişir |
| `notify.go:521` `SendProblemAlert` | ekip maili ve kanallar durur. Kurallar, anomali, olay kaydı (`incident_alert.go:30`), hata grubu ve çözüldü bildirimi buradan geçer | değişmez |
| `sre_followup.go:128` | CoSRE takip mesajı durur | değişmez |
| `maintenance.go:135` `IsMaintenanceActive` | tek çağıranı `notify.go:307` | tekrar hesabı burada |
| `maintenance.go:44` `ListMaintenanceWindows` | çağıranlar: `notify.go:299`, `api.go:5249`, `maintenance.go:112` | koşul genişler |
| `internal/api/api.go:1228-1230`, `:5247-5313` | listele, oluştur, sil; admin; denetim kaydı var, düzenleme yok | kendi dosyasına taşınır (`api.go` büyüyemez) |
| `frontend/src/pages/settings/MaintenanceTab.tsx:22`, `:39`, `:174`; `lib/api.ts:4468-4481`, `:4961` | durum rozeti, tablo, form, tip | güncellenir |
| `internal/api/config_iox.go:46` | dışa / içe aktarma, kolonları kendisi bulur | kod değişmez, test eklenir |
| `internal/chstore/purge.go:136`, `state_replication_test.go:38` | tablo silinmez, ortak durum tablosudur | değişmez |

**Pencereye bakmayan yollar (bugün de böyle):** P1 hata grubunun ekip maili (`exception_notifier.go:586`, doğrudan `sendOne`), runbook
bitti bildirimi (`notify.go:1114`), Problem atama maili (`problem_assign_notify.go:71`), P3 özeti (`digest.go:154`). Bu spec bunları
değiştirmez; karar 5.

**Koddan görülen üç kusur (test edilmedi):**
1. Silme, kaydı son 30 günde *oluşturulanlar* arasında arar (`maintenance.go:49`, `:112`). Daha eski bir pencere bulunamaz, yine de
   204 döner ve denetime "silindi" yazılır (`api.go:5307-5312`). Tekrarlayan pencere uzun yaşar, bu yüzden **önce bu düzeltilir**.
2. Silme `created_at` alanını taşımaz (`maintenance.go:85`), tarih bugüne döner.
3. Pencere içinde açılıp pencere bitince hâlâ açık olan Problem için bildirim gitmez: kural açılışta bir kez gönderir
   (`evaluator.go:957-1014`), sonrası ancak şiddet yükselirse (`:1278-1325`). Her gece susan bir pencerede etkisi büyür; karar 4.

## 3. Kural

```json
{"freq":"weekly","days":[1,3],"from":"23:00","to":"02:00","tz":"Europe/Istanbul","since":"2027-01-04","until":"2027-06-30"}
```

| Alan | Anlam |
|---|---|
| `freq` | `daily`, `weekly` (`days`: 1 Pazartesi … 7 Pazar, en az bir) ya da `monthly` (`day`: 1-31 ya da `"last"`) |
| `from`, `to` | duvar saati, dakika hassasiyeti |
| `tz` | IANA adı. "Local" ve bilinmeyen ad reddedilir (`ValidateCalendarTimezone`, `anomaly_calendar.go:94`). Dilim verisi binary'de gömülü (`main.go:21`) |
| `since`, `until` | ilk ve son gün, `tz` takviminde; `until` boşsa süresiz |

Servis, şiddet ve neden alanları bugünküdür. Bilinmeyen alan ya da bozuk değer 400 döner, sessizce düzeltilmez.

**Sınır kuralları:**
- **Gece yarısı:** `to` ≤ `from` ise bitiş ertesi gündür. Pencere başladığı güne aittir: "Pazartesi 23:00-02:00" Salı 02:00'de biter.
  `from` = `to` tam 24 saattir ve form bunu yazar. Tek açılış 24 saati aşamaz; hafta sonu iki gün seçilerek kurulur.
- **Ayın 29, 30, 31'i:** o gün yoksa ayın **son günü** (31 → 28 Şubat, artık yılda 29). Önizleme gerçek tarihi gösterir. Karar 2.
- **Yaz saatine geçiş (atlanan saat):** var olmayan başlangıç ya da bitiş, atlamadan sonraki ilk ana kayar. İkisi de boşluktaysa o gün
  açılış yoktur ve önizleme bunu göstermez.
- **Kış saatine geçiş (iki kez yaşanan saat):** başlangıç ilk, bitiş ikinci geçiştir; pencere o gece bir saat uzar.
- Go'nun `time.Date`'i atlanan saatte hangi yöne kayacağını garanti etmez; kural açıkça yazılır ve sınanır.
- Türkiye saati bugün sabittir (UTC+3); geçiş testleri `Europe/Berlin` ile yapılır.
- Çakışan pencereler: biri eşleşirse susturur (bugünkü gibi).

**Hesap:** saf fonksiyonlar `Occurrences(rule, after, n)` ve `ActiveAt(rule, t)`. `ActiveAt` yalnız t'nin yerel gününe ve önceki iki
güne bakar, geçmişi taramaz. Satır oluşturan arka plan işi yoktur: iş durursa pencere açılmaz ve gece herkes uyanırdı.

## 4. Saklama seçenekleri

| | A. Yeni kolon (öneri) | B. Var olan alan | C. Ayar blobu |
|---|---|---|---|
| Nasıl | `recurrence String DEFAULT ''` | kural `reason` ya da `service` içine gömülür | `system_settings` içinde `maintenance.recurring` |
| Şema | bir `ADD COLUMN`, onay ister | yok | yok |
| Artı | tek liste, tek kimlik, tek silme; yedekleme kendiliğinden | hızlı | şemasız, geri alması kolay |
| Eksi | kolon gelmeden okuma kırılmamalı | arayüzde bozuk metin; eski sürüm yanlış yorumlar; aranamaz | iki kaynak, iki silme yolu; aynı anda iki admin birbirini ezer |

**Öneri A.** Aynı kavram için ikinci saklama yeri açılmaz. Şema onaylanmazsa C yapılır; B yapılmaz.

**A'nın güvenli hali:**
- Satırın `start_at` / `end_at` alanları **ilk açılışı** taşır, bütün dönemi değil. Böylece kolonu bilmeyen eski sürüm yalnız ilk
  açılışı susturur; aylarca sessiz kalmaz.
- Kolon var mı diye açılışta bakılır (var olan örnek: `store.go:5516`). Yoksa bugünkü sorgu çalışır ve tekrarlayan pencere kaydı "tablo
  hazır değil" diye reddedilir. Aksi halde okuma hatası, yeni açılan pod'da bütün pencereleri etkisiz bırakırdı (`notify.go:299-304`).
- Tablo replikalı durum tablosudur, Distributed sarmalayıcısı yoktur (`state_replication_test.go:1-15`). Dış yönetilen prod
  kümesinde `ALTER`'ı kimin koşacağı doğrulanmadı.
- Liste koşulu `end_at >= now() OR recurrence != ''` olur; `until`'i geçmiş kurallar Go'da elenir. `LIMIT 500` kalır, tekrarlayanlar önce sıralanır.
- Okunamayan kural **susturmaz**, loglanır ve listede "kural okunamadı" görünür: kaçan alarm fazladan bildirimden kötüdür.

## 5. API ve ekran

- `internal/api/maintenance.go`: üç uç `api.go`'dan taşınır. `POST` isteğe bağlı `recurrence` alır; alan yoksa bugünkü davranış aynıdır.
- `POST /api/maintenance-windows/preview`: yalnız hesap, yazmaz; sonraki üç açılışı döner. Hesap tek yerde, sunucudadır; ekran kendi hesaplamaz.
- Liste yanıtına `nextStart`, `nextEnd`, `active` eklenir; durum rozeti bunları okur (bugün istemci `startAt` / `endAt`'ten çıkarır).
- Denetim kaydı kuralı da taşır; bugün yalnız servis ve şiddet yazılıyor (`api.go:5301`).
- **Form:** "Tekrar: yok, her gün, haftanın günleri, ayın günü". Varsayılan "yok" ve form bugünkü gibi. Seçilince gün, saat, saat dilimi
  (tarayıcınınki dolu gelir), bitiş günü ve altında "Sonraki üç açılış". Saat pencerenin diliminde yazılır, tarayıcı farklıysa yereli yanında.
- **Tablo:** "Tekrar" sütunu eklenir ("Her Pazar 02:00-04:00"); var olan sütunların hepsi kalır.
- Silme onayı tekrarlayan pencerede "bütün gelecek açılışlar kalkar" der. Yönetim ekranı çevrilmez (`.claude/rules/frontend.md`).

## 6. Geri alma

- Kod geri alınırsa kolon durur ve zararsızdır; kolon silinmez. Eski sürüm tekrarlayan pencereyi yalnız ilk açılışında uygular,
  sonrasında **susturmaz**: bildirimler geri gelir, kaybolmaz.
- Karışık sürümlü geçişte eski pod da böyle davranır; gece penceresinde geçiş yapılırsa birkaç bildirim kaçabilir.
- Eski yedek yeni sürüme alınırsa eksik kolon boş dolar (`config_iox.go:641-646`), pencere tek seferlik kalır.

## 7. Dilimler

| Dilim | İş | Şema | Kabul |
|---|---|---|---|
| 0 | Silme kaydı kimlikle bulsun, bulamazsa 404; `created_at` korunsun; uçlar `api.go`'dan taşınsın | yok | 40 gün önce oluşturulmuş pencere gerçekten kapanır |
| 1 | Kural ve hesap, saf kod; henüz çağıran yok | yok | §8 tablosu geçer |
| 2 | Kolon, okuma, yazma, önizleme ucu, susturma | **onay** | tekrarlayan pencere açılışta susturur, arada susturmaz; eski satırların sonucu aynı |
| 3 | Form, önizleme, tablo | yok | ekran görüntüsü; tek seferlik akış aynı |

## 8. Testler

`IsMaintenanceActive` için bugün hiç test yok (arama 0 eşleşme). Önce bugünkü davranış sabitlenir: sınır anları dahil, önek, şiddet, kapalı satır.

| Durum | Beklenen |
|---|---|
| Haftalık Pzt 23:00-02:00 | Salı 01:59 susar, 02:01 susmaz; Pazartesi 01:00 susmaz |
| Aylık 31, Şubat 2027 ve Şubat 2028 | 28 Şubat; 29 Şubat |
| Berlin 28 Mart 2027, 02:15-04:00 ve 02:15-02:45 | 03:00-04:00; açılış yok |
| Berlin 31 Ekim 2027, 02:00-02:30 | ilk 02:00'den ikinci 02:30'a, 1,5 saat |
| İstanbul 02:00, sunucu UTC | 23:00 UTC'de başlar |
| 24 saatlik pencere, geçiş günü | `ActiveAt` ile `Occurrences` aynı cevabı verir |
| `since` öncesi, `until` günü başlayıp ertesi gün biten | susmaz; sonuna kadar susar |
| Rastgele 1.000 kural × an | `ActiveAt(t)` ⇔ t, listelenen bir açılışın içinde |
| Bozuk kural, kolon yok, eski yedek | susturmaz ve loglanır; eski sorgu; tek seferlik |

## 9. Operatör kararları

1. **`maintenance_windows` tablosuna `recurrence` kolonu eklensin mi?** Öneri: evet. Hayırsa ayar blobu (C).
2. **Ayın 31'i kısa aylarda ne olsun?** Öneri: ayın son günü. Öbür yol o ayı atlamaktır.
3. **"Ayın ikinci Salısı" da olsun mu?** Windows yama günleri için işe yarar. Öneri: ilk sürümde hayır; istenirse kurala bir alan eklenir.
4. **Pencere bitince hâlâ açık Problem için bildirim gitsin mi?** Bugün gitmiyor. Öneri: evet, ama ayrı dilim ve önce gölgede sayılsın;
   canlı bildirim davranışı değişir, bu spec onu değiştirmez.
5. **Pencereye bakmayan P1 hata maili de sussun mu?** Öneri: evet, ayrı onayla; bugünkü davranış istemeden kalmış görünüyor.
6. **Süresiz kurala izin verilsin mi?** Öneri: evet, ama form bitiş günü boşken "süresiz" diye açıkça yazar.
7. **Dilim 0 tekrardan bağımsız hemen yapılsın mı?** Öneri: evet; bugünkü silme kusurunu düzeltir, şema istemez.
