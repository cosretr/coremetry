# Pyroscope Java profilini `POST /ingest` ile almak: Faz 0 denetimi

Taban: v0.10.2730 (`3d64a7f00`), 2026-12-27. Kod değişmedi. `pyroscope-fixture/` depoda ve diskte bulunamadı; ölçümler
aynı agent sürümüyle (`pyroscope.jar` 2.10.0, yayın sha256'sı eşleşti) yerelde yakalanan 18 gövdeyle yapıldı.
Ölçüm makinesi macOS/arm64, JDK 25; Linux ve eski JDK ölçülmedi. `[V]` = varsayım.

## Özet
Bugün Java agent'ın gönderdiği gövde 200 alıyor, ekranda boş görünüyor ve içindeki JVM parametreleri ClickHouse'a yazılıyor;
B1–B6'nın hepsi doğrulandı. Öneri: gövde istek içinde, sınırlı eşzamanlılıkla `grafana/jfr-parser` ile pprof'a çevrilsin, tip başına bir
satır yazılsın, ham JFR hiç saklanmasın. Çevirme ucuz: ağır yükte 10 saniyelik gövde 11 ms sürdü. Asıl maliyet saklama ve okumadadır.
Dilim 1'in kapsamına bir iş eklenmelidir: span ayrıntısındaki "Top methods" bugün profil tiplerini ayırmadan topluyor. Alloc ve lock
satırları gelmeye başladığı gün bu panel nanosaniye, nesne ve kilit sayısını toplar. Ayrıca `span_id` "labels" parçasında değil, JFR olayının içindedir.

## Bugünkü durum

| # | Sonuç | Kanıt |
|---|---|---|
| B1 | Doğru | `format=collapsed` ile agent günlüğü: `Unknown format collapsed, using JFR`. Parça adı `jfr`, gzip'li; `labels` yalnız etiket kullanılınca geliyor |
| B2 | Doğru, ek bulgu var | Gövde olduğu gibi yazılıyor (`internal/api/api.go:4121`). `IsPprof` false, ağaç değeri 0. `SampleCount` yine de 94–430 dönüyor (satır sayıyor, `internal/profileconv/profileconv.go:374`): liste "430 örnek" yazar, profil boş açılır |
| B3 | Doğru | İstek `name=orders.api{env=…,pod=…}`; `api.go:4073` son noktadan böler |
| B4 | Doğru | 18 gövdenin hepsinde açılmış JFR `-D` ile verilen işareti içeriyor; üretilen pprof'ların hiçbirinde yok |
| B5 | Doğru | itimer+alloc+lock: 3 profil. `wall`: 2 profil (wall ve cpu) |
| B6 | Doğru | `SkipPath` `/api/` dışındaki her yolu kimliksiz bırakıyor (`internal/auth/auth.go:339`); `/ingest` kaydında rol koruması yok (`api.go:606`), OTLP'de var (`api.go:592`) |

Ek bulgular:
- **E1.** 64 MiB üstü gövde reddedilmiyor, kesilip yazılıyor (`api.go:4052`). Eşzamanlılık sınırı yok.
- **E2.** Span paneli tip süzmüyor: `IterateProfilesForSpan` (`internal/chstore/profile.go:225`) her tipi verir, `profileHotspotsForSpan`
  (`api.go:4303`) hepsini tek ağaçta toplar.
- **E3.** Ekranlar pprof'un yalnız ilk değerini okur (`profileconv.go:40`, `BuildFlame(data, 0)`). Birim hiçbir yanıtta yok.
- **E4.** Özet en yeni 200 profili alır (`api.go:4224`, tavan 500), kesildiğini söylemez. Tek serviste 100 pod, 10 sn gönderimde 200 profil 20 saniyedir.
- **E5.** Span araması 20 profille sınırlı ve pod'a bakmaz (`profile.go:240`): çok pod'lu serviste gösterilen profil başka pod'undur.
- **E6.** Her profil ayrı bir INSERT (`profile.go:10`); async insert bağlamı kullanılmıyor.
- **E7.** `api.go:599` yorumu Alloy ve diğer Pyroscope istemcilerinin çalıştığını söylüyor. Go/Python SDK'ları da multipart gönderiyor [V];
  öyleyse onlar da aynı biçimde boş profil yazıyor.

## Seçenekler ve önerilen karar

### S1. JFR → pprof
**Öneri: `github.com/grafana/jfr-parser` v0.19.0** (2026-09-09, Apache-2.0; Pyroscope'un kendi ayrıştırıcısı).

| Konu | Ölçülen |
|---|---|
| Tipler | cpu, wall, alloc, lock gerçek gövdelerle; ayrıca park, live ve malloc kodda var |
| Yük | `go.mod`'a 5 modül (kendisi, `pyroscope/api`, `vtprotobuf`, `gnostic` ×2), `google/pprof` bir sürüm yükselir. İkili 113,0 → 114,9 MB |
| Panik | `ParseJFR` panikleri hataya çevirir. 3.000 rastgele bozuk girdide süreç çökmedi. **Düzeltme (dilim 1):** hazırlanmış gövde sonsuz döngüye ya da onlarca GB ayırmaya yol açıyor; çevirme bu yüzden alt süreçte |
| Bozuk veri | Kesik JFR'ın 999 biçiminin 999'u hata. **Baytı değişmiş 2.000 JFR'ın yaklaşık dörtte üçü sessizce geçti** (JFR'da sağlama yok) |
| Boş gövde | Hata vermez, 0 profil döner |

- gzip zorunlu olsun: CRC bozuk baytı yakalar. Boş gövde 400; geçerli ama örneksiz JFR 200, satır yazılmaz.
- `sampleRate=0` ise CPU değerleri 0 çıkıyor. Eksik ya da 1–1000 dışındaysa 100 alınır.
- Alternatif: yalnız gereken olayları okuyan kendi ayrıştırıcımız. Bağımlılık yok, ama JDK ve async-profiler sürüm farklarını biz izleriz. Önerilmez.

### S2. Çevirme nerede
**Öneri: istek içinde, ayrı bir eşzamanlılık sınırıyla.** Kuyruk 200 dedikten sonra kaybeder ve ham JFR'ı bellekte bekletir.

| Sınır | Değer | Dayanak |
|---|---|---|
| İstek gövdesi | 4 MiB → 413 | Ağır yükte en çok 0,94 MB |
| Açılmış JFR | 16 MiB → 413, kesilmez | Ağır yükte en çok 3,7 MB |
| Eşzamanlı çevirme | 4; 2 sn yer beklenir → 429 + `Retry-After` | Çevirme açık boyutun ~4,3 katı bellek ayırıyor: en kötü ~350 MB |
| Bozuk gzip, JFR ya da multipart | 400 | |
| ClickHouse hatası | 503 | |

Agent 429 ve 5xx'i 1–30 sn aralıkla en çok 8 kez dener, öteki 4xx'i denemez; bekleyen gönderimi 8'dir, fazlası düşer (`OkHttpExporter`, v2.10.0).
Hata iletisi gövdeden parça içermez. Span alımı ayrı kuyruktan yürür; ortak olan yalnız pod'un CPU'su ve belleğidir.

### S3. Tipler ve birimler
Bir tip = bir satır. Yazılan pprof'un ilk değeri **sayı** olur; Go istemcisi de böyle gönderdiği için bugünkü ekran doğru kalır.

| JFR'dan gelen | `profile_type` | 1. değer | 2. değer |
|---|---|---|---|
| `process_cpu` | `cpu` | örnek (ns ÷ periyot) | ns |
| `wall` | `wall` | örnek | ns |
| `memory` (TLAB içi, dışı, sample) | `alloc`, birleştirilir | nesne | bayt |
| `mutex`, `block` | `lock`, birleştirilir | bekleme | ns |

Ekran bugün tipi ayırıyor ama eksik: seçicide `wall` ve `lock` yok (`frontend/src/pages/Profiling.tsx:40`), birim hiç yazmıyor.
`sample_count` farklı yığın sayısıdır, örnek sayısı değil; JFR satırlarında gerçek örnek sayısı yazılır.

### S4. Servis adı
**Öneri: tip listesi değil, biçim ayırsın.** Gövdede `jfr` parçası varsa ad hiç bölünmez; tip JFR'dan gelir. Yoksa bugünkü kural aynen
kalır (`app.cpu` → `app` + `cpu`). Yalnız liste yetmez: adı `.cpu` ya da `.lock` ile biten servis yine bölünürdü.
Ad `OTEL_SERVICE_NAME` ile aynı yazılmalı; Coremetry düzeltme yapmaz.

### S5. Pod adı ve etiketler
Etiketler `name` içindeki süslü parantezde geliyor. Bugün yalnız `host`, `pyroscope.app.host`, `instance` okunuyor (`api.go:4093`).
**Öneri:** `pod` → `host` → `instance` sırası. Agent ayarı: `PYROSCOPE_LABELS=pod=$(POD_NAME)` (`POD_NAME`: Downward API, `metadata.name`).
Span'in `host_name` değeri `host.name`'dir (`internal/otlp/convert.go:82`); Kubernetes'te pod adıyla aynıdır [V], prod'da bir serviste bakılmalı.
`labels_keys` / `labels_values` INSERT'te zaten var (`profile.go:18`), bugün boş; kalan etiketler buraya yazılır. Şema değişmez.

### S6. Gerçek span'e inmek
**Evet, yeni tablo gerekmeden.** Gerçek agent ile denendi: `setTracingContext` ile verilen kimlik, pprof örneklerine `profile_id` etiketi olarak çıktı.
- Kimlik JFR olayının alanındadır; `labels` parçası yalnız `span_name` metnini taşır. Ama `ParseJFR`'a `labels` için `nil` verilirse kimlik
  de düşer: parça gelmediğinde boş bir `LabelsSnapshot` verilmeli.
- Uygulamaya `otel-profiling-java` uzantısı gerekir (v2.2.0). Varsayılanı `rootSpanOnly=true`: yalnız giriş span'i işaretlenir, alt span'ler
  giriş span'inin profilini gösterir. Uzantı span'e `pyroscope.profile.id` özniteliği de yazar; ekran hangi span'de bağlantı olduğunu buradan bilir.
- %10 örnekleme SDK'da yapılıyorsa işaretlenmeyen istekler zaten saklanmayan trace'lerdir [V]; collector'da yapılıyorsa hepsi işaretlenir.
  İki durumda da saklanan trace bağlantısını korur.
- 10 ms'de bir örnek alınır: CPU'da 10 ms'den az kalan span çoğunlukla örneksizdir. Ekran o zaman bugünkü pencere görünümüne döner ve bunu yazar.

### S7. Hacim
100 pod, 10 sn: günde 864.000 gönderim, saniyede 10. Boyutlar gzip'li pprof; satır ve GB hesaptır, kopya (replica) hariçtir.

| Senaryo | Profil boyutu | Satır/gün | GB/gün | 7 gün |
|---|---|---|---|---|
| cpu, küçük örnek uygulama | ~5 KB | 0,86 M | 4 | 30 |
| cpu, ağır (sürekli `javac`) | ~45 KB | 0,86 M | 39 | 272 |
| cpu + alloc, ağır | ~45 + 138 KB | 1,73 M | 158 | 1.100 |

Gerçek servis büyük olasılıkla ilk iki satırın arasındadır [V]; tek serviste ölçülmeden yaygınlaştırılmaz. TTL ayrı ayarlanabilir (`retention.profiles`);
verilmezse span süresidir, kurulum varsayılanı 7 gün (`internal/chstore/retention_enforce.go:49`). Saniyede 10 tekil INSERT çok parça üretir:
yeni yol bir isteğin satırlarını tek yığında ve mevcut async insert bağlamıyla (`internal/chstore/repo.go:77`) yazar.

## Kapsam dışı
- OTLP profiles, Alloy, Pyroscope'un başka dillerdeki SDK'ları (E7). Multipart olup `jfr` parçası taşımayan gövdeye 415 dönülür; bugün boş profil yazılıyor.
- `/v1/profiles`'ın kimliksiz olması: `docs/agent/iis-profiling-plan.md` soru 4'te açık.
- Agent'ın uygulamaya yükü ölçülmedi.

## Dilim planı

| # | Kapsam | Giriş | Çıkış | Koruma | Risk |
|---|---|---|---|---|---|
| 1 | Handler kendi dosyasına, JFR → pprof, sınırlar, servis ve pod adı, etiket kolonları, toplu yazım. **E2: span paneli yalnız `cpu` toplar** | Karar 1, 2, 3; fikstür | Bir JFR → tip başına satır; işaret açılmış pprof'ta yok; `/v1/profiles` aynı | Prompt 2'deki a–e testleri; span panelinde karışık tip testi; `api_go_lines` düşer | Orta: yeni bağımlılık |
| 2 | Seçiciye wall ve lock, değer seçimi (sayı ya da bayt/ns), birim; E4 kesinti bilgisi; Java kurulum tarifi | Dilim 1 | Her tip doğru birimle, ekran görüntüsüyle | API birim testi, önyüz testleri | Düşük |
| 3 | `profile_id` etiketi, span'e inen sorgu, pod eşlemesi (E5), pencereye dönüş notu | Dilim 1; uzantılı bir test servisi | İşaretli span yalnız kendi örneklerini gösterir | İki span'li gövdeyle test | Orta: uzantı uygulamaya kurulur |

Dilim 2 ve 3 birbirinden bağımsızdır.

## Operatör kararları
1. **`grafana/jfr-parser` bağımlılığı eklensin mi?** a) evet, b) kendi ayrıştırıcımız. Öneri: a. Bekleyen: dilim 1.
2. **`/ingest` kime açık olsun?** a) kimliksiz kalsın, ingest rolü olmayan pod 501 dönsün; b) a + isteğe bağlı belirteç (agent `PYROSCOPE_AUTH_TOKEN`
   ile gönderebiliyor, yeni ayar gerekir); c) bugünkü gibi. Öneri: a. Dikkat: bugün api pod'una gönderen istemci varsa çalışıyor, a ile kesilir. Bekleyen: dilim 1.
