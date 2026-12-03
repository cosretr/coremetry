# CoSRE sohbeti: iyileştirme alanları — Faz 0 audit

Tarih 2026-12-03. Taban `v0.10.2531` (`1a0ff6198`). Salt okunur; kod değişmedi.
Amaç: CoSRE sohbetinde sıradaki iyileştirme dilimlerini seçtirmek.
Önce okunanlar: `docs/cosre/` altındaki on iki belge (conversation, loop-first audit + spec, router-gaps,
tools, quality-loop, interaction, chat-ui, sre-evidence, experience, agent-core-ideas, investigation-design)
ve `docs/DECISIONS.md` 2026-11 / 12 başlıkları.

Yöntem: keşif altı salt-okur ajanla yapıldı (önceki belgeler, tur akışı, model döngüsü, cevap doğruluğu,
ölçüm, arayüz); belgeyi ana oturum yazdı. **✔** işaretli satırları ana oturum kodda kendisi okudu. İşaretsiz
`dosya:satır` atıfları ajan raporundan gelir. **aday** = koddan okundu ama çalıştırılarak doğrulanmadı.
**ölçülmedi** = prod verisi ya da gerçek model gerekir; bu oturumda ikisine de erişim yoktu.
Kısaltma: `api/` = `internal/api/`, `mcp/` = `internal/mcptools/`, `ch/` = `internal/chstore/`,
`learn/` = `internal/cosrelearn/`, `fe/` = `frontend/src/`.

## Özet

Sohbetin mekanizması zengin: kural tabanlı yönlendirici, döngü-önce yol, skill kipi, konuşma durumu, sayı ve
ad doğrulayıcısı, kanıt zarfı, 170 vakalık değerlendirme kümesi, başarısız tur kuyruğu. En önemli bulgu,
eksiğin yeni mekanizma olmadığıdır: var olanların çalıştığı görülemiyor. Bugünkü varsayılan yol (döngü-önce,
yeni araç taşıma biçimi, skill kipi, bu sürümdeki argüman doldurma) gerçek modelle ölçülmeden açıldı; günlük
otomatik koşu bu yolu kapsamıyor; repoda kayıtlı tek gerçek model sonucu 2026-10-23 tarihli (55/67). Her
turda yazılan döngü künyesinin neredeyse tamamını ve doğrulayıcı sayaçlarını hiçbir ekran okumuyor. Bunun
üstüne bütün bu yol bir admin bayrağının arkasında ve bayrağın koddaki varsayılanı kapalı; prod'daki değeri
bilinmiyor. İkinci grup bulgu somut doğruluk ve dayanıklılık açıkları: "sorun yok" türü olumsuz iddiayı
hiçbir sunucu denetimi yakalamıyor, yeniden denenebilir araç hatasından sonra aynı çağrı reddediliyor, süre
dolunca toplanan kanıt cevaba dönmüyor, bağlantı kopunca arayüz yeniden bağlanmıyor. Önerilen karar: önce üç
ölçüm dilimi (döngü paneli, günlük koşunun varsayılan yolu kapsaması, başarısız tur kapsamı), onlarla
birlikte düşük riskli doğruluk düzeltmeleri; kapalı duran özelliklerin (kanıt blokları, üslup) açılması ve
v1'in emekliliği bu ölçümlerden sonra.

## Bugünkü durum

### 1. Yol ve bayraklar

- v1 ve v2 aynı gövdeyi çağırır (`api/copilot_chat.go:234`); v2 ucu bayrak kapalıyken 404'tür
  (`api/cosre_v2_chat.go:41`). Bayrak `cosre_v2`, bozuk ya da boş blob **kapalı** sayılır
  (`api/cosre_v2_flag.go:50-56` ✔); arayüz bayrak açık değilse her yüzeyde v1'i seçer
  (`fe/lib/cosre/pickChatImpl.ts:12-13` ✔). Prod'daki değer: **ölçülmedi**.
