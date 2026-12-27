import { useState } from 'react';
import { Combobox } from '@/components/Combobox';
import { ServicePicker } from '@/components/ServicePicker';
import { ExploreFilterChips } from './ExploreFilterChips';
import { FilterGroupBuilder } from '@/components/FilterGroupBuilder';
import { Button } from '@/components/ui/Button';
import { IconButton, SegmentedControl } from '@/components/ui';
import { QueryRow as MxQueryRow } from '@/components/coremetry/metrics';
import { EXPLORE_AGGS, EXPLORE_FIXED_SUM, EXPLORE_FNS, fromMx, toMx } from './mxAdapter';
import { AGG_OPTIONS, EXPLORE_STATIC_SEEDS } from './presets';
import { OperationField } from './OperationField';
import { SplitByPicker } from './SplitByPicker';
import {
  type BuilderQuery, type QuerySource,
  blankQuery, operationOf, pinnedService, withOperation,
} from './model';
import type { FilterGroup } from '@/lib/types';
import { isFlatAndGroup } from '@/lib/urlState';
import { useT } from '@/lib/i18n';
import { AGGS_BY_METRIC, SPAN_METRICS, applySpanMetric, spanMetricOf, type SpanMetric } from './spanMetric';

// v0.10.2609 — Configure view alan etiketi (Dynatrace düzeni).
const CFG_LABEL = 'field-label';
function CfgField({ label, grow, children }: { label: string; grow?: boolean; children: React.ReactNode }) {
  return (
    <div className={grow ? 'field row-grow' : 'field'}>
      <span className={CFG_LABEL}>{label}</span>
      {children}
    </div>
  );
}

