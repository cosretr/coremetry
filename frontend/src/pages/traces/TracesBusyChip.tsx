// TracesBusyChip — Operator-reported 2026-12-18: "filtre yazınca sayfa
// yüklenirken herhangi bir loading ikonu çıkmıyor; beklendiği anlaşılmıyor".
// Kısa beklemeyi ortak çizgi (.soft-wait) söyler; bu çip 2 sn'yi aşan sorguda tablonun
// üstünde, görünür alanda yapışık durur: hareketli mini histogram + metin +
// geçen süre. Yüzde YOK: sunucu ilerleme bildirmiyor, uydurma yüzde yazılmaz.
//
// Üst bileşen çipi yalnız sorgu sürerken bağlar (`{busy && <TracesBusyChip/>}`);
// sayaç ve gecikme bağlanışta sıfırdan başlar, effect içinde setState yok.
import { useEffect, useState } from 'react';
import { t as tl, type Lang } from '@/lib/i18n';

/** Kısa bekleme ortak çizgide kalır; çip yalnız uzun sorguda, süresiyle birlikte gelir. */
export const BUSY_CHIP_DELAY_MS = 2000;
/** Süre bu saniyeden itibaren yazılır ("3 sn"); kısa beklemede yalnız metin. */
export const BUSY_CHIP_SECS_FROM = 2;

/** SAF: geçen milisaniye → gösterilecek tam saniye (yazılmayacaksa null). */
export function busyChipSecs(elapsedMs: number): number | null {
  const s = Math.floor(elapsedMs / 1000);
  return s >= BUSY_CHIP_SECS_FROM ? s : null;
}

export function TracesBusyChip({ lang, label }: { lang: Lang; label?: string }) {
  const [shown, setShown] = useState(false);
  const [elapsedMs, setElapsedMs] = useState(0);
  useEffect(() => {
    const t0 = performance.now();
    const show = window.setTimeout(() => setShown(true), BUSY_CHIP_DELAY_MS);
    // Yalnız sorgu sürerken yaşar; gizli sekmede sayaç yazılmaz.
    const tick = window.setInterval(() => {
      if (!document.hidden) setElapsedMs(performance.now() - t0);
    }, 1000);
    return () => { window.clearTimeout(show); window.clearInterval(tick); };
  }, []);
  if (!shown) return null;
  const secs = busyChipSecs(elapsedMs);
  return (
    <div className="trl-loading-anchor">
      <div className="trl-loading" role="status" aria-live="polite" data-traces-busy="1">
        <span className="trl-loading-bars" aria-hidden="true"><i /><i /><i /><i /></span>
        <span>{label ?? tl('tracesP.searching', lang)}</span>
        {secs !== null && <span className="trl-loading-secs">{secs} {tl('tracesP.sec', lang)}</span>}
      </div>
    </div>
  );
}
