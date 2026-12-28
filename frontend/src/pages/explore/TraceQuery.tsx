// pages/explore/TraceQuery.tsx — Trace sekmesinin sorgusu: servis, operasyon,
// süre ve durum tek satırda, kalan süzgeçler altında (mockup:
// docs/frontend/mockups/explore-trace.html). Alanların ayrı durumu yok: hepsi
// sayfanın `filters` listesindeki çiplerdir, bu yüzden adres ve kayıtlı
// görünümler değişmez. Alanda duran çip aşağıda bir kez daha yazılmaz.
import { useState, type ReactNode } from 'react';
import { SegmentedControl } from '@/components/ui';
import { ServicePicker } from '@/components/ServicePicker';
import { useT } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';
import { DurationField } from './DurationField';
import { ExploreFilterChips } from './ExploreFilterChips';
import { OperationField } from './OperationField';
import { splitTraceFilters, withErrorOnly, withTraceDuration, withTraceOperation, withTraceService } from './traceFields';

export function TraceQuery({ filters, onChange, suggestedValues, end }: {
  filters: FilterExpr[];
  onChange: (next: FilterExpr[]) => void;
  suggestedValues: Readonly<Record<string, readonly string[]>>;
  end?: ReactNode;
}) {
  const t = useT();
  const f = splitTraceFilters(filters);
  return (
    <div className="xp-q">
      <div className="field">
        <span className="field-label">{t('exploreP.cfg.service')}</span>
        <ServiceField value={f.service} onCommit={s => onChange(withTraceService(filters, s))} />
      </div>
      <div className="field">
        <span className="field-label">{t('exploreP.cfg.operation')}</span>
        <OperationField service={f.service} value={f.operation} onCommit={o => onChange(withTraceOperation(filters, o))} />
      </div>
      <div className="field">
        <span className="field-label">{t('exploreP.cfg.duration')}</span>
        <DurationField value={f.duration} onCommit={d => onChange(withTraceDuration(filters, d))} />
      </div>
      <div className="field">
        <span className="field-label">{t('exploreP.trace.status')}</span>
        <SegmentedControl aria-label={t('exploreP.trace.status')} value={f.errorOnly ? 'error' : 'all'}
          onChange={v => onChange(withErrorOnly(filters, v === 'error'))}
          options={[{ value: 'all', label: t('exploreP.trace.all') }, { value: 'error', label: t('exploreP.trace.errors') }]} />
      </div>
      <div className="xp-q-filters xp-flush" role="group" aria-label={t('exploreP.cfg.filter')}>
        <ExploreFilterChips service={f.service} value={f.rest} onChange={rest => onChange([...f.pins, ...rest])}
          recentKey="explore-recent-filters" suggestedValues={suggestedValues} end={end} />
      </div>
    </div>
  );
}

// ServiceField — yazılan metin yerel kalır; liste yalnız SEÇİMLE (ya da Enter /
// temizleme ile) yeniden okunur. Trace araması sayfanın en ağır okumasıdır.
function ServiceField({ value, onCommit }: { value: string; onCommit: (s: string) => void }) {
  const t = useT();
  const [draft, setDraft] = useState(value);
  const [seen, setSeen] = useState(value);
  if (seen !== value) { setSeen(value); setDraft(value); }
  return (
    <div onBlur={() => setDraft(value)}>
      <ServicePicker value={draft} width={200} placeholder={t('exploreP.cfg.serviceAll')}
        onChange={v => { setDraft(v); if (!v && value) onCommit(''); }}
        onEnter={picked => { const v = (picked ?? draft).trim(); if (v !== value) onCommit(v); }} />
    </div>
  );
}
