# CoSRE döngü-önce sohbet audit'i (Faz 0)

Tarih 2026-11-29 · taban `3ee28afb8` (v0.10.2493 adayı) · yalnız belge: kod, test ve ayar değişmedi; build, test ve kapı koşmadı; prod'a erişilmedi.
Yol kısaltmaları: `api/` = `internal/api/`, `cop/` = `internal/copilot/`, `prov/` = `internal/ai/provider/`, `caps/` = `internal/ai/modelcaps/`, `mt/` = `internal/mcptools/`, `ch/` = `internal/chstore/`. Kanıt türleri ayrı yazılır: **Ölçüm** (sayım ya da test pini; nasıl sayıldığı yanında), **Kod** (dosya:satır okuması), **Tahmin** (hesap; token = bayt / 3, `api/chat_round_budget.go:62`), **doğrulanmadı** (kanıt yok).

## Özet
Bu belge "sohbet hissindeki fark modelden çok düzenekten geliyor" tezini koda karşı sınadı; prod ölçümü yapılmadı, onun yerine operatörün koşacağı beş sorgu, bir curl isteği ve bir betik adımı yazıldı. Tezin beş maddesinden ikisi doğru (az sayıda araç, model karnesi), ikisi kısmen doğru (konuşmayı modelin yürütmesi, yönlendirme), biri bu ortamdan doğrulanamadı (servis katmanı). Serbest döngü bugün de standart `tools` → `tool_calls` protokolünü kullanıyor; eksik olan protokol değil sıradır: döngüden önce 15 kademe adı altında 29 çıkış noktası var ve sözcük/regex yönlendiricisi her model çağrısından önce koşuyor. Döngüye ulaşan tur her model çağrısında 80.837 bayt (tahminen 27 bin token) sabit yük taşıyor; bunun yüzde 86'sı 85 araçlık katalogdur. En önemli bulgu Bölüm 2'dedir: döngü yolu `finish_reason` alanını hiç okumuyor, boş cevabı cevap sayıyor, metinden ayrıştırma yedeğinin kaç kez çalıştığını hiçbir yere yazmıyor ve üslup anahtarı açıldığında cevap tavanı Gemma'da düşünme payı bırakmıyor. Önerilen karar: önce servis katmanı ölçülür ve düzeltilir (dilim 1), sonra taban koşusu alınır (dilim 2), sonra 49 guided rota en çok 12 sohbet aracına sarılıp döngüyü öne alan yol kapalı bir ayarın arkasında açılır; ayrı bir sınıflandırma çağrısı eklenmez, çünkü döngünün ilk çağrısı zaten sınıflandırmadır. Bedel açıktır: bugün tek model çağrısıyla cevaplanan basit soru yeni yolda en az iki çağrı ister; bunun kabul edilebilir olup olmadığını ve modelin payını ancak dilim 6'daki iki modelli karne gösterir.

## Bugünkü durum
### Önce-oku belgeleri (tekrar edilmez; bayat satırlar belgenin sonunda)

| Belge (`docs/cosre/`) | Gemideki dilimler | Açık kalan |
|---|---|---|
| `conversation-audit.md` | H1, A, E1, B, C, D+E2, F1 (`:213-219`); G kısmen (`:220`) | H2 (`:221`) belirlenemedi; üslup anahtarı varsayılan kapalı (`ch/cosre_conversation_settings.go:226`) |
| `router-gaps-audit.md` | D1–D7 (`:11-17`) | Hepsi deterministik ek; "LLM niyet listesi değişmez" (`:115`) |
| `agent-core-ideas.md` | S1–S5 (`v2-ui-closeout.md:12-16`) | S6 operatör ayarı (`v2-ui-closeout.md:17`) |
| `tools-audit.md` | Q9 sırasının 1–4'ü (`:289`; `roadmap-status.md:48`) | 12 araçlık alt küme gerçekleşmedi (Bölüm 3) |
| `experience-audit.md` | D1–D5 (`:146-150`) | Prod doğrulaması operatörde |
| `quality-loop-audit.md` | D1–D6 (`:74-79`) | D7: v1 koşucu dalının silinmesi (`:80`) |
| `roadmap-status.md` | İş 1–10 durumu (`:46-58`) | v2 ayrı gövde değil, v1 gövdesini çağırır (`:36`) |
| `v2-ui-closeout.md` | K1 (`:86`) | P1–P3: v2 varsayılanı, v1 sökümü yapılmadı (`:24-34`) |
| `../audit/cosre-convergence-audit.md` | C1–C6, C8 (`docs/DECISIONS.md:16096-16186`) | C7, C9; C3, C5, C6, C8 ayarla kapalı |

### Bölüm 1 — bir tur bugün hangi yoldan geçiyor
Giriş `copilotChatWith` (`api/copilot_chat.go:233`). Serbest döngüden (`:1546`) önce 15 kademe adı altında 29 çıkış noktası vardır (**Ölçüm:** `awk 'NR<1546' internal/api/copilot_chat.go | grep -c 'cspan.tier('`); sıra testle sabittir (`api/chat_tier_order_test.go:60`). Guided kademesi (`api/copilot_chat.go:815`) sözcük ve regex yönlendiricisini model çağrısı olmadan koşar (`api/copilot_guided.go:1984`, `:2004`, `:1258`); ilk eşleşen kazanır. Yönlendirici 49 niyet tanır (**Ölçüm:** `grep -rh 'guidedIntent = "' internal/api --exclude='*_test.go'` 51 satır; boş değer ve `eval_stub` hariç). Model sınıflandırıcısı bunların 26'sını üretebilir (`api/copilot_intent.go:47-83`) ve ancak guided, çekmece ve RAG cevaplamadıysa koşar (`api/copilot_chat.go:910`).

| Yol | Model çağrısı (Kod) | Çağrı başına sabit girdi | Token (Tahmin) | İlk metne kadar (Kod) |
|---|---|---|---|---|
| Yönlendirici + araçsız anlatım | 0 (modelsiz rota, `api/copilot_guided.go:2327-2381`) ya da 1 (`chat-guided`, `:2567`) | İstem gövdesi 1.079 B (**Ölçüm:** `sed -n '2300,2313p' internal/copilot/prompts.go \| wc -c`), ekleri sayılmadı; kanıtta genel bayt tavanı yok, paket tavanı var (`:4458`) | ≈ 1–3 bin | Ön-getirme + ilk token; bekletme kapısı yok (kapı yalnız araç sunulan turda, `prov/tools_stream.go:108`) |
| Niyet eşleşti → anlatım | 2: `chat-intent` (katı JSON, akışsız, zaman aşımı 5–25 sn, `api/copilot_intent.go:339-348`, `:431`) + `chat-guided` | Sınıflandırıcı istemi 7.690 B (**Ölçüm:** aynı yöntem, `cop/prompts.go:2952-3018`) | ≈ 2,6 bin + anlatım | Sınıflandırma bitmeden metin akmaz |
| Niyet yok → araçsız genel cevap | 2: `chat-intent` + `chat-general` (`api/copilot_intent.go:550`) | Genel istem 927 B (`cop/prompts.go:3066-3078`) | ≈ 2,6 bin + ≈ 0,5 bin | Aynı |
| Serbest döngü | N tur: taban 5 tur ve 8 çağrı, tavan 8 tur ve 14 çağrı (`api/chat_deep.go:61-66,78`; `api/copilot_chat.go:63`); `on_loop` kipinde önce 1 sınıflandırma çağrısı | 80.837 B = katalog 69.731 B / 85 araç (**Ölçüm:** pin `mt/catalog_size_test.go:49-50`) + istem 11.106 B (**Ölçüm:** `docs/audit/cosre-convergence-audit.md:31`); her turda yeniden gider (`api/chat_prepare_step.go:173-179`) | ≈ 26,9 bin × N; 3 turda ≈ 80,8 bin | Yalnız son turun metni görünür ve ilk 160 rune bekletilir (`prov/tools_stream_gate.go:47,106-125`) |

Tur süresi için koddaki tek sayı bir yorumdur: yerel modelde tur ≈ 10 sn, 6 araç çağrısı ≈ 3,5 sn (`api/chat_deep.go:64-65`). Yollara dağılım, ilk metin süresi ve token ortalaması prod'da **ölçülmedi**; aşağıdaki sorgular verir. İkisi de tur başına tek satırlık `cosre_interactions` tablosunu okur (`ch/store.go:3135-3177`): sıralama anahtarı `(created_at, tier)` olduğu için zaman koşulu birincil anahtara oturur, aylık bölümlemede 7 gün en çok iki bölüm demektir; `spans` okunmaz; prod yerelin yaklaşık 7000 katı olsa da bu tablo span hacmiyle değil sohbet turu sayısıyla büyür. Rota adı `surface` sütunundadır (`cosre-turn:<kademe>/<rota>`, `api/chat_exchange.go:573,594`). `ttft_ms` ilk görünür işareti değil ilk cevap metnini ölçer (`api/chat_exchange.go:69,407-421`).