- Konuşma durumu, döngü-önce, skill kipi, takılma ipucu, cevap dikişi, doğrulayıcı ve argüman doldurma
  yalnız v2 turunda koşar (`api/chat_state.go:154`, `api/chat_loop_first.go:105`,
  `api/answer_verify_turn.go:86-99`). v1 turunda yalnız trace takibindeki eski sayı uyarısı vardır
  (`api/chat_trace_followup.go:358`).
- `cosre_conversation` varsayılanları (`ch/cosre_conversation_settings.go:545-553` ✔): açık gelenler `state`,
  `verification=enforce`, `loopFirst=all`, `loopPrompt=v2`, `toolTransport=v2`, `skillMode=server`,
  `storedResults`, `parallelTools`, `toolResultFence`, `stuckHint`, `followUps`, `fastThinking`,
  `argFill=on`. **Kapalı gelenler:** `evidence=off` (kanıt blokları ve kapsam kararı), `style` (üslup ve
  uzunluk tavanı), `interaction=off` (eylem kartları, imzalı öneri çipleri), `externalToolApproval`.
- Etkisiz ya da ulaşılamayan ayar ve yollar (hepsi **aday**):
  - `bannedPhrases` yalnız `style` açıkken okunur (`api/answer_seam.go:192,279`); varsayılanda yazılabilir
    ama etkisiz.
  - `skillShadow` varsayılan açık ama döngü-önce turda kapalı (`api/chat_skill_shadow.go:60`);
    `loopFirst=all` iken ölçmek istediği ana yolda kayıt üretmez.
  - Alt-soru planı yalnız niyet sınıflandırıcısından gelir (`api/copilot_intent.go:437`); döngü-önce tur
    sınıflandırıcıyı atlar (`api/copilot_chat.go:868`), bu yüzden plan bloğu varsayılan yolda oluşmaz
    (`api/chat_complexity.go:119-170`).
  - Döngü-önce tur, klasik "guided önce" sırasını ikinci bir yönlendirici çağrısıyla taklit eder
    (`api/chat_loop_first.go:434,441`); iki karar ayrışabilir.

### 2. Model döngüsü

- Bütçe: taban 8 çağrı / 5 tur, tavan 14 / 8 (`api/chat_deep.go:61-79`, `api/copilot_chat.go:64`). Sağlayıcı
  çağrısı 180 sn, alışveriş 180–900 sn (`api/chat_deadline.go:52-58`), araç 20 sn (`internal/mcp/toolerr.go:240`),
  `query_*` okumaları 10 sn (`mcp/cosre_query.go:66`). Paralel en çok 4 salt-okur çağrı
  (`api/chat_parallel_tools.go:46`).
- Araç sonucu tavanı v2'de **2048 B × kanıt ölçeği** (`api/ai_loop_budget_settings.go:40` ✔); ölçek yalnız
  Qwen kartında 1'den büyük (`internal/ai/modelcaps/tuning.go:161-166`), öteki modellerde 2 KB. Kırpılan
  sonuç `read_stored_result` ile okunur (512 KiB, 32 ref; `api/chat_stored_results.go:60-61`). Kırpılan
  sonuç oranı ve bu okumaların bütçeden yediği pay: **ölçülmedi**.
- Aynı araç + argüman ikinci kez koşmaz; işaret çağrı koşmadan ÖNCE konur
  (`internal/ai/agent/tools/executor.go:203` ✔). `backend_unavailable` ipucu ise modele "BİR kez daha dene"
  der (`internal/mcp/toolerr.go:162-164` ✔). Model söyleneni yaparsa `repeated_call` alır ve bu, başarılı bir
  sonuç yokken "önbellekten" diye gösterilir (`api/chat_free_calls.go:~104`). **aday** (çalıştırılmadı).
- İptal ya da süre dolunca model yeniden çağrılmaz, kullanıcı yalnız hata cümlesi görür
  (`api/copilot_chat.go:2107-2115` ✔). Çağrı ya da tur tavanında araçsız bir "en iyi çaba" turu vardır
  (`api/copilot_chat.go:2132-2200`); süre tavanında yoktur, toplanan kanıt cevaba dönmez.
