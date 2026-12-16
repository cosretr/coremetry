# CoSRE araç dizisi örnekleri (trajectory few-shot) — spec

Tarih 2026-12-16. Kaynak: `~/research_notes/coremetry-tech-scan-2026-12/brainstorm.md` C1 (operatör seçimi).
Taban `origin/main` @ `76793d510` (`v0.10.2637-32`). Kod değişmedi; onay bekler.
Kısaltma: `api/` = `internal/api/`, `cl/` = `internal/cosrelearn/`, `ch/` = `internal/chstore/`.

## What
Serbest döngü-önce turunda, kullanıcının sorusuna benzeyen 1–2 **objektif olarak başarılı** geçmiş turun
**araç sırası** (araç adı + argüman şekli, veri değil) istemin değişken kısmına "işe yarayan sıra" örneği
olarak eklenir. Amaç: küçük yerel model (Qwen3.8 Flash, gemma4) doğru araca ilk turda gitsin, tekrar
ve gereksiz `load_skill` turu azalsın. Seçim model çağrısı yapmaz; 👍/👎 hiçbir yerde okunmaz.

## Sorun ve kanıt
- İstemdeki örnekler **statik ve aracı göstermiyor**: döngü-önce istemi = kural gövdesi + 4 sabit diyalog
  (`api/chat_loop_first.go:152-154`). Diyalogda modele giden tek alan `Text` ("K:/C:" satırları); araç
  olguları (`olgular:`) yalnız inceleme içindir (`internal/copilot/styledialogs/styledialogs.go:52-58`,
  `dialogs.txt:113-149`). Model hangi aracı hangi sırayla çağıracağını hiçbir örnekte görmez.
- Yanlış/eksik araç seçimi ölçülmüş: 30 günlük prod kaydında 149 döngü-önce turun 80'inde `load_skill`
  çağrıldı, 85 yüklemenin 46'sında ardından gelen araç zaten temel tablodaydı (`internal/mcptools/skill_mode.go:16-21`).
- Benzer vaka yalnız Problem sohbetinde ve olgu olarak var (`api/chat_problem_record.go:129`); araç dizisi değil.

## "Başarılı örnek" tanımı (yalnız mevcut objektif sinyaller)
Aday = son 30 günün `cosre_interactions` satırı, yüzey `turn:loop/loop_first` (`api/chat_exchange.go:612`,
`aisurface.TurnLabel`), ve HEPSİ:
1. `cl.DetectFailedTurns` gerekçesi **yok** (`cl/failed_turns.go:314`): hata/boş/zaman aşımı/araç hatası/
   yalnız-netleştirme (`:244-277`), `reask`, `complaint_followup`, `verify_mismatch` (`:339`), loop_stop
   gerekçeleri `round_cap/truncated/empty/deadline` (`cl/loop_stop.go:377`). Satır `ComplaintWindow`
   (10 dk, `:86`) dolmadan değerlendirilmez.
2. `no_evidence = 0`, `answer_chars > 0`, ≥ 1 araç ve tüm `tool_ok = 1` (`ch/store.go:3283-3320`).
3. loop_stop künyesinde `arg_bad = 0` (`cl/loop_stop.go` `ParseLoopStopDetail`).
4. Hakem satırı varsa `verdict = grounded` (`ch/store.go:3564`, `cl/grounding.go:107-127`); `ungrounded`
   ya da `judge_error` olan düşer. Hakem günde 40 tur örnekler (`cl/grounding.go:26`) → bkz. Soru 2.
5. Kaynak tur kabul edilmiş bir aday vakaya (`saved_views page='cosre_evalset_candidate'`,
   `ch/saved_view.go:76`) ya da gömülü değerlendirme setine dönmemiş (eval sızıntısı yok).
Oylar (`ai_feedback`, `SigThumbs*`) builder'a girmez; `cl/votes_weak_test.go:1-10` sözleşmesi builder
paketine de uygulanır (import/okuma yasağı testi).

