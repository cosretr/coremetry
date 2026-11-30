// v0.10.2307 / v0.10.2400 — vitest kurulumu: TR ve EN katalogları üretimde
// tembel (lib/i18n.ts loadCatalog; main.tsx ilk çizimden önce bekler).
// Testler ikisini de eşzamanlı görsün — modül düzeyindeki t() sabitleri
// (NOISE_REASONS, ANOMALY_KIND_PLAIN…) dahil — diye kataloglar burada
// globalThis'e bırakılır; lib/i18n.ts yalnız MODE==='test'te, kendi
// değerlendirmesinde okur (üretimde ölü kod). i18n'i burada STATİK import
// etmiyoruz: modül, test dosyasının vi.mock('@/lib/branding') kaydından önce
// gerçek branding ile önbelleğe girerdi. Katalog dosyalarının bağımlılığı yok.
import { EN, EN_EAGER } from '../lib/i18n.en';
import { TR } from '../lib/i18n.tr';

(globalThis as { __cmI18nPreload?: unknown }).__cmI18nPreload = { tr: TR, en: EN, eager: EN_EAGER };

// v0.10.2513 — Node 25 kendi global `localStorage`ını taşır (dosya yolu verilmeden
// kullanılamaz: getItem işlev değil) ve jsdom ortamında window.localStorage'ı
// gölgeleyebilir. Depoyu MODÜL YÜKLENİRKEN okuyan kütüphaneler (@grafana/ui
// logger; tembel grafik parçası yüklendiği anda) "window.localStorage.getItem is
// not a function" ile testin tamamını düşürüyordu — yük altında ara ara
// (Messaging.lang), Problem sayfasına grafik satırı gelince her koşuda
// (AlertProblemDetail.layout). Depo bozuksa bellek içi bir eşdeğeri konur;
// çalışan jsdom deposuna ve testlerin kendi stub'larına dokunulmaz.
if (typeof window !== 'undefined') {
  for (const key of ['localStorage', 'sessionStorage'] as const) {
    let cur: Storage | undefined;
    try { cur = window[key]; } catch { cur = undefined; }
    if (cur && typeof cur.getItem === 'function') continue;
    const mem = new Map<string, string>();
    const shim: Storage = {
      get length() { return mem.size; },
      clear: () => mem.clear(),
      getItem: k => (mem.has(k) ? mem.get(k)! : null),
      key: i => [...mem.keys()][i] ?? null,
      removeItem: k => { mem.delete(k); },
      setItem: (k, v) => { mem.set(k, String(v)); },
    };
    Object.defineProperty(window, key, { value: shim, configurable: true, writable: true });
    Object.defineProperty(globalThis, key, { value: shim, configurable: true, writable: true });
  }
}
