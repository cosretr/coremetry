// pages/metrics/ChartTools — sonuç kartının kıyas seçimi, ayarları ve
// tıklanan anın bağlantıları.
import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import { ChevronDown, X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { Toggle } from '@/components/shadcn/toggle';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { tsMinute } from '@/lib/format/time';
import { t, tf, useLang } from '@/lib/i18n';
import type { MxCompare } from '@/lib/metricsExplorer/compare';
import type { PointPivot } from '@/lib/metricsExplorer/pointPivot';
import type { ChartUrl } from './chartUrl';

const COMPARE: MxCompare[] = ['off', '24h', '7d'];

export function ChartTools({ value, onChange, unit, deploysOff }: {
  value: ChartUrl;
  onChange(p: Partial<ChartUrl>): void;
  unit?: string;
  /** Yayın işareti neden çizilemiyor; boş = çizilebilir. */
  deploysOff: string;
}) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const [thr, setThr] = useState('');
  useEffect(() => { setThr(value.mthr === null ? '' : String(value.mthr)); }, [value.mthr]);
  const commit = () => {
    const n = Number(thr.trim().replace(',', '.'));
    onChange({ mthr: thr.trim() && Number.isFinite(n) ? n : null });
  };
  const on = [value.mlog, value.mthr !== null, value.mdep].filter(Boolean).length;
  return (
    <>
      <SegmentedControl<MxCompare> size="sm" aria-label={t('mxChart.compare', lang)} value={value.compare} onChange={compare => onChange({ compare })}
        options={COMPARE.map(c => ({ value: c, label: t(`mxChart.compare.${c}`, lang) }))} />
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button type="button" variant="outline" size="xs">
            {t('mxChart.settings', lang)}{on > 0 ? ` (${on})` : ''}<ChevronDown aria-hidden="true" />
          </Button>
        </PopoverTrigger>
        <PopoverContent align="end" className="flex w-72 max-w-[calc(100vw-2rem)] flex-col gap-3 p-3" aria-label={t('mxChart.settings', lang)}>
          <Toggle variant="outline" size="sm" pressed={value.mlog} onPressedChange={mlog => onChange({ mlog })}>{t('mxChart.log', lang)}</Toggle>
          <label className="flex items-center gap-2 text-sm">
            <span className="flex-1">{t('mxChart.threshold', lang)}{unit ? ` (${unit})` : ''}</span>
            <Input value={thr} inputMode="decimal" onChange={e => setThr(e.target.value)} onBlur={commit}
              onKeyDown={e => { if (e.key === 'Enter') commit(); }} className="h-8 w-24 bg-field dark:bg-field" />
          </label>
          <Toggle variant="outline" size="sm" pressed={value.mdep && !deploysOff} disabled={!!deploysOff} title={deploysOff || undefined}
            onPressedChange={mdep => onChange({ mdep })}>{t('mxChart.deploys', lang)}</Toggle>
          {deploysOff && <span className="text-xs text-muted-foreground">{deploysOff}</span>}
        </PopoverContent>
      </Popover>
    </>
  );
}

/** Tıklanan anın trace ve log bağlantıları; süzgece girmeyen koşul yazılır. */
export function PointStrip({ window: w, pivot, onClose }: { window: { fromNs: number; toNs: number }; pivot: PointPivot; onClose(): void }) {
  const lang = useLang();
  const range = `${tsMinute(w.fromNs)} – ${tsMinute(w.toNs).split(' ')[1]}`;
  return (
    <div role="status" className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border bg-muted/40 px-3 py-1.5 text-sm">
      <b className="tabular-nums">{range}</b>
      {pivot.service && <span className="font-mono text-xs">{pivot.service}</span>}
      <Button asChild variant="outline" size="xs"><Link to={pivot.traces}>{t('mxChart.traces', lang)}</Link></Button>
      <Button asChild variant="outline" size="xs"><Link to={pivot.logs}>{t('mxChart.logs', lang)}</Link></Button>
      {pivot.skipped.length > 0 && (
        <span className="text-xs text-muted-foreground">{tf('mxChart.skipped', lang, { list: pivot.skipped.join(', ') })}</span>
      )}
      <span className="flex-1" />
      <Button type="button" variant="ghost" size="icon-xs" aria-label={t('mxChart.close', lang)} onClick={onClose}><X aria-hidden="true" /></Button>
    </div>
  );
}
