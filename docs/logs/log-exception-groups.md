# Loglardan exception grupları — kısa spec (2026-12-20, operatör onaylı)

## Ne
Coremetry exception gruplarını yalnız span'lerden kuruyordu. Bazı Java
uygulamaları exception'ı LOGA yazar: üst düzey metin alanı `throwable`
(sınıf + mesaj + stack, çoğu 256 karakterden uzun → kullanılabilir `.keyword`
yok), isteğe bağlı `error_code` (takım kod aileleri, çoğu iş akışı), seviye
alanı yok. Ölçüm (prod, 1 sa, ES|QL `LEFT(throwable, 90)` gruplaması) 3,2 sn;
kural: `error_code` YOK ≈ teknik exception, VAR ≈ iş/akış hatası.

Bu dilim log kaynaklı exception gruplarını sınırlı bir okuma olarak ekler:
logstore yeteneği → API ucu → CoSRE metni. Ekran paneli SONRAKİ tur
(ekran görüntüsü ister).

## Sözleşme
- **logstore** `LogExceptionGrouper.LogExceptionGroups(ctx, q)` (isteğe bağlı
  yetenek; Switchable iletmez, çağıran `logstore.Unwrap` ile sorar).
  - Kapsam ZORUNLU: servis, servis kümesi ya da takım değerleri. Kapsamsız
    filo taraması yok (`ErrLogExceptionsScope`).
  - Pencere varsayılan 15 dk, tavan 1 sa; istek zaman aşımı ≤ 10 sn; ≤ 50 grup.
  - **ES**: ES|QL (`POST /_query?format=json`), mevcut istemci / kimlik.
    Kapsam (zaman, servis, takım, env) mevcut log okumalarının AYNI Query DSL
    yan tümcesiyle `filter` parametresinde; işaret alanı listesi
    `errorMarkerFields` (varsayılan `throwable`). Sürüm bağlantıda okunur:
    < 8.11 `ErrLogExceptionsUnsupported`; 8.11 baş-80 gruplaması (sınıf / maske
    Go'da); ≥ 8.12 `LEFT` + `REPLACE` ile ES|QL'de sınıf + maskeli mesaj;
    ≥ 8.14 servis listesi (`VALUES`); ≥ 8.16 örnek satır (`MAX`). Haritada
    olmayan isteğe bağlı sütun (`error_code`, servis alanı, ek işaret)
    "Unknown column" reddiyle düşürülüp tek kez yeniden denenir.
    Takım istenip takım alanı ayarlı değilse istek GİTMEZ (yan tümcesiz sorgu
    filo taraması olurdu).
  - **CH**: `logs` tablosu `(service_name, severity_num, time)` sıralı; servis
    kapsamlı + zaman sınırlı + `LIMIT 50` + `max_execution_time` ile ucuz.
    İşaret: `exception.stacktrace` / `throwable` / `exception.type`+`message`
    öznitelikleri. Takım kapsamı CH'de rol değil → `unsupported`.
  - Son işlem Go'da (iki backend ortak, SAF): ilk satır, sınıf (ilk `:` ya da
    boşluk öncesi), mesaj maskesi (uuid / hex / sayı), aynı (sınıf, mesaj)
    birleşimi, `kind`: `coded == 0` ya da `coded/count < 0.2` → `technical`,
    aksi `coded`.
- **API** `GET /api/logs/exception-groups?service=|team=&env=&range=` (ya da
  `from`/`to` ns). Rol kapısı yok (viewer görür, salt okunur). `serveCached`
  60 sn; anahtar tüm girdileri (backend yapılandırma özeti, servis, takım +
  çözülen değerler, env, pencere) özetler. Cevap: `groups[{class, message,
  count, coded, kind, services[], firstSeen, lastSeen, sample}]`, `total`,
  `window`, `backend`, `partial`, `timeout`, `unsupported`.
- **CoSRE** (yalnız sonuç metni; araç açıklaması / şeması DEĞİŞMEZ):
  `top_errors breakdown=exceptions` (servis) ve takım exception demeti span
  gruplarından SONRA "Loglardaki exception grupları (log kaynaklı)" bölümü:
  ≤ 5 grup, teknik önce. Desteklenmiyor / zaman aşımı → tek satır, "yok"
  denmez. Servis sağlık log bölümü ilk 3 teknik grubu kısaca anar (turda tek
  sınırlı çağrı, 60 sn önbellek, log okumalarıyla paralel).

## Dosyalar
- `internal/logstore/log_exception_groups.go` — tipler, hatalar, SAF son işlem
- `internal/logstore/log_exception_groups_es.go` — ES|QL kurucu + ES uygulaması
- `internal/logstore/log_exception_groups_ch.go` — CH SQL kurucu + uygulama
- `internal/api/log_exception_groups.go` — uç, anahtar, ortak okuyucu
- `internal/api/copilot_log_exceptions.go` — CoSRE bölümü
