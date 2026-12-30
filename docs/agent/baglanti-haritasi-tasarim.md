# Windows ajanı: bağlantı haritası tasarımı

Tarih 2026-12-29 · Taban `845b0c76b` (v1.0.13 dalı) · Durum: **ONAYLANDI** (operatör 2026-12-30, bütün öneriler). Dilimler tek tek yapılır; dilim 1 kodlandı
(`hostagent/internal/netconn`), test sunucusu henüz seçilmedi.
Atıflar 2026-12-30'da v1.0.25 koduyla karşılaştırıldı. Ekran taslağı: `docs/frontend/mockups/baglanti-haritasi.html`.
İstek: ajan, sunucudaki hangi sürecin hangi adrese bağlandığını toplasın (plan: `docs/plans/dynatrace-eksikleri.md` §3.6; bu dosya henüz depoya işlenmedi). Kod okundu, hiçbir şey Windows'ta çalıştırılmadı. "Hesap" yazan sayı varsayımdan türetildi, ölçüm değildir.

## 1. Özet

- Ajan dakikada bir Windows'un TCP tablosunu okur, geçici portları birleştirir ve **metrik** olarak gönderir.
- Adı bilinen adres sunucu ya da node adına çevrilir; bilinmeyen IP olarak kalır, tahmin edilmez.
- İlk yüzey sunucu sayfasında "Bağlantılar". Topoloji sonra, ayrı ve kapalı bir katman olarak gelir.
- Varsayılan **kapalı**. Yeni tablo, kolon ya da sunucuya kurulan yeni parça yok.

## 2. Bugün ne var

| Bulgu | Kanıt |
|---|---|
| Ajan TCP tablosunu zaten dakikada bir okuyor ama yalnız duruma göre sayı gönderiyor | `network` ölçümü `hostagent/internal/collectorcfg/render.go:117`; varsayılan aralık 60 sn `hostagent/internal/config/config.go:204-205`; contrib v0.167.0 `networkscraper/network_scraper.go:163`; gopsutil v4.26.11 `net/net_windows.go:22,394` (`GetExtendedTcpTable`, süreç kimlikli tablo) |
| Süreç, karşı adres ve port gönderilmiyor | aynı ölçüm yalnız durum sayısı üretir, `network_scraper.go:168` |
| Kendi alıcımızı yazmanın hazır örneği var: değişeni hemen, değişmeyeni 5 dakikada bir gönderir, sunucu başına 300 tavanlı | `hostagent/internal/winsvc/receiver.go:34-38`, `winsvc.go:83` |
| Alıcı açılamazsa öbür ölçümler sürer | `hostagent/internal/embedcol/embedcol.go:78-81` (`patient`) |
| `w3wp.exe` sürecinden havuz adı bulunabiliyor | `hostagent/internal/tracing/system_windows.go:397`, `parse.go:42` |
| Topoloji yalnız trace'ten çıkıyor; süreç varlık türü yok | `internal/topology/aggregator.go:1-7`, `internal/entity/identity.go:19-34` |
| Sunucunun IP adresi hiçbir yoldan gelmiyor | `host.ip` araması `internal` ve `hostagent` içinde 0 eşleşme |
| Node ve pod IP'si varlık etiketinde var | `internal/entity/normalize.go:173`, `:193` |

## 3. Toplama

**Çağrı.** `GetExtendedTcpTable`, `TCP_TABLE_OWNER_PID_ALL`, IPv4 ve IPv6 için ayrı. Dinleyenler ve bağlantılar tek çağrıda gelir. En az Windows Server 2008 ister; Microsoft'un sayfası özel yetki şartı yazmıyor ([kaynak](https://learn.microsoft.com/en-us/windows/win32/api/iphlpapi/nf-iphlpapi-getextendedtcptable)). UDP kapsam dışı: UDP tablosunda karşı adres yoktur. ETW ya da sürücü kullanılmaz.

**Süreç adı** (biçim `windows-agent-design.md` K6 ile aynı):

