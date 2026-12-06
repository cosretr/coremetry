# Spec — Trace takibi döngü-önce yoluna

Tarih: 2026-12-06 · Durum: **onaylandı (2026-12-06: üç karar "önerin"), dilim 1–3 uygulandı (v0.10.2600)** · Kapsam: `internal/api` sohbet yönlendirmesi

## 1. Neden

Operatör (2026-12-06): "modelin trace bağlamını görmesi ve araçları kendisinin seçmesi mantıklı; daha iyi sonuç alırız."

Prod AI paketi (2026-12-06, son 48 saat): döngü-önce yolu herkese açık (`loopFirst=all`, v0.10.2497), ama **trace takibi**
bilerek dışarıda. Trace açıkken sorulan 15 devam sorusu klasik yoldan cevaplandı: 10'u eski serbest döngü, 5'i guided rota.
Yanlış cevapların kaynağı guided olanlar:

| Soru (trace açıkken) | Cevaplayan | Cevap | Doğrusu |
|---|---|---|---|
| "bu bir timeout hatası mı, yoksa `<Sınıf>.java:57` satırından mı" | guided `service_health` | "Sağlıklı, timeout yok" (servisin son 3 saati) | Trace'in hata span'i ve stack'i |
| "hangi poda erişimde sorun yaşanıyor?" | guided `pod_health` | "Bu servisin metrik yayınlayan pod'u yok" | Trace'teki timeout'a düşen alt çağrının hedefi |
| "nereye erişimde sorun yaşayıp timeout oluyor?" | guided `problems` | Servisin açık problemleri | Trace'in dış bekleme / hata zinciri |

Guided rotalar sözcüğe bakar ("pod", "timeout", "sağlık") ve trace'i görmez. Model trace bağlamını görürse doğru aracı
kendisi seçer (`explain_trace`, `search_logs trace_id=…`, `dependencies`).

## 2. Bugünkü akış (v0.10.2599)

- Tetik: `drawerTraceFollowUp` — özne trace/span (32-hex trace, span öznesinde 16-hex) **ve** önceki açıklama bağlamı dolu
  (`req.Context.Explain`), ya da sayfa AYNI trace'i kanıtlıyor.
- Döngü-önce kapısı: `codeTurnPanelContext(req)` (açıklama ya da özne dolu) turu **bloklar** (`copilot_chat.go` ~525).
- Sıra: guided (yapıştırılan kimlik / somut özne) → guided oturmazsa **eski serbest döngü**: tam yerli katalog
  (rol süzgeci), sistem mesajına AKTİF BAĞLAM (trace, span, servis, ortam, cluster/namespace, pencere) +
  `copilot.TraceFollowUpAddendum()` + önceki açıklama VERİ bloğu olarak. Cevaba iki deterministik ek: sayı denetimi
  (`numeric_claims.go`) ve sıfır araçta önceki açıklamayı adlandıran künye.
- Diğer özneler (exception, problem …) çekmece yolunda kalır; exception öznesi `read_source_code` için tek araçlı döngüye
  geçebilir (`chat_exception_followup.go`). Bu spec onlara **dokunmaz**.

## 3. Öneri

Trace takibi turu döngü-önce turu olur:

1. **Guided atlanır** (yanlış cevapların kaynağı). Yapıştırılan yeni bir trace / istek kimliği bugünkü gibi
   `runLoopFirstPastedID` ile doğrudan `explain_trace`'e gider.
2. **Katalog:** döngü-önce kataloğunun 12 aracı (`loopFirstOrder`).
3. **Bağlam aynen taşınır:** AKTİF BAĞLAM bloğu, `TraceFollowUpAddendum` ve önceki açıklama VERİ bloğu döngü-önce
   istemine eklenir (bugün eski döngüde olduğu gibi). Sunucu kapsamı (servis, ortam, pencere, trace kimliği)
   `applyScreenContext` ile araç argümanına iner; model trace kimliğini yazmasa da `explain_trace` ve
   `search_logs trace_id` doğru trace'e bakar.