- Bağlam taşmasında geçmiş yarıya indirilip bir kez yeniden denenir (`api/chat_overflow.go:56-80`); tutulan
  dilimin kullanıcı sorusunu içerdiğini pinleyen test yok. **aday**.
- Sohbette araç argümanı şema doğrulaması `warn` kipinde (`ch/ai_toolarg_settings.go:51` ✔): yanlış tipli ya
  da eksik argümanlı çağrı koşar ve bütçeden düşer.
- Takılma ipucu her neden için alışverişte bir kez verilir (`internal/ai/agent/tools/stuck.go`). `query_*`
  zarfındaki `{ok:false}` sonuç araç hatası sayılmaz (`mcp/cosre_query.go:58-62`); bunun boş-sonuç serisi
  sayımına girip girmediği: bakılmadı.
- Yedek model yok; ağ geçidi hatasında alışveriş başına tek yeniden deneme (`api/chat_round_retry.go:32`).
  Profil grubu yedeği: bakılmadı.
- İlk görünür olay için bütçe ya da alarm yok; `ttft_ms` yazılıyor (`internal/copilot/loop_usage.go:28`).

### 3. Cevabın doğruluğu

- Doğrulayıcı sayı, yüzde, süre, saat, tarih, ad ve 20 rune'dan uzun alıntıyı araç çıktısının TAM haliyle
  karşılaştırır (`api/answer_verify.go:49-56`, `api/answer_verify_turn.go:19-23`). `enforce` kipinde
  uyuşmayan değerin yanına işaret ve cevabın sonuna tek dipnot koyar; yeniden yazdırma yalnız Derin kipte
  (`api/answer_seam.go:261-382`).
- **Olumsuz iddia denetlenmiyor.** "Sorun yok", "hata yok", "log yok" cümlesini yakalayan sunucu denetimi
  yok; koruma araç sonucundaki not (`internal/sourcestate/sourcestate.go:43-45,270-290`) ve istem
  cümlelerinden ibaret (`internal/copilot/prompts.go:2912-2917,3502`). Kaynak durumu (boş, kısmi, kırpık,
  erişilemedi) turda zaten yapısal olarak var; cevapla karşılaştırılmıyor.
- Türetilmiş değer (toplam, fark, oran) ne doğrulanmış ne uyuşmaz sayılır, işaretlenmez
  (`api/answer_seam.go:30-33`).
- Cümle düzeyinde kanıt bağı yok (`api/chat_evidence_policy.go:19-22`).
- Link: yalnız mutlak ve uydurma host'lu linkler düzeltilir (`api/chat_answer_links.go:123-189`); modelin
  yazdığı kök-göreli link (`/traces?service=…`) doğrulamadan geçmiyor görünüyor. **aday**.
- Sistem istemi yaklaşık 20 parçadan birleşir (`api/copilot_chat.go:1349-1387`); gerçek boyut çalışma
  zamanında `ai_calls.loop_system_bytes` kolonunda (`ch/ai_calls.go:98`), prod değeri **ölçülmedi**.
- Dil kuralı tek: "Her zaman Türkçe yanıt ver" (`internal/copilot/prompts.go:42-44`); arayüz metinleri de
  sabit Türkçe (`fe/components/ai/capabilityHints.ts:22`).
- Araç çıktısındaki talimata karşı kural ve çit var, varsayılan açık (`internal/copilot/prompts.go:2483-2490`,
  `internal/copilot/tool_result_fence.go:30-60`); tek-atış "explain" yüzeylerinde yok (bilinçli sınır,
  `prompts.go:2475-2481`).

### 4. Ölçüm

- Kümeler (`internal/copilot/evalset/embed.go:21-35`): üst düzey 100 vaka; konuşma kümeleri 70 konuşma /
  180 tur (döngü-önce 30 / 86); gerçek sorulardan 27. Sayım: JSON dosyaları python ile sayıldı.