| Sıra | Anahtar | Nereden |
|---|---|---|
| 1 | `iis:<havuz>` | `w3wp.exe` komut satırı, var olan kod |
| 2 | `svc:<servis>` | servis listesindeki süreç kimliği; aynı çağrı `winsvc/read_windows.go` içinde yapılıyor |
| 3 | `proc:<exe adı>` | süreç listesi (`CreateToolhelp32Snapshot`), sürece tutamaç açılmaz |

K6 üçüncü sırada exe yolunun özetini yazar; burada okunur ad seçildi. Birden çok servis taşıyan `svchost.exe` üçüncü sırada kalır.

Program adı küçük harfe çevrilir. Gelen bağlantıda HTTP.sys `sys:http.sys`, çekirdeğin öbür portları (111, 139, 445, 1723, 2049) ve giden
bağlantıları `proc:system` olur (ikisi de süreç 4). HTTP.sys yalnız IIS değildir: WinRM (5985) gibi başka programlara da hizmet eder.

**Yetki.** Ajan varsayılan LocalSystem koşar (`docs/agent/windows-agent-kurulum.md:201`). Havuz adı için
`PROCESS_QUERY_LIMITED_INFORMATION` yeter (`system_windows.go:425`). Sanal hesapla kurulmuş ajanda bazı havuz adları okunamayabilir;
o satır `proc:w3wp.exe` olur. Ajan yalnız okur, süreçlere dokunmaz. Komut satırı gönderilmez.

**Sıklık.** 60 saniyede bir okunur. Yeni hedef bir sonraki okumada, değişmeyen 5 dakikada bir gönderilir. Değer son 5 dakikadaki en yüksek eşzamanlı bağlantı sayısıdır.

**Sunucuya yük: ölçülmedi.** IPv4 satırı 24, IPv6 satırı 56 bayttır; 10.000 bağlantı 240 KB ile 560 KB arası tampon demektir (hesap). Aynı çağrı bugün de dakikada bir yapıldığı için ek yük ikinci bir okuma ve süreç adı aramasıdır. Yalnız havuz adı saklanır,
sürecin başlama zamanıyla birlikte: Windows kimlikleri yeniden kullanır. Program ve servis adı her okumada listeden yeniden gelir.

**Görülmeyen.** İki okuma arasında açılıp kapanan bağlantı kaçar. Kapanmakta olan (`TIME_WAIT`) satırın sahibi genelde 0'dır, sürece bağlanamaz ve sayılmaz (denenmedi). Sayfa bu yüzden "bağlantı yok" demez, "görülmedi" der.

## 4. Birleştirme ve tavan

1. Dinleyen portlar çıkarılır. Yerel portu dinlenen satır **gelen**, öbürü **giden** sayılır.
2. Giden: yerel (geçici) port atılır → `süreç, karşı IP, karşı port`.
3. Gelen: karşı (geçici) port atılır → `süreç, yerel port, istemci IP`.
4. Karşı port 49152 ve üstüyse (RPC gibi) `dynamic` yazılır; yoksa her yeniden başlatma yeni seri açar.
5. Sunucunun kendisiyle konuşması (loopback, kendi IP'si) ve ajanın kendi süreci sayılmaz.
6. Bir süreç aynı porta 50'den çok adrese bağlanıyorsa fazlası `other` olur. Dinleyen port başına en çok 20 istemci, fazlası `other`.
7. Sunucu başına en çok **200 seri** (giden 150, gelen 50). Seçilen seri bir saat görülmedikçe yerini kaybetmez: sıralama oynadıkça seri açılıp kapanmasın. Tavan dolarsa sayısı ajan loguna ve sayfaya yazılır.

Dilim 1'de kesinleşenler:

- Sayılan durumlar `ESTABLISHED` ve `CLOSE_WAIT`: ikisinde de süreç bağlantıyı hâlâ tutar, biriken `CLOSE_WAIT` görülmeye değer. Yanıt
  almamış bağlantı denemesi (`SYN_SENT`) sayılmaz.
- 50 ve 20 sınırı kendi adıyla görünen adreslerdir; `other` satırı bunlara eklenir ama 150 / 50 tavanının içindedir.
- Yalnız loopback'te dinleyen port gönderilmez: dışarıdan kimse bağlanamaz.
- Yer boşken en çok bağlantılı hedef önce girer; eşitlikte ada göre. Yeri olan hedef sayısı düşse de yerini korur.
- Dinlenen yerel port 49152 ve üstüyse birleştirilmez (4. madde yalnız karşı port içindir). Yeniden başlayınca değişen RPC portları bir saat
  yer tutabilir; bir günlük ölçümde `left_out_in` sıfırdan büyükse yeniden bakılır.
- İstemcisi olmayan port satırı (`peer` boş) yerini yalnız başka isteyen yokken tutar: gelen tavanı dolunca yeni istemciye bırakır, kendi portuna
  istemci gelince hemen silinir. Yer bulamayan boş port da `left_out` metriğine girer; logda ayrı
  yazılır (`left_out_idle`), tavan kararı ona göre verilmez.
- Kabul edilmiş bağlantı, dinleyen soket kapansa da gelen sayılır. Dinleyeni hiç görülmemişse (iki okuma arasında açılıp kapanmış) yön bilinemez ve
  giden görünür; yerel port 49152'nin altında, karşı port 32768 ve üstündeyse karşı port `dynamic` yazılır (Linux istemcileri 32768'den başlar).
  Yerel port da 49152 ve üstüyse ayırt edilemez, port olduğu gibi kalır.
