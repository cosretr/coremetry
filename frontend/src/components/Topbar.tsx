import { useEffect, useRef, type ReactNode } from 'react';
import { TimeRangePicker } from './TimeRangePicker';
import { RefreshPicker } from './RefreshPicker';
import { TopbarShare } from './TopbarShare';
import { EnvPicker } from './EnvPicker';
import { LangToggle } from './LangToggle';
import { DensityToggle } from './DensityToggle';
import { ThemeToggle } from './ThemeToggle';
import { TopbarSearch } from './TopbarSearch';
import type { TimeRange } from '@/lib/types';
import { ContextBar, type ContextBarProps } from './ContextBar';
import { setPageTitle } from '@/lib/branding';
import { SamplingCorrectionBadge } from './coremetry/SamplingCorrectionBadge';
import type { SamplingSurface } from '@/lib/samplingCorrection';
import { BrandMark } from './coremetry/BrandMark';
import { useSadeShell } from '@/lib/useSadeShell';
import { useIsNarrow } from '@/lib/useNarrow';
import { useT } from '@/lib/i18n';

// `range` is optional — pages that aren't time-bound (e.g. /users) omit it
// and the time picker is hidden. The global env picker (v0.8.383) rides the
// same gate: an env filter only means something on telemetry-bound pages.
//
// v0.8.516 (perf raporu #22) — showEnv: Inbox/Problems gibi range'siz
// AMA env-filtreli sayfalar picker'ı ayrıca isteyebilir. Eskiden env
// bu sayfalarda UYGULANIYOR ama DEĞİŞTİRİLEMİYORDU — başka sayfada
// seçilen 'uat' inbox'ı sessizce daraltıp kalıyordu.
//
// v0.9.864 (UX denetimi §4.3 seçenek (b), operatör onayı 2026-08-09) —
// envApplies: bu sayfa env filtresini GERÇEKTEN uyguluyor mu? Varsayılan
// false; picker uygulamayan sayfada devre dışı + dürüst ipuçlu görünür.
// Gerekçe ve neden gizlemek yerine devre dışı: EnvPicker.tsx.
export function Topbar({ title, range, onRangeChange, showEnv, envApplies, context, sampling }: {
  title: string;
  range?: TimeRange;
  onRangeChange?: (r: TimeRange) => void;
  showEnv?: boolean;
  /** Sayfa `?env=` değerini kendi sorgularına GEÇİRİYORSA true. */
  envApplies?: boolean;
  /** v0.10.250 — ContextBar: verilirse EnvPicker+TimeRangePicker çiftinin yerine geçer (aynı yuva). */
  context?: ContextBarProps;
  /** v0.10.2435 — span-RED sayfası: örnekleme düzeltmesi işareti (yalnız mod on iken görünür). */
  sampling?: SamplingSurface;
}) {
  // v0.10.1340 (Web Interface Guidelines) — sayfa başlığı sekmeye de yazılır:
  // `${title} · ${marka}` (bileşim + marka yeniden çözümü lib/branding.ts
  // setPageTitle'da; applyBranding aynı bileşimi korur). Unmount yalnız KENDİ
  // başlığını temizler — sıradaki sayfanın başlığını silmez.
  useEffect(() => {
    setPageTitle(title);
    return () => setPageTitle('', title);
  }, [title]);
  const sade = useSadeShell();
  const narrow = useIsNarrow();
  const timed = !!(range && onRangeChange);
  if (sade) {
    // Sade kabuk (dilim 2): başlık üst çubuktan sayfa başına (#page-head) iner; aynı kontroller,
    // aynı koşullar. Telefonda tek satır: arama, zaman ve kalanı taşıyan "⋯" (denetim kararı 7a).
    const env = (showEnv || timed) && !context && <EnvPicker applies={envApplies} />;
    const refresh = !context && (range || showEnv) && <RefreshPicker />;
    const prefs = (
      <div className="topbar-prefs">
        <TopbarShare /><LangToggle /><DensityToggle /><ThemeToggle />
      </div>
    );
    return (
      <>
        <div id="topbar">
          <span className="tb-brand"><BrandMark label={false} /></span>
          <TopbarSearch />
          {context && <ContextBar {...context} />}
          {!narrow && env}
          {!context && timed && <TimeRangePicker value={range} onChange={onRangeChange} />}
          {narrow ? <TopbarMore>{env}{refresh}{prefs}</TopbarMore> : <>{refresh}{prefs}</>}
        </div>
        <div id="page-head">
          <div>
            <h1>{title}</h1>
            {sampling && range && <SamplingCorrectionBadge surface={sampling} range={range} />}
          </div>
        </div>
      </>
    );
  }
  return (
    <div id="topbar">
      <h1>{title}</h1>
      {sampling && range && <SamplingCorrectionBadge surface={sampling} range={range} />}
      {/* v0.9.1019 (G1) — global aramanın GÖRÜNÜR kapısı.
          Öncelik sırası dar topbar'da şu: başlık ezilir (`h1` zaten tek
          esneyebilen eleman, D2.6), sonra arama kutusunun kısayol
          ipuçları düşer, sonra yer tutucu metni kısalır. Range/env/live
          hiç dokunulmuyor — onlar sayfanın SORGUSUNU değiştiriyor,
          arama yalnız gezinme. Bir operatörün yanlışlıkla pencereyi
          daraltması, arama kutusunu kaybetmesinden pahalı. */}
      <TopbarSearch />
      {context ? <ContextBar {...context} /> : (
        <>
          {showEnv && !(range && onRangeChange) && <EnvPicker applies={envApplies} />}
          {range && onRangeChange && (
            <>
              <EnvPicker applies={envApplies} />
              <TimeRangePicker value={range} onChange={onRangeChange} />
            </>
          )}
          {/* v0.10.1430 — Grafana tarzı global yenileme: zaman seçicinin
              hemen sağında (operatör: "sağ üstte zaman yanında"). Zaman ya
              da env taşıyan her sayfada; saat yalnız allowlist rotalarda
              çalışır, ↻ her yerde (lib/autoRefresh.ts). */}
          {(range || showEnv) && <RefreshPicker />}
        </>
      )}
      {(range || context || showEnv) && <div className="topbar-prefs-sep" />}
      <div className="topbar-prefs">
        <TopbarShare />
        <LangToggle />
        <DensityToggle />
        <ThemeToggle />
      </div>
    </div>
  );
}

// Telefonda üst çubuğun taşan kontrolleri. Yerel <details>: klavye ve durum tarayıcıdan gelir,
// kabuk Radix katmanını içe aktarmaz (bundleBudget.pin). Dışarı tık ve Esc kapatır.
function TopbarMore({ children }: { children: ReactNode }) {
  const t = useT();
  const ref = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    const close = () => { if (ref.current) ref.current.open = false; };
    const onDown = (e: PointerEvent) => {
      const el = e.target as Element;
      // Tema listesi gövdeye portallanır: oradaki tık menüyü kapatmaz.
      if (!ref.current?.contains(el) && !el.closest?.('[role="menu"]')) close();
    };
    document.addEventListener('pointerdown', onDown);
    return () => document.removeEventListener('pointerdown', onDown);
  }, []);
  return (
    <details ref={ref} className="tb-more" onKeyDown={e => {
      if (e.key !== 'Escape' || !ref.current?.open || e.defaultPrevented) return;
      ref.current.open = false;
      ref.current.querySelector('summary')?.focus();
    }}>
      <summary aria-label={t('tb.more')}><span aria-hidden="true">⋯</span></summary>
      <div className="tb-more__pop">{children}</div>
    </details>
  );
}
