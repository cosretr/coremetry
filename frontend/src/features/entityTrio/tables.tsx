// entityTrio/tables — columns.ts tanımlarının TEK çizimi (coremetry DataTable,
// tablo standardı): ad gerçek bağlantı (yeni sekme çalışır), satırın geri kalanı
// yan paneli açar (openRow), satır düğmesi yok. Sayılar lib/format.
import { Link, type LinkProps } from 'react-router';
import { DataTable, MiddleEllipsis, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { Sparkline } from '@/components/Sparkline';
import { useLang, type Lang } from '@/lib/i18n';
import { decimal } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { duration } from '@/lib/format/duration';
import { bytes } from '@/lib/format/bytes';
import { relTime } from '@/lib/format/time';
import { NO_DATA } from '@/lib/format/lang';
import { clusterHref } from '@/lib/entityHref';
import { podColumns, redColumns, ratioView, type InstanceKind, type PodRowT, type RatioValue, type RedRowT } from './columns';
import { useS } from './i18n';

// ── değer metinleri (lib/format sarmalı; yerel biçimleyici tanımı değil) ──
export const rateText = (v: number | null | undefined, lang: Lang) => (v == null ? NO_DATA : `${decimal(v, lang)}${lang === 'tr' ? '/sn' : '/s'}`);
export const pctText = (v: number | null | undefined, lang: Lang) => percent(v, lang, { from: 'pct' });
export const durText = (ms: number | null | undefined, lang: Lang) => duration(ms, lang);
export const bytesText = (n: number | null | undefined, lang: Lang) => bytes(n, lang);
export const ratioText = (v: number, lang: Lang) => `${decimal(v, lang)}×`;

/** Satırı yan panel açan tablolarda ad bağlantısı: tık satıra çıkmaz (gezinme bağlantınındır). */
export function RowLink(props: LinkProps) {
  return <Link {...props} onClick={e => e.stopPropagation()} />;
}

export function RatioBadge({ r }: { r: RatioValue }) {
  const lang = useLang();
  const s = useS();
  const v = ratioView(r);
  if (v.kind === 'none') return <span className="trio-faint">{NO_DATA}</span>;
  if (v.kind === 'nosib') return <span className="trio-faint" title={s('ratio.tip')}>{s('ratio.noSib')}</span>;
  if (v.kind === 'plain') return <span title={s('ratio.tip')}>{ratioText(v.value!, lang)}</span>;
  return <span className={v.kind === 'err' ? 'badge b-err' : 'badge b-warn'} title={s('ratio.tip')}>▲ {ratioText(v.value!, lang)}</span>;
}

interface TableCtx<T> {
  hrefOf: (row: T) => string;
  isOpen: (row: T) => boolean;
  onOpen: (row: T) => void;
  state: DataTableStateInput<T>;
  ariaLabel: string;
  /** Sayfanın aralığı: cluster bağlantısı aynı pencereyi açar. */
  range?: string | null;
}

export function PodTable({ rows, storageKey, ctx, nowMs, of }: { rows: PodRowT[]; storageKey: string; ctx: TableCtx<PodRowT>; nowMs: number; of?: InstanceKind }) {
  const s = useS();
  const lang = useLang();
  const columns = podColumns(s, of);
  const cell = (r: PodRowT, c: ColumnDef<PodRowT>) => {
    switch (c.id) {
      case 'name': return r.self
        ? <span className="trio-nm"><MiddleEllipsis text={r.name} /><span className="badge b-gray">{s('st.this')}</span></span>
        : <RowLink to={ctx.hrefOf(r)} className="trio-el" title={[r.cluster, r.namespace, r.name].filter(Boolean).join('/')}><MiddleEllipsis text={r.name} title={[r.cluster, r.namespace, r.name].filter(Boolean).join('/')} /></RowLink>;
      case 'cluster': return r.cluster && r.cluster !== '?'
        ? <RowLink to={clusterHref(r.cluster, ctx.range)} title={r.cluster}>{r.cluster}</RowLink> : NO_DATA;
      case 'state': return r.phase ? r.phase
        : r.lastSeenNs == null ? NO_DATA
        : nowMs - r.lastSeenNs / 1e6 < 10 * 60_000 ? s('st.seen') : s('st.quiet', { t: relTime(r.lastSeenNs, lang, nowMs) });
      case 'req': return r.rps == null ? <span title={s('st.reqUnknown')}>{NO_DATA}</span> : rateText(r.rps, lang);
      case 'err': return pctText(r.errPct, lang);
      case 'p95': return durText(r.p95Ms, lang);
      case 'mem': return bytesText(r.memBytes, lang);
      case 'ratio': return <RatioBadge r={r.ratio} />;
      default: return null;
    }
  };
  return (
    <DataTable<PodRowT> storageKey={storageKey} columns={columns} rows={rows} renderCell={cell}
      sort={{ initial: { id: 'ratio', dir: 'desc' } }} state={ctx.state} ariaLabel={ctx.ariaLabel}
      getRowKey={r => r.id} openRow={{ isOpen: ctx.isOpen, onActivate: ctx.onOpen }}
      renderHeader={c => (c.id === 'ratio' ? <span title={s(of === 'host' ? 'col.ratioHost' : 'col.ratio')}>{c.label}</span> : c.label)} />
  );
}

export function RedTable({ kind, rows, storageKey, withRatio, ctx, detail, omit, extra }: {
  kind: 'endpoint' | 'service'; rows: RedRowT[]; storageKey: string; withRatio: boolean; ctx: TableCtx<RedRowT>;
  /** pod sayfası: servis satırı yerinde açılır (endpoint tablosu). */
  detail?: { isOpen: (r: RedRowT) => boolean; render: (r: RedRowT) => React.ReactNode; toggle: (r: RedRowT) => React.ReactNode };
  /** Bu sayfada kaynağı olmayan sütunlar (pod: eğilim serisi yok). */
  omit?: readonly string[];
  /** Sayfaya özgü sütunlar, sona eklenir (pod: uygulamanın ölçtükleri, trace'ler). */
  extra?: { columns: ColumnDef<RedRowT>[]; cell: (r: RedRowT, id: string) => React.ReactNode };
}) {
  const s = useS();
  const lang = useLang();
  const columns = [...redColumns(kind, s, withRatio).filter(c => !omit?.includes(c.id)), ...(extra?.columns ?? [])];
  const cell = (r: RedRowT, c: ColumnDef<RedRowT>) => {
    switch (c.id) {
      case 'name': return <span className="trio-nm">{detail?.toggle(r)}<RowLink to={ctx.hrefOf(r)} className="trio-el" title={r.name}><MiddleEllipsis text={r.name} tail={kind === 'endpoint' ? 16 : 8} /></RowLink></span>;
      case 'req': return rateText(r.rps, lang);
      case 'err': return pctText(r.errPct, lang);
      case 'avg': return durText(r.avgMs, lang);
      case 'p95': return durText(r.p95Ms, lang);
      // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
      case 'trend': return r.trend && r.trend.some(v => v != null) ? <Sparkline values={r.trend} width={90} height={18} unit="ms" /> : <span className="trio-faint">{NO_DATA}</span>;
      case 'ratio': return <RatioBadge r={r.ratio ?? null} />;
      default: return extra?.cell(r, c.id) ?? null;
    }
  };
  return (
    <DataTable<RedRowT> storageKey={storageKey} columns={columns} rows={rows} renderCell={cell}
      sort={{ initial: { id: 'req', dir: 'desc' } }} state={ctx.state} ariaLabel={ctx.ariaLabel}
      getRowKey={r => r.id} openRow={{ isOpen: ctx.isOpen, onActivate: ctx.onOpen }}
      detail={detail ? { isOpen: detail.isOpen, render: detail.render, cellClassName: () => 'row-detail' } : undefined} />
  );
}