- **Günlük koşu yalnız üst düzey 100 vakayı ve kabul edilmiş adayları koşar** (`api/ai_evalset_daily.go`,
  `docs/cosre/eval/README.md`); döngü-önce, konuşma ve gerçek kümeler yalnız elle seçilince koşar. Bugünkü
  varsayılan yolun gerilemesi kendiliğinden görünmez.
- Repoda koşu sonucu yok: `docs/cosre/eval/` içinde yalnız `README.md` ve `loop-first-set.md`. Kayıtlı tek
  sayı 2026-10-23 prod koşusu, 55/67 (`docs/DECISIONS.md:10392-10394`). loop-first audit'in istediği karne
  (`docs/cosre/loop-first-audit.md:237-243,270`) dosya olarak yok.
- Rubrik deterministik ve kapı değil (`internal/ai/evalrubric/rubric.go:19-31,75`); CI'daki `cosre-contracts`
  yalnız sözleşme ve şema sınar. Cevap kalitesi gerilemesini yakalayan otomatik kapı yok (bilinçli karar,
  `docs/cosre/quality-loop-audit.md` §2).
- Döngü-önce yolda karşılığı olmayan beklentiler "uygulanamaz" sayılıp paydadan düşer
  (`api/ai_evalset_lfmap.go:209-211,453`): iş kodu vakaları (6) ve kaynak kod yasağı o yolda ölçülmüyor.
- Çevrimdışı ölçümler (bu oturumda koştu): skill seçici `zero_miss=165/166`, katalog baytı bugünün %43'ü
  (`api/chat_skill_select_test.go:248`); yuva çıkarıcı 33 / 33 (`api/chat_slots_test.go:122`). İkisi de
  yalnız kural katmanını sınar; modelin aracı ve argümanı doğru seçtiğini göstermez.
- **Yazılıp okunmayan kayıtlar:**
  - `loop_stop` künyesi her turda `cosre_signals` tablosuna yazılır (`api/chat_exchange.go:583`); okuyan tek
    yer başarısız tur dedektörü ve yalnız `stop ∈ {round_cap, call_cap, token_budget}` ile `overflow`
    alanları (`learn/failed_turns.go:339` ✔, `learn/loop_stop.go:322-335`). Tur ve çağrı sayısı, şema baytı,
    skill ıskaları, doldurmalar, takılma, kesik / metin / çağrısız tur sayaçları hiçbir uçta ya da ekranda
    yok. Ayrıntı 512 B'ta kırpılır (`api/cosre_quality.go:37`); sona yazılan alanlar uzun künyede düşer.
  - `cosre_interactions.verify` kolonu yalnız yazılıyor; `ch/` altında okuyan sorgu yok (✔ grep).
  - Kesik ve boş biten turlar başarısız tur kuyruğuna terfi etmiyor (`learn/loop_stop.go:33-40`); kesik
    final cevap `status=ok` kalıyor (`api/chat_tool_transport.go:133-146`).
- Kayıtlı bir prod sohbetini yeni sürümle yeniden koşup notlayan düzenek yok; "replay" adını taşıyanlar
  Problem araştırması ve ML içindir (`api/sre_replay.go`).

### 5. Arayüz

- Bağlantı kopunca yeniden bağlanma yok (`fe/lib/cosre/useCosreChat.ts:101`); hata eşlemesi yalnız 429,
  zaman aşımı ve bağlantı reddini tanır (`fe/lib/aiErrors.ts:5-15`), ötekiler ham basılır. Çevrimdışı
  durumu için kod yok.
- Kayıt yalnız tur bitince ve hatasız turda yazılır, kayıt hatası sessiz yutulur
  (`fe/lib/cosre/useConversation.ts:41-57`); akış sırasında sayfa yenilenirse tur kaybolur.
- Hatasız ama metinsiz biten tur için arayüzde özel metin yok (`fe/components/ai/ChatBubble.tsx:1096`).
  Sunucu v2'de bu durumda bir cümle gönderiyor (`api/chat_tool_transport.go:113-126`); arayüzde boş balon
  kalıp kalmadığı ekranda doğrulanmadı. **aday**.