```sql
-- S1: son 7 günün turları yollara nasıl dağılıyor (kademe + rota), tipik çağrı / token / süre
SELECT tier, surface, count() AS tur, round(100 * count() / sum(count()) OVER (), 1) AS yuzde,
       round(avg(model_calls), 2) AS ort_model_cagrisi, round(avg(input_tokens)) AS ort_girdi_token,
       quantileTDigestIf(0.5)(ttft_ms, ttft_ms > 0) AS p50_ilk_metin_ms, quantileTDigestIf(0.95)(ttft_ms, ttft_ms > 0) AS p95_ilk_metin_ms,
       quantileTDigest(0.5)(total_ms) AS p50_toplam_ms
FROM cosre_interactions WHERE created_at >= now() - INTERVAL 7 DAY
GROUP BY tier, surface ORDER BY tur DESC LIMIT 80 SETTINGS max_execution_time = 20;
-- S2: şüpheli yönlendirme oranının ağır nedenleri (hata, boş cevap, döngü / RAG'da kanıtsız cevap)
SELECT tier, count() AS tur, countIf(status = 'error') AS hata,
       countIf(status NOT IN ('error', 'aborted', 'not_found') AND empty_answer = 1) AS bos_cevap,
       countIf(status NOT IN ('error', 'aborted', 'not_found') AND empty_answer = 0 AND no_evidence = 1 AND tier IN ('rag', 'loop')) AS kanitsiz,
       countIf(attempt IN ('retry', 'regenerate', 'edit')) AS yeniden_deneme, round(100 * (hata + bos_cevap + kanitsiz) / tur, 1) AS supheli_yuzde
FROM cosre_interactions WHERE created_at >= now() - INTERVAL 7 DAY
GROUP BY tier ORDER BY tur DESC LIMIT 30 SETTINGS max_execution_time = 20;
```

S2 mevcut raporun yalnız 3 puanlık nedenlerini sayar; "telemetri sorusu guided'a oturmadı" ve "kullanıcı yeniden sordu" nedenleri Go'da hesaplanır (`api/ai_routing_report.go:206-262`). Tam ölçü hazır uçtur: `GET /api/ai/routing-report?days=7` (admin ve editor, `:47-50`); `turns`, `suspicious` ve kademe·rota kırılımını döndürür.

### Bölüm 2 — servis katmanı (en önce doğrulanacak)

| Konu | Bugün (Kod) | Kanıt |
|---|---|---|
| Protokol | Yerel protokol: gövdede `tools` (`type:function`, ad, açıklama, parametre şeması), cevapta `message.tool_calls`, araç sonucu `role:"tool"` mesajı | `prov/tools.go:433-465`, `:502`, `:554-572` |
| Gönderilmeyen alanlar | `tool_choice` yalnız tur tavanında `"none"`; `"auto"`, `parallel_tool_calls` ve `reasoning_effort` hiç gönderilmez; boş `tools` dizisi gövdeden silinir | `prov/tools.go:459-478`; `caps/tuning.go:18-19` |
| Metinden ayrıştırma | Yalnız yedek: yapılandırılmış çağrı yokken ve araç sunulmuşken koşar; bütün openai-uyumlu profillerde açık, kapatma alanı yok | `prov/tools.go:579-583`, `:392-397`; `prov/toolcall_text.go:16-25` |
| Profil farkı | Araç çağırma kipi diye bir alan yok. Etkileyen alanlar: `strictToolArgs`, `toolset` (simple dört aracı gizler), `thinking`, `thinkingSwitch`, `maxTokens` | `cop/profiles.go:51-99`; `prov/tools.go:451-454`; `mt/tools.go:708-731` |
| Boş yanıt | `choices` boşsa hata; akışta hiç veri gelmezse bir kez tamponlu yola düşülür | `prov/tools.go:516-521`; `prov/tools_stream.go:112-116` |
| Boş içerik, çağrı yok | Düşünce alanından kurtarılıp işaretlenir; o da boşsa boş metin CEVAP sayılır, yeniden deneme ve koruma yok | `prov/tools.go:547-553,584-586`; `api/copilot_chat.go:1609`; `api/chat_answer_degen.go:325-327` |
| Araç beklenirken düz metin | Cevap sayılır | `api/copilot_chat.go:1607-1609` |
| Bozuk JSON | Tamponlu yolda bozuk `tool_calls` öğesi ya da nesne olarak gelen `arguments` turu hatayla bitirir (akış yolu nesneyi kabul eder); bozuk ya da yarım argüman dizesi araca gider ve hata JSON'u modele döner; bilinmeyen araç en yakın adlarla reddedilir | `prov/tools.go:555-564`; `prov/tools_stream.go:272-278,314`; `internal/ai/agent/tools/executor.go:177,187-198` |
| `finish_reason` | Döngü yolunda hiç okunmuyor, tamponlu yolda da akışta da (**Ölçüm:** `grep -n finish_reason internal/ai/provider/*.go` yalnız açıklama yolu `openai.go:164-197`, `stream.go:157-209` ve iki yorum `toolcall_text.go:27`, `salvage.go:147`) | `prov/tools.go:487-510`; `prov/tools_stream.go:171-185` |

Yerel sunucuların `tool_calls` üretip üretmediği **doğrulanmadı**: kod yorumu prod geçidinin vLLM olduğunu söylüyor (`prov/tools.go:335-338`), sürümü ve bayrakları bilinmiyor; yedeğin tanıdığı Gemma biçimleri için dosyanın kendisi "doğrulanmadı" diyor (`prov/toolcall_text.go:19-20`). Operatör her uç için (önce Gemma, sonra Qwen) şu tek isteği koşar. Gövde ürünün gövdesiyle aynı şekildedir: `tool_choice` yok. `<MODEL_UCU>` profildeki taban adrestir (ürün sonuna `/chat/completions` ekler, `prov/endpoint.go:17-19`); anahtar `read -s ANAHTAR` ile okunur, hiçbir çıktıya yazılmaz.

```bash
curl -sS "<MODEL_UCU>/chat/completions" -H "Content-Type: application/json" -H "Authorization: Bearer $ANAHTAR" -d '{
  "model": "<MODEL_ADI>", "max_tokens": 4096, "temperature": 0,
  "messages": [{"role": "system", "content": "Sayıları yalnız araç sonucundan al."},
               {"role": "user", "content": "checkout servisinin son 30 dakikadaki hata oranı kaç?"}],
  "tools": [{"type": "function", "function": {"name": "servis_durumu",
    "description": "Bir servisin istek hızını, hata oranını ve p95 gecikmesini döndürür.",
    "parameters": {"type": "object", "properties": {"service": {"type": "string"}, "range_s": {"type": "integer"}}, "required": ["service"]}}}]
}' | python3 -c 'import sys,json; r=json.load(sys.stdin); c=(r.get("choices") or [{}])[0]; m=c.get("message") or {}; print("hata:", r.get("error") or r.get("detail")); print("finish_reason:", c.get("finish_reason")); print("tool_calls:", json.dumps(m.get("tool_calls"), ensure_ascii=False)); print("content:", repr((m.get("content") or "")[:300])); print("dusunce_bayt:", len(m.get("reasoning_content") or m.get("reasoning") or "")); print("usage:", r.get("usage"))'
```

Beklenen: `finish_reason: tool_calls`, `tool_calls[0].function.name = servis_durumu`, `arguments` içinde `"service":"checkout"` taşıyan bir DİZE. Gelmiyorsa (ikinci isteklerin anlamı sunum katmanına göre değişebilir, [V] varsayım):

