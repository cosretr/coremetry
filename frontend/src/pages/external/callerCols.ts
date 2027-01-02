import type { ColumnDef } from '@/components/coremetry/DataTable';
import { errorTone } from '@/lib/format/tone';
import { t, type Lang } from '@/lib/i18n';
import type { ExternalCaller } from '@/lib/types';

// Tabanların toplamı 768 px ekranda 606 px: birimli yazım ("60,3 ms" = 72 px) hiçbir sütunu menüye itmez.
// `peakP99`: yedek kaynakta p99 yerine en yüksek 5 dk p99 var.
export const callerCols = (lang: Lang, peakP99 = false): ColumnDef<ExternalCaller>[] => [
  { id: 'service',   label: t('extd.col.service', lang), sortValue: c => c.service,   naturalDir: 'asc', flex: true, minWidth: 150, priority: 1, mono: true },
  { id: 'calls',     label: t('extd.col.calls', lang),   sortValue: c => c.calls,     numeric: true, naturalDir: 'desc', width: 90, minWidth: 72, priority: 2 },
  { id: 'errorRate', label: t('extd.col.errRate', lang), sortValue: c => c.errorRate, numeric: true, naturalDir: 'desc', width: 96, minWidth: 96, priority: 2,
    tone: c => errorTone(c.errorRate) ?? 'faint' },
  { id: 'avgMs',     label: t('extd.col.avg', lang),     sortValue: c => c.avgMs,     numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
  { id: 'p50Ms',     label: 'P50',                       sortValue: c => c.p50Ms ?? 0, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
  { id: 'p95Ms',     label: 'P95',                       sortValue: c => c.p95Ms ?? 0, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
  { id: 'p99Ms',     label: t(peakP99 ? 'p99.peak5m' : 'extd.col.p99', lang), sortValue: c => c.p99Ms, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, headPx: peakP99 ? 152 : undefined, priority: 2,
    tone: c => (c.p99Ms > 1000 ? 'err' : undefined) },
];