- Servis listesi okunamazsa son okunan liste kullanılır (program adı değişmemiş süreçler için). Hiç okunamadıysa ilk 5 okuma atlanır, sonra program adı yazılır.
- IPv4 ya da IPv6 tablosundan biri okunamazsa o tablonun son bilinen dinleyenleri kullanılır: `[::]` dinleyen soket IPv4 istemci de alır, satırı
  eksik olsa istemciler giden hedef görünürdü. Hiç okunamadıysa ilk 5 okuma atlanır, sonra yalnız okunan tabloyla sürer.
- 200, aynı andaki tavandır. Yer bir saatte boşaldığı için **bir günde** en çok yaklaşık 200 × 24 = 4.800 farklı istemcili ya da giden seri açılabilir; boş
  port satırları buna eklenir. Aşağıdaki tablo aynı andaki seriyi sayar; günlük sayı logdaki `new_series` ile ölçülür.
- Link-local IPv6 adresinin bölge numarası yazılmaz: numara ağ kartlarıyla değişir.

**IIS'te gelen bağlantı.** IIS'in portunu Windows çekirdeği (HTTP.sys, süreç 4) dinler. Gelen bağlantı bu yüzden havuza değil "IIS (HTTP.sys)" satırına yazılır (bilinen Windows davranışı, bu iş için denenmedi). Giden bağlantı havuzun kendisindedir.

| Hesap, 2.000 sunucu (`docs/DECISIONS.md` 2026-12-28 aynı sayıyı kullanır) | Seri | Örnek/sn |
|---|---|---|
| Ortalama 100 hedef (varsayım) | 200.000 | ~670 |
| Herkes tavanda (200) | 400.000 | ~1.330 |
| Kıyas: Windows servisleri | ~120.000 | ~400 |

Gerçek hedef sayısı ölçülmedi. Dilim 1 bunu ölçer; sonuç tavanı aşağı çekebilir.

## 5. Veri hangi yoldan gelir

| Seçenek | Artı | Eksi |
|---|---|---|
| **A. Metrik (öneri)** | Prod'da çalışan yol: ajan → merkezi Collector → VictoriaMetrics. "Son 15 dakikada kim kime" tek sorgu. Sunucu tarafında okuma kodu var (`internal/api/host_services.go`) | Adres etikettir; tavan şart |
| B. Log kaydı | Seri açmaz, uzun liste tek kayda sığar | Merkezi Collector ajan logunu ancak ayrı hat kurulursa taşır (`docs/operator/server-logs.md`); o kayıt ES'e değil `server_logs`'a gider. "Kim bana bağlanıyor" gövde araması ister |
| C. Ajanın OpAMP bağlantısı | Collector'a bağlı değil | OTLP değil; isteğe bağlı bağlantı; geçmiş tutmaz |

Biçim (adlar öneridir, sunucunun `host.name` bilgisi kaynaktan gelir):

