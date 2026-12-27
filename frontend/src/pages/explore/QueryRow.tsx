import { useState } from 'react';
import { Combobox } from '@/components/Combobox';
import { ServicePicker } from '@/components/ServicePicker';
import { ExploreFilterChips } from './ExploreFilterChips';
import { FilterGroupBuilder } from '@/components/FilterGroupBuilder';
import { Button } from '@/components/ui/Button';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { IconButton } from '@/components/ui';
import { QueryRow as MxQueryRow } from '@/components/coremetry/metrics';
import { EXPLORE_AGGS, EXPLORE_FIXED_SUM, EXPLORE_FNS, fromMx, toMx } from './mxAdapter';
import { EXPLORE_STATIC_SEEDS } from './presets';
import { FIELD_SURFACE } from '@/components/coremetry/Field';
import { DurationField } from './DurationField';
import { OperationField } from './OperationField';
import { SplitByPicker } from './SplitByPicker';
import {
  type BuilderQuery, type QuerySource,
  blankQuery, durationOf, operationOf, pinnedService, withDuration, withOperation,
} from './model';
import type { FilterGroup } from '@/lib/types';
import { isFlatAndGroup } from '@/lib/urlState';
import { tf, useLang, useT } from '@/lib/i18n';
import { AGGS_BY_METRIC, SPAN_METRICS, applySpanMetric, spanMetricOf, type SpanMetric } from './spanMetric';

// v0.10.2609 — Configure view alan etiketi (Dynatrace düzeni).
const CFG_LABEL = 'field-label';
function CfgField({ label, grow, children }: { label: string; grow?: boolean; children: React.ReactNode }) {
  return (
    <div className={grow ? 'field xp-split' : 'field'}>
      <span className={CFG_LABEL}>{label}</span>
      {grow ? <div className="row row-wrap gap-2">{children}</div> : children}
    </div>
  );
}

// QueryRow — one builder query (explore-v2 Phase 2):
//   [A◉] [kaynak] [ölçü] [hesap] [servis] [operasyon] [süre] [böl] [⧉ ×]
//   [süzgeçler] [VE / VEYA] [bu serviste son kullanılanlar]
// The letter badge toggles enabled (MQE precedent). Source flip resets the
// source-specific slots (metric/agg/unit) but keeps scope/filters/splitBy —
// the operator's narrowing intent survives the flip.