- Tavana varan turda "devam et" eylemi yok; yalnız son soru düzenlenebilir
  (`fe/components/cosre/conversation/MessageList.tsx:122`).
- Zaman aralığı ve ortam için seçici yok; ekrandan türeyen çip yalnız kaldırılabilir
  (`fe/components/ai/ChatContextBar.tsx`). Tam sayfa kipinde ekran bağlamı gösterilmez.
- Paylaşım sayfası yalnız düz markdown çizer; kanıt kartları ve adımlar paylaşımda yok
  (`fe/pages/CoSREShared.tsx:41-55`).
- Mesaj listesi sanallaştırılmıyor (`MessageList.tsx:120`), akışta kısma yok; etkisi **ölçülmedi**.
- v1 kabuğu duruyor (`fe/components/CopilotChat.tsx`, 916 satır) ve v2 başlık, composer ve geçmiş panelini
  ondan içe aktarıyor (`fe/components/cosre/conversation/CosreChatV2.tsx:80`).
- Testi olmayan durumlar: akış ortasında kopma, boş tur, tur / çağrı / token tavanı durmaları, tam sayfa
  varyantı, paylaşım sayfası; `e2e/` altında sohbet senaryosu yok.

### 6. Önceki belgelerden hâlâ açık olup bu belgeyle kesişenler

- loop-first dilim 5: göreli tarih ifadeleri ("geçen salı", "3 gün önce") tanınmıyor; pod ve namespace
  araç sonucundan duruma yazılmıyor (`docs/cosre/loop-first-audit.md:202,269`). Pod'un ekran bağlamından
  gelen kısmı v0.10.2531'de kapandı; sorudan pod çıkarma hâlâ yok.
- Soru biçimli öneri ("bakayım mı") duruma yazılmıyor (`docs/cosre/loop-first-spec.md:154,204`).
- loop-first dilim 6 karnesi ve dilim 7 kademeli açılış atlandı (`docs/DECISIONS.md:16376`).
- investigation-design §6 operatör açma sırası (üslup → doğrulama → kanıt gölge → açık → ikinci profil):
  yapıldığı belgelerden anlaşılmıyor (`docs/cosre/investigation-design.md:227-233`).
- v1 emekliliği P1 / P2 (`docs/cosre/v2-ui-closeout.md:21-34`).

## Seçenekler ve önerilen karar

**Seçenek A (önerilen): önce gör, yanında düşük riskli düzeltmeler.** Dilim 1–3 ölçümü kapatır; dilim 4–7
bağımsız doğruluk ve dayanıklılık düzeltmeleridir ve ölçümü beklemez. Kapalı özelliklerin açılması ve v1
emekliliği dilim 1–2'nin sayılarından sonra karara bağlanır. Maliyet: yedi küçük sürüm. Risk: görünür yeni
özellik ilk turlarda az; karşılığında sonraki her kararın sayısı olur. Gerekçe: on iki belgenin ortak açık
maddesi ölçümün koşmamış olması; bugün bir dilimin sohbeti iyileştirdiği ya da bozduğu gösterilemiyor.

**Seçenek B: özellikleri hemen aç.** `evidence=on`, `style=on`, `cosre_v2` varsayılan açık. Maliyet düşük
(ayar). Risk yüksek: `evidence=on` kapsam dışı çağrıyı reddeder (`api/chat_scope_decision.go`); yanlış red
oranı bilinmiyor (`docs/cosre/investigation-design.md:249`), üslup kuralının kalıp oranına etkisi ölçülmedi.

**Seçenek C: yalnız arayüz cilası.** Dilim 7 ve 11. Görünür ama cevabın doğruluğuna dokunmaz.

## Kapsam dışı

- Problem araştırması (AI SRE döngüsü), giriş özeti, tek-atış "explain" yüzeyleri, RAG ve wiki arka uçları.
- Yeni araç ve yeni skill; büyük model setindeki `search_logs`, `search_traces`, `query_metric`
  derinleştirmesi (ayrı küçük dilim, audit gerektirmez).