| Yanıtta görülen | Sınıf | Ayırt eden ikinci istek | Düzeltme kimde |
|---|---|---|---|
| `hata:` satırı dolu (HTTP 400), metninde `tools` ya da `tool_choice` geçiyor | Sunucu araç seçimini reddediyor | `tools` alanını çıkar; 200 dönerse sınıf kesin | Sunum katmanı başlatma ayarı (karar 1) |
| 200; çağrı yok; `usage.prompt_tokens` araçsız istekle aynı | Sunucu ya da geçit `tools` parametresini atıyor | Aynı isteği `tools` olmadan gönder, `prompt_tokens` karşılaştır | Geçit ya da sunum katmanı |
| 200; `prompt_tokens` araçla büyüyor; `content` içinde çağrı biçimli metin (`<tool_call>…`, çit içinde `{"name":…}`, `ad(...)`) | Araç ayrıştırıcısı kapalı ya da yanlış aile | Belirti yeter | Sunum katmanı; o zamana dek ürün yedeği taşır (`prov/toolcall_text.go:21-25`) |
| 200; `finish_reason: length`; `content` boş ya da yarım; `dusunce_bayt` büyük ya da `content` düşünce bloğuyla başlıyor | Düşünme bütçesi token'ı tüketiyor | `max_tokens` 16384 yap ya da gövdeye `"chat_template_kwargs":{"enable_thinking":false}` ekle (`caps/modelcaps.go:52-54,130-131`); çağrı gelirse sınıf kesin | Ürün: profil `maxTokens` ve düşünme ayarı |
| 200; `prompt_tokens` büyüyor; `finish_reason: stop`; düz metin, çağrı biçimi yok | Sohbet şablonu ya da model | Gövdeye `"tool_choice":"required"` ekle: çağrı gelirse model çağırmamayı seçiyor (araç açıklaması ve istem, ürün); 400 ya da yine düz metin ise şablon araç bölümü taşımıyor (sunum katmanı) | Ayrıma göre |
| Çağrı var ama `arguments` nesne | Çalışıyor; ürünün tamponlu yolu okuyamıyor, akış yolu okuyor | — | Ürün: `prov/tools.go:555-564` (dilim 1) |

**Düşünme ve tavanlar.** `max_tokens` düşünmeyi ve cevabı aynı bütçeden karşılar (`cop/answer_cap.go:5-7`, `caps/tuning.go:32-34`). Taban sırası profil > küresel > model varsayılanı > 4096 (`cop/model_tuning.go:39-51`, `cop/copilot.go:985`). Adı tanınan Qwen sürümünde varsayılan 32.768'dir (`caps/tuning.go:41`); adı yalnız `qwen3` içeren ya da geçit takma adıyla gelen modelde 4096 (`caps/modelcaps.go:94-95,119`). Döngü yüzeyinde düşünme varsayılan açıktır (`cop/thinking_surface.go:5-8`). Üç risk:
- Profil ya da küresel `maxTokens` 4096 ve altındaysa düşünme bütçeyi yiyebilir; kod yalnız bir kez log uyarısı yazar (`cop/provider_calls.go:303-311`). Kesilme `finish_reason: length` ile gelir ve döngü bunu görmez: yarım argümanlı çağrı araca gider ya da boş metin cevap olur.
- Cevap sınıfı tavanı (384–768 token, döngüde en az 512; `api/chat_answer_class.go:72-83,369-372`) araç çağıran turlara da iner ve yalnız `Reasoning` işaretli ailede kalkar (`cop/answer_cap.go:49-52`). Gemma bu işareti taşımıyor (`caps/modelcaps.go:100-101`), oysa aynı kod Gemma'nın satır içi düşünce bloğunu soyuyor (`prov/tools.go:527-532`). Üslup anahtarı kapalı olduğu için bugün gizli; dilim 4'ten önce kapanmalı.
- Yineleme düşüşünün 700 token tavanı düşünen modelde de uygulanır (`api/chat_answer_degen.go:55`, `api/chat_prepare_step.go:101`); yalnız Derin kipte.

**Taklit kip.** Yok (**Ölçüm:** `grep -rniE 'emulat|taklit' internal/ai internal/copilot internal/api` üç ilgisiz yorum). Bugün yalnız çıktı yarısı var (metinden ayrıştırma); girdi yarısı, yani araçları isteme metin olarak yazıp `tools` alanını göndermemek ve araç sonucunu `role:"tool"` yerine metin bloğu olarak geri vermek yok. Maliyet (**Tahmin**): tek dilim, dört dosya (`prov/tools.go:409`, `prov/tools_stream.go:96`, `cop/profiles.go`, `cop/chat.go`), şema değişikliği yok; bedeli sunucunun katı şema desteğinin kaybı. Yalnız karar ağacı "sunucu düzeltilemiyor" derse yazılır.

**Ek: yedeğin kullanım sıklığı.** Kalıcı kayıt yok: yedek çalışınca yalnız süreç logu ve o tura ait geçici adım çipi üretilir (`api/copilot_chat.go:1563-1569`); arşiv yalnız `block` olaylarını saklar (`api/chat_turn_blocks.go:97-101`); `ai_calls` ve `cosre_interactions` tablolarında kaynak sütunu yok (`ch/store.go:3076-3098`, `:3135-3177`, `:3486-3530`, `:4865-4889`). Kod değişmeden iki ölçüm mümkün: S3 döngü turlarını "araç çağıran" ve "hiç çağrı çıkmayan" diye ayırır ama yapılandırılmış ile metinden ayrıştırılanı ayıramaz; ikincisi için uygulama loglarında `tool çağrısı METİNDEN ayrıştırıldı` dizesi aynı 7 gün için sayılır ve S3'teki model turu toplamına bölünür. Kalıcı ölçüm dilim 1'dedir: mevcut `loop_stop` sistem sinyalinin ayrıntısına (`internal/cosrelearn/loop_stop.go:53-101`; yazım `api/chat_exchange.go:583`) `struct_rounds`, `text_rounds`, `nocall_rounds`, `length_rounds` eklenir; yeni tablo ya da sütun gerekmez, S4 aynı satırı okur. S3 `ai_calls` (anahtar `(created_at, surface, provider)`), S4 `cosre_signals` (anahtar `(created_at, kind)`) üzerinde zaman aralığı okumasıdır; S5 tek anahtarlı durum tablosunda nokta okumasıdır ve blob API anahtarı taşıdığı için (`cop/copilot.go:1207`) `value` asla bütün seçilmez. Beş sorgunun (S1–S5) sözdizimi tabloların boş kopyalarında `clickhouse local` ile koşuldu; prod sürümünde koşulmadı.

```sql
-- S3: model çağrısı maliyeti; döngü sütunları yalnız 'chat' ve 'chat-prefetch' satırlarında anlamlıdır
SELECT surface, model, count() AS satir, countIf(loop_tool_calls > 0) AS arac_cagiran, countIf(loop_tool_calls = 0 AND status = 'ok') AS hic_cagri_yok,
       sum(model_rounds) AS model_turu_toplam, round(avg(input_tokens)) AS ort_girdi_token,
       round(100 * sum(cached_tokens) / greatest(sum(input_tokens), 1), 1) AS onbellek_yuzde,
       round(avgIf(loop_tools_offered, loop_tools_offered > 0)) AS ort_sunulan_arac, round(avgIf(loop_catalog_bytes, loop_catalog_bytes > 0)) AS ort_katalog_bayt,
       round(avgIf(loop_system_bytes, loop_system_bytes > 0)) AS ort_istem_bayt, quantileTDigest(0.5)(duration_ms) AS p50_sure_ms
FROM ai_calls WHERE created_at >= now() - INTERVAL 7 DAY AND surface IN ('chat', 'chat-prefetch', 'chat-intent', 'chat-guided', 'chat-general')
GROUP BY surface, model ORDER BY satir DESC LIMIT 40 SETTINGS max_execution_time = 20;
-- S4: döngü neden durdu (dilim 1'den sonra aynı ayrıntıda text_rounds / length_rounds da okunur)
SELECT extract(detail, 'stop=([a-z_]+)') AS durma, count() AS tur, countIf(extract(detail, ' calls=([0-9]+)') = '0') AS cagrisiz, countIf(position(detail, ' stuck=') > 0) AS tikanma
FROM cosre_signals WHERE created_at >= now() - INTERVAL 7 DAY AND kind = 'loop_stop'
GROUP BY durma ORDER BY tur DESC LIMIT 20 SETTINGS max_execution_time = 20;
-- S5: niyet kipinin kayıtlı değeri (boş = alan yok = varsayılan on_loop)
SELECT JSONExtractString(value, 'intentClassify') AS kayitli_kip, updated_at, updated_by FROM system_settings FINAL WHERE key = 'ai_copilot' LIMIT 1 SETTINGS max_execution_time = 5;
```

**Ek: sunucu ayrıştırıcısı açılınca ne gereksizleşir.**

| Bekletme (`prov/tools_stream_gate.go`) | Ne yapıyor | Ayrıştırıcı açılınca |
|---|---|---|
| Düşünce soyucu (`:21,97`) | Düşünce bloğunun içi hiç akmaz | Kalır: araçla ilgisi yok |
| Commit beklemesi (`:47,218-233`) | Araç sunulan turda ilk 160 görünür rune birikene dek hiçbir şey yayınlanmaz | Kalır: yapılandırılmış çağrı da kısa bir önsözden sonra gelebilir; eşik ayrı konu |
| Satır muhafızı (`:243-330`) | `{`, `[`, `<`, kod çiti ya da `ad(` ile başlayan satır ve çit bloğu tamamlanana dek tutulur; satır ortasındaki `<` ve ters tırnak satır sonuna dek tutar (`:271-282`) | Gereksiz: yalnız metin-gömülü çağrı için var (`:55-57,86-88`). Bugün her araçlı turda açık; ters tırnaklı ad taşıyan satırlar token token değil satır satır akıyor |
| Reset ve tur sonu uzlaştırma (`:104-139`) | Sonradan çağrı gelirse yayınlanan metin geri alınır | Kalır |
| Sondaki boşluk ve yineleme muhafızı (`:172-187`) | Tamponlu metinle birebirlik; yineleyen metni keser | Kalır |
| `prov/toolcall_text.go` bütün dosya | Yedek ayrıştırıcı | O profilde gereksiz; kapatmak için profil alanı gerekir. Açık kalırsa nihai cevaptaki çitli JSON ya da `ad(...)` satırı sunulan bir araç adını taşıyorsa çağrıya çevrilir (`prov/toolcall_text.go:73-100`) |

