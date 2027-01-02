import { Fragment, Suspense, useMemo, useRef, useState, type ReactNode } from 'react';
import { seriesColor } from '@/lib/chartFmt';
import { Link } from 'react-router';
import { useSearchParams } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { Button, DisclosureButton } from '@/components/ui';
import { useServiceBacktrace } from '@/lib/queries';
import { fmtNum, tsLong, rangeToSince, timeRangeToNs, fmtMs, fmtPct, fromInteractive } from '@/lib/utils';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps,
  MiddleEllipsis,
} from '@/components/ui/DataTable';
import { computeSortedRows, type DataTableColumn } from '@/lib/dataTable';
import type { CallerRow, TimeRange } from '@/lib/types';
import { rowKeyboard } from '@/lib/a11y';
import { useMediaQuery } from '@/lib/useMediaQuery';
import { backtraceView, callerIdentity, type CallerGroup } from '@/pages/service/backtraceGroups';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { tracesPivotHref } from '@/lib/pivotHref';
import { PageShell } from '@/components/coremetry/PageShell';
import { tf, useLang, useT, uiT } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// Servisin çağıranları: çağıran servis başına tek satır, açılınca o servisin
// host / instance × istemci IP × user-agent kırılımı. Servis satırının ve üst
// satırın toplamları SUNUCUDAN gelir (kırılım listesi 200 satırda kesilir);
// yalnız arama bir servisin satırlarının bir kısmını seçtiğinde gelen satırlardan
// hesaplanır (pages/service/backtraceGroups.ts).

// v0.9.257 — local SINCE_MAP replaced by rangeToSince() in lib/utils.ts.
// This copy was correct; the point is that it no longer has to be. No cap
// here: the backtrace endpoint already served '720h' for a 30d selection and
// this change keeps that byte-identical.

// Kimlikler (p50Ms dahil) sıralama bağlantılarının ve kaydının anahtarı; p50Ms bugün gerçek ortalama.
// Dar ekranda (1280) genişlikler kısılır ve "Son görülme" iki satıra iner; hiçbir sütun gizlenmez.
const backtraceCols = (wide: boolean): DataTableColumn<CallerGroup>[] => [
  { id: 'callerService', label: 'Caller service', sortValue: g => g.service, naturalDir: 'asc', flex: true, minWidth: 168 },
  { id: 'callerCluster', label: 'Cluster', sortValue: g => g.clusters[0] ?? '', naturalDir: 'asc', width: wide ? 128 : 112, priority: 2 },
  { id: 'instances',  label: 'Instances', sortValue: g => g.instances, numeric: true, naturalDir: 'desc', width: wide ? 92 : 86, priority: 2 },
  { id: 'calls',      label: 'Calls', sortValue: g => g.calls,      numeric: true, naturalDir: 'desc', width: 76 },
  { id: 'errorRate',  label: 'Err %', sortValue: g => g.errorRate,  numeric: true, naturalDir: 'desc', width: wide ? 84 : 80 },
  { id: 'p50Ms',      label: 'Average',        sortValue: g => g.avgMs,      numeric: true, naturalDir: 'desc', width: wide ? 98 : 94 },
  { id: 'p95Ms',      label: 'Highest 5m p95', sortValue: g => g.max5mP95Ms, numeric: true, naturalDir: 'desc', width: wide ? 104 : 86 },
  { id: 'p99Ms',      label: 'Highest 5m p99', sortValue: g => g.max5mP99Ms, numeric: true, naturalDir: 'desc', width: wide ? 104 : 86 },
  { id: 'lastSeenNs', label: 'Last seen', sortValue: g => g.lastSeenNs, numeric: true, naturalDir: 'desc', width: wide ? 152 : 98, keepWidth: true, priority: 3 },
  { id: 'actions',    label: '', width: 76, keepWidth: true, priority: 1, hiddenAffordPx: 0 },
];
// Kırılım satırları servis satırlarıyla aynı sütun ve yönde sıralanır.
const DETAIL_SORT: DataTableColumn<CallerRow>[] = [
  { id: 'callerService', label: '', sortValue: r => callerIdentity(r)[0] ?? '' },
  { id: 'callerCluster', label: '', sortValue: r => r.callerCluster ?? '' },
  { id: 'instances',  label: '', sortValue: r => callerIdentity(r)[0] ?? '' },
  { id: 'calls',      label: '', sortValue: r => r.calls },
  { id: 'errorRate',  label: '', sortValue: r => r.errorRate },
  { id: 'p50Ms',      label: '', sortValue: r => r.avgMs },
  { id: 'p95Ms',      label: '', sortValue: r => r.max5mP95Ms },
  { id: 'p99Ms',      label: '', sortValue: r => r.max5mP99Ms },
  { id: 'lastSeenNs', label: '', sortValue: r => r.lastSeenNs },
];
// Kırılım satırının kimlik hücresi bu sütunların yerini kaplar.
const IDENTITY_COLS: ReadonlySet<string> = new Set(['callerService', 'callerCluster', 'instances']);