## Depolama
- Yeni tablo **yok**. Havuz `saved_views(page='cosre_tool_example')` sistem sayfası: emsal aday vakalar
  (`api/ai_evalset_candidates.go:7`; RMT(version), `ORDER BY id`, `ch/store.go:2865`). Genel `/api/views`
  ucu yazamaz. `query_string` = sürümlü JSON, satır ≤ 1 KiB, havuz tavanı 500 satır.
- Satır: `id` (kaynak exchange_id hash), `team` (kayıt anındaki `users.team`), `question_tpl`, `tokens`,
  `answer_class`, `skills`, `steps[{tool, args}]` (≤ 6), `model`, `catalog_ver`, `built_at`, `hidden`.
- **Şablonlama** (veri değil şekil): araç argümanlarında geçen değerler (servis, pod, namespace, trace/span
  kimliği, sayı, zaman) soruda ve argümanda `<servis>`, `<pod>`, `<trace_id>`, `<sayı>` yer tutucusuna
  çevrilir; `range_s` gibi kapalı değerler kalır. Araç çıktısı ve cevap metni **saklanmaz**.
- Ayar `system_settings` `cosre_conversation` blobunda yeni alan `toolExamples`: `off | shadow | on`,
  **varsayılan `off`** (alan yok = off). Mevcut `LoadPersisted/SavePersisted` sahibi
  (`ch/cosre_conversation_settings.go:92,328`); PUT bütün blobu taşır, audit `settings.cosre_conversation.update`.

## Getirim (ucuz, model çağrısı yok)
- Gece işi (`cl/job.go`, lider kilidi) havuzu kurar; her pod havuzu 10 dk'da bir belleğe okur. Tur yolunda
  CH sorgusu, embedding ya da LLM çağrısı yok.
- Süzgeç sırası: (a) **kapsam**: `team == kullanıcının takımı` (`api/chat_user_scope.go:149`); takımsız
  kullanıcı → örnek yok (filo araması yok kuralı). (b) her adımın aracı bu turda **sunulan** katalogda ve
  argüman anahtarları güncel şemada (bayat örnek düşer). (c) `hidden = 0`.
- Benzerlik: `cl.QuestionTokens` + Jaccard (`cl/failed_turns.go:164-186`, yeniden-sorma tespitinin aynı
  saf işlevleri), şablonlanmış iki soru üzerinde; aynı cevap sınıfı (`api/chat_answer_class.go:130`) ve
  aynı skill kümesi (`api/chat_skill_select.go`) +0,1. Eşik 0,35 (gölgede ayarlanır), en çok 2 örnek,
  aynı araç dizisi tekrarı tekilleşir. Embedding (`internal/rag/rag.go:161`) ayrı HTTP ucu ve isteğe
  bağlı → bu spec'te yok (Soru 5).

## İstem biçimi ve tavan
Değişken blok, statik önekten SONRA (önek önbelleği; `api/chat_loop_first.go:156-169`), konuşma durumu
satırından önce (`api/copilot_chat.go:1454`):
```
BENZER SORULARDA İŞE YARAYAN ARAÇ SIRASI (yol gösterir; değerleri bugün araçla oku):
Soru: <servis> son 1 saatte neden yavaş
1) resolve_entity(name=<servis>) 2) service_health(service=<servis>, range_s=3600) 3) find_traces(service=<servis>, sort=slowest)
```
Örnek ≤ 400 B, blok ≤ 900 B, ≤ 6 adım; test pinler. Statik istem tavanı (`LoopFirstPromptMaxBytes = 3072`,
`internal/copilot/prompts_loop_first.go:33`) değişmez. Metin modelden bağımsız, iki profile aynı gider.

## Ölçüm ve kabul eşiği
- **Gölge (`shadow`)**: getirim koşar, istem bayt aynı; loop_stop künyesine `ex=<n> exsim=<en iyi>
  exfirst=<örneğin ilk aracı>` yazılır (yeni sütun yok). 7 gün: kapsam (örnek bulunan döngü-önce tur oranı)
  ve modelin ilk aracının örnekle uyuşması.