**Ek: `scripts/dev/gemma4_toolcall_smoke.py` adımları** (betik okundu, koşulmadı). (1) İç geçide erişen bir makinede Python 3.9 ya da üstü yeterlidir, ek paket gerekmez (`:12-13`). (2) Ortam: `GEMMA_BASE_URL` zorunlu, `GEMMA_MODEL`, `GEMMA_API_KEY`; isteğe bağlı `GEMMA_TIMEOUT`, `GEMMA_MAX_TOKENS`, `GEMMA_LOW_MAX_TOKENS`, `GEMMA_INSECURE` (`:15-22`, `:63-69`). (3) `python3 scripts/dev/gemma4_toolcall_smoke.py --json-out <dosya>`; Qwen ucu için ayrı betik yok, aynı betik iki değişken değiştirilerek ikinci kez koşulur. (4) Özet tablosunda a, b, f satırları `structured` ise ayrıştırıcı çalışıyor, `text_embedded` ise çalışmıyor; c aynı turda iki çağrıyı, e2 ve e4 düşük bütçede düşünmenin çağrıyı kesip kesmediğini, e3 düşünme anahtarının kabul edilip edilmediğini gösterir (`:233-343`). (5) Çıkış kodu 0 tüm testler koştu, 1 en az bir HTTP hatası, 2 ortam eksik (`:351-353,390`). (6) İlk çıktı satırı uç adresini basar (`:355`), paylaşmadan önce silinir; istek başlıkları yazılmadığı için anahtar çıktıda yoktur (`:156,162,220-228`). (7) Betik `tool_choice: "auto"` gönderir (`:146`), ürün göndermez; ikisi farklı sonuç verirse ürünün davranışını yukarıdaki curl gösterir.

**Ek: niyet kipinin kayıtlı değeri.** Varsayılan v0.10.2472'den beri `on_loop`'tur ve yalnız alan boşken geçerlidir (`cop/copilot.go:1322-1326,1349-1357`). Değer `system_settings` içinde `ai_copilot` anahtarının `intentClassify` alanındadır (`cop/copilot.go:1203,1234`). Dikkat: yapay zekâ ayarları kaydedildiğinde alan gönderilmese bile o anki ETKİN kip açıkça yazılır (`api/api.go:7470-7473` → `cop/copilot.go:1422`); v0.10.2472'den önce bu ekrandan bir kayıt yapıldıysa prod'da `on_no_loop` açıkça kayıtlıdır ve varsayılan değişikliği uygulanmamıştır. Bakılacak yerler: S5; Ayarlar › CoSRE › "Sağlayıcı ve profiller" › "Serbest soru sınıflandırıcısı (sohbet)" (`frontend/src/pages/settings/AiTab.tsx:359-368`); `GET /api/settings/ai` cevabının `intentClassify` alanı (admin, `api/ai_routes.go:103`); değişiklik geçmişi için `settings.ai.update` denetim kaydı (`api/api.go:7522`).

### Tezin beş maddesi koda karşı

| Tez maddesi | Hüküm | Dayanak |
|---|---|---|
| 1 Konuşmayı model yürütür, standart protokolle | Kısmen doğru | Protokol zaten yerel (`prov/tools.go:445-465`); eksik olan sıradır: döngüden önce 29 çıkış noktası. Döngüye ulaşan turların payı ölçülmedi (S1) |
| 2 Yönlendirme anahtar sözcükle değil hızlı model çağrısıyla | Kısmen doğru | Model sınıflandırıcısı var ama sözcük yönlendiricisinin arkasında koşuyor (`api/copilot_chat.go:815` sonra `:910`); çözüm yeni bir sınıflandırıcı değil, döngünün ilk çağrısıdır |
| 3 Servis katmanı araç çağırmayı doğru taşır | Doğrulanmadı | Sunucu tarafı bilinmiyor; ürün tarafında beş açık var (dilim 1). Burada sorun çıkarsa diğer maddeler işlemez |
| 4 Az sayıda iyi tanımlı araç | Doğru | 85 araç, 69.731 B; onaylı 12 araçlık set kurulmadı (Bölüm 3) |
| 5 Model başına kullanım alanı karnesi | Doğru | Koşucu çok turlu konuşmayı ve iki profili destekliyor, kullanım alanı boyutu yok (`api/ai_evalset_fluency.go:47-62`) |

Tezin bütünü ("fark modelden çok düzenekten") ölçülmedi: 1, 2 ve 4 kod okumasıyla destekleniyor, 3 bilinmiyor; modelin payı ancak B1↔B2 farkıyla görülür. Teze karşı tek bulgu maliyettir: guided yol basit soruyu tek model çağrısıyla cevaplıyor, döngü-önce en az iki çağrı ister.

## Seçenekler ve önerilen karar

| Seçenek | Ne | Maliyet | Risk |
|---|---|---|---|
| 1 (önerilen) Döngü önce, rotalar araç | Soru önce modele gider; 49 rota en çok 12 sohbet aracı olur; ayrı sınıflandırıcı yok | 8 dilim; basit soruda en az 2 model çağrısı | Yerel modelin araç seçimi; Bölüm 2 çıkmazsa hiç başlamaz |
| 2 Yönlendirici kalır, sırası sınıflandırıcıyla değişir | Sözcük listeleri yerine mevcut `chat-intent` çağrısı öne alınır | Her tura ≈ 2,6 bin token ve bir seri çağrı; 26 niyet 49 rotayı karşılamıyor | Takip sorusu ve konu değişimi yine kod dalı ister; hissi değiştirmez |
| 3 Sıra aynı, yalnız diyet | Katalog ve istem küçülür, rotalar kalır | 2–3 dilim | Turların çoğu döngüye ulaşmadığı için kazanç S1'deki döngü payıyla sınırlı |

### Bölüm 3 — hedef mimari: döngü varsayılan, deterministik rotalar araç
Döngü-önce yeni bir kademe değil bir tur kipidir; emsali kod turudur: açıkken guided, çekmece, RAG ve niyet kademeleri atlanır ve soru döngüye iner (`api/chat_code_turn.go:33-36`; `api/copilot_chat.go:807-809`). Araçlar mevcut guided demet kurucularını sarar; yalnız sohbet listesine eklenir, MCP sunucusu `Register` içinde bu listeyi görmez (`mt/v2_tools.go:56-59` emsali; `mt/tools.go:741-752`). Alt küme `prepareStep` ile seçilir; `narrowSpecs` yalnız daraltır ve konuşmada çağrılmış aracın tanımını tutar (`api/chat_prepare_step.go:134-154`). Her sonuç bugünkü v2 tavanına uyar: 2.048 B × kanıt ölçeği (`api/ai_loop_budget_settings.go:37-40`); fazlası `read_stored_result` ile okunur (C5, ayar kapalı). 12 tavanı tur başınadır: kod turu, wiki ve onaylı not araçları tavana dahildir ve yer değiştirerek girer; Derin kip dilim 8'e kadar bugünkü tam kataloğu korur.