```
host.process.connections  gauge {connections}   direction=out  process=iis:odeme  peer=10.0.0.12  port=1521
host.process.connections  gauge {connections}   direction=in   process=svc:kuyruk peer=10.0.0.40  port=5672
host.process.connections.left_out  gauge {targets}  direction=out
host.address              gauge 1               address=10.0.0.7      (dilim 3)
```

- `host.process.connections.left_out` tavana sığmayan hedef sayısıdır (sayfadaki "37 satır sığmadı"). Yalnız sıfırdan büyükken her okumada,
  sıfıra dönünce bir kez gider. `other` içinde sayılan adres sığmış sayılır.
- Bir hedef son gönderimden sonra hiç görülmediyse gönderilmez; görülüp kapandıysa son en yüksek değeri bir kez daha gider.

- Son 5 dakikada istemcisi görülmeyen dinleyen port `peer` boş, değer 0 olarak gider.
- Sunucunun kendi IP'si **kaynağa eklenmez**, ayrı küçük seridir: kaynağa eklenen her özellik var olan bütün serilere yeni kimlik verir (`render.go:75-77` aynı nedenle kaçınıyor).
- ClickHouse metrik yoluna iş eklenmez; prod metrikleri VictoriaMetrics'tedir.

## 6. Adres → ad

| Sıra | Kaynak | Sonuç |
|---|---|---|
| 1 | `host.address` serisi: ajan kurulu öbür sunucular | sunucu sayfasına bağlantı |
| 2 | Node'un `internal_ip` etiketi | node sayfası. Cluster'dan çıkan trafik çoğu kurulumda node IP'siyle görünür: "bu node'dan", hangi pod olduğu bilinmez |
| 3 | Hiçbiri | IP ve port olduğu gibi, "tanınmıyor" |

- Bir IP iki ada çıkıyorsa eşleme yapılmaz, "belirsiz" yazılır ve adaylar gösterilir.
- Yük dengeleyici, proxy ya da NAT arkasındaki gerçek hedef görünmez; ekranda dengeleyicinin adresi kalır.
- Süreç → servis: `iis:<havuz>` var olan havuz ↔ servis kuralıyla bağlanır (`internal/winevents`, `Serves`). Sunucu adından servis adı türetilmez.
- Ajanın DNS'e ters sorgu atması önerilmez: 2.000 sunucudan yeni DNS yükü ve eskiyen adlar. Karar 4.

## 7. Nerede görünür

**Sunucu sayfası, "Bağlantılar"** (servis listesinden sonra, `HostServerView.tsx:266`). İki tablo, `DataTable`:
- Kime bağlanıyor: süreç, hedef, port, bağlantı sayısı, son görülme. Kim bağlanıyor: port, süreç, istemci, sayı, son görülme.
- Üstte tek cümle: "8 süreç 23 hedefe bağlanıyor, 4'ü tanınmıyor."
- Liste tavanı dolduysa tablonun altında tek satır: "Liste dolu: en çok 150 giden satır tutulur, 37 satır sığmadı."
- Dar ekranda sığmayan sütunlar ürünün "+N sütun" menüsünden açılır (`HeadMenu.tsx`); yeni kalıp yok.
- Toplama kapalıysa bölüm boş değil "kapalı" der; veri okunamadıysa "okunamadı" der.
- Uç: `GET /api/hosts/connections?host=`, kendi dosyasında, `serveCached` 60 sn.

**Topoloji.** "Sunucu bağlantıları" adlı ayrı katman, varsayılan kapalı. Kesikli çizgi; çağrı, hata ve süre sayısı taşımaz, çünkü bilinmez. `topology_edges_5m`'e **yazılmaz**: o tablo çağrı grafiğidir ve kök neden hesabını besler (aynı uyarı
`internal/chstore/identity.go:80-85`). Trace'te zaten olan kenar ikinci kez çizilmez. Yalnız seçili düğümün bir adım çevresi okunur.
Sunucu kutusuna tıklayınca ürünün düğüm çekmecesi (`ui/Drawer`) açılır: bağlanan süreç, port, "Çağrı, hata ve süre bilinmiyor", sayfa bağlantısı. Servis düğümünde bugün ilk tık odaklar, ikinci tık çekmeceyi açar (`serviceMapNodeClick.ts`); taslak sunucu kutusunda tek tık gösterir.