- **A/B**: değerlendirme koşusuna `toolExamples` zorlaması (`evalConvTurn`, `SkillMode` emsali,
  `api/ai_evalset_conv_seam.go:76-78`); `conversationSet=loopfirst` (`api/ai_evalset_loopfirst.go`) ve
  başarısız tur replay'i (`api/cosre_failed_turn_replay.go`) off/on, iki profil ayrı, 3 tekrar.
- Metrikler: geçme oranı, `anyOfCalls` isabeti, tur başına araç çağrısı, tekrar çağrı oranı, `load_skill`
  turu, `firstEventMs` ve toplam süre. Token büyümesi tek başına ölçüt değil.
- **Kabul (her iki model ayrı ayrı)**: geçme oranı off kolundan ≥ +3 puan **ve** hiçbir modelde düşüş yok;
  araç çağrısı/tur artmıyor; p50 toplam süre ≤ +%10; replay geçen tur sayısı ≥ off. Gölgede kapsam
  < %20 ise `on` önerilmez (havuz çok seyrek).

## Riskler ve önlemler
- **Seyrek havuz** (~5 döngü-önce tur/gün): 30 gün penceresi; kapsam gölgede ölçülür, düşükse dur.
- **Bayat örnek** (araç adı/şema değişti): katalog + argüman şeması süzgeci her turda, `catalog_ver`, 30 gün.
- **Aşırı uyum / yanlış örneğe çapa**: eşik, en çok 2, "yol gösterir" ifadesi, A/B'de yanlış-araç oranı.
- **Kendini besleme**: örnekli turun kendisi havuza girer; künyede `ex>0` olanlar havuzun ≤ %50'si.
- **Kapsam sızıntısı**: takım süzgeci + şablonlama + çıktı/cevap saklanmaz; takımsız → yok. PII maskeleme
  yok (kural); admin havuzu görür ve satır gizler.
- **Eval kirlenmesi**: aday vaka kaynakları ve gömülü set soruları (Jaccard ≥ 0,8) havuzdan çıkar.

## Dosyalar (sırayla)
- `cl/tool_examples.go` (yeni) — SAF: uygunluk, şablonlama, satır kurma; gece işi kancası (`cl/job.go`).
- `ch/saved_view.go` (+) — `ToolExamplePage` sabiti, liste/yaz/gizle.
- `ch/cosre_conversation_settings.go` (+) — `ToolExamples` alanı, `ValidCosreToolExamples`.
- `api/chat_tool_examples.go` (yeni) — bellek havuzu, süzgeç, Jaccard sıralama, istem bloğu, künye.
- `api/copilot_chat.go` (+2) — bloğu `loopFirstPromptV2` değişken listesine ekle.
- `api/cosre_tool_examples.go` (yeni) — `GET /api/ai/tool-examples` admin, `POST …/{id}/hide` admin +
  audit `ai.tool_example.hide` (`registerRoutesExtra`).
- `api/ai_evalset_conv_seam.go` (+) — `ToolExamples` zorlaması; koşu isteği alanı.
- FE: Settings › CoSRE tek satır (off/shadow/on); Değerlendirme sekmesinde salt-okur havuz listesi + gizle.

## Testler
Uygunluk tablosu (her gerekçe tek başına düşürür; oy satırı etkisiz); şablonlama (değer → yer tutucu,
çıktı yok); takım süzgeci ve takımsız = boş; katalog dışı araç/eski argüman anahtarı düşer; Jaccard sıralama
ve eşik; blok ≤ 900 B ve statik önek bayt aynı; `off`/`shadow` istek baytı aynı; builder `ai_feedback`
okumaz (votes_weak emsali); eval sızıntı süzgeci.

