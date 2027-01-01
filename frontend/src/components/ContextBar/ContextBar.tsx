// ContextBar.tsx — v0.10.250 (DataTable/ContextBar audit §10). Yeni bir
// şerit DEĞİL: Topbar'ın bastığı EnvPicker+TimeRangePicker çiftinin yerine
// geçer (`#topbar` içinde, uygulama kromu — feedback-no-floating-strips).
// Kontroller soldan sağa mevcut atomlarla: TimeRangePicker · EnvPicker
// applies · Cluster (≤10 değer <select>, üstü Combobox serverFiltered) ·
// ServicePicker · Compare çipi.
// v0.10.710 (operatör: "Namespace kaldır") — Namespace kutusu ÇIKTI: hiçbir
// sayfa bu boyutu çubuğa uygulamıyordu (backend FilterExpr yok, audit soru
// 8), yani her sayfada devre dışı "—" olarak ölü bir alan çiziliyordu.
// `?namespace=` URL boyutu kendi okuyan sayfalarda (Rollouts, Services, Pod)
// aynen yaşar; yalnız çubuk çizmez.
// Uygulanmayan boyut devre dışı + ipucu (ürün-önce tasarımdan aşılanan
// `applies`). Dar ekranda üç kapsam kontrolü DisclosureButton "Kapsam (n)"
// arkasına (PageControls emsali). Yoğunluk cascade'i globals.css'te;
// satır içi ölçü yok. role="group" aria-label="Query context".

import { QueryErrorInline } from '@/components/QueryError';
import { isUnread } from '@/lib/unreadParts';
import { useMemo, useState, type ReactNode } from 'react';
import { TimeRangePicker } from '../TimeRangePicker';
import { RefreshPicker } from '../RefreshPicker';
import { EnvPicker } from '../EnvPicker';
import { ServicePicker } from '../ServicePicker';
import { Combobox } from '../Combobox';
import { Chip } from '../ui/Chip';
import { DisclosureButton } from '../ui/DisclosureButton';
import { useClusters } from '@/lib/queries/services';
import { useIsNarrow } from '@/lib/useNarrow';
import { t, useLang, uiT, tf } from '@/lib/i18n';
import type { ContextParamsResult, ContextPatch } from '@/hooks/useContextParams';
import type { ContextDim } from '@/lib/contextParams';

export interface ContextBarProps {
  ctx: ContextParamsResult;
  /** Sayfa `?env=` değerini sorgularına geçiriyorsa true (EnvPicker applies). */
  envApplies?: boolean;
  /**
   * v0.10.257 (operatör: "service filtresi iki defa olmuş") — sayfanın KENDİ
   * kontrolüyle zaten sunduğu boyutlar çubukta HİÇ çizilmez (devre dışı
   * kutu bile değil). Uygulanmayan-ama-gelecek boyut (compare) devre dışı
   * + ipucu kalır.
   */
  hidden?: ContextDim[];
}

const NOT_APPLIED = 'ui.g.notAppliedOnThisPage';
const CLUSTER_SELECT_MAX = 10;

function scopeCount(p: ContextParamsResult['params']): number {
  return [p.cluster, p.service].filter(Boolean).length;
}

export function ContextBar({ ctx, envApplies = false, hidden = [] }: ContextBarProps) {
  const lang = useLang();
  const { params, applies, set, windowNs } = ctx;
  const hide = new Set<ContextDim>(hidden);
  const narrow = useIsNarrow();
  const [open, setOpen] = useState(false);
  const clusterOn = applies.has('cluster');
  const clustersQ = useClusters(windowNs.from, windowNs.to);
  const clusters = useMemo(() => (clusterOn ? (clustersQ.data ?? []) : []), [clusterOn, clustersQ.data]);
  const patch = (p: ContextPatch) => set(p);

  const scopeControls: ReactNode = (
    <>
      {!hide.has('cluster') && <ClusterControl value={params.cluster} options={clusters} disabled={!clusterOn} onRetry={clusterOn && isUnread(clustersQ) ? () => { void clustersQ.refetch(); } : undefined}
        onChange={v => patch({ cluster: v })} />}
      {!hide.has('service') && (
        <div className="ctx-field" title={applies.has('service') ? undefined : t(NOT_APPLIED, lang)}>
          <span className="field-label">{uiT('ui.m.service')}</span>
          {applies.has('service')
            ? <ServicePicker value={params.service} onChange={v => patch({ service: v })} placeholder={uiT('ui.m.allServices')} width={180} />
            : <input className="ctx-disabled" disabled aria-label={uiT('ui.m.service')} placeholder="—" title={t(NOT_APPLIED, lang)} />}
        </div>
      )}
    </>
  );

  return (
    <div className="context-bar" role="group" aria-label={uiT('ui.m.queryContext')}>
      {/* v0.10.255 (operatör): zaman seçici EN SAĞDA kalır — eski Topbar
          düzeni (EnvPicker → TimeRangePicker); kapsam kontrolleri araya girer. */}
      <EnvPicker applies={envApplies && applies.has('env')} />
      {narrow ? (
        <>
          <DisclosureButton anatomy="row" className="ctx-more" expanded={open} onClick={() => setOpen(o => !o)}
            title={t('ui.t.scopeControlsBehindButton', lang)}>
            {t('cmem.col.scope', lang)}{scopeCount(params) ? ` (${scopeCount(params)})` : ''}
          </DisclosureButton>
          <div role="group" aria-label={t('cmem.col.scope', lang)} className={open ? 'ctx-panel is-open' : 'ctx-panel'}>{scopeControls}</div>
        </>
      ) : scopeControls}
      {applies.has('compare') && !hide.has('compare') && (
        params.compare
          ? <Chip active pill onRemove={() => patch({ compare: '' })} removeLabel={t('ui.t.turnOffComparison', lang)}>{uiT('ui.m.comparePrior')}</Chip>
          : <Chip pill onClick={() => patch({ compare: 'prior' })} title={t('ui.t.compareWithPreviousWindow', lang)}>{uiT('ui.m.compare')}</Chip>
      )}
      {applies.has('range') && <TimeRangePicker value={params.range} onChange={r => patch({ range: r })} />}
      {/* v0.10.1430 — global yenileme, Topbar'daki yuvanın aynısı (zaman seçicinin sağı). */}
      <RefreshPicker />
    </div>
  );
}

function ClusterControl({ value, options, disabled, onRetry, onChange }: { /** Yalnız liste okunamadığında verilir. */ onRetry?: () => void; value: string; options: string[]; disabled: boolean; onChange: (v: string) => void }) {
  const lang = useLang();
  const title = disabled ? t(NOT_APPLIED, lang) : undefined;
  if (disabled || options.length <= CLUSTER_SELECT_MAX) {
    return (
      <div className="ctx-field" title={title}>
        <span className="field-label">Cluster</span>
        <select aria-label="Cluster" value={value} disabled={disabled} onChange={e => onChange(e.target.value)}>
          <option value="">{t('ep.allClusters', lang)}</option>
          {options.map(c => <option key={c} value={c}>{c}</option>)}
          {value && !options.includes(value) && <option value={value}>{value}</option>}
        </select>
        {onRetry && <QueryErrorInline text={tf('readErr.short', lang, { name: t('unread.clusterList', lang) })} onRetry={onRetry} />}
      </div>
    );
  }
  return (
    <div className="ctx-field">
      <span className="field-label">Cluster</span>
      <Combobox value={value} onChange={onChange} options={options} placeholder={t('ep.allClusters', lang)} width={160} ariaLabel="Cluster" />
    </div>
  );
}