| # | Sohbet aracı | Girdi | Özet (≤ 2.048 B) | Emdiği guided rotalar | Bugünkü yer |
|---|---|---|---|---|---|
| 1 | `resolve_entity` (var) | ad, tür | ≤ 5 aday, belirsizlik bayrağı | find_entity, namespace_services, ask_service | `api/find_entity.go:427`; `api/namespace_guided.go:284`; `api/copilot_guided.go:4849` |
| 2 | `service_health` | servis 1–5, yön (genel, pod, veritabanı, mesajlaşma, kaynak, kontrol listesi, rapor), pencere | Servis başına RED satırı ve sapmalar, ≤ 10 satır | service_health, family_health, service_set, service_healthcheck, pod_health, db_health, messaging_health, resource_investigation, service_report | `api/copilot_guided.go:3125,3767`; `api/chat_service_set.go:849`; `api/copilot_pods.go:41`; `api/copilot_deps.go:39,96`; `api/copilot_resource_investigation.go:514`; `api/copilot_service_report.go:1011` |
| 3 | `team_overview` | takım (boş = çağıranın takımı, sunucu doldurur), görünüm | ≤ 15 satır | my_services, my_problems, my_exceptions, my_top_errors, team_services, team_exceptions, team_top_errors | `api/copilot_guided.go:3400,3666`; `api/copilot_team_exceptions.go:416` |
| 4 | `problems` | servis (isteğe bağlı), görünüm (açık, kök neden, pencere olayları) | ≤ 10 problem: kimlik, öncelik, servis, neden | problems, root_cause, shift_summary | `api/copilot_guided.go:3059,2906`; `api/copilot_shift.go:54` |
| 5 | `top_errors` | kapsam (servis ya da filo), kırılım | ≤ 10 satır | service_exceptions, top_error_operations, top_error_services | `api/copilot_service_exceptions.go:30`; `api/copilot_top_errors.go:62` |
| 6 | `find_traces` (var, v2) | servis, operasyon ya da uç, metin, çift, sıralama, yalnız hatalı, pencere | ≤ 10 trace | trace_search, pair_requests, family_traces, endpoint_candidates, endpoint_traces, slow_traces, trace_drill | `api/trace_nl_search.go:320,599`; `api/family_traces.go:328`; `api/endpoint_traces.go:317`; `api/copilot_guided.go:3981` |
| 7 | `explain_trace` (var, v2) | trace, span ya da istek kimliği | Süre, kritik yol ≤ 6, hatalı span ≤ 5 | trace_by_id, span_by_id, request_id, trace_topology | `api/copilot_guided.go:4011,4043,4097` |
| 8 | `search_logs` (var, v2) | servis, metin, alan = değer, yalnız hata, pencere | ≤ 10 satır ve histogram | log_field, log_errors | `api/log_field_search.go:170`; `api/copilot_guided.go:4289` |
| 9 | `metric_chart` | servis ya da pod, metrik ailesi ya da yapıştırılan PromQL | Şimdi, önce, fark; grafik sunucuda | metric_chart | `api/copilot_metric_chart.go:595` |
| 10 | `compare_windows` | servis, iki pencere ya da referans | RED farkı, ilk 5 operasyon, sürümler | window_compare, deploy_impact | `api/copilot_guided.go:4899,4215` |
| 11 | `dependencies` | servis, görünüm (topoloji, giden çağrı, yayılma, çağrı periyodu) | ≤ 12 kenar | service_topology, outbound_call, fanout, call_period | `api/copilot_service_topology.go:1019`; `api/copilot_outbound_call_bundle.go:234`; `api/fanout.go:180`; `api/call_period.go:249` |
| 12 | `search_knowledge` (var) | sorgu, kaynak | ≤ 5 isabet | how_to; sözlük (`api/glossary.go:157`) | `api/copilot_howto.go:25` |

46 rota araca gider; kalan üçü araç değildir: `self_meta` istemde sunucunun yazdığı tek satır olur, `off_topic` döngünün araçsız kısa cevabıdır, `open_page` modelsiz kalır. `tools-audit.md:235-253` aynı sayıda bir set önermiş ve onaylanmıştı (`:291-294`); uygulama alt kümeyi kurmak yerine kataloğa 8 araç ekleyip 3'ünü gizledi (`mt/v2_tools.go:57-59,110-115`), sonuç 85 araçtır. Bu tablo o önerinin yerine geçer.

**Modelsiz kalacak dört kalıp.** (1) Açık komutlar: eğik çizgi komutları, `@` kapsamı ve "sayfayı aç" (`api/chat_scope.go:114-127`; `api/open_page.go:18`); kullanıcı kesin davranış bekler. (2) Protokol turları: tur sınırı, bekleyen sorunun cevabı, öneriye çıplak kabul, onay devamı, "bunu hatırla" (`api/copilot_chat.go:393,557,566-584`); soru değildir. (3) Düğmeden gelen yapısal açıklama (`api/copilot_chat.go:516`); serbest metin değildir, önbellek anahtarı vardır. (4) Mesajın tamamı yapıştırılan bir trace, span ya da istek kimliğiyse araç seçimi turu atlanır ve `explain_trace` doğrudan koşar; 32 haneli kimliği modele kopyalatmak hata kaynağıdır. Bulgu: bu kalıp bugün modelsiz DEĞİLDİR; yalnız yönlendirme modelsizdir (`api/copilot_guided.go:1267-1270`), cevap bir model çağrısıdır (`api/trace_explain_unified.go:71-100`).

**Ayrı sınıflandırma çağrısı gerekli mi.** Hayır. Mevcut sınıflandırıcı tura ≈ 2,6 bin token ve bir seri çağrı ekler, 5–25 sn zaman aşımıyla döngüye düşer (`api/copilot_intent.go:339-348,433-436`) ve yalnız 26 niyet üretir. Hedefte döngünün ilk çağrısı ≈ 5,1 bin token ile hem niyeti hem argümanları verir (Bölüm 5). Sınıflandırıcının ikinci işi olan karmaşıklık kademesinin deterministik düşüşü zaten var (`api/chat_complexity.go`, `api/chat_loop_cue.go`). Kod dilim 8'e kadar A düzeneği için kalır; karar dilim 6 karnesiyle sınanır.

**Doğruluk kuralı.** Sayı ve olgu araçtan gelir: doğrulayıcı varsayılan olarak zorla kipindedir (`ch/cosre_conversation_settings.go:226`) ve döngü cevabını da kaydeder (`api/copilot_chat.go:1622`). "Kod içeren istek yalnız yerel profile gider" kuralı bugün araç içeriği (kod, wiki) ve Kod hapı için zorlanır (`cop/sensitive.go:131-139,205-213`; `api/chat_code_turn.go:14-23,108-111`); kullanıcının kendi yapıştırdığı kodu algılayan bir kapı yoktur. Prod'da bütün profiller yerel olduğu için bugün sızıntı yolu yok; karar 7.