function errClass({ errorRate }: { errorRate: number }): string {
  const errBad = errorRate >= 5;
  const errWarn = !errBad && errorRate > 0;
  return errBad ? 'cell-err' : errWarn ? 'cell-warn' : '';
}

// Uzun başlık kesilmez, iki satıra iner; ipucu değerin ne olduğunu söyler.
const PEAK_TIP: Record<string, string> = { p95Ms: 'p95', p99Ms: 'p99' };
function backtraceHead(c: { id: string; label: string }) {
  const q = PEAK_TIP[c.id];
  return <span title={q ? uiT('ui.m.highest5mTip', { q }) : undefined}
    style={{ display: 'inline-block', maxWidth: 'calc(100% - 16px)', whiteSpace: 'normal', verticalAlign: 'bottom' }}>{c.label}</span>;
}

function BacktraceInner() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [searchParams] = useSearchParams();
  const svc = searchParams.get('name') ?? '';
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  if (!svc) {
    return (
      <>
        <Topbar title={tn('page.backtrace')} range={range} onRangeChange={setRange} />
        <PageShell><Empty icon="⚠" title={uiT('ui.m.missingServiceName')} /></PageShell>
      </>
    );
  }
  return (
    <>
      <Topbar title={`${tn('page.backtrace')} · ${svc}`} range={range} onRangeChange={setRange} />
      <PageShell><BacktraceBody svc={svc} range={range} /></PageShell>
    </>
  );
}

/** Backtrace gövdesi (çağıran KPI'ları + süzgeç + tablo). Klasik sayfa ve
 *  üçlü prototipin servis sayfasındaki Backtrace sekmesi AYNI gövdeyi çizer;
 *  `embedded` yalnız "← Service overview" geri bağlantısını gizler. */
