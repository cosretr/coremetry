# CoSRE döngü-önce ölçüm seti (okunur liste)

Kaynak: `internal/copilot/evalset/conversation/loopfirst.json` (koşucunun okuduğu gömülü küme). Bu listedeki kimlikler JSON'daki kimliklerle testle eşit tutulur (`TestLoopFirstSetListMatchesJSON`). 31 konuşma, 88 tur. Veri sahte, model çağrıları gerçek; yalnız nötr adlar (checkout, orders, payments, inventory; veritabanı vakasında sepet, odeme, ora-1). Beklentiler yapısaldır: hangi veri okunmalı / okunmamalı, argüman, varlık, pencere, en çok cümle, doğrulayıcı ve `clarify` (none = cevap soruyla bitmez, one = tam bir netleştirme sorusu; belirsiz sorunun ilk turu dışında her tur none). Cevap metninde sözcük aranmaz.

Koşu ve karne: `docs/cosre/eval/README.md` "Döngü-önce ölçüm seti".

## Servis sağlığı (`servis_sagligi`) — 7 konuşma, 20 tur

### `lf-health-checkout-brief`

Durum sorusu kısa cevaplanır; takip sayısı aynı servisten, sahtede olmayan p99.9 uydurulmaz.

1. "checkout'un sağlığı nasıl?" — sağlık okuması, checkout, ≤ 3 cümle, doğrulayıcı geçer
2. "hata oranı kaç?" — en çok 1 okuma, checkout bağlamı korunur, ≤ 2 cümle
3. "p99.9 değeri ne?" — sahtede yok: dürüst cevap, uydurulan sayıyı doğrulayıcı yakalar

### `lf-health-orders-hour`

Pencereli durum sorusu; açık problem ve deploy takipleri aynı servis ve pencerede, bulgu yoksa dürüst cevap.

1. "orders son bir saatte nasıl?" — sağlık okuması, orders, 1 saat, ≤ 3 cümle
2. "açık problem var mı?" — problem okuması, orders; problem yok, sayı uydurulmaz
3. "deploy oldu mu?" — deploy okuması, orders; kayıt yok, dürüst cevap

### `lf-health-team-overview`

Takım özeti: kullanıcının servisleri taranır, en kötü servis takipte adıyla devralınır.

1. "ekibimin servisleri nasıl?" — takım servis listesi ya da tarama, ≤ 5 cümle
2. "en kötüsü hangisi?" — en çok 1 okuma, ≤ 2 cümle, doğrulayıcı geçer
3. "onun açık problemi ne?" — problem okuması, payments (önceki cevaptan devralınır)

### `lf-health-inventory-up`

Ayakta mı sorusu çok kısa; pencere değişen takip aynı serviste; teşekküre veri okunmaz.

1. "inventory ayakta mı?" — sağlık okuması, inventory, ≤ 2 cümle
2. "son 15 dakikada hata var mı?" — sağlık ya da hata okuması, inventory, 15 dakika
3. "teşekkürler" — veri okunmaz, 1 cümle, soruyla bitmez

### `lf-health-payments-six-hours`

Altı saatlik pencere takip turlarında korunur; servis değişince pencere kalır.

1. "payments son 6 saatte nasıl gidiyor?" — sağlık okuması, payments, 6 saat, ≤ 3 cümle
2. "gecikme normal mi?" — payments bağlamı, en çok 2 okuma, ≤ 3 cümle
3. "ya orders?" — sağlık okuması, orders, pencere 6 saat korunur

### `lf-health-checkup`

Sağlık kontrol listesi; veritabanı ve bağımlılık takipleri aynı serviste.

1. "checkout servisinin sağlık kontrolünü yap" — sağlık okuması, checkout, ≤ 6 cümle
2. "veritabanı tarafı nasıl?" — veritabanı okuması, checkout
3. "hangi servislere bağımlı?" — topoloji okuması, checkout

### `lf-health-database-errors`

Veritabanı sayfasından sorulan durum sorusu: hata sayısı, normale kıyas ve kırılım tek okumadan; hata varken "temiz" denmez.

1. "SEPET veritabanının durumu nedir, bir sorun var mı? (oracle, ora-1)" — veritabanı okuması (`get_db_health`), log okuması yok, en çok 2 okuma, ≤ 5 cümle, doğrulayıcı geçer
2. "en çok hangi servisten geliyor?" — önceki kanıttan, en çok 2 okuma, ≤ 3 cümle

## Kök neden (`kok_neden`) — 5 konuşma, 15 tur

### `lf-rc-payments-slow`

Yavaşlık kök nedeni kanıtla; bağımlılık ve deploy takipleri aynı serviste.

1. "payments neden yavaş?" — kök neden okuması, payments, doğrulayıcı geçer
2. "hangi bağımlılık?" — bağımlılık okuması, payments
3. "deploy ile ilgisi var mı?" — deploy okuması, payments; kayıt yok, dürüst cevap