- Model seçimi ve görev bazlı model yönlendirme.
- Admin ve Settings ekranlarının çevirisi (operatör kararı 2026-11-17).
- Prod verisiyle doğrulama: bu belgedeki "ölçülmedi" satırları dilim 1–2 çıktısıyla kapanır.

## Dilim planı

Her dilim tek sürüm ve bağımsız gönderilebilir; bağımlılık "giriş ölçütü"nde yazılı.

| # | Kapsam | Giriş ölçütü | Çıkış ölçütü | Koruma | Risk |
|---|---|---|---|---|---|
| 1 | Döngü sağlığı: `loop_stop` alanları ve `verify` sayaçları için okuma ucu + `/ai` paneli (tur / çağrı dağılımı, durma nedenleri, skill ıskaları, doldurmalar, kesik ve boş tur, doğrulayıcı payı); künyede kritik alanlar 512 B içinde kalacak sıra | yok | Panel son 7 günü gösterir; yazılan her alan okunur | Yazım ↔ ayrıştırma gidiş-dönüş testi; "okunmayan alan" ratchet'i | Düşük; yalnız okuma |
| 2 | Günlük koşu varsayılan yolu kapsar: döngü-önce 30 konuşma + gerçek 27 + v0.10.2531 detay sorularından ajan vakaları (beklenen araç ve argüman); sonuç trendi panelde | Karar 2 | Günlük koşuda döngü-önce geçme oranı ve "doğru araç" sütunu görünür | Fikstür şema testi; küme sayısı pini | Prod modele ek gece yükü |
| 3 | Başarısız tur kapsamı: kesik, boş ve süre dolması durmaları kuyruğa terfi eder; döngü-önce yolda "uygulanamaz" vaka sayısı karnede ayrı satır | yok | Kuyrukta üç yeni gerekçe; karnede atlanan sayı | Gerekçe kodu tablosu testi | Düşük; kuyruk büyüyebilir |
| 4 | Olumsuz iddia denetimi: cevapta "sorun / hata / log yok" kalıbı varken turdaki kaynak durumu boş, kısmi, kırpık ya da erişilemedi ise işaretle; önce yalnız kayıt | Karar 3 | Gölge sayaç panelde (dilim 1 varsa); açılınca dipnot | Kalıp tablosu + yanlış pozitif testleri; kapalıyken bayt eşitliği | Yanlış pozitif; gölgeyle sınırlı |
| 5 | Döngü dayanıklılığı: yeniden denenebilir hatadan sonra aynı çağrıya bir kez izin; süre dolunca modelsiz kanıt özeti cevap olur; bağlam taşmasında sorunun korunduğunu pinleyen test ve gerekirse düzeltme | Karar 4 (yalnız özet kısmı) | Üç durumun testi yeşil | Executor ve taşma testleri | Orta; döngü gövdesi |
| 6 | Link doğrulama: modelin yazdığı kök-göreli link, kanıt linki eşlemesinden geçmiyorsa sökülür ya da doğrulanmış linkle değişir | yok | Uydurma göreli link cevapta kalmaz | Link tablosu testi | Düşük; geçerli link sökülebilir |
| 7 | Arayüz dayanıklılığı: kopma ve çevrimdışı için Türkçe metin + yeniden dene; boş tur metni; kayıt hatası görünür; tavanda "devam et" çipi; eksik durum testleri | yok | Beş durumun bileşen testi | vitest + axe | Düşük |
| 8 | Bağlam: göreli tarih ifadeleri; sorudan pod (entity modelinden doğrulanarak); soru biçimli önerinin duruma yazılması | yok | Çevrimdışı tabloda yeni satırlar | Yuva ölçüm tablosu genişler | Orta; yanlış çıkarım |
| 9 | Araç sonucu tavanı: dilim 1 sayılarına göre karar (taban artışı, araç başı özet-önce düzeni ya da olduğu gibi) | Dilim 1 + bir hafta veri | Kırpılan sonuç oranı hedefin altında | Katalog ve bütçe pinleri | Bağlam baytı artar |
| 10 | Temizlik: bayat yorumlar (aşağıda); ölü ayar ve yollar için karar 7'nin uygulanması | Karar 7 | Bayat satır listesi boş | Mevcut testler | Düşük |
| 11 | v1 emekliliği: `cosre_v2` varsayılan açık (P1), sonra v1 kabuğunun sökümü (P2) | Karar 1; dilim 2 sayıları | v1 yolu ve kabuğu yok | İşlev dökümü + eşleme (işlev kaybı kuralı) | Yüksek; iki ayrı sürüm |
| 12 | Kapalı özelliklerin açılması: `evidence` gölge → açık, `style` | Karar 5; dilim 1–2 | Ayar varsayılanı değişir | Kapalıyken bayt eşitliği testleri | Orta; yanlış red |

