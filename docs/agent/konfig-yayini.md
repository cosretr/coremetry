# Ajan konfigini yayınlama (Settings → Agents → Konfigler)

Windows ajanlarının ayarlarını Coremetry'den değiştirme kılavuzu. Ajanı bağlamak ve alanların anlamı:
`windows-agent-uzaktan-yonetim.md`. Sözleşme: `opamp-server-design.md` §K6, §S4.

Yalnız Coremetry Windows ajanları konfig alır. OpenShift Collector'ları listede görünür ama konfigleri GitOps'ta kalır.

## Katmanlar

Bir ajan kendisine uyan bütün katmanları alır. Aynı alan birden çok katmanda varsa **sonraki** kazanır:

| Sıra | Kapsam | Uyan ajanlar |
|---|---|---|
| 1 | Genel | hepsi; ortam yazılırsa yalnız o ortam |
| 2 | Ortam | token'ının ortamı bu olanlar |
| 3 | Fleet | yapılandırmasında bu `fleet` olanlar; ortam da yazılabilir |
| 4 | Host | tek ajan; çekmecedeki "Ajanı kapat / aç" oluşturur |

Formda "Olduğu gibi" kalan alan gönderilmez: önceki katmanın ya da ajanın yerel değeri geçerlidir. "ajan henüz uygulamıyor"
yazan alanlar kabul edilir ama bugünkü ajan sürümünde etkisizdir.

## Yayın

1. **+ Katman** (ya da katmanda **Düzenle**) → alanları doldurun → **Önizle**.
2. Önizleme kaç ajanın etkileneceğini, hangi ortamlarda olduklarını ve satır farkını gösterir.
3. **Yayınla**. Genel, ortam ve fleet yayını ajanlara 60 saniyeye yayılarak gider; böylece Collector'lar aynı anda yeniden
   başlamaz. Sırası gelmeyen ajanda durum **Bekliyor**'dur. Çevrimdışı ajan yeniden bağlanınca alır.

   Beklemeyenler (bağlı ajana saniyeler içinde, HTTP ile bağlanana en geç 30 sn'de gider): tek host'a yayın, **Ajanı kapat / aç**, **Geri al**,
   ajanı kapatan (`agent: off`) her yayın ve yeni bağlanan ajanın ilk ayarı. Redis'siz ayrık kurulumda yayın en çok 30 sn geç
   fark edilir. Beklerken yeni bir yayın gelirse ajan yalnız sonuncusunu alır.

**Üretim:** ortamı üretim olan ya da ortamı boş bırakılan katmanda düğme **Onaya gönder** olur. Başka bir yönetici katmanı
açıp **İncele ve onayla** der. İsteyen kendi değişikliğini onaylayamaz, API token'ı ne isteyebilir ne onaylayabilir. Onay
beklerken katmana ikinci değişiklik yazılamaz; **Geri çek** / **Reddet** bekleyeni düşürür. Tek yöneticili kurulumda üretime
yayın yapılamaz: önce ikinci yönetici tanımlayın.

**Yayına girmedi:** yazım yarıda kalmış (süreç öldü) revizyon. Ajanlara hiç gitmedi, geri alınamaz; değişikliği yeniden yayınlayın.

**Geri alma:** revizyon satırında **Geri al**. Eski gövde yeni bir revizyon olarak yayınlanır; geçmiş silinmez.

**Kaldırma:** ajanlar kalan katmanlara döner. Hiç katman kalmazsa açık bir varsayılan (`agent: on`, `instrumentation: auto`)
gider ve geri kalan her şey yerel yapılandırmadan gelir.

## Tek host'u kapatma

Ajan çekmecesi → **Ajanı kapat**. Collector durur, ajan bağlı kalır ve aynı yerden açılır. Üretim host'unda bu da ikinci onayı
bekler; acil durumda sunucuda `coremetry-agent disable` onaysız çalışır. Anahtar ajanın kimliğine (`instance_uid`) bağlıdır:
state klasörü silinip ajan yeniden kurulursa yeni kimlik kapalı gelmez.

## Durumlar (ajan çekmecesi, "Uzaktan konfig")

| Durum | Anlamı | Ne yapmalı |
|---|---|---|
| Bekliyor | Yayının sırası bu ajana gelmedi (en çok 1–2 dakika) ya da ajan bağlı değil | Uzun sürerse bağlantıya bakın |
| Uyguluyor | Ajan deniyor; Collector yeniden başladıysa yaklaşık 2 dakika sürer | Bekleyin |
| Yanıt yok | 5 dakikadır sonuç bildirmedi | `agent.log` |
| Uygulandı | İstenen konfig çalışıyor | |
| Geri döndü | Ajan uygulayamadı, önceki konfigle çalışıyor; neden "Hata" satırında | Düzeltip yeni revizyon yayınlayın |

Denetim kayıtları: `opamp.config.publish`, `.rollback`, `.request`, `.reject`.
