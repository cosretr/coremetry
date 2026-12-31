// coremetry/logs/LogDetailSheet — v0.10.1880 (Log Search Faz 3 dilim 3.1; audit
// §6 "Satır detayı", §9-13 kararı: satır içi genişleme yerine çekmece; mockup
// görünüm 2). coremetry/DetailSheet üstünde; URL `?doc=<ts>.<id>` (çağıranın
// useSheetParam'ı — paylaşılan kalıcı link aynı çekmeceyi açar, Geri kapatır).
//
// Sıra (mockup): başlık (zaman + seviye rozeti + ↑/↓) → DÜZ CÜMLE → eylemler
// (Trace (t) · Filtrele (f) · Hariç tut (e) · Bağlantıyı kopyala · açıkla) →
// [exception yuvası, dilim 3.3] → Alanlar (Tablo/JSON + alan süz; + − ▥) →
// [çevre loglar yuvası, dilim 3.2] → Teknik kanıt (kapalı).
// Dar `_source` satırının tam dokümanı çağıranda çekilir (açılınca TEK `ids`
// isteği); burada durum notu. Saf sunum; ui/ importu ve satır içi stil yok.
// Paylaşılan bileşik: servis Logs sekmesi kompakt kipi (dilim 3.10) aynısını takar.
import { useMemo, useState, type ReactNode } from 'react';
import { ChevronDown, ChevronUp, Columns3, Minus, Plus } from 'lucide-react';
import { DetailSheet } from '@/components/coremetry/DetailSheet';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { Button } from '@/components/shadcn/button';
import { CopyButton } from '@/components/CopyButton';
import { coreFieldFilter, detailFields, plainLogSentence, severityLabel, severityStatus, technicalFields } from '@/lib/logDetail';
import { fmtClock, isoStampLocal } from '@/lib/utils';
import { nsToMs } from '@/lib/format/time';
import { getRaw, setRaw } from '@/lib/storage';
import type { LogRow } from '@/lib/types';
import { t, tf, useLang } from '@/lib/i18n';
import { LogFieldSearch } from './LogFieldSearch';

const TAB_KEY = 'logs.docTab'; // LogTable'ın doküman sekmesi hafızasıyla aynı anahtar
type DocTab = 'table' | 'json';
const TABS = [{ value: 'table' as const, label: 'logs.x.tabTable' }, { value: 'json' as const, label: 'JSON' }];
const readTab = (): DocTab => (getRaw(TAB_KEY) === 'json' ? 'json' : 'table');

export interface LogDetailSheetProps {
  /** Açık satır; null = kapalı. */
  row: LogRow | null;
  onClose(): void;
  /** Dar okunmuş satırın tam dokümanı: 'loading' | 'error' | undefined (tam). */
  fullDoc?: 'loading' | 'error';
  /** Görünen tablo kolonları (▥ eylemi ekle/kaldır). */
  columns?: readonly string[];
  onFilter?(key: string, value: string): void;
  onExclude?(key: string, value: string): void;
  onToggleColumn?(key: string): void;
  onPrev?(): void;
  onNext?(): void;
  /** Trace + loglar (t). */
  onOpenTrace?(traceId: string): void;
  /** Mutlak kalıcı link (Bağlantıyı kopyala). */
  permalink?: string;
  /** Satır sonu ek eylemler (ör. ✨ açıkla). */
  actions?: ReactNode;
  /** Exception bölümü yuvası (dilim 3.3). */
  exception?: ReactNode;
  /** Çevre loglar bölümü yuvası (dilim 3.2). */
  context?: ReactNode;
  /** Çekmece genişliği anahtarı. */
  resizeKey?: string;
}

const clockOf = (ns: number) => {
  const ms = nsToMs(ns); // tablo ve satır içi ayrıntıyla aynı milisaniye
  return `${fmtClock(ms)}.${String(ms % 1000).padStart(3, '0')}`;
};