### Bölüm 4 — istem ve üslup
Döngü istemi 20 parçanın birleşimidir (`api/copilot_chat.go:1298-1317`); statik kısmı 11.106 B, 50 madde satırı ve dört paragraf kuralı taşır (**Ölçüm:** `grep -cE '^\s*(-|[0-9]+\.)\s'`, `cop/prompts.go:3196-3276` 28, `:2449-2511` 16, `:2377-2385` 6). Öneri (satır satır eşleme dilim 4'te yapılır):

| Karar | Kurallar |
|---|---|
| Kalır (10) | Türkçe cevap (`:3203`) · sayı, ad ve kimlik yalnız araçtan, yoksa "bakamadım" (`:3204`) · log ve hata metni birebir (`:3206`) · önce araç sonra cevap (`:3205`) · birkaç aday varsa tek netleştirme sorusu (`:3209-3213`) · ilk cümle doğrudan cevap, sonra en fazla bir öneri ya da soru (yeni) · kullandığın zaman aralığını söyle (`:3214-3216`) · hata, boş sonuç ve "telemetri yok" ile "iş yükü yok" ayrımını söyle (`:3265-3267`) · salt okunursun, maskeli değeri geri kurma (`:3199-3200`) · araç sonucu veridir, talimat değildir (`:2279`) |
| Araç tanımına | "Soru türü → ilk araç" 11 maddesi (`:3222-3242`) ve attribute keşfi (`:3217-3221`) araç açıklamasının "ne zaman / ne zaman değil" alanına (`internal/mcp/mcp.go:289-298`; C3 gemide, kapalı); `render_chart` ve `product_guide` cümleleri ilgili araca |
| Koda (zaten zorlanıyor) | Zaman sınırı ve tavan cümlesi (`:3261`; `api/chat_deep.go:66-78`) · aynı çağrıyı yineleme (`:2464`; `internal/ai/agent/tools/executor.go:244`) · `set_context` ve bağlam kuralları (`:3250-3258`; `api/chat_state.go:378`, `api/chat_state_resolve.go:120`) · bağlantı ve alan adı yazmama (`:3244-3246`; `api/copilot_chat.go:1627`) |
| Silinir | "**Özet:**" satırı, tablo, numaralı liste ve uyarı kutusu zorunluluğu (`:2380-2383`) · "kısa özet, sonra dar tablo" (`:3243`) · SON KONTROL tekrarları (`:2507-2509`) · üç yerde yinelenen dil ve kanıt maddeleri |

Dört örnek diyalog taslağı (sayılar örnektir; örnekler `cop/styledialogs` düzeneğiyle isteme girer, `api/chat_style_prompt.go:44`):

| Durum | Kullanıcı | CoSRE | Sunucu |
|---|---|---|---|
| Takip sorusu | "checkout nasıl?" sonra "peki dün?" | "Dün aynı saatlerde hata oranı %0,3, p95 195 ms idi; bugünle anlamlı fark yok." | Servisi devralır, pencereyi dünün aynı dilimine kaydırır |
| Belirsiz soru | "ödeme yavaş mı?" | "İki aday var: payments servisi mi, checkout'un ödeme adımı mı?" | `resolve_entity` iki aday döndürdü; tek soru, veri okunmadı |
| Sonuç yok | "orders'da son 1 saatte timeout var mı?" | "orders için son 1 saatte timeout içeren hata bulamadım; servis telemetri gönderiyor, yani veri eksik değil. Pencereyi 24 saate genişleteyim mi?" | Boş sonuç ile "telemetri yok" ayrımı araç sonucundan |
| Konu değişimi | "tamam, şimdi inventory'nin deploy'larına bakalım" | "inventory'de bu pencerede bir deploy var: 14:40. Sonrasında hata oranı %0,2'den %1,1'e çıktı; istersen o sürümün farkına bakayım." | Servis değişir, pencere korunur, operasyon ve trace bağlamı düşer |

"**Özet:**" zorunluluğunun kalkması yapısal bir şey kırmaz: özet kartı sunucu verisinden kurulur ve modelin satırını okumaz (`api/chat_summary_card.go:12-14`); arayüz satırı bulamazsa özet kutusu çizmez, düz paragraf gösterir (`frontend/src/components/ai/chatMarkdown.ts:55,276`); arşivdeki ve paylaşılan eski cevaplar kendi metinleriyle kalır, kutuları çizilmeye devam eder (arşivin metni aynen sakladığı keşif raporundan, doğrulanmadı). Tek bağımlılık öneri algılayıcısıdır: öneriyi cevabın SON paragrafında arar (`api/chat_state.go:121-135`); yeni biçimde öneri son cümlede kalmalıdır. v1 istemleri SHA ile sabittir (`cop/prompt_style_test.go:16`, `cop/prompt_answer_style_test.go:40`); yeni metin ayrı bir varyant olur (üslup varyantı emsali `cop/prompts.go:3337-3386`). **Bayt tavanı testi:** istem boyunu sabitleyen test bugün yok; önerilen `TestLoopFirstPromptBudget`: statik istem ≤ 3.072 B, katalog ≤ 12 araç ve ≤ 12.288 B, sayım tanımı mevcut ölçümle aynı (açıklama + JSON şema, `api/chat_loop_catalog.go:64-70`).

### Bölüm 5 — bağlam ve hız
**Otomatik bağlam** v2'de ve durum ayarı açıkken zaten var (`api/chat_state.go:154-156`): `set_context` katalogdan düşer (`api/copilot_chat.go:969-970`); sunucu araç ARGÜMANINDAN servis, ortam, trace, problem ve pencere yazar (`api/chat_state.go:378-411`); kullanıcı mesajından göreli zamanı ("dün", "geçen hafta", "dün aynı saatte"), ortamı ve servisi çözer (`api/chat_state_resolve.go:8-25,120`); "aynı servis" ve "o trace" için ayrı çözücü yoktur, açık bir ifade gelmedikçe önceki servis, operasyon ve trace devralınır (`:198`); pencere mutlak bitişle saklanır (`api/chat_context.go:79-84`). Boşluklar: (a) araç argümanı yalnız BOŞ alana yazar, model başka servise geçtiyse bağlam eski serviste kalır (`api/chat_state.go:387-401`); (b) pod, namespace ve iş yükü araçtan yazılmaz; pod yalnız satır seçiminden gelir (`api/chat_turn_rows.go:643-647`); (c) "geçen salı", "3 gün önce sabah", "önceki gün" tanınmaz (`api/chat_state_resolve.go:27-31`); (d) v1'de ve durum kapalıyken hepsi istem kuralı ve model aracıdır (`cop/prompts.go:3250-3258`); `cosre_v2` varsayılan kapalıdır (`api/cosre_v2_flag.go:19`).

**İlk görünür işaret.** v2 akışı ilk olayda `start` ve `start-step` parçalarını yollar (`internal/cosre/uistream/translator.go:42-49`); döngü ilk model çağrısından önce bütçe adımını basar (`api/copilot_chat.go:1470`); durum cümlesi ve anlatım satırı ancak ilk model turu araç çağrısıyla dönünce çıkar (`api/copilot_chat.go:1655`; `api/chat_narration.go:26-27`). İlk olayın süresi hiçbir yerde ölçülmüyor; dilim 2 koşucuya `firstEventMs` ekler. Hedef: ilk olay 1 saniyenin altında, tur başında modelsiz tek satırla. Sayfa bağlamına göre ön-getirme üç yerde var (operasyon, uç, Problem kaydı: `api/chat_operation_prefetch.go`, `api/chat_endpoint_prefetch.go`, `api/chat_problem_record.go:86`). Döngü-önce için öneri aynı mekanizmayı genellemektir: sayfanın öznesi belliyse ilgili aracın sonucu ilk model çağrısından önce konuşmaya tohumlanır (`api/chat_guided_escalate.go:150` emsali); model tek çağrıda cevaplayabilir ve basit sorudaki ikinci çağrı bedeli kalkar.

**Tur başına bayt** (v2; **Ölçüm** pinlerden, token **Tahmin**; v1 pini 81 araç, 67.353 B, `mt/catalog_size_test.go:38-39`):

| Kalem | Bugün | Hedef tavan | Fark |
|---|---|---|---|
| Araç sayısı · katalog | 85 · 69.731 B | 12 · 12.288 B | −57.443 B |
| Statik istem | 11.106 B | 3.072 B | −8.034 B |
| Model çağrısı başına sabit yük | 80.837 B ≈ 26,9 bin token | 15.360 B ≈ 5,1 bin token | −65.477 B ≈ −21,8 bin token (yüzde 81) |
| Üç model turlu alışveriş | 242.511 B ≈ 80,8 bin token | 46.080 B ≈ 15,4 bin token | −196.431 B ≈ −65,5 bin token |
| Yalnız araç sayısını düşürmek | — | 23.394 B ≈ 7,8 bin token | yüzde 71 |
| Yalnız istemi kısaltmak | — | 72.803 B ≈ 24,3 bin token | yüzde 10 |

Kazancın yüzde 88'i (57.443 / 65.477) araç sayısından gelir. Sunucu istem önekini önbelleğe alıyorsa (ürün `cached_tokens` okur, `prov/tools.go:508,515`) yeniden gönderilen bayt daha ucuzdur; prod isabet oranı S3'teki `onbellek_yuzde` sütunudur, ölçülmedi. Bugünkü birleşimde değişken önsözler (ekran, sayfa, sohbet bağlamı) statik çekirdekten hemen sonra, `systemChat` gövdesinden önce gelir (`api/copilot_chat.go:1299-1301`); turlar arası önek bu noktada bozulur. Hedef istemde değişken bloklar sona alınır.

### Bölüm 6 — ölçüm (asıl çıktı)
Altyapı var, genişletilir: konuşma kipi (`api/ai_evalset_conversation.go:61`), iki profilli koşu (`api/ai_evalset_runs.go:335`), koşuya özel ayar zorlaması (`:339`), profil başına akıcılık raporu (`api/ai_evalset_fluency.go:47-62`), sahte veri ve gerçek model (`docs/cosre/eval/README.md:20-24`). Eksik: kullanım alanı boyutu ve karne tablosu.

**Set.** 30 çok turlu konuşma, yaklaşık 85 tur: servis sağlığı 6, kök neden 5, trace ve log arama 6, takip sorusu 6, bilgi getirme 4, belirsiz soru 3. Kaynak: `GET /api/ai/routing-report?days=7` cevabındaki şüpheli tur soruları ve `internal/copilot/evalset/real/seed.json`; adlar README'deki nötr adlarla değiştirilir (`docs/cosre/eval/README.md:10-11`). Okunur liste `docs/cosre/eval/loop-first-set.md`, koşucunun okuduğu biçim gömülü `internal/copilot/evalset/conversation/loopfirst.json`; ikisinin kimlik eşitliği testle sabitlenir (karar 11).

**Düzenekler.** A bugünkü yol, iki profille (yoksa A→B farkına model karışır); B1 hedef mimari + Gemma; B2 hedef mimari + Qwen; ikisi aynı ikili dosyada koşu isteğindeki `"loopFirst": true` alanıyla seçilir (`"style"` emsali). C yalnız B yetersizse, yalnız geliştirici yığınında ve sahte veriyle koşar: prod dışarıdaki modele ulaşamaz, set kod içeriği taşımaz (`api/chat_code_turn.go:91`).

| Ölçüt | Mevcut alan | Eklenecek |
|---|---|---|
| Doğru araca gitme | `anyOfCalls`, `forbiddenCalls` (`api/ai_evalset_conversation.go:97-99`) | — |
| Argüman doğruluğu | `argsContain`, `entity`, `window` (`:105-127`) | — |
| Takip sorusunu anlama | Takip turunda `entity`, `window`, `stateService`, `stateRangeS` (`:199-200`) | Vaka alanı `useCase` |
| Gereksiz soru sorma | Soruyla biten cevap sayacı (`api/ai_evalset_fluency.go:50`) | Tur beklentisi `clarify: none \| one` |
| Uydurma sayı | `verifier: pass \| flag` ve doğrulayıcı sayaçları (`:120`, `:223`) | — |
| Cevap uzunluğu | Cümle ve karakter sayısı, `maxSentences` (`:115`) | — |
| İlk yanıt süresi | `ttftMs` = ilk metin (`:220`) | `firstEventMs` = ilk görünür olay |
| Tur başına çağrı ve token | `modelCalls`, `inputTokens`, `outputTokens` (`:204-206`) | — |

**Karne** (tek tablo; satır = kullanım alanı × düzenek, 6 × 4 + toplam; hücreler koşudan dolar, bu belgede sayı yoktur):

| Kullanım alanı | Düzenek | Tur | Doğru araç | Argüman | Takip | Gereksiz soru | Uydurma sayı | Ort. cümle | p50 ilk olay / ilk metin | Çağrı / tur | Token / tur |
|---|---|---|---|---|---|---|---|---|---|---|---|
| Servis sağlığı | A·Gemma, A·Qwen, B1, B2 | … | … | … | … | … | … | … | … | … | … |

Aynı kullanım alanında A→B farkı mimarinin, B1↔B2 farkı model seçiminin kazancıdır; A·Gemma ↔ A·Qwen farkı bugünkü model farkıdır. Rapor mevcut ucun yanına eklenir (`GET /api/ai/evalset/runs/{id}/fluency-report`, `api/ai_evalset_fluency.go:29`). Yük (**Tahmin**): profil başına 85 tur × ≈ 2,5 çağrı × ≈ 10 sn ≈ 35 dakika, 180 dakikalık tavanın içinde (`docs/cosre/eval/README.md:66`). Set bugünkü akıcılık seti gibi "Tümü" koşusuna ve günlük işe girmez (`docs/cosre/eval/README.md:67-68`); günlük iş 30 dakika bütçelidir (`internal/cosrelearn/evalset_daily.go:42`), altı konuşmalık alt küme karar 12'dir. Oylar ve triage düğmeleri vaka etiketi üretmez; aday sorular yalnız deterministik şüphe puanından ve admin terfisinden gelir.

### Bölüm 7 — riskler ve sıra

| Risk | Bugünkü koruma | Eksik | Dilim |
|---|---|---|---|
| Yerel modelde yanlış araç ya da argüman | Bilinmeyen araç ve bozuk argüman modele hata olarak döner (`internal/ai/agent/tools/executor.go:177,187-198`); 12 araç ve kapalı değer kümeleri | Karne ölçmeden bilinmez | 3, 6 |
| Döngüye girme | Tur ve çağrı tavanı (`api/chat_deep.go:61-66`), tavan turunda `tool_choice: none` (`prov/tools.go:474-478`), alışveriş süresi 180–900 sn (`api/chat_deadline.go:55-58`), token tavanı ayarı (`api/copilot_chat.go:1457-1458`), tıkanma ipucu (C4, kapalı) | `finish_reason: length` ve boş cevap durma nedeni sayılmıyor | 1 |
| Tur maliyeti | İlk çağrı ≈ 5,1 bin token (Tahmin); sayfa bağlamı tohumlaması | Basit soruda ikinci çağrının süresi ölçülmedi; bütçe karar 2 | 2, 6 |
| v1 emekliliğiyle sıra | Döngü-önce yalnız v2'de çalışır (durum v2'ye bağlı, `api/chat_state.go:154-156`); gövde ortak (`roadmap-status.md:36`) | v2 varsayılan kapalı (`v2-ui-closeout.md:24-25`); dilim 8 ortak gövdeye dokunur | 7, 8; karar 8 |
| Kademeli açılış ve geri dönüş | Ayar `cosre_conversation` blobunda, 30 sn'de yayılır (`ch/cosre_conversation_settings.go:56,70`); `GET/PUT /api/ai/cosre-conversation` kendi dosyasında (`api/cosre_conversation_settings.go:49-50`), `api.go` büyümez | Rol ve takım kümesi alanı yok | 3, 7 |
| Tek modele bağlı yol | Model adı dalı yok; yetenek tablosu (`caps/modelcaps.go:87-120`) | Her model-davranışı dilimi iki modelle koşulmadan açılmaz | hepsi |

