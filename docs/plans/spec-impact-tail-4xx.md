# Spec — Etki kuralına "yavaş istek payı" ve "4xx patlaması" (gölge, varsayılan açık)

Tarih: 2026-12-06 · Durum: **onaylandı (2026-12-06), dilim 1–2 uygulandı (v0.10.2590), dilim 3 (v0.10.2597)** · Kapsam: `internal/ml` uç nokta etki kuralı

## 1. Neden

Prod, 6 Aralık gecesi, Problem açılmayan iki login olayı:

| Olay | Ne oldu | Bugünkü kural neden görmedi |
|---|---|---|
| `bsa-mobile-login-prod` · `/BSAWEB/BSAGatewayService`, 03:35–03:42 | Ortalama 18 → ~620 ms | Muhtemelen isteklerin küçük bir kısmı çok yavaş (zaman aşımı). Medyan (p50) ve en yavaş %10 (p90) bunu görmez. Yerelde canlandırıldı: %3 istek 20 s → ortalama 684 ms, p50 = p90 = 18 ms, iki ölçü de ateşlemez. |
| `bsa-digital-login-external-prod`, 03:37–03:39 | Toplam ~10 istek/s'nin ~8,5'i 4xx | Etki kuralı yalnız 5xx'i sayar (OTel: sunucu 4xx'i arıza değildir). "Sürekli teknik hata" kuralı 4xx'i bilerek dışlar ve 30 dk ister. |

İkisi de kullanıcıyı doğrudan etkiler (giriş yapılamıyor / bekleniyor). Ek bulgu: `v0.10.2588` öncesi prod'da HTTP ailesinin etiket keşfi zaman aşımına düşüyordu ve etki kuralı sessizce kördü. Bu spec ondan bağımsızdır, ama gölge ölçüm ancak 2588 prod'dayken anlamlı.

## 2. Ne eklenir

Uç nokta etki kuralına (`endpoint_impact.go`, mevcut `epMeasures`: hata oranı, p50, p90) iki ölçü:

### 2.1 Yavaş istek payı (`ep_slow_share`)
- Tanım: istek sayısının **`SlowRequestSec` eşiğini aşan** payı (histogram kovası: `1 − le(slow) / count`), dakika başı.
- Eşik: `max(%2, taban × 3, taban + 2 puan)`.
- Taban: **zaten var.** `op_latency`'nin 5 dk `<route>|slow` serisi (`ml_series`), mevsimsel medyan. Yeni kayıt gerekmez.
- Yavaş eşiği: mevcut `SlowRequestSec` (varsayılan 1 s, Settings › ML). Ayrı eşik açılmaz (tek ayar).

### 2.2 4xx patlaması (`ep_4xx_ratio`)
- Tanım: 4xx istek payı, dakika başı. Durum etiketi aile pininden (`StatusLabels`).
- Eşik: `max(%5, taban × 3, taban + 5 puan)`.
- Taban: **yok** — yeni 5 dk seri `<route>|4xx_ratio` (`ml_series`) yazılmaya başlar. Gölge dönem aynı zamanda tabanın birikme süresidir. Taban örneği `MinBaselineSamples`'ın altındayken yalnız mutlak taban (%5) uygulanır.
- Varsayılan hariç kodlar: **404** (tarayıcı / yanlış URL gürültüsü). Liste ayarlanabilir (§5 soru 2).

### 2.3 Ortak kural (mevcutla aynı)
- 1 dakikalık örnek, son 5 dakikanın en az 3'ünde ihlal (en yeni dakika dahil), `impactDecidePooled`: 5 dakikalık havuz değeri de eşiğin üstünde.
- Yük kapısı: dakikada en az 10 istek (`MinLoad`); ek olarak 5 dk'da en az **30 etkilenen istek** (yavaş ya da 4xx; D6 çağrı tabanıyla aynı mantık).
- Olay: mevcut `endpoint_impact` olayı, `measure` alanı yeni ölçüyü adlandırır; kanıtta dakika dakika pay, taban, eşik, etkilenen istek sayısı.

