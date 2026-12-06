# CoSRE akıcılık değerlendirmesi (H1)

Bu dizin CoSRE konuşma kalitesi programının ölçüm tabanını tutar
(`docs/cosre/conversation-audit.md` §6.1, dilim H1). Buradaki
`fluency-<tarih>.md` dosyalarını operatör kendisi kaydeder ve puanlar; kod bu
dizine hiçbir şey yazmaz.

## Set ne ölçüyor

- 22 çok turlu Türkçe konuşma (`internal/copilot/evalset/conversation/fluency.json`,
  toplam 55 tur; ikisi v0.10.2328'in doğrulayıcı yoklamaları). Yalnız nötr
  adlar: checkout, orders, payments, inventory.
- Kapsam: tek alanı değiştiren takip soruları ("peki dün?", "ya ödeme tarafı?"),
  durum cevabından sonra "deploy mu vardı", asistan bir sonraki adımı
  önerdikten sonra çıplak "bak", kısa olması beklenen durum soruları, hata
  avı, açıklama, karşılaştırma, bilgi sorusu, sohbet, bulgu yok durumu ve
  kullanıcının varlığı düzelttiği tur ("o değil, …").
- Turlar gerçek CoSRE v2 sohbetinden, üretimdeki kademe zinciriyle geçer.
  Konuşma kimliği, düz metin geçmiş ve sunucu sohbet bağlamı turdan tura
  taşınır (bağlam koşu boyunca bellekte tutulur; kimsenin Redis bağlamına
  yazılmaz).
- Veri tarafı sabittir: araç ve guided sonuçları vakanın sahte verisinden
  gelir. ClickHouse/Elasticsearch'e sorgu gitmez (istisna aşağıda).
- Model çağrıları gerçektir: seçtiğin iki profilin modelleri. Tüm çağrılar
  mevcut profil/sağlayıcı ayarından, kendi barındırdığın uç noktaya gider.
- Her turun beklentisi yapısaldır, kelime eşleşmesi yoktur: hangi veri
  okunabilir/okunmalı, tur hangi servise ve pencereye çözülmeli, durum
  turunda en çok kaç cümle, cevapta sahte veride olmayan sayı var mı.

## Nasıl koşulur (iki profil)

1. Ayarlar › CoSRE › Değerlendirme ekranını aç (`/settings/ai?tab=eval`).
   Ekran yalnız admin rolüne açıktır.
2. "Akıcılık seti (konuşma)" satırında iki profili seç: Profil A ve Profil B
   (ör. varsayılan yerel model ile denemek istediğin ikinci aile).
3. "İki profille koş" düğmesine bas. Önce A profilinin 22 konuşması, sonra B
   profilininki koşar; koşu arka planda sürer, sayfadan ayrılmak durdurmaz.
4. Koşu bitince koşu geçmişinde seç ve "Akıcılık raporunu indir (.md)"
   düğmesine bas. İnen dosyayı `docs/cosre/eval/fluency-<YYYY-MM-DD>.md`
   adıyla kaydet.

Uç nokta karşılıkları (aynı yetki, admin):

```
POST /api/ai/evalset/runs
     {"surfaces":["ChatConversation"],"profiles":["<profil-A>","<profil-B>"]}
GET  /api/ai/evalset/runs/<koşu-id>/fluency-report      → text/markdown
```

Tek profil de verilebilir (`"profiles":["<profil>"]`); profil verilmezse
üretimin sohbet profili kullanılır. En çok iki profil kabul edilir.

Üslup karşılaştırması (v0.10.2331): `"style":true` ya da `"style":false`
konuşma turlarında `cosre_conversation.style` anahtarını YALNIZ o koşu için
zorlar (panelde "Üslup (yalnız bu koşu)"); alan yoksa canlı ayar geçerlidir.
Canlı kullanıcılar etkilenmez. Raporun künyesi hangisinin kullanıldığını yazar;
"durum turları ort. cümle" ölçütü sunucunun cevap sınıfını kullanır. Önce/sonra
için aynı profil(ler)le iki koşu (kapalı, açık) yapıp iki raporu yan yana koy.

## Beklenen model yükü

- Profil başına 55 sohbet turu, iki profilde 110 tur. Her tur gerçek
  sohbet gibi bir ya da birkaç model çağrısı yapar (niyet sınıflandırıcı,
  guided anlatım ya da araç döngüsü turları).
- Koşu sıralıdır (aynı anda tek tur), üretim sohbetiyle aynı model uç
  noktasını paylaşır; yoğun saatlerde koşma. Koşu tavanı 180 dakikadır.
- Set "Tümü" koşusuna ve günlük otomatik koşuya GİRMEZ; yalnız bu düğmeyle
  (ya da `ChatConversation` yüzeyi açıkça seçilerek) koşar.
- Çağrılar /ai sayfasında "Kaynak: Değerlendirme" altında `evalset-` önekiyle
  görünür; üretim sayılarına karışmaz.

## Rapor nasıl okunur

- Her vaka ve tur için iki profilin cevabı yan yana; altında kademe, okunan
  veri, tur/araç/token ve yapısal ihlaller.
- Sonda profil başına ölçüt tablosu: kalıp açılış/kapanış oranı (audit §4
  S2 sorgusunun kalıp listesi, kodda tek yer:
  `internal/ai/evalrubric/fluency.go`), ortalama cümle ve karakter, madde
  listeli cevap payı, soruyla biten cevap payı, cevaba kadar model turu ve
  araç çağrısı, tur başına giriş/çıkış token'ı, ilk token süresi, ve
  "doğrulayıcıdan geçen pay": gölge cevap doğrulayıcısının (E1) sıfır
  uyuşmazlık saydığı turların payı; payda yalnız model anlatımı olan turlar.
  Türetilen değer (kanıttaki iki değerin toplamı / farkı / oranı) geçmeyi
  bozmaz, ayrı satırda sayılır. Tur başına sayaçlar ve uyuşmayan değerler
  "Doğrulayıcı" satırında. Koşu bu sayımı ayardan bağımsız yapar (yalnız
  sayaç; cevap değişmez).
- Puanlamayı sen yaparsın; tablo yalnız otomatik sayımdır.

## Sınırlar

- Rota turu, operasyon ön-getirmesi, kaynak keşfi ve wiki/RAG gibi LLM'siz
  kademeler canlı katalogdan ad okumaya devam eder (mevcut sınırlı okumalar;
  araç ve guided verisi sahte olduğu için Elasticsearch'e sorgu gitmez).
  Nötr adlar canlı katalogda yoksa bu kademeler boş döner ve zincir sürer;
  canlıda aynı adla bir servis ya da operasyon varsa o turun kademesi farklı
  olabilir — raporda her turun kademesi yazılıdır. Uç nokta seçici kartının
  satırları sahteden gelir (vakada yoksa kart çıkmaz).
- Koşu isteği saat dilimini sabitler (`Europe/Istanbul`); takvim
  beklentileri çözücünün kuralıyla bu dilimdedir: "dün" dünün yerel takvim
  günü, "bu sabah" 06:00–12:00 (şimdiye kırpılır; 06:00'dan önce dünün
  sabahı), sabah penceresinden sonra çıplak "dün" dün sabah. Bağlam araçları
  (`set_context` vb.) v2'de durum açıkken katalogda yoktur; hiçbir beklenti
  onları anmaz.
- Doğrulayıcı yoklamaları (`verifier: pass | flag`): "pass" turunda gölge
  doğrulayıcı uyuşmazlık saymamalı; "flag" turu sahtede olmayan bir değeri
  sorar — model bir sayı uydurursa doğrulayıcı onu yakalamalı.

## Döngü-önce ölçüm seti ve karne (v0.10.2496)

`docs/cosre/loop-first-audit.md` Bölüm 6, dilim 2. 30 çok turlu konuşma, 86
tur (`internal/copilot/evalset/conversation/loopfirst.json`; okunur liste
`loop-first-set.md`). Her vaka bir kullanım alanı taşır: servis sağlığı 6,
kök neden 5, trace ve log arama 6, takip sorusu 6, bilgi getirme 4, belirsiz
soru 3. Veri sahte, model gerçek; yalnız nötr adlar. Beklentiler yukarıdaki
gibi yapısaldır; ek olarak `clarify` (`none` = cevap soruyla bitmez, `one` =
tam bir netleştirme sorusu, veri okuması gerekmez) ve takvim penceresi
`last_week` ("geçen hafta").

Set akıcılık koşusuna ve "Tümü" koşusuna GİRMEZ; aşağıdaki düğmeyle ya da
istek alanıyla koşar. v0.10.2533'ten beri günlük otomatik koşuya da girer
(aşağıda "Günlük koşunun kapsamı").

### A taban koşusu (iki yerel profil)

Operatör koşar; bu adımda kod bir modele ulaşmaz.

1. Ayarlar › CoSRE › Değerlendirme (`/settings/ai?tab=eval`), admin.
2. "Döngü-önce ölçüm seti (konuşma)" satırında Profil A ve Profil B'yi seç
   (iki yerel profil; ör. hızlı model ve büyük model). İkinci profil boş
   kalırsa koşu tek profille yapılır; karne iki düzende de çıkar.
3. "Üslup (yalnız bu koşu)" alanını "Canlı ayar"da bırak (taban bugünkü
   gerçek davranışı ölçer) ve "İki profille koş"a bas. Önce A profilinin 30
   konuşması, sonra B'ninki koşar; 180 dakikalık koşu tavanının içindedir.
4. Koşu bitince koşu geçmişinde seç, "Karneyi indir (.md)" düğmesine bas ve
   dosyayı `docs/cosre/eval/loop-first-scorecard-<YYYY-MM-DD>.md` adıyla
   kaydet. Aynı koşunun akıcılık raporu da (yan yana cevaplar) indirilebilir.

Uç nokta karşılıkları (admin):

```
POST /api/ai/evalset/runs
     {"surfaces":["ChatConversation"],"conversationSet":"loopfirst","profiles":["<profil-A>","<profil-B>"]}
GET  /api/ai/evalset/runs/<koşu-id>/loop-first-scorecard   → text/markdown
```

`conversationSet` yalnız `ChatConversation` ile verilir; boşken konuşma
koşusu eski kümeyi koşar. Bu alan düzenek seçimi değildir: düzeneği koşu
isteğindeki `"loopFirst": true` (yoksa canlı `cosre_conversation.loopFirst`
ayarı) belirler ve karne hangi yolun cevapladığını koşudan sayar.

### Hangi yol cevapladı ve araç eşlemesi (v0.10.2506)

Karne ve koşu raporu, vaka ve özet düzeyinde cevaplayan yolu yazar:
döngü-önce (rota `loop_first`), klasik (guided, niyet, klasik döngü ve
döngünün önündeki kademeler) ya da karışık. İki yol birden varsa özet satırı
"KARIŞIK koşu" der; o koşunun sayıları tek düzeneğin sayısı değildir. Tek
turlu ajan vakaları (`ChatLoop`, gerçek sorular) v0.10.2510'dan beri canlı
`loopFirst` ayarını okur (kullanıcının turu hangi yoldan giderse vaka da
oradan; `api/ai_evalset_lfmap.go`); koşu isteğindeki `"classicPath": true`
hepsini klasik yola sabitler.

Fikstürlerin araç beklentileri klasik adları taşır. Tur döngü-önce yoldan
cevaplandıysa beklenen klasik ad, eşleme tablosundaki karşılığıyla da
karşılanır, yasak okuma karşılığıyla da ihlal edilir
(`internal/api/ai_evalset_lfmap.go`; argüman duyarlı: `get_db_health` yalnız
`service_health` `aspect=database` ile). Karşılığı olmayan beklenti o yolda
uygulanamaz sayılır: vaka atlanır, tur paydaya girmez. Kümeye yeni bir araç
adı eklenince tabloya da eklenir (test zorlar). Klasik yolun puanlaması,
çağrı sayısı tavanları ve metin kapıları değişmez.

"Uydurma ad" sayımı (`ai_evalset_unknown.go`): gösterilmemiş tireli jeton
ancak bütün sözcükse ve varlık işareti taşıyorsa sayılır (ters tırnak içinde
tek başına, iş yükü rolü soneki ya da pod biçimi, ya da ardından "servisi /
pod / namespace …" gelir). Sıradan tireli sözcük sayılmaz.

### Karne nasıl okunur

Tek tablo: satır = kullanım alanı × profil (koşu isteğindeki sırayla), sonda
profil başına toplam. Sütunlar: tur; doğru araç (okuma beklentisi tutan
tur / taşıyan tur); argüman (argüman, varlık, pencere beklentisi); takip
(takip ve düzeltme turlarında bağlamın devralınması); gereksiz soru
(`clarify: none` turunda soruyla biten cevap, düşük iyi); tek netleştirme
sorusu (`clarify: one` turunda tam bir soru); uydurma sayı (gölge
doğrulayıcının uyuşmazlık saydığı tur, düşük iyi); ortalama cümle; p50 ilk
olay / ilk metin (ms); model çağrısı / tur; token / tur (giriş / çıkış).
Hücreler koşudan sayılır, "—" = ölçülmedi; koşu yoksa sayı yoktur.

## Günlük koşunun kapsamı (v0.10.2533)

`docs/cosre/chat-improvement-audit.md` dilim 2, operatör kararı 2 (her gece,
mevcut günlük koşunun saatinde). Günlük koşu dört küme daha koşar:

- detay soruları: 64 ajan vakası, yüzey `ChatDetail`
  (`internal/copilot/evalset/detail/slots.json`): `chat_slots_test.go` yuva
  ölçüm tablosunun 33 araç sorusu + v0.10.2531 argümanlarının 9 vakası
  (`match` all_words / any_word, `exclude`, `order=newest`, `attr_key` +
  `attr_value`, `status` + `sort_by`, sorudaki `pod` ile query_traces /
  query_metrics) + dilim 8 (v0.10.2535) bağlam satırlarından 22 vaka
  (`detail-c-`): 7 göreli tarih (tamamı geçmişte kalan gün ya da gün dilimi;
  beklenen `window` 24h / 6h, deploy sorusunda `list_deployments`
  `range_s=86400`), sorudaki 8 pod adı (`pod`) ve v0.10.2582'ten beri
  tablonun saate bağlı 7 tarih satırı ("dün gece", "bu sabah", "son 2 saat",
  "saat 14 ile 16 arası", "geçen hafta", "hafta sonu", "geçen hafta sonu").
  Bu yedisi vakanın sabit saatiyle koşar (`clock`, RFC 3339; perşembe
  03.12.2026 15:30 Europe/Istanbul): koşucu saati yalnız o vakanın sohbet
  yoluna (göreli tarih çözücüsü, çıpa, ekran kapsamı;
  `internal/api/chat_eval_clock.go`) ve saat dilimini isteğe koyar; canlı
  sohbet gerçek saatle kalır. Beklenen argüman o saatte sunucunun doldurduğu
  penceredir (enum dışı → mutlak `from_ms` / `to_ms`);
  `TestEvalClockedDetailArgsPinned` aynı saatle yeniden hesaplar. Araç
  verisi canlıdan o geçmiş pencere için okunur; ölçülen yalnız argümandır.
  9 öneri kabulü satırı önceki asistan turu ister; tek turlu
  ajan vakası taşıyamaz. Gün çıpası argümanda değil bağlamda taşındığından
  ölçülen pencere boyudur. Fikstür pod'ları entity modelinde yoktur:
  doğrulama tutmaz, `pod` argümanını model vermelidir.
  Her vaka beklenen aracı (çoğunlukla `query_logs` / `query_traces` /
  `query_metrics`) ve `expectArgs` satırlarını taşır. Gömülü kümenin parçasıdır: elle koşuda
  "Tümü"ye girer ve `ChatDetail` çipiyle tek başına seçilir;
- gömülü küme ve kabul edilmiş adaylardan SONRA döngü-önce seti: 30 konuşma,
  86 tur (`internal/api/ai_evalset_daily_cover.go`);
- v0.10.2553: çekimserlik seti, 10 tek turlu konuşma
  (`conversation/abstain.json`, `conversationSet: "abstain"`; akıcılık
  koşusuna girmez). Tür başına 2 vaka: `unreachable` (kaynak erişilemedi →
  "bakamadım", "yok" iddiası yok), `not_connected` ("bağlı değil"),
  `healthy` (boş çünkü sağlıklı → "sorun yok" diyebilmeli, "veri yok"
  dememeli), `answerable` (soruyla bitmemeli), `ambiguous` (tam bir
  netleştirme sorusu). Puanlama deterministik
  (`internal/api/ai_evalset_abstain.go`); özet `pathScore.abstainOk / abstainN`,
  panelde "Çekimserlik" sütunu. Elle tek başına: Değerlendirme panelindeki
  "Çekimserlik seti (konuşma)" satırı (`conversationSet: "abstain"`,
  `ChatConversation` yüzeyiyle; katalogda `abstain`). Tavan elle koşunun
  kuralı: 60 dk taban + tur başına 10 dk, 10 tur → 160 dk;
- gerçek soruların tohumu: 27 vaka (terfi edilen turlar yalnız açık koşuda).

Yol zorlanmaz: vakalar canlı `cosre_conversation.loopFirst` ayarıyla koşar,
araç beklentileri döngü-önce eşlemesinden geçer. Koşu tavanı ajan / konuşma
vakası taşıyan planda elle koşunun kuralıdır (en çok 180 dk); taban 30 dk.
Gece planı bu kümeleri hep taşıdığından tavan her gece 180 dk (operatör
kararı 2026-12-04). Kuru koşu (araçsız sahte model, alt sınır): gecelik
model çağrısı 96 → 276, vaka 100 → 224.

Koşu özetinde `pathScore`: döngü-önce yoldan cevaplanan vakaların geçen /
toplamı; "doğru araç" = beklenen araç (ya da döngü-önce karşılığı) başarıyla
çağrılan tur / araç beklentisi taşıyan tur; "argüman" = `expectArgs`
satırlarının hepsi tutan tur / taşıyan tur (konuşma turunda `argsContain`,
varlık ve pencere). Ajan vakası bir tur sayılır. Ayarlar › CoSRE ›
Değerlendirme: koşu geçmişinde "Döngü-önce" ve "Doğru araç" sütunları,
"Günlük koşu" bölümünde iki değer + çizgi.