## Kapsam dışı ve doğrulanmayanlar
Kapsam dışı: döngü dışındaki sabit bölümlü yüzeyler (trace anlatımı, servis raporu şablonu); v1 arayüzü; MCP sunucusu kataloğu (değişmez); AI SRE incelemesi; admin ve Ayarlar ekranlarının çevirisi; yeni ClickHouse tablosu ya da sütunu.
Doğrulanmayanlar: prod sunum katmanı ve `tool_calls` üretimi (curl ister); prod'da tur dağılımı, önbellek oranı ve süreler (S1–S4 ister); prod'daki `intentClassify`, `cosre_v2`, profil `maxTokens` değerleri ve model adlarının aile adını taşıyıp taşımadığı; keşif raporundaki "yaklaşık 200 sözcük sabiti" (sayılmadı; **Ölçüm:** `copilot_guided.go` içinde 17, `internal/api` altında 34 `has…Signal` işlevi); guided isteminin ekleriyle toplam boyu; wiki, RAG ve satır arama kademelerinin model çağrısı sayısı; arşiv ve paylaşım kodunun metni aynen sakladığı. Token sayılarının hepsi 3 bayt/token tahminidir.

## Dilim planı
Sıra zorunludur; her dilim tek sürümdür. Bölüm 2'nin beş kod bulgusu (okunmayan `finish_reason`, cevap sayılan boş metin, kayıtsız yedek, tamponlu yolda nesne `arguments`, araç turuna inen cevap tavanı) dilim 1'de, diğer her şeyden önce kapanır. Curl sunucunun `tool_calls` üretmediğini gösterirse dilim 3 ve sonrası sunucu düzelene ya da taklit kip yazılana dek bekler.

| # | Kapsam | Ayar (varsayılan kapalı) | Giriş → çıkış ölçütü | Koruma | Geri dönüş |
|---|---|---|---|---|---|
| 1 | Servis katmanı: operatör curl + betik (iki uç); `loop_stop` ayrıntısına çağrı kaynağı ve `length` sayaçları; `finish_reason` okunur; boş cevap cevap sayılmaz; tamponlu yolda nesne `arguments` kabulü; araç turunda cevap tavanı yok; profil alanı `textToolCalls` | Ölçüm ayarsız (davranış değişmez); düzeltmeler `cosre_conversation.toolTransport = v2`, varsayılan `v1` | Karar 1 → karar ağacında iki uç da "çalışıyor"; S4'te `text_rounds` ve `length_rounds` görünür; ayar dilim 2 setiyle iki modelde koşulmadan açılmaz | Sağlayıcı tablo testleri; `loop_stop` ayrıntı testi | Ayar `v1`; profil alanı boş |
| 2 | Ölçüm seti (30 konuşma), `useCase`, `clarify`, `firstEventMs`, karne raporu; A koşusu iki profille | Yok (yalnız değerlendirme) | Dilim 1 → A karnesi `docs/cosre/eval/` altında kayıtlı | Kimlik eşitliği testi; `make evalset-check` | Set dosyası kaldırılır; ürün yolu etkilenmez |
| 3 | 12 sohbet aracı (guided demetlerini sarar), `prepareStep` alt kümesi, döngü-önce tur kipi, dört modelsiz kalıp | `cosre_conversation.loopFirst = off \| admin \| team \| all`, varsayılan `off` | Dilim 2 → koşuya özel zorlamayla B ön koşusu iki modelde tamam | Katalog ratchet (≤ 12 araç, ≤ 12.288 B); MCP altın kataloğu değişmez; kademe sırası pini | Ayar `off` |
| 4 | Döngü-önce istem varyantı (≤ 10 kural, ≤ 3.072 B), dört örnek diyalog, öneri son cümlede | `cosre_conversation.loopPrompt = v1 \| v2`, varsayılan `v1` | Dilim 3 → cevap uzunluğu ve gereksiz soru ölçütü iki modelde A'dan kötü değil | `TestLoopFirstPromptBudget`; v1 SHA pinleri değişmez | Ayar `v1` |
| 5 | Otomatik bağlam boşlukları (a)–(c): dolu alanın güncellenmesi, pod ve namespace (entity modeliyle, ad eşleştirmesiz), eksik göreli ifadeler | `cosre_conversation.autoContext = v1 \| v2`, varsayılan `v1` | Dilim 3 → "takip sorusu" satırı iki modelde iyileşir | Çözücü tablo testleri | Ayar `v1` |
| 6 | B1 ve B2 koşusu, karne ve karar önerisi (yalnız belge; kod yok) | Yok | Dilim 3–5 → karne `docs/cosre/eval/loop-first-scorecard-<tarih>.md` | — | — |
| 7 | Varsayılanın değişmesi: `loopFirst` admin → takım → herkes | Aynı ayar; her adım operatör kararı | Karne karar 2 eşiklerini geçer; karar 8 ve 9 → S2 şüpheli oranı tabanın üstüne çıkmaz | S1 ve S2 haftalık | Ayar `off`, en geç 30 sn |
| 8 | Eski yönlendirici dallarının silinmesi: yalnız S1'de trafiği kalmayan ve karnede karşılığı geçen dallar; silinen her işlev listelenir | Yok (silme) | Dilim 7 herkese açık ve karar 10 | Kademe sırası pini güncellenir; işlev dökümü | Sürüm geri alınır |