3. **Saklanmış ham JFR ne olsun?** Önce sayılır: `SELECT count() FROM profiles WHERE startsWith(pprof_data, '--')`. Sıfır değilse a) o satırlar silinsin,
   b) TTL ile düşsün. Öneri: a, ayrı onayla; içlerinde parola olabilir. Dilim 1'i yalnız sonuç sıfır değilse bekletir.
4. **Prod'da hangi tipler ve aralık?** a) yalnız cpu, 10 sn; b) cpu + alloc + lock, 10 sn; c) yalnız cpu, 60 sn. Öneri: tek serviste a, ölçümden sonra
   yaygınlaştırma. Agent ayarıdır, dilim bekletmez.
5. **Profiller kaç gün saklansın?** a) span süresiyle aynı, b) 3 gün. Öneri: tek servis ölçümüne kadar a. Dilim bekletmez.

## Kararlar (operatör, 2026-12-27)
1: a · 2: a · 3: iş yok, tabloda veri yok · 4: a · 5: a. Sıra: dilim 1, dilim 3 (span bağlantısı), dilim 2 (ekran).
Dilim 1'e eklenen: span panelinin zaman eşleşmesi pod adını da kullanır; pod bilgisi yoksa bugünkü davranış kalır.

## Bayat satırlar
- `internal/api/api.go:599`: "Alloy / Pyroscope agents … publish" → Java agent için yanlış (B2).
- `docs/agent/windows-agent-design.md:31`: `/ingest` `internal/api/api.go:606`'da, doğru; dilim 1'den sonra bayatlar.