## 8. Açma, kapama, sürüm

- Yerel ayar `receivers.connections: off | on`, varsayılan `off`. Yalnız gömülü Collector'da çalışır (servis alıcısı gibi, `render.go:130`).
- Uzaktan ayrı anahtar **ilk sürümde yok**: eski ajan tanımadığı anahtarda gelen ayarın tamamını reddeder (`hostagent/internal/intent/intent.go:193`, `:224`). Uzaktan "Performans sayaçları" kapatılırsa bu da kapanır (`render.go:127-130` ile aynı kural).
- Yerel dosya da tanınmayan anahtarı reddeder (`hostagent/internal/config/config.go:179`): eski sürüme dönülecekse satır önce silinir.
- Ajan kendini güncellemez; yeni sürüm paketle, operatörün eliyle kurulur. Sunucuya Collector kurulmaz.

## 9. Dilimler ve kabul

| Dilim | İş | Kabul |
|---|---|---|
| 1 | Alıcı, birleştirme, tavan (saf kod + Windows okuyucu). Tek test sunucusu | 10.000 bağlantılı CI denemesinde bir okuma < 200 ms ve ek bellek < 20 MB; seri ≤ 200; kapalıyken üretilen Collector ayarı bayt bayt bugünkü; bir gün sonra hedef ve seri sayısı yazılır |
| 2 | Uç ve sunucu sayfası, IP'ler çıplak | sayfa açılışında en çok 2 VM sorgusu; `netstat -ano` ile elle kıyasta aynı anda açık her hedef listede; kapalı, boş ve hata durumları ayrı |
| 3 | `host.address` ve adres defteri | iki test sunucusu birbirini adıyla gösterir; aynı IP'li iki sunucu "belirsiz"; bilinmeyen IP'ye ad uydurulmaz |
| 4 | Topoloji katmanı | katman kapalıyken bugünkü yanıt aynı ve ek sorgu yok; kök neden ve varlık ilişkileri değişmez |

Süre ve bellek sınırları öneridir. Testler: yön ayrımı, port birleştirme, tavanın kararlılığı, IPv6 ve IPv4-eşlemeli adres, kimliği yeniden kullanılan süreç, eski ajan ayarının aynen geçmesi. Her dilim ayrı onaylanır; dilim 1 sonucu olmadan dilim 2 başlamaz.

**Geri alma:** ayar `off` ve ajanı yeniden başlat; VM serileri saklama süresiyle düşer. Şema değişmediği için geri alınacak tablo yoktur.

## 10. Operatör kararları

Hepsi 2026-12-30'da önerildiği gibi onaylandı. 7. maddede sunucu henüz seçilmedi.

1. **Veri metrik olarak mı gelsin?** Öneri: evet (A). Log yolu ek Collector ayarı ister.
2. **Varsayılan kapalı mı?** Öneri: evet; önce tek test sunucusu. Varsayılanı açmak ölçümden sonra ayrıca sorulur.
3. **Sunucu başına 200 seri tavanı uygun mu?** Öneri: evet, dilim 1 ölçümüyle yeniden bakılır.
4. **Tanınmayan IP için DNS sorulsun mu?** Öneri: hayır. İhtiyaç çıkarsa ajan değil Coremetry, sınırlı ve önbellekli sorar.
5. **İstemci IP'leri görünsün mü?** Son kullanıcı bilgisayarları da listeye düşebilir. Öneri: evet, port başına en çok 20, kalanı `other`.
6. **Topoloji katmanı bu programda mı?** Öneri: evet ama son dilim; sunucu sayfası işe yararsa.
7. **Hangi test sunucusu?** Operatör seçer; IIS ve en az bir Windows servisi taşıyan bir sunucu en çok şeyi gösterir.

## 11. Doğrulanmadı

Okumanın gerçek sunucudaki süresi ve belleği (CI denemesi `TestTenThousandRowsOfWindows`); prod'da sunucu başına hedef sayısı; VictoriaMetrics'in bu seri sayısındaki sorgu süresi; HTTP.sys ve
`TIME_WAIT` satırlarının sahibi; sanal hesapta okunamayan süreçler; merkezi Collector'ın yeni metrik adlarını süzüp süzmediği.