// QueryRow — one builder query (explore-v2 Phase 2):
//   [A◉] [Spans|Metric] [agg of field | metric-picker agg] [scope] [filters] [split] [×]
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

  return (
    // v0.10.926 — kapalı sorgu soluklaşır ama opaklık ATAYA değil çocuklara
    // (`.qr-off`, globals.css): atadaki opaklık Tooltip kutusunu da yarı
    // saydam çizip satırın yığın bağlamına hapsediyordu.
    <div className={q.enabled ? undefined : 'qr-off'} style={{
      display: 'flex', alignItems: 'flex-start', gap: 8, flexWrap: 'wrap',
      padding: '8px 12px', borderTop: '1px solid var(--divider)',
    }}>
      {/* Letter badge — click toggles the query on/off.
          v0.10.924 — buton bütünlüğü Faz 2: `all: unset` + satır-içi dolu
          accent yerine IconButton `active` (aria-pressed, atomun tint'i);
          MetricQueryEditor'daki kardeş rozetle tek dil. Ad sabit, durum
          pressed'den okunur. */}
      {q.source !== 'metric' && <IconButton variant="secondary" active={q.enabled}
        icon={<b>{q.letter}</b>}
        aria-label={`Sorgu ${q.letter}`}
        onClick={() => onChange({ ...q, enabled: !q.enabled })}
        tooltip={q.enabled ? 'Sorguyu kapat' : 'Sorguyu aç'}
        style={{ marginTop: 2 }} />}

      <div style={{ marginTop: 1 }}>
        <SegmentedControl aria-label="Sorgu kaynağı" value={q.source} onChange={setSource} options={[
          { value: 'span', label: 'Spans', title: 'Span sinyalleri (rate / error_rate / persentiller)' },
          { value: 'metric', label: 'Metric', title: 'Katalog metriği (OTel metric_points)' },
        ]} />
      </div>

      {q.source === 'metric' ? (
        // v0.10.1866 (Metrics Explorer Faz 2 dilim 2.6) — metrik satırı ORTAK
        // sorgu bileşenini çizer; model (?q=) ve veri yolu (/api/metrics/query)
        // aynı: ./mxAdapter dokunulmamış satırı bayt-aynı tutar.
        <MxQueryRow grow query={toMx(q)} onChange={mx => onChange(fromMx(mx, q))}
          fnOptions={EXPLORE_FNS} aggOptions={EXPLORE_AGGS} fixedSumFns={EXPLORE_FIXED_SUM} showLegend={false}
          onDuplicate={canDuplicate ? onDuplicate : undefined} onRemove={canRemove ? onRemove : undefined} />
      ) : (
        // v0.10.2609 — "Configure view" düzeni (mockup explore-configure-view.html):
        // etiketli alanlar Metric · Aggregation · (Field) · Service · Split by;
        // altında "Filter requests" satırı. Model aynı (q.agg / q.metric); eşleme
        // spanMetric.ts. Satır işlemleri, gruplu süzgeç, DSL ve split aynen.
        <div className="stack gap-3 row-grow">
          <div className="row row-wrap gap-3">
            <CfgField label={tn('exploreP.cfg.metric')}>
              <SegmentedControl aria-label={tn('exploreP.cfg.metric')} value={metricKind}
                onChange={m => onChange(applySpanMetric(q, m as SpanMetric))}
                options={SPAN_METRICS.map(m => ({ value: m, label: tn(`exploreP.cfg.m.${m}`) }))} />
            </CfgField>
            <CfgField label={tn('exploreP.cfg.aggregation')}>
              <select value={q.agg} aria-label={tn('exploreP.cfg.aggregation')}
                onChange={e => onChange({ ...q, agg: e.target.value })}>
                {AGG_OPTIONS.filter(o => AGGS_BY_METRIC[metricKind].includes(o.v)).map(o => <option key={o.v} value={o.v}>{o.label}</option>)}
              </select>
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
                placeholder="tüm servisler" width={200} />
            </CfgField>
            {operation !== null && (q.scope || operation) && (
              <CfgField label={tn('exploreP.cfg.operation')}>
                <OperationField service={q.scope} value={operation}
                  onCommit={op => onChange(withOperation(q, op))} />
              </CfgField>
            )}
            <CfgField label={tn('exploreP.cfg.split')} grow>
              {splitSlot ?? <SplitByPicker value={q.splitBy} service={pinnedService(q)} onChange={by => onChange({ ...q, splitBy: by })} />}
            </CfgField>
            {/* v0.9.847 — ⧉ Çoğalt / × Sil (MetricQueryEditor ile tek dil). */}
            <div className="row-actions">
              <IconButton icon="⧉" onClick={onDuplicate} disabled={!canDuplicate}
                aria-label="Sorguyu çoğalt"
                tooltip={canDuplicate
                  ? 'Sorguyu çoğalt — filtreler, scope, split ve DSL aynen kopyalanır'
                  : undefined}
                title={canDuplicate ? undefined : 'En fazla 4 sorgu (A–D)'} />
              <IconButton icon="×" onClick={onRemove} disabled={!canRemove}
                aria-label="Sorguyu sil"
                tooltip={canRemove ? 'Sorguyu sil' : undefined}
                title={canRemove ? undefined : 'Son sorgu silinemez'} />
            </div>
          </div>

          <div className="row gap-2">
            <span className={CFG_LABEL}>{tn('exploreP.cfg.filter')}</span>
            <div className="row-grow">
              {/* Span sorgusu düz çipleri gruplu AND/OR oluşturucuya çevirebilir
                  ((A OR B) AND C, gap-2); düz oluşturucu VARSAYILAN. Filtre
                  çubuğu FAZ 4: düz satır FilterBar çipleri, gruplu aynen. */}
              {!grouped ? (
                <ExploreFilterChips service={q.scope} value={q.filters} onChange={f => onChange({ ...q, filters: f })}
                  recentKey="explore-recent-filters" suggestedValues={EXPLORE_STATIC_SEEDS} />
              ) : (
                <FilterGroupBuilder value={q.filterGroup ?? { join: 'AND', filters: [] }}
                  onChange={setGroup} />
              )}
              {q.dsl.trim() !== '' && (
                <div className="row gap-1">
                  <span className={CFG_LABEL}>DSL</span>
                  <input value={q.dsl} spellCheck={false}
                    onChange={e => onChange({ ...q, dsl: e.target.value })}
                    style={{ flex: 1, fontFamily: 'var(--font-mono)', fontSize: 12 }}
                    title="Gelişmiş DSL — chip filtreleriyle AND'lenir (eski derin linklerden gelir)" />
                  <IconButton size="xs" icon="✕" aria-label="DSL'i kaldır"
                    onClick={() => onChange({ ...q, dsl: '' })} />
                </div>
              )}
            </div>
            {/* VE / VEYA iki süzgeçten azken anlamsız: düğme ancak o zaman çıkar. */}
            {grouped ? (
              <Button variant="secondary" size="sm" title={tn('tracesP.flattenTip')} onClick={flattenGroup}>
                {tn('tracesP.flatten')}
              </Button>
            ) : q.filters.length > 1 && (
              <Button variant="secondary" size="sm" title={tn('exploreP.cfg.groupTip')} onClick={enterGrouped}>
                {tn('exploreP.cfg.group')}
              </Button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