export function QueryRow({ q, canRemove, canDuplicate, onChange, onDuplicate, onRemove, splitSlot }: {
  q: BuilderQuery;
  canRemove: boolean;
  // v0.9.847 — çoğaltma harf havuzu (A–D) dolduğunda kapanır. Butonu
  // GİZLEMEK yerine disabled bırakıyoruz: kaybolan bir düğme "bu satırda
  // çoğaltma yok" diye okunur, gri bir düğme "yer kalmadı" der (title
  // sebebini söyler) — silme düğmesinin v2'den beri süregelen dili.
  canDuplicate: boolean;
  onChange: (q: BuilderQuery) => void;
  onDuplicate: () => void;
  onRemove: () => void;
  /** Bölme alanının yerine çizilir (Boyutlar görünümü: DimensionBar). */
  splitSlot?: React.ReactNode;
}) {
  const setSource = (source: QuerySource) => {
    if (source === q.source) return;
    const base = blankQuery(q.letter, source);
    // Keep the operator's narrowing intent across the flip — scope, flat chips,
    // splitBy AND any grouped builder (the group is inert on a metric query but
    // restored when they flip back to spans).
    onChange({
      ...base, enabled: q.enabled, scope: q.scope,
      filters: q.filters, splitBy: q.splitBy, filterGroup: q.filterGroup,
    });
  };

  // grouped — the genuine OR / nested builder is active. The flat FilterBuilder
  // is the DEFAULT render (existing queries are untouched); the operator opts
  // into grouped mode, mirroring the /traces toggle UX (gap-2). Only offered on
  // span queries — the metric-source fetch (api.metricQuery) takes no group.
  const grouped = q.filterGroup != null;
  const enterGrouped = () =>
    onChange({ ...q, filterGroup: { join: 'AND', filters: q.filters } });
  const flattenGroup = () =>
    onChange({
      ...q,
      // grouped→flat keeps the top-level leaves (OR / nested structure has no
      // flat representation), then clears the group.
      filters: (q.filterGroup?.filters ?? []).filter(f => f.k && f.k.trim()),
      filterGroup: undefined,
    });
  // Yalnız VE'li, alt grupsuz kurucu düz süzgeç yolundan gider: iki liste
  // birlikte yazılmazsa kurucudaki değişiklik sorguya hiç girmez.
  const setGroup = (next: FilterGroup) =>
    onChange({ ...q, filterGroup: next, ...(isFlatAndGroup(next) ? { filters: next.filters } : {}) });
  const tn = useT();
  const lang = useLang();
  const metricKind = spanMetricOf(q);

  // Operasyon seçildiği servise aittir: servis başka bir ada dönünce düşer
  // (B'de o ad büyük olasılıkla yok, grafik nedensiz boş kalırdı). Servis
  // temizlenince ya da servissiz bir linke servis seçilince kalır.
  const operation = operationOf(q);
  const [opAt, setOpAt] = useState({ operation, scope: q.scope });
  if (opAt.operation !== operation) setOpAt({ operation, scope: q.scope });
  const setScope = (scope: string) => {
    const drop = !!operation && !!scope && !!opAt.scope && scope !== opAt.scope;
    onChange({ ...(drop ? withOperation(q, '') : q), scope });
  };

  const duration = durationOf(q);
  const groupButton = grouped ? (
    <Button variant="secondary" size="sm" title={tn('tracesP.flattenTip')} onClick={flattenGroup}>
      {tn('tracesP.flatten')}
    </Button>
  ) : q.filters.length > 1 && (
    // VE / VEYA iki süzgeçten azken anlamsız: düğme ancak o zaman çıkar.
    <Button variant="secondary" size="sm" title={tn('exploreP.cfg.groupTip')} onClick={enterGrouped}>
      {tn('exploreP.cfg.group')}
    </Button>
  );

  return (
    // v0.10.926 — kapalı sorgu soluklaşır ama opaklık ATAYA değil çocuklara
    // (`.qr-off`, globals.css): atadaki opaklık Tooltip kutusunu da yarı
    // saydam çizip satırın yığın bağlamına hapsediyordu.
    <div className={q.enabled ? 'xp-q' : 'xp-q qr-off'}>
      {/* Letter badge — click toggles the query on/off.
          v0.10.924 — buton bütünlüğü Faz 2: `all: unset` + satır-içi dolu
          accent yerine IconButton `active` (aria-pressed, atomun tint'i);
          MetricQueryEditor'daki kardeş rozetle tek dil. Ad sabit, durum
          pressed'den okunur. */}
      {q.source !== 'metric' && <IconButton variant="secondary" active={q.enabled}
        icon={<b>{q.letter}</b>}
        aria-label={tf('exploreP.q.name', lang, { letter: q.letter })}
        onClick={() => onChange({ ...q, enabled: !q.enabled })}
        tooltip={tn(q.enabled ? 'exploreP.q.off' : 'exploreP.q.on')} />}

      <CfgField label={tn('exploreP.cfg.source')}>
        <NativeSelect size="sm" className={FIELD_SURFACE} value={q.source} aria-label={tn('exploreP.cfg.source')} title={tn('exploreP.cfg.sourceTip')}
          onChange={e => setSource(e.target.value as QuerySource)}>
          <NativeSelectOption value="span">{tn('exploreP.cfg.source.span')}</NativeSelectOption>
          <NativeSelectOption value="metric">{tn('exploreP.cfg.source.metric')}</NativeSelectOption>
        </NativeSelect>
      </CfgField>

      {q.source === 'metric' ? (
        // v0.10.1866 (Metrics Explorer Faz 2 dilim 2.6) — metrik satırı ORTAK
        // sorgu bileşenini çizer; model (?q=) ve veri yolu (/api/metrics/query)
        // aynı: ./mxAdapter dokunulmamış satırı bayt-aynı tutar.
        <MxQueryRow grow query={toMx(q)} onChange={mx => onChange(fromMx(mx, q))}
          fnOptions={EXPLORE_FNS} aggOptions={EXPLORE_AGGS} fixedSumFns={EXPLORE_FIXED_SUM} showLegend={false}
          onDuplicate={canDuplicate ? onDuplicate : undefined} onRemove={canRemove ? onRemove : undefined} />
      ) : (
        // Tek satır: kaynak · ölçü · hesap · servis · operasyon · süre · böl
        // (docs/frontend/mockups/explore-sade.html); altında süzgeçler. Model
        // aynı (q.agg / q.metric); eşleme spanMetric.ts.
        <>
          <CfgField label={tn('exploreP.cfg.metric')}>
            <NativeSelect size="sm" className={FIELD_SURFACE} value={metricKind} aria-label={tn('exploreP.cfg.metric')}
              onChange={e => onChange(applySpanMetric(q, e.target.value as SpanMetric))}>
              {SPAN_METRICS.map(m => <NativeSelectOption key={m} value={m}>{tn(`exploreP.cfg.m.${m}`)}</NativeSelectOption>)}
            </NativeSelect>
          </CfgField>
          <CfgField label={tn('exploreP.cfg.aggregation')}>
            <NativeSelect size="sm" className={FIELD_SURFACE} value={q.agg} aria-label={tn('exploreP.cfg.aggregation')}
              onChange={e => onChange({ ...q, agg: e.target.value })}>
              {AGGS_BY_METRIC[metricKind].map(a => <NativeSelectOption key={a} value={a}>{tn(`exploreP.agg.${a}`)}</NativeSelectOption>)}
            </NativeSelect>
          </CfgField>
          {metricKind === 'custom' && (
            <CfgField label={tn('exploreP.cfg.field')}>
              <Combobox value={q.metric} onChange={m => onChange({ ...q, metric: m })}
                options={['duration_s', 'http.status_code', '1']}
                placeholder="http.status_code" width={150} />
            </CfgField>
          )}
          <CfgField label={tn('exploreP.cfg.service')}>
            <ServicePicker value={q.scope} onChange={setScope}
              placeholder={tn('exploreP.cfg.serviceAll')} width={180} />
          </CfgField>
          {operation !== null && (q.scope || operation) && (
            <CfgField label={tn('exploreP.cfg.operation')}>
              <OperationField service={q.scope} value={operation}
                onCommit={op => onChange(withOperation(q, op))} />
            </CfgField>
          )}
          {duration && (
            <CfgField label={tn('exploreP.cfg.duration')}>
              <DurationField value={duration} onCommit={d => onChange(withDuration(q, d))} />
            </CfgField>
          )}
          <CfgField label={tn('exploreP.cfg.split')} grow>
            {splitSlot ?? <SplitByPicker value={q.splitBy} service={pinnedService(q)} onChange={by => onChange({ ...q, splitBy: by })} />}
          </CfgField>
          {/* v0.9.847 — ⧉ Çoğalt / × Sil (MetricQueryEditor ile tek dil). */}
          <div className="row-actions">
            <IconButton icon="⧉" onClick={onDuplicate} disabled={!canDuplicate}
              aria-label={tn('exploreP.q.duplicate')}
              tooltip={canDuplicate ? tn('exploreP.q.duplicateTip') : undefined}
              title={canDuplicate ? undefined : tn('exploreP.addQuery.max')} />
            {canRemove && (
              <IconButton icon="×" onClick={onRemove}
                aria-label={tn('exploreP.q.remove')} tooltip={tn('exploreP.q.remove')} />
            )}
          </div>

          <div className="xp-q-filters" role="group" aria-label={tn('exploreP.cfg.filter')}>
            {/* Span sorgusu düz çipleri gruplu AND/OR oluşturucuya çevirebilir
                ((A OR B) AND C, gap-2); düz oluşturucu VARSAYILAN. */}
            {!grouped ? (
              <ExploreFilterChips service={q.scope} value={q.filters} onChange={f => onChange({ ...q, filters: f })}
                recentKey="explore-recent-filters" suggestedValues={EXPLORE_STATIC_SEEDS} end={groupButton} />
            ) : (
              <div className="row gap-2">
                <div className="row-grow">
                  <FilterGroupBuilder value={q.filterGroup ?? { join: 'AND', filters: [] }}
                    onChange={setGroup} />
                </div>
                {groupButton}
              </div>
            )}
            {q.dsl.trim() !== '' && (
              <div className="row gap-1">
                <label className="row gap-1 row-grow" title={tn('exploreP.q.dslTip')}>
                  <span className={CFG_LABEL}>DSL</span>
                  <input value={q.dsl} spellCheck={false} className="mono row-grow"
                    onChange={e => onChange({ ...q, dsl: e.target.value })} />
                </label>
                <IconButton size="xs" icon="✕" aria-label={tn('exploreP.q.dslRemove')}
                  onClick={() => onChange({ ...q, dsl: '' })} />
              </div>
            )}
          </div>
        </>
      )}
    </div>
  );
}