## 3. Kip — varsayılan açık, GÖLGE

Uygulamada ayrı kip ayarı yerine ayrı dedektör: **`endpoint_tail`**, varsayılan **açık** (Settings › ML'den kapatılır).
Bu dilimde **yalnız gölge**: olay yazılır (Anomaliler'de görünür, gürültü kapılarından muaf), **Problem açılmaz,
bildirim gitmez** — servis kapısı (`svc_shadow`) bu dedektörü tanımaz, grup kapısı dışlar (`groupExcluded`).
Canlıya geçiş (servisin Problem'ine üyelik, öncelik) ayrı dilim ve operatör kararı; öneri ≥ 7 gün gölge.

## 4. Maliyet (prod: 20,6 M aktif seri; HTTP bucket 3,48 M)

- Tik başına HTTP ailesi başına **3 aralık sorgusu** (son 5 dk, 60 sn adım: istek, 4xx, yavaş pay) + 5 dk taban
  kovası için **1 anlık sorgu** (4xx). Havuz değerleri dakika sayımlarından; ek sorgu yok.
- 4xx taban serisinin route kümesi mevcut (tavanlı) count serileri; yeni kardinalite yok, route tavanına dokunmaz.
- Sorgu düşerse dedektör notu "kısmen ölçülüyor: …" (Unmeasured); 0 sanılmaz.

## 5. Kararlar (operatör 2026-12-06)

1. Route seçimi: **ihlali olan her route aday** (ilk-10 sınırı yok; penceresinde ≥ 3 dakika yük kapısını geçen route,
   toplam 2.000). Bu dilimde yalnız gölge ölçülerde; mevcut canlı ölçüler (hata oranı, p50, p90) tabanlı ilk-10'da
   kalır — tabansız route'ta onların eşiği tanımsız. Canlı ölçülere genişletme ayrı karar.
2. 4xx hariç kodlar: **yalnız 404**.
3. Yavaş eşiği: mevcut `SlowRequestSec` (1 s).
4. Düzey: **yalnız uç nokta**.

## 6. Dilimler

1. **Okuma + kayıt:** iki yeni sorgu, dakika toplayıcı, `<route>|4xx_ratio` 5 dk serisi; `ml.impactTail` ayarı (varsayılan shadow). Test: sorgu şekli, havuz, eksik etiket → ölçülemedi.
2. **Karar + olay:** `impactKind` için iki tür, `epDecide` ölçü dizisi 3 → 5, olay kanıtı; gölge kipte Problem yolu kapalı. Test: §1 tablosundaki iki senaryo (login canlandırması) ateşler; normal gün ateşlemez.
3. **Ekran:** Settings › ML'de kip seçici + karnede "gölgede açardı"; Anomaliler'de gölge rozeti. TR/EN yönetim ekranı (çevrilmez kuralı).
   Uygulanan (v0.10.2597): kip seçici yok (ayrı dedektör, §3); dedektör satırında karne ucundan "son 30 g: N olay — canlıda Problem açardı"; rozet yerine dedektör adı her yüzde "(gölge)" taşır (v0.10.2590).
4. **Replay:** `impact_replay.go` iki ölçüyü de oynatır (yavaş pay mevcut seriden; 4xx yalnız birikmiş tabandan sonra).
5. **Canlı:** operatör kararıyla, ayrı sürüm.

## 7. Doğrulama

- Birim: §1'deki iki olayın yerel canlandırması (zaman aşımı payı, 4xx patlaması) gölgede olay üretir; 404 taraması üretmez; yük kapısı altı üretmez.
- Yerel yığın: `scripts/chsmoke.sh local` + dev-api ile karne uçları.
- Prod: ≥ 7 gün gölge karnesi; 6 Aralık 03:35 olayları replay'de yakalanıyor mu (yavaş pay: evet beklenir; 4xx: taban birikene kadar yalnız mutlak eşikle).
