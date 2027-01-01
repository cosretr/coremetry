// PodEventsSection — bu pod'un Kubernetes olayları (k8s_events tablosu; cluster'ın
// API sunucusundan okunur). Sorgu yalnız operatör açınca atılır: yeni pod sayfasında Olaylar sekmesi (PodEventsTable), klasikte kapalı bölüm.
// Bölümün açık hâli bilerek hatırlanmaz; çağıran `key={entityId}` verir.
import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { tsCompact, tsLong } from '@/lib/format/time';
import { count } from '@/lib/format/number';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import type { PodEventRow, PodEventsReason, PodEventsResponse } from '@/lib/types';

const NONE: PodEventRow[] = [];
const MIN = 60e9; // sunucu aralığı dakikaya yuvarlar

const REASONS = new Set<string>([
  'off', 'disabled', 'table', 'store', 'stale', 'unknown', 'write', 'no_permission', 'unreachable', 'tls', 'api_error', 'waiting'] satisfies PodEventsReason[]);

/** SAF: yeni olay neden okunmuyor; okunuyorsa ''. Kapalı kayıt "kurulu değil" sayılmaz. */
function readingText(d: PodEventsResponse, lang: Lang): string {
  if (d.state === 'ok') return '';
  if (d.state === 'not_configured' && d.reason !== 'disabled') return t('podpage.ev.notConfigured', lang);
  return t(`podpage.ev.un.${d.reason && REASONS.has(d.reason) ? d.reason : 'unknown'}`, lang);
}

/** SAF: listenin neden eksik olabileceği. Boşsa aralık baştan sona okundu. */
function gapTexts(d: PodEventsResponse, from: number, lang: Lang): string[] {
  const out: string[] = [];
  const cut = !!d.from && d.from > from + MIN;
  if (cut) {
    const days = d.retentionDays ?? 0;
    out.push(days <= 0 ? t('podpage.ev.windowPart', lang)
      : Number.isInteger(days) ? tf('podpage.ev.window', lang, { n: days }) : tf('podpage.ev.windowHours', lang, { n: Math.round(days * 24) }));
  }
  if (d.since && d.since > (cut ? d.from! : from) + MIN) out.push(tf('podpage.ev.since', lang, { t: tsLong(d.since) }));
  if (d.dropped) out.push(t('podpage.ev.dropped', lang));
  return out;
}

const cols = (lang: Lang): ColumnDef<PodEventRow>[] => [
  { id: 'last', label: t('podpage.ev.last', lang), width: 150, minWidth: 110, priority: 1, sortValue: r => r.last },
  { id: 'type', label: t('podpage.ev.type', lang), width: 100, minWidth: 80, priority: 2, sortValue: r => r.type },
  { id: 'reason', label: t('podpage.ev.reason', lang), width: 180, minWidth: 110, priority: 1, sortValue: r => r.reason, naturalDir: 'asc' },
  { id: 'message', label: t('podpage.ev.message', lang), width: 520, minWidth: 200, priority: 1, flex: true, truncate: 'wrap' },
  { id: 'count', label: t('podpage.ev.count', lang), width: 90, minWidth: 70, priority: 2, numeric: true, sortValue: r => r.count },
];

interface Props {
  /** pod:<cid>/<ns>/<pod> — boşsa (cluster kaydı çözülmedi) sorgu atılmaz. */
  entityId: string; from: number; to: number;
  /** Kimlik hâlâ çözülüyor: "çözülemedi" denmez, sorgu atılmaz. */
  resolving?: boolean;
  /** Cluster / yol isteği düştü: "kurulu değil" ya da "kayıt yok" denmez. */
  lookupFailed?: boolean;
  onRetryLookup?: () => void;
}

export function PodEventsSection(p: Props) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  return (
    <CollapsedSection id="pod-events" title={t('podpage.ev.title', lang)} summary={t('podpage.ev.sum', lang)} open={open} onOpenChange={setOpen}>
      <PodEventsTable {...p} />
    </CollapsedSection>
  );
}

/** Tablo + durumları; monte edilince okur. */
export function PodEventsTable({ entityId, from, to, resolving, lookupFailed, onRetryLookup }: Props) {
  const lang = useLang();
  const q = useQuery({
    queryKey: ['pod-events', entityId, from, to],
    queryFn: ({ signal }) => api.podEvents(entityId, from, to, signal),
    enabled: !!entityId && !resolving,
    staleTime: 60_000, retry: false, refetchOnWindowFocus: false,
    placeholderData: undefined, // önceki pod'un / aralığın olayları burada görünmesin
  });
  const d = q.data;
  const rows = !q.isError && d ? d.events : NONE;
  const columns = useMemo(() => cols(lang), [lang]);
  // "Kurulu değil", "şu an okunamıyor", "eksik olabilir" ve "olay yok" ayrı söylenir.
  const reading = d ? readingText(d, lang) : '';
  const gaps = d && d.state !== 'not_configured' ? gapTexts(d, from, lang) : [];
  const state = resolving ? { kind: 'loading' as const }
    : !entityId && lookupFailed ? { kind: 'error' as const, message: t('podpage.ev.lookupFailed', lang), onRetry: onRetryLookup }
    : !entityId ? { kind: 'empty' as const, message: t('podpage.ev.noId', lang) }
    : q.isPending ? { kind: 'loading' as const }
    : q.isError ? { kind: 'error' as const, message: t('podpage.ev.failed', lang), detail: q.error instanceof Error ? q.error.message : undefined, onRetry: () => { void q.refetch(); } }
    : reading ? { kind: d?.state === 'unavailable' ? 'error' as const : 'empty' as const, message: [reading, ...gaps].join(' ') }
    : { kind: 'empty' as const, message: gaps.length ? [t('podpage.ev.noneStored', lang), ...gaps].join(' ') : t('podpage.ev.none', lang) };
  const notes = rows.length > 0 ? [reading, ...gaps, d?.truncated ? t('podpage.ev.truncated', lang) : ''].filter(Boolean) : [];

  return (
    <>
      {/* Uzun listenin altında gözden kaçmasın: eksik bilgisi tablodan önce. */}
      {notes.length > 0 && <div className={`mb-2 text-[length:var(--fs-sm)] ${reading || d?.dropped ? 'text-(--warn)' : 'text-(--text3)'}`}>{notes.join(' ')}</div>}
      <DataTable<PodEventRow> storageKey="pod-events" columns={columns} rows={rows} state={state} contentVisibility
        sort={{ initial: { id: 'last', dir: 'desc' } }} getRowKey={(r, i) => `${r.last}|${r.reason}|${i}`} ariaLabel={t('podpage.ev.title', lang)}
        renderCell={(r, col) => {
          switch (col.id) {
            case 'last': return <span title={tsLong(r.last)}>{tsCompact(r.last)}</span>;
            case 'type': return r.type === 'Warning' ? <StatusBadge status="warn">{t('podpage.ev.warning', lang)}</StatusBadge>
              : r.type === 'Normal' ? t('podpage.ev.normal', lang) : r.type || '—';
            case 'reason': return <span title={r.component || undefined}>{r.reason || '—'}</span>;
            case 'count': return <span title={r.first ? tf('podpage.ev.first', lang, { t: tsLong(r.first) }) : undefined}>{count(r.count, lang)}</span>;
            default: return r.message || '—';
          }
        }} />
    </>
  );
}
