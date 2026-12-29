# v1.0.0

Yeni arayüz ve kararlı sürüm serisi. Bir önceki sürüm: v0.10.2736.

## Yenilikler
- **Yeni görünüm:** üst çubuk, menü, listeler, grafikler, ayrıntı sayfaları, topoloji, giriş, CoSRE ve ayarlar aynı düzende;
  telefonda ve dar ekranda da çalışır.
- **Beş yeni tema:** Legacy (varsayılan), Coremetry, Mavi, Orman, Gece ve "Sistemle aynı". Eski temalar listede kalır.
- **Topoloji:** bir servise tıklayınca yolu öne çıkar ve ayrıntısı açılır.
- Logs, Metrics ve grafik yazılarının çoğu Türkçe ve İngilizce.

## Düzeltmeler
- Topoloji, yarıda kesilen sorguda "servis yok" göstermiyor; hata veriyor.
- Vardiya sayfasında üst çubuk kaymıyor.

## Geçiş
- v0.10.2736'dan geçişte yeni tablo, kolon, göç ya da zorunlu ortam değişkeni yok. Daha eski sürümden geçiş için
  `docs/RELEASE-1.0.md` §3.
- Tema seçmiş kullanıcının renkleri aynı kalır, sayfa düzeni herkeste yenidir.
- **Klasik görünüme dönmek:** Ayarlar › Branding › "Yeni temaları herkese aç" kutusunu kapatın.

## Bilinen eksikler
- Logs ve Metrics'te birkaç yazı (durum satırı, karşılaştırma etiketleri) İngilizce arayüzde hâlâ Türkçe.
