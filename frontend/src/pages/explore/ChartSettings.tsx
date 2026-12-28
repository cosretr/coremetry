import { Chip, SegmentedControl } from '@/components/ui';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { FIELD_SURFACE } from '@/components/coremetry/Field';
import { useLang, useT } from '@/lib/i18n';
import {
  EXPLORE_COMPARE, TOP_N_OPTIONS, effectiveTopN, type BuilderState, type ExploreCompare,
} from './model';
import { STEP_OPTIONS } from './presets';
import { DIMS_CHART_TOP } from './dims';

// ChartSettings — grafiğin seyrek değişen ayarları ("Ayarlar ▾" satırı): adım,
// en çok seri, log ölçek, önceki dönemle karşılaştırma. Model aynı (?q=).
const CMP_LABEL_KEY: Record<ExploreCompare, string> = {
  '24h': 'exploreP.cmp.day', '7d': 'exploreP.cmp.week', '30d': 'exploreP.cmp.month', prev: 'exploreP.cmp.prev',
};
const hasLog = (s: BuilderState) => s.viz === 'line' || s.viz === 'area' || s.viz === 'bars';
const hasCompare = (s: BuilderState) => s.viz !== 'heatmap' && s.viz !== 'dims';

/** Varsayılandan farklı ayar sayısı: satır kapalıyken düğmede yazar. */
export function changedSettings(s: BuilderState): number {
  return [s.step > 0, !!s.topN, hasLog(s) && !!s.logY, hasCompare(s) && !!s.cmp].filter(Boolean).length;
}

export function ChartSettings({ value: s, onChange }: {
  value: BuilderState;
  onChange: (patch: Partial<BuilderState>) => void;
}) {
  const t = useT();
  const lang = useLang();
  return (
    <div className="xp-settings">
      <label className="row gap-2" title={t('exploreP.stepTip')}>{t('exploreP.step')}
        <NativeSelect size="sm" className={FIELD_SURFACE} value={s.step} onChange={e => onChange({ step: Number(e.target.value) })}>
          {STEP_OPTIONS.map(o => <NativeSelectOption key={o.v} value={o.v}>{o.v === 0 ? t('exploreP.stepAuto') : o.label}</NativeSelectOption>)}
        </NativeSelect>
      </label>
      <label className="row gap-2" title={t('exploreP.topTip')}>{t('exploreP.top')}
        <NativeSelect size="sm" className={FIELD_SURFACE}
          value={effectiveTopN(s.topN ?? (s.viz === 'dims' ? DIMS_CHART_TOP : undefined))}
          onChange={e => onChange({ topN: Number(e.target.value) })}>
          {TOP_N_OPTIONS.map(o => <NativeSelectOption key={o} value={o}>{o}</NativeSelectOption>)}
        </NativeSelect>
      </label>
      {/* v0.8.418 (DE3) — log10 y ekseni; yalnız çizgi / alan / çubukta. v0.9.788:
          yığılmış alanda çizilen sayı kümülatiftir, log eksende katman kalınlıkları
          değerleriyle orantısını kaybeder. Bayrak ?q='de kalmış olabilir; görünmeyen
          anahtar çalışmaz (sayfa logScale'i de geçirmez). */}
      {hasLog(s) && (
        <Chip active={!!s.logY} tone="accent" title={t('exploreP.logYTip')}
          onClick={() => onChange({ logY: !s.logY || undefined })}>{t('exploreP.logY')}</Chip>
      )}
      {/* v0.9.824 — VARSAYILAN KAPALI, maliyeti ipucunda yazar: açık her kip
          ikinci bir fan-out koşturur. Isı haritasının ve boyutların hayaleti yok. */}
      {hasCompare(s) && (
        <span className="row gap-2">{t('exploreP.cmp.label')}
          <SegmentedControl size="sm" aria-label={t('exploreP.cmp.aria')} value={s.cmp ?? 'off'}
            onChange={v => onChange({ cmp: v === 'off' ? undefined : v })} options={[
              { value: 'off' as const, label: t('exploreP.cmp.off'), title: t('exploreP.cmp.offTip') },
              ...EXPLORE_COMPARE.map(m => ({ value: m, label: t(CMP_LABEL_KEY[m]),
                title: t('exploreP.cmp.tip').replace('{label}', t(CMP_LABEL_KEY[m]).toLocaleLowerCase(lang)) })),
            ]} />
        </span>
      )}
    </div>
  );
}
