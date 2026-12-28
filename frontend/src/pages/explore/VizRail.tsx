import { useState } from 'react';
import { EXPLORE_VIZ, type ExploreViz } from './model';
import { SegmentedControl } from '@/components/ui'; // v0.10.914 dilim 2 (buton bütünlüğü)
import { Button } from '@/components/ui/Button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger,
} from '@/components/coremetry/overlay';
import { t, useLang } from '@/lib/i18n';
import { useIsNarrow } from '@/lib/useNarrow';

// VizRail — the builder's viz mode picker.
// line / area / bars render on TimeSeriesPanel; stat / toplist render the
// per-series summary (SummaryViz); table is the GroupTable alone; heatmap
// keeps the LatencyHeatmap path (query A).
// Sık kullanılan beşi düğme, kalanı "Diğer ▾" menüsünde; menüden seçilenin adı
// düğmede yazar.
const MAIN: readonly ExploreViz[] = ['line', 'grid', 'table', 'dims', 'heatmap'];
// Telefonda beş düğme sığmaz: ilk üçü kalır, ötekiler aynı menüye iner.
const MAIN_NARROW = MAIN.slice(0, 3);

// Ad ve ipucu katalogdan; grid ve dims anahtarları kendi bölümünde.
const key = (v: ExploreViz) => (v === 'grid' || v === 'dims' ? `exploreP.${v}.viz` : `exploreP.viz.${v}`);

export function VizRail({ value, onChange, disabled }: {
  value: ExploreViz;
  onChange: (v: ExploreViz) => void;
  /** v0.10.393 — viz → sebep; kapalı düğme sebebi title'da söyler (model.vizDisabledFor). */
  disabled?: Partial<Record<ExploreViz, string>>;
}) {
  const lang = useLang();
  const main = useIsNarrow() ? MAIN_NARROW : MAIN;
  const more = EXPLORE_VIZ.filter(v => !main.includes(v));
  const [open, setOpen] = useState(false);
  const tip = (v: ExploreViz) => disabled?.[v] ?? t(`${key(v)}Tip`, lang);
  const off = (v: ExploreViz) => !!disabled?.[v] && value !== v;
  const other = more.includes(value);
  return (
    <div className="row gap-2">
      <SegmentedControl aria-label={t('exploreP.viz.aria', lang)} value={value} onChange={onChange}
        options={main.map(v => ({ value: v, label: t(key(v), lang), title: tip(v), disabled: off(v) }))} />
      <DropdownMenu open={open} onOpenChange={setOpen}>
        <DropdownMenuTrigger asChild>
          <Button variant="secondary" active={other || undefined}>{t(other ? key(value) : 'exploreP.viz.more', lang)} ▾</Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start">
          <DropdownMenuRadioGroup value={value} onValueChange={v => onChange(v as ExploreViz)}>
            {more.map(v => (
              <DropdownMenuRadioItem key={v} value={v} disabled={off(v)} title={tip(v)}>{t(key(v), lang)}</DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