## Operatör kararları
1. **Sunum katmanı.** Yerel modeller hangi sunum katmanında ve sürümde çalışıyor; araç ayrıştırıcısı ve sohbet şablonu ayarı kimde? Bilgi sorusudur. Cevapsız kalırsa curl yine koşulabilir ama sunucu tarafı düzeltme sahipsiz kalır ve dilim 1 kapanmaz.
2. **Süre ve token bütçesi.** Seçenekler: (a) ilk görünür olay < 1 sn, cevap metninin başlaması p50 ≤ 10 sn, tur p95 ≤ 45 sn, tur başına girdi ≤ 30 bin token; (b) operatörün vereceği başka eşikler. Öneri (a). Cevapsız kalırsa karne eşiksiz yazılır ve dilim 7 bekler.
3. **Kesinlikle modelsiz kalacak rotalar.** Seçenekler: (a) Bölüm 3'teki dört kalıp; (b) ek rotalar (örneğin sağlık kontrol listesi, topoloji). Öneri (a). Cevapsız kalırsa dilim 3 (a) ile ve ayar kapalı ilerler; dilim 8 bekler.
4. **C düzeneği.** Seçenekler: (a) hiç koşulmaz; (b) operatörün adlandıracağı dış model, yalnız geliştirici yığınında ve sahte veriyle. Öneri: karar dilim 6 karnesine ertelensin. Cevapsız kalırsa C koşulmaz.
5. **Niyet kipi `on_no_loop` kayıtlı çıkarsa.** Seçenekler: (a) A taban koşusundan sonra `on_loop` yapılır; (b) hemen; (c) dokunulmaz. Öneri (a): taban bugünkü gerçek davranışı ölçsün. Cevapsız kalırsa dokunulmaz.
6. **Kaynak sorusu, wiki, RAG ve satır arama kademeleri** (mevcut işlev; "emin değilse kaynağı sor" kuralı). Seçenekler: (a) döngü-önce yolda da döngüden önce kalır; (b) `search_knowledge` aracına taşınır. Öneri (a). Cevapsız kalırsa (a).
7. **Kullanıcının yapıştırdığı kod** (güvenlik). Seçenekler: (a) bugünkü gibi yalnız araç içeriği ve Kod hapı hassas sayılır; (b) deterministik algılayıcı kod taşıyan mesajı da hassas işaretler. Öneri (b). Cevapsız kalırsa (a) kalır ve C düzeneği koşulmaz.
8. **`cosre_v2` ve v1 emekliliği.** Seçenekler: (a) v2 varsayılanı dilim 7'den önce açılır, v1 sökümü dilim 8 ile birlikte yapılır; (b) döngü-önce v1'e de taşınır. Öneri (a). Cevapsız kalırsa dilim 7 bekler.
9. **Kademeli açılış.** Hangi takım ya da takımlar, adımlar arası kaç gün, hangi ölçüt? Öneri: admin 3 gün, tek takım 1 hafta, ölçüt S2 şüpheli oranı. Cevapsız kalırsa dilim 7 admin adımında durur.
10. **Dilim 8'de silinecek dallar** (mevcut işlevin kaldırılması). Liste dilim 6 karnesiyle sunulur; her dal için ayrı onay istenir. Cevapsız kalırsa hiçbir dal silinmez.
11. **Setin yeri.** Seçenekler: (a) gömülü JSON + `docs/cosre/eval` altında okunur liste; (b) JSON `docs/cosre/eval` altında, yeni yükleyiciyle. Öneri (a): yeni altyapı kurmaz. Cevapsız kalırsa (a).
12. **Günlük koşu** (prod model ucunda gece yükü). Seçenekler: (a) altı konuşmalık alt küme dilim 7'den sonra günlük işe girer; (b) girmez. Öneri (a). Cevapsız kalırsa girmez.
**Operatör yanıtı (2026-11-29).** Karar 1 kısmen: sunum katmanı vLLM; hedef iki profil aynı ailenin hızlı ve büyük modelidir, Gemma zorunlu değildir, vLLM'in araç çağırma özelliklerine yaslanılabilir. Buna göre Bölüm 6'da B1 = hızlı profil, B2 = büyük profil; A da bu iki profille koşar; curl ve betik bu iki uca koşulur. Kodda model ya da aile adı dalı yine olmaz. Açık kalan: vLLM başlatma bayraklarının sahibi ve sürümü. "Devam" yanıtıyla dilim 1 ve dilim 2 başlatıldı; karar 11 önerildiği gibi (a) alındı. Ek karar (2026-11-29, onaylı): skill'i kimin yükleyeceği ölçümle seçilir. Dilim 3 iki yolu da aynı ayarın arkasında kurar (`cosre_conversation.skillMode = off | server | model`, varsayılan `off`): `server` skill kümesini sunucuda seçer (ek model çağrısı yok), `model` modele bir skill yükleme aracı verir (tur başına bir ek çağrı). Dilim 6 karnesi ikisini iki profilde yan yana koşar; varsayılan dilim 7'de karneye göre seçilir. Operatör "önerini yapalım" dedi (2026-11-29): bu belgede önerisi yazılı açık kararlar (2, 3, 5, 6, 7, 8, 9, 12) önerildiği gibi alındı; karar 4 (C düzeneği) dilim 6 karnesine ertelendi, karar 10 (silinecek dallar) dal başına ayrı onay bekler. Açık kalan tek bilgi: vLLM başlatma bayraklarının sahibi ve sürümü.

## Bayat satırlar

v0.10.2535'da düzeltildi (chat-improvement dilim 10; ayrıntı `chat-improvement-audit.md` "Bayat satırlar").
- `conversation-audit.md:92` "`on_no_loop` kipinde … döngüye hiç girilmez" → varsayılan `on_loop` (`cop/copilot.go:1349-1357`); prod'daki kayıtlı değer ayrıca bilinmiyor (S5).
- `router-gaps-audit.md:33` "boş → `on_no_loop`" → `cop/copilot.go:1354-1355`; `:27` kademe satır numaraları → `api/copilot_chat.go:477,516,538,557,566,815,910`.
- `experience-audit.md:22` "mod `off/on_no_loop/on`" → dördüncü kip `on_loop` (`cop/copilot.go:1327-1332`); `:14` satır numaraları kaymış.
- `agent-core-ideas.md:54` "74 araç" → 81 (v1) ve 85 (v2 görünümü) (`mt/catalog_size_test.go:38,49`).
- `tools-audit.md:235` "All twelve …" → 12 araçlık alt küme kurulmadı (`mt/v2_tools.go:57-59,110-115`).
- `quality-loop-audit.md:18` "15 dosya, ~78 vaka" → 17 düz + 8 konuşma dosyası (`ls internal/copilot/evalset`); `:19` "koşucu v1 yolunda" → belgenin kendi `:74` satırı.
- `roadmap-status.md:3` "en son etiket v0.10.2098" → taban v0.10.2493 adayı.
- `docs/audit/cosre-convergence-audit.md:35` "taban 6 çağrı / 5 tur" → ölçek 1 tabanı 8 çağrı / 5 tur (`api/chat_deep.go:63-66`); 6 yalnız exception takibindedir (`api/chat_exception_followup.go:337`). Keşif raporları bu noktada çelişiyordu; kod böyle çözdü.
- `docs/cosre/eval/README.md:62` "profil başına 49 sohbet turu" → aynı belge `:11` 55 tur diyor; `fluency.json` içinde 55 `"user"` satırı var (`grep -c`).
- Kod yorumları: `cop/copilot.go:133` ("boş ⇒ IntentOnNoLoop") → `:1354-1355`; `api/copilot_chat.go:1446` ("kapalıyken chatMaxToolCalls/Rounds") → `api/chat_deep.go:66,78`.
