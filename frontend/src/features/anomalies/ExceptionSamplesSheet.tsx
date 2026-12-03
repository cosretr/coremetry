// ExceptionSamplesSheet — v0.10.2529 (operatör: "İsterse tüm traceleri
// görebilmeli kullanıcı; sample traces yeterli olmuyor bazen yeni gelen
// tracelerle.").
//
// Hata grubu detayındaki "Sample traces" kartı 14 satır gösterir; kartın
// başlığındaki "tümü ▸" bu çekmeceyi (coremetry/DetailSheet) TEMBEL açar.
// Liste GET /api/exception-groups/{fp}/samples-page: en yeni önce, sunucu
// sayfalı (50), "↓ Daha eski" ile birikir (Pager cursor). >100 birikmiş
// satırda `cv-row` (content-visibility). Kayıt listesi = DataTable; sıra
// sunucunun → kolonlar yalnız boyutlanır (sortValue yok, server binding).
// Trace hücresi kartla AYNI bileşen (SampleTraceId): link / Tempo rozeti /
// "Coremetry'de yok". "Yalnız trace'li satırlar" varsayılan AÇIK.
// Yenileme: global ↻ (lib/autoRefresh çapası sorgu anahtarında) ilk sayfadan
// taze liste; çekmecenin kendi yoklayıcısı yok.
import { useState } from 'react';
import { DetailSheet } from '@/components/coremetry/DetailSheet';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { CheckboxField } from '@/components/coremetry/Field';
import { Pager } from '@/components/Pager';
import { Stack } from '@/components/ui';
import { useExceptionSamplePages, EXC_SAMPLE_PAGE_SIZE } from '@/lib/queries/exceptionSamplePage';
import { traceHref } from '@/lib/traceHref';
import { tsLong } from '@/lib/utils';
import type { ExceptionSample } from '@/lib/types';
import { t, useLang, type Lang } from '@/lib/i18n';
import { SampleTraceId } from './ExceptionSampleRow';
import { sampleTraceLinkable } from './sampleTrace';

const cols = (lang: Lang): ColumnDef<ExceptionSample>[] => [
  { id: 'time', label: t('excAll.col.time', lang), width: 170, minWidth: 140, hideable: false },
  { id: 'trace', label: t('excAll.col.trace', lang), width: 300, minWidth: 200, mono: true, ownLink: true, hideable: false },
  { id: 'op', label: t('excAll.col.op', lang), width: 200, minWidth: 120 },
  { id: 'msg', label: t('excAll.col.msg', lang), width: 320, flex: true },
  { id: 'detail', label: t('excAll.col.detail', lang), width: 200, minWidth: 120 },
];

/** Gövde ayrı (test edilebilir): toggle + tablo + Pager. */
export function ExceptionSamplesList({ fingerprint, enabled }: { fingerprint: string; enabled: boolean }) {
  const lang = useLang();
  const [traced, setTraced] = useState(true);
  const q = useExceptionSamplePages(fingerprint, traced, enabled);
  const rows = q.data?.pages.flatMap(p => p?.samples ?? []) ?? [];
  const state: DataTableStateInput<ExceptionSample> =
    q.isLoading ? { kind: 'loading', skeletonRows: 6 }
      : q.isError ? { kind: 'error', message: t('excAll.err', lang), onRetry: () => { void q.refetch(); } }
      // Taranan dilimde satır yok ama pencere bitmedi (Oracle 24 sa dilimi /
      // span aday tavanı): "yok" deme, "↓ Daha eski" altta durur.
      : q.hasNextPage ? { kind: 'empty', message: t('excAll.noneYet', lang) }
      : { kind: 'empty', message: t(traced ? 'excAll.emptyTraced' : 'excAll.empty', lang) };
  return (
    <Stack gap={3}>
      <CheckboxField label={t('excAll.traced', lang)} checked={traced} onCheckedChange={setTraced} />
      <div className="card" data-exc-all-list="">
        <div className="table-wrap">
          <DataTable<ExceptionSample> storageKey="exc-all-samples" columns={cols(lang)} rows={rows}
            ariaLabel={t('excAll.title', lang)}
            getRowKey={(r, i) => `${r.time}:${r.spanId}:${i}`}
            sort={{ server: { page: 0, pageSize: EXC_SAMPLE_PAGE_SIZE, hasMore: !!q.hasNextPage, onPage: () => { void q.fetchNextPage(); } } }}
            getRowHref={r => (r.traceId && sampleTraceLinkable(r) ? traceHref(r.traceId) : undefined)}
            contentVisibility={rows.length > 100}
            state={state}
            renderCell={(r, c) => {
              switch (c.id) {
                case 'time': return <span className="cell-faint">{tsLong(r.time)}</span>;
                case 'trace': return r.traceId ? <SampleTraceId s={r} chars={32} /> : '—';
                case 'op': return r.spanName ? <span title={r.spanName}>{r.spanName}</span> : '—';
                case 'msg': return r.message ? <span title={r.message}>{r.message}</span> : '—';
                case 'detail': return r.statusMsg ? <span title={r.statusMsg}>{r.statusMsg}</span> : '—';
              }
              return null;
            }} />
        </div>
      </div>
      {(rows.length > 0 || q.hasNextPage) && (
        <Pager mode="cursor" count="skip" hasMore={!!q.hasNextPage} loading={q.isFetchingNextPage}
          loaded={rows.length} moreLabel={t('excAll.more', lang)}
          onMore={() => { void q.fetchNextPage(); }} />
      )}
    </Stack>
  );
}

export default function ExceptionSamplesSheet({ fingerprint, open, onOpenChange }: {
  fingerprint: string;
  open: boolean;
  onOpenChange(open: boolean): void;
}) {
  const lang = useLang();
  return (
    <DetailSheet open={open} onOpenChange={onOpenChange} title={t('excAll.title', lang)}
      width={1040} resizeKey="exc-all-samples-w" ariaLabel={t('excAll.title', lang)}>
      <ExceptionSamplesList fingerprint={fingerprint} enabled={open} />
    </DetailSheet>
  );
}