4. **Deterministik ekler korunur:** sayı denetimi ve sıfır araç künyesi döngü-önce turunda da koşar.
5. **Kod soruları:** kod turu (`ct.On`) ve yapışkan kod konuşması bugünkü gibi önce gelir. Bugünkü takibin
   `read_source_code` / `search_code` aracı (`sourceCodeToolsFor`) döngü-önce trace takibinde de sunulur; istemde kaynak
   kod kuralı (`chatSourceCodePromptTR`) aynen.
6. **Skill kipi (server, prod varsayılanı):** trace takibi turunda `traces` ve `logs` skill'leri sorunun sinyalinden önce
   seçilir (`skillSelectIn.TraceFollowUp`); `explain_trace` ve `search_logs` her zaman sunulur. Çevrimdışı ölçüm 0/3 → 3/3.
7. **Ayar:** `cosre_conversation.loopFirstTraceFollowUp` = off | on. Kapalıyken akış bayt bayt bugünkü.

## 4. İşlev dökümü (kayıp yok)

Son 30 günde trace takibinde çağrılan araçlar ve döngü-önce karşılığı:

| Bugünkü araç | Ne verir | Döngü-önce karşılığı | Not |
|---|---|---|---|
| `get_trace` | Trace span'leri | `explain_trace` | Kritik yol, dış bekleme, hata span'leri (≤5); ham span listesi yok |
| `get_logs_for_trace` | Trace'in logları | `search_logs trace_id=…` | Aynı okuma (trace kimliğiyle, servis süzgeci yok) |
| `search_logs` / `query_logs` | Log arama | `search_logs` | pod / order / match / exclude 2583'ten beri |
| `list_exception_groups` | Exception grupları | `top_errors breakdown=exceptions` | |
| `get_operation_health` | Operasyon RED | `top_errors breakdown=operations`, `service_health` | |
| `trace_stats` | Pencere trace istatistiği | `find_traces` | Prod'da zaman aşımı veren araç (p95 20 sn) |
| `get_correlated_changes` | Deploy / değişiklik | `compare_windows baseline=deploy`, `problems view=window_events` | |
| `get_log_histogram`, `get_log_anomalies` | Log hacmi / anomali | `search_logs` (histogram döner), `problems` | Ayrı anomali aracı yok |
| `read_source_code`, `search_code` | Kaynak kod | Aynı araçlar (takipte sunulur) | Madde 3.5 |
| `build_link` | Sayfa bağlantısı | Araç sonuçlarının `page_url` alanı | |
| guided `trace_drill` | En yavaş trace kırılımı | `explain_trace` | Trace zaten seçili; drill bir trace seçmek içindi |

Karşılığı olmayan işlev yok.

## 5. Kararlar (operatöre)

1. **Varsayılan:** `on` mu (önerim: on — döngü-önce her yerde varsayılan, eval aynı yolu ölçer), yoksa `off` başlayıp
   prod'da tek kullanıcıyla mı?
2. **Guided'ı tamamen atlamak:** önerim evet; guided'ın trace takibinde doğru cevapladığı bir soru türü görmedim
   (5/5 yanlış ya da alakasız). Alternatif: yalnız sağlık / pod / problem rotalarını atla.
3. **Eval:** §1 tablosundaki üç soruyu (adlar fikstür) çok turlu ChatConversation vakası olarak ekleyeyim mi?
   Önerim evet; beklenti: `explain_trace` ya da `search_logs trace_id` çağrılır, `service_health` / pod sağlığı çağrılmaz.

## 6. Dilimler

1. **Yönlendirme + ayar:** `loopFirstTraceFollowUp`, trace takibi bloğunun kalkması (yalnız trace/span öznesi), guided
   atlanması. Test: karar tablosu (özne, ayar, kod turu), kapalıyken bayt aynılık.
2. **Bağlam taşıma:** AKTİF BAĞLAM + addendum + önceki açıklama döngü-önce istemine; sayı denetimi ve künye. Test:
   istem içeriği, trace kimliğinin araç argümanına inmesi.
3. **Eval:** §5 karar 3.
4. **Doğrulama:** yerel yığında §1'in üç sorusu (ekran görüntüsü), sonra prod eval + bir sonraki AI paketi.