export function LogDetailSheet({
  row, onClose, fullDoc, columns = [], onFilter, onExclude, onToggleColumn, onPrev, onNext,
  onOpenTrace, permalink, actions, exception, context, resizeKey = 'logs.detailSheet.w',
}: LogDetailSheetProps) {
  const lang = useLang();
  const [tab, setTabState] = useState<DocTab>(readTab);
  const setTab = (t: DocTab) => { setTabState(t); setRaw(TAB_KEY, t); };
  const [needle, setNeedle] = useState('');
  const fields = useMemo(() => (row ? detailFields(row, needle) : []), [row, needle]);
  const tech = useMemo(() => (row ? technicalFields(row) : []), [row]);
  const json = useMemo(() => (row ? JSON.stringify(row, null, 2) : ''), [row]);
  const colSet = useMemo(() => new Set(columns), [columns]);
  const open = !!row;
  const clock = row ? clockOf(row.timestamp) : '';
  const svcFilter = row ? coreFieldFilter(row, 'service.name') : null;
  return (
    <DetailSheet open={open} onOpenChange={o => { if (!o) onClose(); }} resizeKey={resizeKey} width={640}
      ariaLabel={t('logs.x.detailAria', lang)}
      title={tf('logs.x.recTitle', lang, { clock })}
      badges={row && (
        <span className="inline-flex items-center gap-1.5">
          <StatusBadge status={severityStatus(row.severity)} size="sm">{severityLabel(row)}</StatusBadge>
          {onPrev && <Button variant="outline" size="icon-xs" aria-label={t('logs.x.prevRec', lang)} title={t('logs.x.prevK', lang)} onClick={onPrev}><ChevronUp /></Button>}
          {onNext && <Button variant="outline" size="icon-xs" aria-label={t('logs.x.nextRec', lang)} title={t('logs.x.nextJ', lang)} onClick={onNext}><ChevronDown /></Button>}
        </span>
      )}>
      {row && (
        <div className="grid gap-4 text-sm" data-testid="log-detail">
          <p className="m-0 text-[length:var(--fs-md)] leading-snug text-(--text)" data-testid="log-detail-lead">
            {plainLogSentence(row, clock)}
          </p>
          <div className="flex flex-wrap items-center gap-1.5">
            {row.traceId && onOpenTrace && (
              <Button size="sm" onClick={() => onOpenTrace(row.traceId)} title={t('logs.x.traceTitle', lang)}>{t('logs.x.traceLogs', lang)}</Button>
            )}
            {svcFilter && onFilter && (
              <Button variant="outline" size="sm" onClick={() => onFilter(svcFilter.key, svcFilter.value)} title={`${svcFilter.key}: ${svcFilter.value} (f)`}>{t('logs.x.filterSvcF', lang)}</Button>
            )}
            {svcFilter && onExclude && (
              <Button variant="outline" size="sm" onClick={() => onExclude(svcFilter.key, svcFilter.value)} title={`NOT ${svcFilter.key}: ${svcFilter.value} (e)`}>{t('logs.x.excludeE', lang)}</Button>
            )}
            {permalink && <CopyButton value={permalink} title={t('logs.x.permalinkShort', lang)} />}
            {actions}
          </div>
          {fullDoc === 'loading' && <p className="m-0 text-[length:var(--fs-xs)] text-(--text3)" role="status">{t('logs.x.fullLoading', lang)}</p>}
          {fullDoc === 'error' && <p className="m-0 text-[length:var(--fs-xs)] text-status-warn" role="status">{t('logs.x.fullError', lang)}</p>}

          {exception}

          <section aria-label={t('logs.x.fieldsAria', lang)} className="grid gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <h3 className="m-0 text-[length:var(--fs-sm)] font-semibold">{t('logs.x.fieldsAria', lang)}</h3>
              <SegmentedControl size="sm" aria-label={t('logs.x.tableJson', lang)} options={TABS.map(o => (o.value === 'table' ? { ...o, label: t(o.label, lang) } : o))} value={tab} onChange={setTab} />
              {tab === 'table' && (
                <LogFieldSearch value={needle} onChange={setNeedle} />
              )}
            </div>
            {tab === 'table' ? (
              <>
                <pre className="m-0 max-h-60 overflow-auto rounded-sm border bg-(--bg2) p-2 font-mono text-[length:var(--fs-xs)] break-words whitespace-pre-wrap">{row.body}</pre>
                <KeyValue labelWidth="wide" data-testid="log-detail-fields">
                  <KeyValueRow k="@timestamp" v={isoStampLocal(new Date(nsToMs(row.timestamp)).toISOString()) ?? String(row.timestamp)} title={String(row.timestamp)} />
                  {fields.map(f => (
                    <KeyValueRow key={f.key} k={f.key} v={f.value} mono={f.mono} actions={f.actionable ? (
                      <>
                        {onFilter && f.filter && <Button variant="ghost" size="icon-xs" aria-label={tf('logs.x.filterF', lang, { field: f.key, value: f.value })} title={t('logs.x.filter', lang)} onClick={() => onFilter(f.filter!.key, f.filter!.value)}><Plus /></Button>}
                        {onExclude && f.filter && <Button variant="ghost" size="icon-xs" aria-label={tf('logs.x.excludeF', lang, { field: f.key, value: f.value })} title={t('logs.x.exclude', lang)} onClick={() => onExclude(f.filter!.key, f.filter!.value)}><Minus /></Button>}
                        {onToggleColumn && f.key !== 'level' && (
                          <Button variant="ghost" size="icon-xs" aria-pressed={colSet.has(f.key)}
                            aria-label={`${colSet.has(f.key) ? t('logs.x.colRemove', lang) : t('logs.x.colAdd', lang)}: ${f.key}`}
                            title={colSet.has(f.key) ? t('logs.x.colRemove', lang) : t('logs.x.colAdd', lang)} onClick={() => onToggleColumn(f.key)}><Columns3 /></Button>
                        )}
                      </>
                    ) : undefined} />
                  ))}
                </KeyValue>
                {fields.length === 0 && needle && <p className="m-0 text-[length:var(--fs-xs)] text-(--text3)">{tf('logs.x.noFieldMatch', lang, { needle })}</p>}
              </>
            ) : (
              <div className="grid gap-1">
                <div className="flex justify-end"><CopyButton value={json} title={t('logs.x.copyJson', lang)} /></div>
                <pre className="m-0 max-h-[60vh] overflow-auto rounded-sm border bg-(--bg2) p-2 font-mono text-[length:var(--fs-xs)] break-words whitespace-pre-wrap" data-testid="log-detail-json">{json}</pre>
              </div>
            )}
          </section>

          {context}

          {tech.length > 0 && (
            <details className="rounded-sm border px-2 py-1.5" data-testid="log-detail-tech">
              <summary className="cursor-pointer text-[length:var(--fs-xs)] text-(--text2)">{t('logs.x.tech', lang)}</summary>
              <KeyValue labelWidth="wide" className="mt-2" items={tech.map(t => ({ id: t.key, k: t.key, v: t.value, mono: true }))} />
            </details>
          )}
        </div>
      )}
    </DetailSheet>
  );
}