export function BacktraceBody({ svc, range, embedded = false }: { svc: string; range: TimeRange; embedded?: boolean }) {
  const tn = useT();
  const lang = useLang(); // v0.10.2488 — hover kartı ölçüleri
  const [filter, setFilterRaw] = useState('');
  const filterRef = useRef<HTMLInputElement>(null);
  // Elle açılan / kapatılan servisler; yoksa arama eşleşmesi kendisi açar.
  const [toggled, setToggled] = useState<ReadonlyMap<string, boolean>>(new Map());
  const [howOpen, setHowOpen] = useState(false);
  // Yeni arama eski "kapattım"ı taşımaz: eşleşen servis yine kendisi açılır.
  const setFilter = (v: string) => {
    setFilterRaw(v);
    setToggled(m => new Map([...m].filter(([, open]) => open)));
  };

  // Keyed on (service, since) — the hook skips the fetch entirely
  // when svc is empty (the "Missing service name" branch below).
  // v0.10.2584 (operator-reported) — özel aralık mutlak from/to ile gider;
  // eskiden süreye çevrilip "şimdiden geriye" okunuyordu (03:34–03:45 seçiliyken
  // satırlar 10:29'u gösteriyordu). Hazır aralıklarda since aynen.
  const btOpts = useMemo(() => range.preset === 'custom'
    ? { ...timeRangeToNs(range), limit: 200 }
    : { since: rangeToSince(range).since, limit: 200 }, [range]);
  const btQ = useServiceBacktrace(svc, btOpts);
  // Hata bayat satırların arkasında kalmaz. Toplamsız yanıt (sürüm geçişinde eski sunucudan) da
  // okunamadı sayılır: kırılımdan toplamak kesik listede eksik sayı verir.
  const failed = btQ.isError || (!!btQ.data && !(btQ.data.services && btQ.data.totals));
  const data = failed ? undefined : btQ.data;
  const view = useMemo(() => backtraceView(data, filter), [data, filter]);

  const wide = useMediaQuery('(min-width: 1360px)');
  const columns = useMemo(() => backtraceCols(wide), [wide]);
  const dt = useDataTable<CallerGroup>({
    storageKey: 'backtrace', columns,
    rows: view.groups, initialSort: { id: 'calls', dir: 'desc' },
  });
  const isOpen = (g: CallerGroup) => toggled.get(g.service) ?? g.hit;
  const allOpen = view.groups.length > 0 && view.groups.every(isOpen);
  const toggle = (g: CallerGroup) => setToggled(m => new Map(m).set(g.service, !isOpen(g)));
  const toggleAll = () => setToggled(new Map(view.groups.map(g => [g.service, !allOpen])));
  const sortDetail = (rows: CallerRow[]) => computeSortedRows(rows, DETAIL_SORT, dt.sort, false);

  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş / eşleşme yok
  // tablonun İÇİNDE, sütun başlıkları durur. "Eşleşme yok" yalnız süzgeç
  // gerçekten etkinken (listeyi süzen AYNI koşul: trim); süzgeç yokken boş
  // liste pencerenin boşluğudur.
  const tableState: Omit<DataTableStateProps<CallerGroup>, 'dt'> =
    btQ.isPending ? { kind: 'loading' }
    : failed ? { kind: 'error' }
    : filter.trim() ? { kind: 'no-match', onClearFilters: () => setFilter(''), returnFocusRef: filterRef }
    : { kind: 'empty', message: tf('ui.g.noCallerOfWasSeen', lang, { a: svc }) };

  const t = view.totals;
  const errRate = t.calls > 0 ? t.errors * 100 / t.calls : 0;
  const ge = t.partial ? '≥' : '';
  const shown = dt.shownColumns;
  const identitySpan = shown.filter(c => IDENTITY_COLS.has(c.id)).length;

  const body = (
    <>
      <div style={{ display: 'flex', gap: '8px 24px', alignItems: 'baseline', marginBottom: 12, flexWrap: 'wrap' }}>
        {!embedded && <EntityLink to={{ kind: 'service', name: svc, opts: { range } }} card={false}>{uiT('ui.m.serviceOverview')}</EntityLink>}
        {!btQ.isPending && !failed && (
          <>
            <Figure value={ge + fmtNum(t.calls)} label={tn('bt.calls')} />
            <Figure value={ge + fmtNum(t.errors)} tone={errRate > 5 ? 'var(--err)' : undefined}
              label={t.calls > 0 ? tf('bt.errorsPct', lang, { p: (t.partial ? '≈' : '') + fmtPct(errRate, 2) }) : tn('bt.errors')} />
            <Figure value={ge + fmtNum(t.services)} label={tn('bt.services')} />
            <Figure value={ge + fmtNum(t.instances)} label={tn('bt.instances')} />
          </>
        )}
      </div>

      {view.cut && (
        <div className="dep-strip" data-testid="bt-cut">
          <span>
            {tf('bt.cut', lang, { total: fmtNum(view.cut.total), shown: fmtNum(view.cut.shown) })}
            {t.partial && ` ${tn('bt.cutPartial')}`}
          </span>
        </div>
      )}
      {view.servicesCut && (
        <div className="dep-strip" data-testid="bt-services-cut">
          <span>{tf('bt.servicesCut', lang, { total: fmtNum(view.servicesCut.total), shown: fmtNum(view.servicesCut.shown) })}</span>
        </div>
      )}

      <div className="controls" style={{ marginBottom: 8 }}>
        <input ref={filterRef} placeholder={uiT('ui.m.filterByServiceHostClusterIp')}
          aria-label={uiT('ui.m.filterBacktraceByServiceHostIp')}
          value={filter} onChange={e => setFilter(e.target.value)}
          style={{ flex: 1, minWidth: 280 }} />
        {filter && <Button variant="secondary" onClick={() => setFilter('')}>{uiT('ui.m.clear')}</Button>}
        {view.groups.length > 0 && <Button variant="secondary" onClick={toggleAll}>{tn(allOpen ? 'bt.closeAll' : 'bt.openAll')}</Button>}
      </div>

      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} renderLabel={backtraceHead} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map(g => {
              const open = isOpen(g);
              const least = g.partial ? '≥' : '';
              const about = g.partial ? '≈' : '';
              const notes = [
                g.hit ? tf('bt.matched', lang, { total: fmtNum(g.rowsTotal), m: fmtNum(g.rows.length) }) : '',
                !open && g.errorRows > 0 ? tf('bt.errorRows', lang, { total: fmtNum(g.hit ? g.rows.length : g.rowsTotal), m: fmtNum(g.errorRows) }) : '',
              ].filter(Boolean);
              return (
                <Fragment key={g.service}>
                  <tr className="cv-row" data-row-action="" data-testid="bt-service" {...rowKeyboard(() => toggle(g))} aria-expanded={open} onClick={e => { if (!fromInteractive(e)) toggle(g); }}>
                    <td>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                        <DisclosureButton expanded={open} aria-label={tf('bt.toggle', lang, { a: g.service })} onClick={() => toggle(g)} />
                        {/* v0.10.2488 — hover kartı satırın kendi sayılarıyla (istek yok, A5). */}
                        <EntityLink to={{ kind: 'service', name: g.service, opts: { range } }}
                          card={{ metrics: [
                            { label: tn('ek.m.calls'), value: least + count(g.calls, lang) },
                            { label: tn('ek.m.errors'), value: about + percent(g.errorRate, lang, { from: 'pct', digits: 2 }) },
                          ] }}
                          style={{ display: 'inline-flex', alignItems: 'center', gap: 8, minWidth: 0, color: 'var(--text)', fontWeight: 600, textDecoration: 'none' }}>
                          <span style={{ flex: 'none', width: 8, height: 8, borderRadius: '50%', background: seriesColor(g.service) }} />
                          <span className="dt-trunc" title={g.service}>{g.service}</span>
                        </EntityLink>
                      </div>
                      {notes.length > 0 && <div className="cell-muted" style={{ paddingLeft: NOTE_INDENT, fontSize: 'var(--fs-xs)', whiteSpace: 'normal' }}>{notes.join(' · ')}</div>}
                    </td>
                    <td className="mono cell-muted" title={g.clusters.join(', ')}>
                      {g.clusters.length > 1 ? tf('bt.clusters', lang, { n: fmtNum(g.clusters.length) })
                        : g.clusters[0] ? <MiddleEllipsis text={g.clusters[0]} /> : '—'}
                    </td>
                    <td className="num">{least}{fmtNum(g.instances)}</td>
                    <td className="num">{least}{fmtNum(g.calls)}</td>
                    <td className={`num ${errClass(g)}`}>{about}{fmtPct(g.errorRate, 2)}</td>
                    <td className="num">{about}{fmtMs(g.avgMs)}</td>
                    <td className="num">{least}{fmtMs(g.max5mP95Ms)}</td>
                    <td className="num">{least}{fmtMs(g.max5mP99Ms)}</td>
                    <td className="num cell-muted" style={{ whiteSpace: 'normal' }} title={tsLong(g.lastSeenNs)}>{tsLong(g.lastSeenNs)}</td>
                    <td className="col-actions">
                      {/* İki servisin BİRLİKTE geçtiği trace'ler (?services=A,B). Servis
                          başına bir kez: kırılım satırlarının hepsi aynı hedefe gidiyordu.
                          v0.7.42 — rootOnly=false: çağıran → çağrılan adımı kök span değil. */}
                      <Link to={tracesPivotHref({ window: range, services: [g.service, svc], view: 'list' })}
                        title={uiT('ui.m.tracesWhereCalled', { a: g.service, b: svc })}
                        style={{ fontSize: 'var(--fs-sm)', color: 'var(--accent2)' }}>
                        {tn('bt.traces')}
                      </Link>
                    </td>
                  </tr>
                  {open && (
                    <>
                      {g.rows.length > 0 && (
                        <tr><td colSpan={shown.length} className="cell-muted" style={{ paddingLeft: DETAIL_INDENT }}><span style={{ fontSize: 'var(--fs-xs)' }}>{tn('bt.detailHead')}</span></td></tr>
                      )}
                      {sortDetail(g.rows).map((r, i) => (
                        <tr key={i} className="cv-row" data-testid="bt-detail">
                          <td colSpan={identitySpan} style={{ paddingLeft: DETAIL_INDENT, whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
                            <div className="mono">
                              {callerIdentity(r).join(' · ') || '—'}
                              <span className="cell-muted">{' · '}{r.clientAddress || '—'}{g.clusters.length > 1 && ` · ${r.callerCluster || '—'}`}</span>
                            </div>
                            {r.userAgent && <div className="cell-muted" style={{ fontSize: 'var(--fs-xs)' }}>{r.userAgent}</div>}
                          </td>
                          {shown.filter(c => !IDENTITY_COLS.has(c.id)).map(c => detailCell(c.id, r))}
                        </tr>
                      ))}
                      {g.rowsMissing > 0 && (
                        <tr><td colSpan={shown.length} className="cell-muted" style={{ paddingLeft: DETAIL_INDENT, whiteSpace: 'normal' }}>
                          {tf('bt.rowsMissing', lang, { total: fmtNum(g.rowsTotal), m: fmtNum(g.rowsMissing) })}
                        </td></tr>
                      )}
                    </>
                  )}
                </Fragment>
              );
            })}
          </tbody>
        </table>
      </div>

      <div style={{ marginTop: 10 }}>
        <DisclosureButton expanded={howOpen} onClick={() => setHowOpen(v => !v)}>{tn('bt.how')}</DisclosureButton>
        {howOpen && <div className="cell-muted" style={{ marginTop: 6, maxWidth: 900 }}>{tn('bt.howRows')} {tn('bt.howPeak')}</div>}
      </div>
    </>
  );
  // Servis sekmesinde yüzeyi sekme gövdesi verir; ayrı sayfada kart.
  return embedded ? body : <div className="card">{body}</div>;
}