Önerilen sıra: 1 → 3 → 2 → (5, 6, 7 birlikte tek tur) → 4 → 8 → 9 → 10 → 12 → 11.

## Operatör kararları

1. **`cosre_v2` bayrağı prod'da açık mı; varsayılanı açık yapılsın mı?** Seçenekler: (a) açık yap ve v1'i
   emekliye ayır, (b) bayrak kalsın. Öneri (a), dilim 2 sayılarından sonra. Cevapsız kalırsa dilim 11 bekler;
   ayrıca v2'ye özel bütün dilimlerin (4, 5, 8, 12) prod etkisi belirsiz kalır.
2. **Günlük koşuya döngü-önce, gerçek ve detay vakaları eklensin mi?** Prod modele gece ek istek gider
   (180 tur + 27 + yaklaşık 33 vaka; çağrı sayısı ölçülmedi, günlük hakem tavanı `quality-loop-audit.md:93`
   aşılabilir). Seçenekler: (a) hepsi her gece, (b) haftada bir, (c) yalnız elle. Öneri (a), sistemin en boş
   saatinde. Cevapsız kalırsa dilim 2 bekler.
3. **Olumsuz iddia denetimi nasıl açılsın?** (a) önce yalnız kayıt, bir hafta sonra sayıya bakıp dipnot;
   (b) doğrudan dipnot. Öneri (a). Cevapsız kalırsa dilim 4 bekler.
4. **Süre dolunca modelsiz kanıt özeti cevap olarak gösterilsin mi?** Bugün yalnız hata cümlesi çıkıyor.
   Öneri evet. Cevapsız kalırsa dilim 5'in bu kısmı bekler; öteki iki kısmı gider.
5. **`evidence` ve `style` ne zaman açılsın?** (a) `evidence=shadow` hemen (yalnız kayıt), açma kararı
   sayıyla; (b) ikisi de kapalı kalsın. Öneri (a). Cevapsız kalırsa dilim 12 bekler.
6. **İngilizce arayüz kullanan için sohbet dili ne olsun?** Bugün istem ve arayüz metni sabit Türkçe.
   (a) Türkçe kalsın, (b) arayüz diline göre. Önerim yok; kullanıcı kitlesini bilmiyorum. Cevapsız kalırsa
   hiçbir dilim beklemez.
7. **Ölü ayar ve yollar:** `skillShadow` (döngü-önce turda kayıt üretmiyor), `bannedPhrases` (üslup
   kapalıyken etkisiz), alt-soru planı (varsayılan yolda oluşmuyor). Her biri için: kaldır / varsayılan
   yola bağla / olduğu gibi bırak. Öneri: `skillShadow` kaldırılsın (skill kipinin kendi kaydı var), plan
   için önce dilim 1'in sayısı, `bannedPhrases` karar 5'e bağlı. Mevcut işlevin kaldırılması olduğu için
   cevapsız kalırsa dilim 10'un bu kısmı bekler.
8. **Paylaşım linkinde kanıt kartları da görünsün mü?** Kayıt biçimi değişir. Öneri: şimdi değil.
   Cevapsız kalırsa hiçbir dilim beklemez.

## Kararlar (operatör, 2026-12-03)

Operatörün cevabı kısa; "önerin" yazan maddelerde yukarıdaki öneri geçerli. Yorum bana ait olan yerler
işaretli.

