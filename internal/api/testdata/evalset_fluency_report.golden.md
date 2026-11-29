# CoSRE akıcılık raporu — 2026-11-17

- Koşu: `ev-golden` · durum done · başlatan admin@example.test
- Uygulama v0.10.2493 · prompt p1 · yol v2
- Profil A: profil-hizli (`model-a`)
- Profil B: profil-buyuk (`model-b`)
- Üslup anahtarı (`cosre_conversation.style`): kapalı (canlı ayar), AÇIK (bu koşu için zorlandı), bilinmiyor (bu sürümden eski koşu)
- Doğrulama kipi (`cosre_conversation.verification`): shadow (canlı ayar), enforce (zorlandı) · zorla kipinde işaretlenen tur 1, yeniden üretilen tur 0
- Küme: `internal/copilot/evalset/conversation/fluency.json`; veri sahte, model çağrıları gerçek. Puanlama operatörün; aşağıdaki ölçütler otomatik sayımdır.

## Konuşmalar

### conv-x

neden conv-x

**Tur 1** — checkout nasıl?

| | profil-hizli (`model-a`) | profil-buyuk (`model-b`) |
|---|---|---|
| Cevap | Tabii! checkout sağlıklı. p95 310 ms.<br><br>Kaynak: service_health | - p95 310 ms<br>- hata \| %0,8<br>Başka bir sorunuz var mı? |
| Kademe | guided service_health | guided |
| Okunan veri | service_health · servis checkout · pencere 1h0m0s | okuma yok |
| Döngü turu · araç · model çağrısı | 0 · 0 · 1 | 0 · 0 · 1 |
| Token giriş / çıkış | 900 / 40 | 800 / 90 |
| Doğrulayıcı (denetlenen / doğrulanan / türetilen / uyuşmayan) | 2 / 1 / 1 / 0 | ölçülmedi |
| Yapısal ihlal | — | — |

**Tur 2** — peki dün?

| | profil-hizli (`model-a`) | profil-buyuk (`model-b`) |
|---|---|---|
| Cevap | Dün de aynıydı. | — |
| Kademe | loop | loop |
| Okunan veri | okuma yok | okuma yok |
| Döngü turu · araç · model çağrısı | 2 · 1 · 2 | 0 · 0 · 0 |
| Token giriş / çıkış | 3000 / 60 | 0 / 0 |
| Doğrulayıcı (denetlenen / doğrulanan / türetilen / uyuşmayan) | 1 / 0 / 0 / 1 — duration:999 ms | ölçülmedi |
| Yapısal ihlal | pencere "yesterday" çözülmedi | no answer (error) |

## Ölçütler

| Ölçüt | profil-hizli (`model-a`) | profil-buyuk (`model-b`) |
|---|---|---|
| Cevaplanan tur / toplam | 2 / 2 | 1 / 2 |
| Yapısal ihlalsiz tur | %50 | %100 |
| Kalıp açılış | %50 | %0 |
| Kalıp kapanış | %0 | %100 |
| Kalıp — model yazdı (dikiş süzgecinden önce) | %50 | %100 |
| Kalıp — sunucu satırı (Kaynak / genel cevap notu) | %50 | %0 |
| Ort. cümle | 2.0 | 1.0 |
| Ort. cümle (durum turları) | 3.0 | 1.0 |
| Ort. karakter | 26.0 | 52.0 |
| Madde listeli cevap | %0 | %100 |
| Soruyla biten cevap | %0 | %100 |
| Ort. döngü turu (cevaba kadar) | 1.0 | 0.0 |
| Ort. araç çağrısı | 0.5 | 0.0 |
| Ort. model çağrısı | 1.5 | 1.0 |
| Ort. veri okuması (sahte) | 0.5 | 0.0 |
| Ort. giriş token / tur | 1950.0 | 800.0 |
| Ort. çıkış token / tur | 50.0 | 90.0 |
| Ort. ilk token ms (döngü cevap turu) | 300.0 | — |
| Ort. döngü model ms / araç ms | 1200.0 / 80.0 | — |
| Doğrulayıcıdan geçen | %50 (1 / 2) | ölçülmedi |
| Türetilen değer içeren tur (değer) | 1 (1) | — |

Tanımlar: kalıp açılış/kapanış, cümle, karakter, madde listesi ve soruyla bitiş audit §4 S2 sorgusunun tanımlarıdır (`internal/ai/evalrubric/fluency.go`; sondaki "Kaynak:" satırı gövdeye girmez). Yüzdeler cevaplanan turlara göredir. Döngü turu ve araç çağrısı v0.10.2318 döngü telemetrisinden (yoksa tur kancası); "—" = ölçülmedi. Doğrulayıcı (E1, gölge): bir tur cevaptaki sayı/saat/ad iddialarının hiçbiri uyuşmazsa geçer; türetilen değer (kanıttaki iki değerin toplamı, farkı, oranı) geçmeyi bozmaz, ayrı sayılır; payda yalnız model anlatımı olan turlardır. Kalıp (v0.10.2338): "model yazdı" = modelin metninde kalıp açılış/kapanış vardı (ekrana ulaşan ya da cevap dikişinin sildiği); "sunucu satırı" = cevap metninde sunucunun düz Kaynak satırı ya da genel cevap notu (v2'de üslup açıkken ikisi de adım çipine taşınır).