// Kırılım ve notlar servis adının altında hizalanır (ok + nokta).
const DETAIL_INDENT = 48;
const NOTE_INDENT = 36; // hücrenin kendi dolgusu 12

function detailCell(id: string, r: CallerRow): ReactNode {
  switch (id) {
    case 'calls': return <td key={id} className="num">{fmtNum(r.calls)}</td>;
    case 'errorRate': return <td key={id} className={`num ${errClass(r)}`}>{fmtPct(r.errorRate, 2)}</td>;
    case 'p50Ms': return <td key={id} className="num">{fmtMs(r.avgMs)}</td>;
    case 'p95Ms': return <td key={id} className="num">{fmtMs(r.max5mP95Ms)}</td>;
    case 'p99Ms': return <td key={id} className="num">{fmtMs(r.max5mP99Ms)}</td>;
    case 'lastSeenNs': return <td key={id} className="num cell-muted" style={{ whiteSpace: 'normal' }} title={tsLong(r.lastSeenNs)}>{tsLong(r.lastSeenNs)}</td>;
    default: return <td key={id} />;
  }
}

function Figure({ value, label, tone }: { value: string; label: string; tone?: string }) {
  return (
    <span className="cell-muted">
      <b style={{ fontSize: 16, fontWeight: 600, marginRight: 6, color: tone ?? 'var(--text)', fontVariantNumeric: 'tabular-nums' }}>{value}</b>
      {label}
    </span>
  );
}

export default function BacktracePage() {
  return (
    <Suspense fallback={<Spinner />}>
      <BacktraceInner />
    </Suspense>
  );
}
