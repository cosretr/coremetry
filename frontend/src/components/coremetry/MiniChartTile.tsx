// coremetry/MiniChartTile — ad, küçük grafik, ortalama ve tepe. SVG çizilir
// (Sparkline): ekranda 24 karo 24 uPlot demek değildir. Ölçek çağıranın:
// `domainMax` verilirse karolar yan yana kıyaslanır.
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link, useNavigate } from 'react-router';
import { Sparkline } from '@/components/Sparkline';
import { Button } from '@/components/shadcn/button';
import { fmtSmart } from '@/lib/chartFmt';
import { tsShort } from '@/lib/format/time';
import { t, useLang } from '@/lib/i18n';

const TILE_MIN = 258;
const GAP = 8;
const PAD = 22; // yatay iç boşluk + kenarlık
const TILE_CHART_HEIGHT = 64;

export interface MiniChartGridProps {
  children: (chartWidth: number) => ReactNode;
  label: string;
  /** En çok bu kadar sütun: az sayıda karo satırı doldurur. */
  maxCols?: number;
}

/** Karo ızgarası; grafik genişliği bir kez, kaptan ölçülür (karo başına gözlemci yok). */
export function MiniChartGrid({ children, label, maxCols }: MiniChartGridProps) {
  const ref = useRef<HTMLDivElement>(null);
  const [{ width, cols }, setSize] = useState({ width: TILE_MIN - PAD, cols: 1 });
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => {
      const w = el.clientWidth;
      const n = Math.min(maxCols ?? Infinity, Math.max(1, Math.floor((w + GAP) / (TILE_MIN + GAP))));
      const chart = Math.max(160, Math.floor((w - GAP * (n - 1)) / n) - PAD);
      setSize(prev => (prev.width === chart && prev.cols === n ? prev : { width: chart, cols: n }));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [maxCols]);
  return (
    <div ref={ref} role="group" aria-label={label} className="grid grid-cols-[repeat(auto-fill,minmax(min(258px,100%),1fr))] gap-2"
      style={maxCols ? { gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` } : undefined}>
      {children(width)}
    </div>
  );
}

export interface MiniChartTileProps {
  name: string;
  /** Ad düğmesinin ipucu; yoksa ad. */
  hint?: string;
  color: string;
  /** Tıklanınca gidilecek yer; bağlantı olduğu için yeni sekmede de açılır. */
  href?: string;
  onOpen?: () => void;
  width: number;
  times: number[];
  values?: (number | null)[];
  avg?: number | null;
  peak?: number | null;
  unit?: string;
  domainMax?: number;
  /** Grafik yüksekliği (px). */
  height?: number;
  /** Grafik yerine çizilen durum (yükleniyor, veri yok, hata, ağır metrik). */
  state?: ReactNode;
  footer?: ReactNode;
}

export function MiniChartTile({ name, hint, color, href, onOpen, width, times, values, avg, peak, unit, domainMax, height = TILE_CHART_HEIGHT, state, footer }: MiniChartTileProps) {
  const lang = useLang();
  const navigate = useNavigate();
  const open = onOpen ?? (href ? () => { void navigate(href); } : undefined);
  const label = (
    <>
      <i className="size-2 flex-none rounded-[2px]" style={{ background: color }} aria-hidden="true" />
      <span className="truncate">{name}</span>
    </>
  );
  return (
    <div data-tile={name} className="flex min-w-0 flex-col gap-1 rounded-md border bg-card px-2.5 py-2">
      <Button asChild={!!href} type={href ? undefined : 'button'} variant="ghost" size="xs" title={hint ?? name}
        className="max-w-full justify-start gap-1.5 self-start px-0 font-mono" onClick={href ? undefined : open}>
        {href ? <Link to={href}>{label}</Link> : label}
      </Button>
      {state ?? (values && (
        <Sparkline values={values} width={width} height={height} color={color} title={name}
          domainMax={domainMax && domainMax * 1.05} onClick={open}
          readout={i => (values[i] == null ? null : {
            title: tsShort(times[i]), rows: [{ label: name, color, value: fmtSmart(values[i]!, unit) }],
          })} />
      ))}
      <div className="flex min-h-5 flex-wrap items-center gap-x-3 text-xs text-muted-foreground tabular-nums">
        {!state && avg !== undefined && <span>{t('mxTile.avg', lang)} <b className="text-foreground">{fmtSmart(avg, unit)}</b></span>}
        {!state && peak !== undefined && <span>{t('mxTile.peak', lang)} <b className="text-foreground">{fmtSmart(peak, unit)}</b></span>}
        {footer}
      </div>
    </div>
  );
}

/** Grafik yüksekliğinde durum satırı: karo dolunca sayfa zıplamaz. */
export function TileState({ children }: { children: ReactNode }) {
  return (
    <div className="flex h-16 min-w-0 flex-col items-start justify-center gap-1 overflow-hidden rounded-sm bg-muted/40 px-2 text-xs text-muted-foreground">
      {children}
    </div>
  );
}
