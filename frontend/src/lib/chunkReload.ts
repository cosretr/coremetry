// chunkReload.ts — lazy chunk yüklenemeyince sayfayı kurtarma (ErrorBoundary,
// main.tsx 'vite:preloadError').
//
// v0.10.2633 — operator-reported: sürüm geçişinden sonra Trace sayfası
// "Failed to fetch dynamically imported module" ile hata ekranında kaldı;
// oto-yenileme de "Reload page" de kurtarmadı. Sunucu, olmayan bir assets/
// dosyasının 404'ünü bir yıllık "immutable" başlığıyla dönüyordu
// (internal/api/spa_cache.go); tarayıcı 404'ü sakladı ve düz yenileme
// saklanan cevabı kullanmaya devam etti. Sunucu artık 404'ü saklatmıyor;
// buradaki adım ZATEN saklanmış 404'ü siler: chunk'ı önbelleği atlayarak
// (cache: 'reload') yeniden ister — taze cevap önbellekteki girdinin yerine
// geçer — sonra sayfayı yeniler.

const CHUNK_ERRORS = [
  /Failed to fetch dynamically imported module/i, // Chromium
  /error loading dynamically imported module/i, // Firefox
  /Importing a module script failed/i, // Safari
  /Loading chunk \d+ failed/i,
];

export function isChunkLoadError(msg: string): boolean {
  return CHUNK_ERRORS.some(re => re.test(msg));
}

/** Hata metnindeki chunk adresi; yalnız aynı origin'in /assets/ yolu. */
export function failedChunkUrl(msg: string, origin: string): string | null {
  const m = /https?:\/\/[^\s'")]+/.exec(msg);
  if (!m) return null;
  try {
    const u = new URL(m[0]);
    return u.origin === origin && u.pathname.startsWith('/assets/') ? u.href : null;
  } catch {
    return null;
  }
}

/**
 * Sayfayı yeniler; hata bir chunk adresi taşıyorsa önce o adresi önbelleği
 * atlayarak ister (en çok 5 sn bekler). Adres yoksa yenileme HEMEN yapılır.
 */
export function reloadPastStaleChunk(msg: string, reload: () => void = () => window.location.reload()): void {
  const url = failedChunkUrl(msg, window.location.origin);
  if (!url) { reload(); return; }
  fetch(url, { cache: 'reload', credentials: 'same-origin', signal: AbortSignal.timeout?.(5_000) })
    .catch(() => { /* ağ yok ya da dosya gerçekten yok: yenileme yine yapılır */ })
    .finally(reload);
}