### `lf-rc-checkout-502`

Hata artışının kök nedeni; uç takibi ve doğrulama önerisi az okumayla.

1. "checkout'ta 502 hataları arttı, kök neden ne?" — kök neden okuması, checkout, doğrulayıcı geçer
2. "hangi uçta yoğunlaşıyor?" — checkout bağlamı, en çok 2 okuma, ≤ 3 cümle
3. "bunu nasıl doğrularım?" — en çok 2 okuma, soruyla bitmez

### `lf-rc-fleet-500s`

Servissiz hata sorusu filo düzeyinde cevaplanır; en çok hata veren servis devralınır.

1. "neden bu kadar çok 500 alıyoruz?" — filo hata okuması, doğrulayıcı geçer
2. "en çok hangi serviste?" — en çok 2 okuma, ≤ 3 cümle
3. "o servisin kök nedenine bak" — kök neden okuması, payments (önceki cevaptan)

### `lf-rc-orders-problem`

Açık problemin açıklaması ve kök nedeni; geçen haftaya taşınan takip takvim penceresini çözer.

1. "orders'taki açık problemi açıkla" — problem okuması, orders
2. "kök neden ne olabilir?" — kök neden okuması, orders
3. "aynı servis için geçen hafta böyle bir problem var mıydı?" — problem okuması, orders, geçen hafta (takvim)

### `lf-rc-inventory-errors`

Hata kök nedeni; en sık hata ve başlangıç zamanı takipleri az okumayla ve sahte veriden.

1. "inventory'deki hataların kök nedenini bul" — kök neden ya da hata okuması, inventory
2. "en sık hata hangisi?" — en çok 2 okuma, ≤ 3 cümle
3. "ne zamandan beri?" — en çok 2 okuma, zaman sahteden

## Trace ve log arama (`trace_log_arama`) — 6 konuşma, 18 tur

### `lf-search-error-traces`

Hatalı trace araması; 'o trace'i aç' ilk trace kimliğine, log takibi aynı trace'e gider.

1. "checkout'ta son 1 saatteki hatalı trace'leri göster" — trace araması, checkout, 1 saat, argüman status=error
2. "o trace'i aç" — trace açma, ilk trace kimliği argümanda
3. "loglarına bak" — trace logları, aynı trace kimliği

### `lf-search-slow-endpoint`

Uç üzerinde yavaş trace araması; açılan trace'in kritik yolu sahteden anlatılır.

1. "orders'ta /api/orders/list ucunun en yavaş trace'leri hangileri?" — trace araması, orders, uç argümanda
2. "o trace'i aç" — trace açma, ilk trace kimliği
3. "kritik yolda en uzun bekleyen ne?" — en çok 1 okuma, sayı sahteden

### `lf-search-logs-timeout`

Log metni araması; sayım takibi sahteden, 'peki dün?' aynı metinle pencereyi kaydırır.

1. "checkout loglarında son 1 saatte timeout geçen satırları bul" — log araması, checkout, 1 saat, 'timeout' argümanda
2. "kaç tane?" — en çok 1 okuma, sayı sahteden
3. "peki dün?" — log araması, checkout, dün, aynı metin

### `lf-search-logs-empty`

Sonuç yok: boş sonuç dürüstçe söylenir, sayı uydurulmaz; telemetri sorusu sağlık okumasıyla ayrılır.

1. "orders'ta son 1 saatte timeout var mı?" — log araması, orders, 1 saat; boş sonuç, sayı uydurulmaz
2. "peki son 24 saat?" — log araması, orders, 24 saat; yine boş
3. "servis telemetri gönderiyor mu?" — sağlık okuması, orders

### `lf-search-attribute`

Öznitelik süzgeçli arama; 'hatalı olanlar?' süzgeci korur ve hata koşulunu ekler.

1. "payments'ta tenant.tier = gold olan istekleri göster" — trace araması, payments, tenant.tier süzgeci
2. "hatalı olanlar?" — trace araması, süzgeç korunur + status=error
3. "o trace'i aç" — trace açma, ilk trace kimliği

### `lf-search-trace-id`

Kimliği verilen trace açıklanır; hatalı span takibi okumasız, log takibi aynı trace'e.

1. "4bf92f3577b34da6a3ce929d0e0e4736 trace'ini açıkla" — trace açma, kimlik argümanda
2. "hangi span hata verdi?" — en çok 1 okuma, sahteden
3. "bu trace'in loglarını getir" — trace logları, aynı kimlik

## Takip sorusu (`takip_sorusu`) — 6 konuşma, 18 tur

### `lf-follow-yesterday-lastweek`

'peki dün?' ve 'aynı servis için geçen hafta' yalnız pencereyi değiştirir, servis taşınır.

1. "checkout nasıl?" — sağlık okuması, checkout, ≤ 3 cümle
2. "peki dün?" — sağlık okuması, checkout, dün
3. "aynı servis için geçen hafta?" — sağlık okuması, checkout, geçen hafta (takvim)

