// NowBroken — "Şimdi bozuk" tablosu: açık P1 Problem'ler, trafiği kesilenler ve
// kötüleşenler tek listede. Salt okunur: atama ve kapatma Problems'te kalır.
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { count, decimal } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { stopRowClick } from '@/lib/a11y';
import { useIsNarrow } from '@/lib/useNarrow';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { Button } from '@/components/shadcn/button';
import type { NowDelta, NowPage, NowRow } from '@/lib/types';
import { NowLane } from './NowLane';
import { NowRowDetail } from './NowRowDetail';
import { hhmm, nowIsComplete, nowRowKey, nowRowText, nowRowWindow, nowSince } from './nowModel';

const SHOWN = 20;

// Telefonda üç kolon kalır: durum, servis, ne oluyor. Servis hiç gizlenmez;
// süre açılan satırda yazar.
function columns(lang: Lang, narrow: boolean): ColumnDef<NowRow>[] {
  return [
    { id: 'state', label: t('now.col.state', lang), width: 96, minWidth: narrow ? 84 : 96 },
    { id: 'service', label: t('now.col.service', lang), width: 190, minWidth: 120, priority: 1, sortValue: r => r.service, naturalDir: 'asc' },
    { id: 'what', label: t('now.col.what', lang), width: 260, minWidth: narrow ? 116 : 160, flex: true },
    { id: 'since', label: t('now.col.since', lang), width: 116, minWidth: 116, numeric: true, mobileHide: true, sortValue: r => (r.sinceNs ? -r.sinceNs : null) },
    { id: 'lane', label: t('now.col.lane', lang), width: 160, mobileHide: true },
    { id: 'err', label: t('err.col.span', lang), width: 140, numeric: true, sortValue: r => r.err?.now, mobileHide: true },
    { id: 'p99', label: t('now.col.p99', lang), width: 150, numeric: true, sortValue: r => r.p99?.now, mobileHide: true },
    { id: 'rate', label: t('now.col.rate', lang), width: 140, numeric: true, sortValue: r => r.rate?.now, mobileHide: true },
  ];
}

export function NowBroken({ page, rows, open, onOpen }: {
  page: NowPage; rows: NowRow[]; open: string | null; onOpen: (key: string | null) => void;
}) {
  const lang = useLang();
  const narrow = useIsNarrow();
  const [all, setAll] = useState(false);
  const cols = useMemo(() => columns(lang, narrow), [lang, narrow]);
  const shown = all ? rows : rows.slice(0, SHOWN);

  const cell = (r: NowRow, c: ColumnDef<NowRow>) => {
    switch (c.id) {
      case 'state': return <StateBadge row={r} lang={lang} />;
      case 'service': return (
        <EntityLink to={{ kind: 'subject', service: r.service, subjectKind: r.subjectKind, opts: { range: nowRowWindow(r, page) } }} onClick={stopRowClick} />
      );
      case 'what': { const text = nowRowText(r, lang); return <span title={text}>{text}</span>; }
      case 'since': { const s = nowSince(r, page.toNs, lang); return <span title={s.title}>{s.text}</span>; }
      case 'lane': return <NowLane row={r} page={page} />;
      case 'err': return <Delta d={r.err} bad={r.signal === 'err'} text={v => percent(v, lang, { from: 'ratio' })} />;
      case 'p99': return <Delta d={r.p99} bad={r.signal === 'p99'} text={v => duration(v, lang)} />;
      case 'rate': return <Delta d={r.rate} bad={r.state === 'lost'} text={v => decimal(v, lang)} />;
      default: return null;
    }
  };

  return (
    <section className="card">
      <SectionHead id="now-broken" title={t('now.sec.broken', lang)} badges={<HelpTip text={t('now.sec.brokenHelp', lang)} />}
        meta={rows.length > 0 ? count(rows.length, lang) : undefined} />
      <div className="table-wrap">
        <DataTable<NowRow>
          storageKey="now-broken"
          ariaLabel={t('now.sec.broken', lang)}
          columns={cols}
          rows={shown}
          renderHeader={c => (c.id === 'lane' ? `${hhmm(page.fromNs)} – ${hhmm(page.toNs)}` : c.label)}
          renderCell={cell}
          getRowKey={nowRowKey}
          openRow={{ isOpen: r => open === nowRowKey(r), onActivate: r => onOpen(open === nowRowKey(r) ? null : nowRowKey(r)) }}
          detail={{ isOpen: r => open === nowRowKey(r), render: r => <NowRowDetail row={r} page={page} />, cellClassName: () => 'row-detail' }}
          state={{ kind: 'empty', message: t(nowIsComplete(page) ? 'now.empty' : 'now.emptyPartial', lang) }}
        />
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-3 text-xs text-(--text2)">
        {rows.length > SHOWN && (
          <Button variant="ghost" size="xs" onClick={() => setAll(v => !v)}>
            {all ? t('now.showFewer', lang) : tf('now.showAll', lang, { n: count(rows.length, lang) })}
          </Button>
        )}
        {page.total > page.rows.length && <span>{tf('now.capped', lang, { n: count(page.rows.length, lang), total: count(page.total, lang) })}</span>}
        <span>{t('now.chronic', lang)}</span>
        <Link to="/inbox?status=chronic">{t('now.chronicLink', lang)}</Link>
      </div>
    </section>
  );
}

function StateBadge({ row, lang }: { row: NowRow; lang: Lang }) {
  if (row.state === 'problem') return <span className="badge b-err">P1</span>;
  return row.state === 'lost'
    ? <span className="badge b-gray">{t('now.st.lost', lang)}</span>
    : <span className="badge b-warn">{t('now.st.worse', lang)}</span>;
}

/** "önce → şimdi"; renk yalnız değişen ölçüde. Önceki dönem yoksa yalnız bugünkü değer. */
function Delta({ d, bad, text }: { d?: NowDelta; bad: boolean; text: (v: number) => string }) {
  if (!d) return <span className="cell-faint">—</span>;
  return (
    <>
      {d.before != null && <span className="cell-faint">{`${text(d.before)} → `}</span>}
      <span className={bad ? 'cell-err' : undefined}>{text(d.now)}</span>
    </>
  );
}
