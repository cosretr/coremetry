# WIP — yarım kalan dilimler (2026-12-20)

Taban: `7c8828f7c` (origin/main). Commit'lenmemiş, kapıdan GEÇMEMİŞ, gözden
geçirilmemiş ajan çıktısı. Uygulamak için: `git apply wip/<ad>.patch`.

- `dilim4-external-frontend.patch` — External audit Dilim 4 (v0.10.2671):
  operatörün ExternalHostDetail.tsx sayfası üstüne liste RED sütunları,
  detay grafikleri, sayfalı yol tablosu, metot süzgeci, zarf (çıplak dizi
  kaldırıldı). Ajan tam kapıyı koşmak üzereydi; kapı koşmadı.
- `db-summary-10s.patch` — v0.10.2672 db_summary_10s (Databases detay 10 sn
  kova, TTL 2 gün, ≤1 sa pencere). Sıra pin testleri güncellendi mi
  doğrulanmadı; kapı koşmadı. Kalan: db_summary_10s_test.go, chsmoke testi,
  FE source tipi + köprüleme max(5, ceil(300/bucketSec)), DECISIONS/SCHEMA.
- Başlanmadı: v0.10.2673 outbound_summary_10s (yol kırılımı yok, TTL 2 gün).

İki yama birbirinden bağımsız uygulanabilir (ikisi de 7c8828f7c üstünde
--check temiz); ikisi birlikte uygulanırsa çakışma denetlenmedi.
Bitince bu dizini sil.