## Açık sorular (her biri önerili)
1. Havuza giriş otomatik mi, aday vakalar gibi admin "Kabul"lü mü? **Öneri:** otomatik + admin gizleme
   (şablonlama ve takım süzgeci var; kabul kuyruğu seyrek havuzu daha da daraltır).
2. Hakem kararı zorunlu mu? **Öneri:** hayır — `ungrounded`/`judge_error` düşer, hakemsiz tur 1–3 ile
   girer; gölgede hakemli ve hakemsiz örneklerin A/B katkısı ayrı raporlanır.
3. Takım süzgeci: aynı takım mı, yoksa şablonlanmış örnekler takımlar arası paylaşılabilir mi?
   **Öneri:** aynı takım (dilim 1–2); kapsam düşükse dilim 3'te soru tekrar sorulur.
4. Örnek sayısı: **Öneri** en çok 2 (brainstorm 1–2; 3 küçük modelde çapa riskini artırır).
5. Embedding benzerliği? **Öneri:** hayır; lexical kapsam < %20 çıkarsa ayrı karar.
6. Kabul eşiği (+3 puan, süre ≤ +%10, iki model ayrı) uygun mu? **Öneri:** evet.

## Dilim planı
1. **Havuz + gölge** (~yarım gün): builder, `saved_views` sayfası, ayar `off|shadow|on` (varsayılan off),
   bellek getirimi, künye alanları, admin liste/gizle. Operatör `shadow` açar, 7 gün kapsam ölçülür.
2. **İstem + A/B** (~yarım gün): `on` istem bloğu, eval zorlaması, loopfirst seti + replay off/on, iki
   profil, rapor. Kabul eşiği geçilirse operatöre `on` önerilir; prod varsayılanı operatör kararı.
3. (Koşullu) kapsam/karar düzeltmesi: takımlar arası paylaşım ya da eşik ayarı — yalnız 1–2 verisi
   gerektirirse.

## Risk / Tahmin
Orta: yanlış örnek modeli yanlış araca iter — gölge + A/B olmadan `on` yok. Tur yolunda CH/LLM çağrısı
yok; bellek Jaccard < 1 ms. Tahmin: dilim başına ~yarım gün.

Spec'i onaylıyor musun? Açık soru varsa o ilkönce.

## Onay (2026-12-16)
Operatör spec'i ve açık sorulardaki ÖNERİLERİN hepsini onayladı; dilim 1 başlıyor.

## Dilim 1 durumu (2026-12-16)
Havuz + gölge uygulandı: `cl/tool_examples.go` (saf kurucu + `RunToolExamplePool`), `ch/cosre_tool_examples.go`
(sayfa, kaynak / hakem okuması, toplu yazım), `api/chat_tool_examples.go` (bellek havuzu, getirim, künye,
gece kancası `AfterQualityDay`), `api/cosre_tool_examples.go` (admin liste / gizle), Settings › CoSRE satırı,
Değerlendirme sekmesinde havuz listesi. Spec'ten ayrılan noktalar:
- `on` dilim 2'ye kadar `shadow` ile aynı (istem bloğu, 900 B testi ve eval zorlaması dilim 2'de).
- Takım, turun zaten çözülen kullanıcı kapsamından (`userScope.Team`) okunur; kapsam ayarı kapalıysa ya da
  kalıp kapsamındaysa örnek yok (tur yolunda ek `users` okuması yok).
- Adımlarda `load_skill` / `read_stored_result` yok; ardışık özdeş çağrı tekilleşir; 6'dan uzun dizi havuza
  girmez (kırpılmaz). Aday vaka kaynaklarının hepsi (kabul edilmemiş olanlar da) dışlanır.
- Künye: getirim koştuysa `ex=N` (0 dahil — kapsamın paydası), N > 0 ise `exsim=<yüzde> exfirst=<araç>`;
  döngü sağlığı paneli bunları sayar. Gizleme ucu `{"hidden": false}` ile geri açar.
- Havuz yalnız ayar `off` değilken kurulur ve belleğe okunur.