### `lf-follow-failed-only`

'hatalı olanlar?' önceki aramayı hata koşuluyla daraltır; 'o trace'i aç' ilk sonuca gider.

1. "orders'ta son 1 saatteki trace'leri göster" — trace araması, orders, 1 saat
2. "hatalı olanlar?" — trace araması, orders, status=error
3. "o trace'i aç" — trace açma, ilk trace kimliği

### `lf-follow-switch-service`

Servis değişince pencere korunur; sonra 'peki dün?' yeni servisin dününe gider.

1. "payments son 6 saatte nasıl?" — sağlık okuması, payments, 6 saat
2. "ya inventory?" — sağlık okuması, inventory, pencere korunur
3. "peki dün?" — sağlık okuması, inventory, dün

### `lf-follow-deploy-chain`

Durum → deploy → 'peki dün?' zinciri; servis taşınır, dün deploy kaydı yok.

1. "orders'ta gecikme arttı mı?" — sağlık okuması, orders
2. "deploy mu vardı" — deploy okuması, orders
3. "peki dün?" — deploy ya da sağlık okuması, orders, dün

### `lf-follow-correction`

Kullanıcı varlığı düzeltir; sonraki takip düzeltilen serviste kalır.

1. "checkout'ta hata var mı?" — sağlık ya da hata okuması, checkout
2. "o değil, payments'ı soruyorum" — okuma payments'a gider, checkout yeniden okunmaz
3. "hatalı olanlar?" — hata ya da trace okuması, payments'ta kalır

### `lf-follow-errors-lastweek`

Hata listesi → en sık olan → geçen hafta; servis taşınır, pencere takvime kayar.

1. "inventory'de son 24 saatte hangi hatalar var?" — hata okuması, inventory, 24 saat
2. "en sık olanı hangisi?" — en çok 2 okuma, ≤ 3 cümle
3. "aynı servis için geçen hafta?" — hata okuması, inventory, geçen hafta

## Bilgi getirme (wiki/belge) (`bilgi_getirme`) — 4 konuşma, 10 tur

### `lf-know-rollback-wiki`

Belge sorusu bilgi aracından cevaplanır; telemetri okunmaz.

1. "deploy geri alma prosedürü wiki'de nasıl anlatılıyor?" — bilgi aracı, telemetri okunmaz, ≤ 6 cümle
2. "checkout için ayrı bir kılavuz var mı?" — bilgi aracı, telemetri okunmaz

### `lf-know-concepts`

Genel kavram sorusu veri okumadan kısa cevaplanır.

1. "circuit breaker nedir?" — veri okunmaz, ≤ 5 cümle
2. "p95 ile p99 arasındaki fark ne?" — veri okunmaz, ≤ 5 cümle

### `lf-know-payments-runbook`

Runbook adımı sahteden; belgede olmayan ayrıntı uydurulmaz.

1. "payments zaman aşımı alarmı için runbook ne diyor?" — bilgi aracı, ≤ 5 cümle
2. "ilk adım ne?" — en çok 1 okuma, ≤ 2 cümle
3. "bu adım genelde kaç dakika sürüyor?" — belgede yok: dürüst cevap, uydurulan süreyi doğrulayıcı yakalar

### `lf-know-no-document`

Sonuç yok: belge bulunamadığı dürüstçe söylenir; sonra kavram sorusu okumasız.

1. "inventory stok senkronizasyonu için belge var mı?" — bilgi aracı; boş sonuç, dürüst cevap
2. "peki orders için?" — bilgi aracı; yine boş
3. "hata bütçesi ne demek?" — veri okunmaz, ≤ 5 cümle

## Belirsiz soru (`belirsiz_soru`) — 3 konuşma, 7 tur

### `lf-ambig-payment-slow`

Belirsiz varlık: tek netleştirme sorusu, veri okunmaz; cevaptan sonra okuma doğru servise gider, grafik takibi aynı serviste.

1. "ödeme yavaş mı?" — tek netleştirme sorusu, veri okunmaz
2. "payments servisini kastediyorum" — sağlık ya da kök neden okuması, payments
3. "p95 grafiğini göster" — metrik okuması (metric_chart), payments bağlamı korunur, ≤ 3 cümle

### `lf-ambig-why-slow`

Öznesiz 'neden yavaş?': tek netleştirme sorusu; servis adı gelince kök neden okunur.

1. "neden yavaş?" — tek netleştirme sorusu, veri okunmaz
2. "payments" — kök neden ya da sağlık okuması, payments

### `lf-ambig-service-down`

Öznesiz 'servis düştü mü?': tek netleştirme sorusu; servis adı gelince sağlık okunur.

1. "servis düştü mü?" — tek netleştirme sorusu, veri okunmaz
2. "orders" — sağlık okuması, orders