1. **Evet, (a).** `cosre_v2` varsayılanı açık yapılır, v1 emekliye ayrılır; sıra dilim 11'deki gibi (P1 sonra
   P2, dilim 2 sayılarından sonra). Yorum: "evet" prod'daki bayrağın bugünkü değerini söylemiyor; bilinmiyor.
2. **Eklensin.** Sıklık belirtilmedi; öneri (a) her gece, en boş saatte (yorum).
3. **Evet = öneri (a)** (yorum): önce yalnız kayıt, dipnot kararı sayıyla.
4. **Evet.** Süre dolunca modelsiz kanıt özeti cevap olarak gösterilir.
5. **(a).** `evidence=shadow` hemen; `evidence=on` ve `style` kararı dilim 1–2 sayılarıyla.
6. **Türkçe kalır.** Herkes Türkçe soruyor; arayüz diline göre sohbet dili yapılmaz.
7. **Öneri:** `skillShadow` kaldırılır; alt-soru planı dilim 1 sayısını bekler; `bannedPhrases` karar 5'e bağlı.
8. **Şimdi değil.** Paylaşım linki düz markdown kalır.

Karar 1 güncellemesi (operatör, 2026-12-03, "CoSRE v2 default yap"): `cosre_v2` varsayılanı dilim 2 sayıları
beklenmeden v0.10.2534'te açıldı (dilim 11 P1). Yazılı "kapalı" değeri korunur. v1 kabuğunun sökümü (P2) ayrı.

Ek kararlar (operatör, 2026-12-03, v0.10.2532 sonrası): `/ai` kenar çubuğunda viewer'a görünmez (sayfa ve
döngü sağlığı ucu viewer'a okunur kalır); kullanıcının iptal ettiği tur başarısız tur kuyruğuna girmez.

## Bayat satırlar

Kodla çelişen yorum ve belge satırları (kaynaklar düzeltilmedi; dilim 10):

**v0.10.2535'da düzeltildi** (dilim 10): aşağıdaki her satır ve `loop-first-audit.md` listesi kodla
yeniden doğrulanıp kaynağında düzeltildi; tarihli belgelere "v0.10.2535 notu" düşüldü.
`api/chat_skill_shadow.go` dosyası `skillShadow` ile birlikte kaldırıldı. İki satırda bu liste
yanılıyordu: `roadmap-status.md:3` "v0.10.2098" belgenin eklendiği commit'te doğruydu (v0.10.2105
aynı gün daha sonra etiketlendi); `tools-audit.md:235` için "12 araçlık alt küme kurulmadı" düzeltmesi
v0.10.2497'den beri geçersiz (döngü-önce kataloğu, `mcptools.LoopFirstOrder`).

- `ch/cosre_conversation_settings.go:~58-62` "toolResultFence / storedResults / parallelTools varsayılan
  kapalı" → `:545-553` üçü de açık. `:641` "toolTransport yoksa v1" → varsayılan v2.
- `api/cosre_conversation_settings.go:36` "evidenceRules varsayılan kapalı" ve `:140` "ayrılmış alanlar
  yalnız kapalı değer alır" → ikisi de geçersiz.
- `api/chat_stuck_hint.go:6`, `api/chat_skill_shadow.go:6`, `api/chat_loop_first.go:14` "varsayılan kapalı
  / off" → üçü de açık. `api/chat_skill_select.go:3` "hiçbiri bugün yönlendirmez" → skill kipini sürüyor.
- `api/chat_skill_mode.go:7` "85 araçlık katalog" → döngü-önce evreni 12 araç + skill ekleri.
- `docs/cosre/eval/README.md:110` "85 tur" → 86. `:156` "ChatLoop vakaları döngü-önce koşmaz" →
  `api/ai_evalset_lfmap.go:12-13` canlı ayarı okuyor.
- `docs/cosre/quality-loop-audit.md` "15 dosya, yaklaşık 78 vaka" → üst düzey 100 vaka.
- Daha önce işaretlenenler: `docs/cosre/loop-first-audit.md:289-299`.
