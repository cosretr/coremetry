import { useEffect, useState } from 'react';
import { durationSec } from '@/lib/format/duration';
import { bytes } from '@/lib/format/bytes';
import { count } from '@/lib/format/number';
import { activeLang } from '@/lib/format/lang';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { Empty, Spinner } from '@/components/Spinner';
import { MultiLineChart } from '@/components/MultiLineChart';
import { api } from '@/lib/api';
import { fmtNum, timeRangeToNs, fmtMs, fmtPct, fmtFixed } from '@/lib/utils';
import { t, tf, useLang, uiT } from '@/lib/i18n';
import { encodeFilters } from '@/lib/urlState';
import type { DBForecast, FilterExpr } from '@/lib/types';
import { dbEtaChip } from '@/lib/fmtEtaHours';
import { statementTracesHref } from '@/lib/pivotHref';
import { metricCatalogueHref } from '@/pages/explore/urlCodec';
import { Button } from '@/components/ui/Button';
import { LinkButton } from '@/components/ui/LinkButton';
import { TileButton } from '@/components/ui';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import type { TimeRange, SpanMetricSeries } from '@/lib/types';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// v0.9.873 (tutarlılık denetimi BT9) — tek dokunuş ÜÇ paneli düzeltiyor:
// TopSQLTable Oracle / Postgres / MySQL tarafından paylaşılıyor.
export type TopSQLRow = { sql: string; elapsedSec: number; executions: number; avgElapsedMs: number };

const TOPSQL_COLS: ColumnDef<TopSQLRow>[] = [
  { id: 'sql',     label: 'SQL',     sortValue: r => r.sql,          naturalDir: 'asc', flex: true },
  { id: 'elapsed', label: 'Elapsed', sortValue: r => r.elapsedSec,   numeric: true, width: 110 },
  { id: 'execs',   label: 'Execs',   sortValue: r => r.executions,   numeric: true, width: 110 },
  { id: 'avg',     label: 'Avg',     sortValue: r => r.avgElapsedMs, numeric: true, width: 110 },
];

// panels/shared — the chrome + drill plumbing every DB-receiver
// engine panel (Oracle / Postgres / MySQL / Redis) composes:
// Stat/GaugeStat KPI tiles, the metric-chart drill modal, the
// engine-authoritative Top-SQL tables, panel header/error atoms
// and the byte/duration formatters. Split out of the
// DependenciesTable monolith (v0.8.252 refactor) verbatim.

// OracleDrill — what the user clicked on. Carries enough state
// to build a metricQuery against /api/metrics/query and label
// the drill-down modal.
export type OracleDrill = {
  metric: string;                    // e.g. 'oracledb.sessions.usage'
  label: string;                     // human-readable for the modal title
  unit?: string;                     // ms / % / bytes — feeds the chart's fmtSmart
  // v0.9.269 — MUST be the shared FilterExpr shape ({k, op, v[]}). It used
  // to be a lookalike `{key, op, value}`, which the Go side
  // (internal/chstore/filterexpr.go:11-15) binds by JSON TAG: `key` and
  // `value` matched nothing, Key came through empty, SQLForMetricPoints
  // returned "missing key", and ApplyMetricFilters swallowed the error with
  // `continue`. The chart drew UNFILTERED while this modal printed the
  // filter chip above it — the UI asserting a filter that was never applied.
  // Typing it as FilterExpr makes the drift a compile error.
  filters?: FilterExpr[];        // e.g. tablespace_name = SYSTEM
  /** Ölçü gruplara bölünmüş gelir (oturum türü × durumu): bu kırılımla okunur ve
   *  toplanır, kutudaki sayı gibi. Verilmezse grupların ortalaması çizilir. */
  sumBy?: string;
  /** Kutunun sınırı: kesikli çizgi + eksen 0'dan. */
  limit?: number;
};

export function Stat({ label, value, tone, onClick, sub }: {
  label: string; value: string; tone?: 'ok' | 'warn' | 'err';
  onClick?: () => void;
  sub?: string;
}) {
  // v0.10.929 (K5) — 'ok' (aralıkta) sağlıklı durum: değer nötr --text, yeşil yok.
  const color = tone === 'err' ? 'var(--err)'
              : tone === 'warn' ? 'var(--warn)'
              : 'var(--text)';
  // When clickable we render the tile as a button so the
  // operator gets keyboard + screen-reader treatment for free,
  // a subtle hover state, and an arrow affordance in the
  // corner to telegraph the drill-down.
  // v0.10.927 — parçalar `span` + `display: block`: düğme içine blok
  // (`div`) konamaz; aynı `inner` statik div ikizinde de piksel-özdeş.
  const inner = (
    <>
      <span style={{
        fontSize: 9, color: 'var(--text3)',
        textTransform: 'uppercase', letterSpacing: 0.4, fontWeight: 600,
        display: 'flex', alignItems: 'center', gap: 4,
      }}>
        {label}
        {onClick && (
          <span aria-hidden style={{ marginLeft: 'auto', opacity: 0.5 }}>↗</span>
        )}
      </span>
      <span style={{ display: 'block', fontSize: 16, fontWeight: 700, color,
                     fontFamily: 'var(--font-mono)' }}>
        {value}
      </span>
      {sub && (
        <span style={{
          display: 'block',
          fontSize: 10, color: 'var(--text3)', marginTop: 2,
          fontFamily: 'var(--font-mono)',
        }}>{sub}</span>
      )}
    </>
  );
  if (onClick) {
    // v0.10.927 — TileButton atomu: çerçeve statik ikizle aynı (bg2,
    // kenarlık, --radius-xs, 8/10); hover (--accent2 + bg3) `.tile-btn`
    // CSS'inde — eski JS onMouseEnter/Leave boyaması kalktı.
    return (
      <TileButton onClick={onClick} title={uiT('ui.m.openMetricChart')}>
        {inner}
      </TileButton>
    );
  }
  // v0.10.927 — köşe --radius-xs (eski literal 4): TileButton ikiziyle her
  // temada aynı (dark/light 4px, redhat 2px).
  return (
    <div style={{
      padding: '8px 10px', borderRadius: 'var(--radius-xs)',
      background: 'var(--bg2)', border: '1px solid var(--border)',
    }}>
      {inner}
    </div>
  );
}

export function GaugeStat({ label, usage, limit, sub, onClick, forecast }: {
  label: string; usage: number; limit: number; sub?: string;
  onClick?: () => void;
  /** v0.10.909 (parite #6 dilim 3) — "kaç saat kaldı" (istek anı projeksiyonu). */
  forecast?: DBForecast;
}) {
  const lang = useLang();
  const eta = dbEtaChip(forecast, lang);
  const pct = limit > 0 ? (usage / limit) * 100 : 0;
  const tone: 'ok' | 'warn' | 'err' =
    pct >= 90 ? 'err' : pct >= 75 ? 'warn' : 'ok';
  // v0.10.929 (K5) — %75 altı doluluk normal: çubuk nötr (clusters pctColor emsali).
  const fill = tone === 'err' ? 'var(--err)' : tone === 'warn' ? 'var(--warn)' : 'var(--text3)';
  // v0.10.927 — parçalar `span` + `display: block` (Stat ile aynı gerekçe;
  // doluluk çubuğu da — `width: %` blok kutu ister).
  const inner = (
    <>
      <span style={{
        fontSize: 9, color: 'var(--text3)',
        textTransform: 'uppercase', letterSpacing: 0.4, fontWeight: 600,
        display: 'flex', alignItems: 'center',
      }}>
        {label}
        {onClick && (
          <span aria-hidden style={{ marginLeft: 'auto', opacity: 0.5 }}>↗</span>
        )}
      </span>
      <span style={{
        display: 'block',
        fontSize: 14, fontWeight: 700,
        fontFamily: 'var(--font-mono)',
        marginBottom: 4,
      }}>
        {fmtNum(usage)} <span style={{ color: 'var(--text3)', fontWeight: 400 }}>/ {fmtNum(limit)}</span>
      </span>
      <span style={{
        display: 'block',
        height: 4, background: 'var(--bg3)', borderRadius: 2, overflow: 'hidden',
      }}>
        <span style={{
          display: 'block',
          width: `${Math.min(100, pct)}%`, height: '100%', background: fill,
          transition: 'width 0.2s',
        }} />
      </span>
      {sub && (
        <span style={{
          display: 'block',
          fontSize: 10, color: 'var(--text3)', marginTop: 4,
          fontFamily: 'var(--font-mono)',
        }}>{sub}</span>
      )}
      {eta && (
        <span style={{ display: 'block', marginTop: 4 }} title={eta.title}>
          {eta.badge
            ? <span className={`badge ${eta.tone}`}>{eta.text}</span>
            : <span style={{ fontSize: 10, color: 'var(--text3)' }}>{eta.text}</span>}
        </span>
      )}
    </>
  );
  if (onClick) {
    // v0.10.927 — TileButton atomu (Stat ile aynı); JS hover kalktı.
    return (
      <TileButton onClick={onClick} title={uiT('ui.m.openMetricChart')}>
        {inner}
      </TileButton>
    );
  }
  // v0.10.927 — köşe --radius-xs: TileButton ikiziyle her temada aynı.
  return (
    <div style={{
      padding: '8px 10px', borderRadius: 'var(--radius-xs)',
      background: 'var(--bg2)', border: '1px solid var(--border)',
    }}>
      {inner}
    </div>
  );
}

/**
 * Grupları tek toplam çizgiye indirir. Bir zaman diliminde eksik kalan grup son
 * bilinen değeriyle sayılır (kutu da her grubun son değerini toplar); yoksa yarım
 * dolmuş son dilim sahte bir düşüş çizerdi. Tek grup aynen döner.
 */
export function sumSeries(series: SpanMetricSeries[], name: string): SpanMetricSeries[] {
  if (series.length < 2) return series;
  const last = series.map(() => undefined as number | undefined);
  const at = new Map<number, [number, number][]>();
  series.forEach((s, i) => s.points.forEach(p => {
    const l = at.get(p.time);
    if (l) l.push([i, p.value]); else at.set(p.time, [[i, p.value]]);
  }));
  const points = [...at.keys()].sort((a, b) => a - b).map(time => {
    for (const [i, v] of at.get(time)!) last[i] = v;
    return { time, value: last.reduce<number>((a, v) => a + (v ?? 0), 0) };
  });
  return [{ groupKey: [name], points }];
}

// OracleMetricDrillModal renders a time-series chart for one
// metric over the panel's current window. Same MultiLineChart
// the services / dashboards use, so an operator who already
// reads our other charts gets identical mechanics (hover
// crosshair, axis formatting, legend). Filters ride through
// to /api/metrics/query so a tablespace row chart only shows
// that tablespace's usage, not every tablespace's blended.
export function OracleMetricDrillModal({ drill, range, instance, engine, onClose, onZoom, onZoomReset }: {
  drill: OracleDrill;
  // v0.9.279 — the panel already knows both; passing them here rather than
  // stamping them onto every DrillSpec keeps four call sites instead of the
  // dozen-odd places a drill is constructed.
  //
  // Without them the chart blended every instance of the engine: an install
  // with two Oracle databases drew one line that belonged to neither. It is
  // NOT expressible as an ordinary filter — service_name names the RECEIVER,
  // so both instances share it (measured: oracledb-receiver for both), and the
  // discriminating key differs per receiver family. The backend compiles it to
  // a per-engine OR; see dbInstanceScopeClause.
  instance: string;
  engine: 'oracle' | 'postgresql' | 'mysql' | 'redis';
  range: TimeRange;
  onClose: () => void;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const [series, setSeries] = useState<SpanMetricSeries[] | null | undefined>(undefined);
  const limit = drill.limit ?? 0; // -1 = sınırsız
  const sig = rangeSig(range);
  useEffect(() => { setSeries(undefined); }, [drill, instance, engine, sig]);
  useEffect(() => {
    let live = true;
    const { from, to } = timeRangeToNs(range);
    const filterArg = drill.filters && drill.filters.length > 0
      ? JSON.stringify(drill.filters)
      : undefined;
    api.metricQuery({
      name: drill.metric,
      filters: filterArg,
      instance,
      engine,
      agg: 'avg',
      groupBy: drill.sumBy,
      from, to,
    })
      .then(r => { if (live) setSeries(drill.sumBy ? sumSeries(r ?? [], drill.label) : r ?? []); })
      .catch(() => { if (live) setSeries(null); });
    return () => { live = false; };
  }, [drill, range, instance, engine]);

  return (
    <div onClick={onClose} style={{
      position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.55)',
      display: 'grid', placeItems: 'center', zIndex: 'var(--z-modal)',
    }}>
      <div onClick={e => e.stopPropagation()} style={{
        width: 880, maxWidth: '94vw', maxHeight: '88vh', overflow: 'auto',
        padding: 20, borderRadius: 8,
        background: 'var(--bg2)', border: '1px solid var(--border)',
      }}>
        <div style={{
          display: 'flex', alignItems: 'baseline', gap: 10, marginBottom: 14,
        }}>
          <div style={{ fontSize: 14, fontWeight: 700 }}>{drill.label}</div>
          <code style={{ fontSize: 11, color: 'var(--text3)' }}>{drill.metric}</code>
          {drill.filters && drill.filters.length > 0 && (
            <span style={{ fontSize: 10, color: 'var(--text3)' }}>
              {drill.filters.map(f => `${f.k} ${f.op} "${f.v.join(', ')}"`).join(' · ')}
            </span>
          )}
          <span style={{ marginLeft: 'auto' }}>
            <Link to={metricCatalogueHref(drill.metric)}
                  style={{ fontSize: 11, marginRight: 12 }}>
              Open in Explore →
            </Link>
            <Button variant="secondary" size="sm" onClick={onClose}>{uiT('ui.m.close')}</Button>
          </span>
        </div>
        {series === undefined && <Spinner />}
        {series === null && (
          <div style={{ fontSize: 12, color: 'var(--err)' }}>
            {uiT('ui.m.failedToLoadMetricSeries')}
          </div>
        )}
        {series && series.length === 0 && (
          <Empty icon="◯" title={uiT('ui.m.noDataPoints')}>
            No metric_points found for <code>{drill.metric}</code> in this window.
            Wire the OracleDB receiver against this instance to populate.
          </Empty>
        )}
        {series && series.length > 0 && (
          <MultiLineChart series={series} unit={drill.unit} height={360} zeroBase={limit > 0}
            thresholds={limit > 0 ? [{ value: limit, label: uiT('ui.m.limitLine', { a: count(limit, activeLang()) }), severity: 'err' }] : undefined} onZoom={onZoom} onZoomReset={onZoomReset} />
        )}
      </div>
    </div>
  );
}

// TopSQLTable lists the heaviest SQL statements by accumulated
// elapsed time over the window — Oracle's authoritative
// "which statement is the DB working hardest on" view.
// Complementary to the span-derived "Top statements" further
// down: V$SQL sees everything the DB executes, traces only see
// what the application emits.
export function TopSQLTable({ rows, system, range, state }: {
  rows: TopSQLRow[];
  /** Motorun db.system değeri; trace bağlantısı buna göre süzer. */
  system: string;
  // v0.9.1324 (§3.1 K2) — the statement→/traces exemplar link was the last
  // windowless pivot in this file; HostLink next to it has carried the
  // window since v0.9.968.
  range: TimeRange;
  // v0.10.954 — tablo standardı T12 (VirtualTable emsali): satır yokken
  // tablonun İÇİNDE çizilecek durum; verilmezse düz "boş".
  state?: Omit<DataTableStateProps<TopSQLRow>, 'dt' | 'leading' | 'trailing'>;
}) {
  const dt = useDataTable<TopSQLRow>({
    storageKey: 'deps-topsql', columns: TOPSQL_COLS, rows,
    initialSort: { id: 'elapsed', dir: 'desc' },
  });
  return (
    <div style={{ marginBottom: 14 }}>
      <div style={{
        fontSize: 11, fontWeight: 700, marginBottom: 6, color: 'var(--text2)',
        textTransform: 'uppercase', letterSpacing: 0.4,
      }}>
        {uiT('ui.m.topSqlByElapsedTime')}
      </div>
      {/* is-scroll: iç kaydırmalı kapta yapışkan başlık. `is-fit` DEĞİL
          (top: var(--controls-h) burada yanlış referans — R7/v0.9.697). */}
      <div className="table-wrap is-scroll" style={{ maxHeight: 240 }}>
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...(state ?? { kind: 'empty' })} /> : dt.sortedRows.map((r, i) => (
              <tr key={i}>
                {/* v0.10.943 (tablo standardı dilim 3) — SQL kimlik hücresi: 11px
                    düştü, renk eklenmedi. maxWidth sabit düzende etkisizdi
                    (genişlik colgroup'ta), wordBreak nowrap altında ölüydü. */}
                <td className="mono">
                  {r.sql
                    ? (
                      <>
                        {r.sql}
                        {/* Trace exemplars — V$SQL text is normalised
                            so the LIKE-prefix is best-effort. Scopes
                            by engine (db.system): the receiver instance
                            is an address, not a service. rootOnly=false
                            (db.statement lives on the child DB span). */}
                        <Link to={statementTracesHref({ window: range, statement: r.sql, system })}
                          onClick={e => e.stopPropagation()}
                          title="Find traces running this statement (LIKE-prefix, best-effort)"
                          style={{
                            marginLeft: 8, fontSize: 10, whiteSpace: 'nowrap',
                            color: 'var(--accent2)', fontWeight: 500,
                          }}>
                          → traces
                        </Link>
                      </>
                    )
                    : <span style={{ color: 'var(--text3)' }}>{uiT('ui.m.unknown2')}</span>}
                </td>
                <DataTableCell dt={dt} col="elapsed" row={r} value={fmtMs(r.elapsedSec * 1000)} />
                <DataTableCell dt={dt} col="execs" row={r} value={fmtNum(r.executions)} />
                <DataTableCell dt={dt} col="avg" row={r} value={fmtMs(r.avgElapsedMs)} />
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// TopSQLSection wraps TopSQLTable with the section header + an
// explicit EMPTY state. Postgres / MySQL receivers only emit
// engine-authoritative statement stats when the operator has
// enabled pg_stat_statements / performance_schema scraping — the
// common case (and the bundled demo, which only emits Oracle) is
// zero rows. We render an explicit empty state with a hint pointing at
// the fix rather than a blank gap, mirroring the no-fake-data policy of
// the rest of the panel. Always the same TopSQLTable the Oracle panel
// uses, so the v0.7.67 statement→/traces exemplar link is shared across
// all three engines.
// v0.10.954 — tablo standardı T12: boşken Empty tabloyu değiştirmez;
// başlık durur, ipucu tablonun İÇİNDE boş satırda.
export function TopSQLSection({ rows, system, hint, range }: {
  rows: { sql: string; elapsedSec: number; executions: number; avgElapsedMs: number }[];
  system: string;
  hint: string;
  range: TimeRange;
}) {
  const lang = useLang();
  return (
    <TopSQLTable rows={rows} system={system} range={range}
      state={{ kind: 'empty', message: tf('ui.g.theEngineReportsNoStatement', lang, { a: hint }) }} />
  );
}

export function fmtBytes(v: number): string {
  return bytes(!isFinite(v) || v <= 0 ? 0 : v, activeLang());
}

// fmtDuration — compact seconds → "Nd Nh" / "Nh Nm" / "Nm" /
// "Ns" for the Redis uptime tile. Sub-day TTLs and uptimes read
// better than a raw second count.
export function fmtDuration(sec: number): string {
  return durationSec(!isFinite(sec) || sec <= 0 ? 0 : sec, activeLang());
}

// PanelHeader is the engine-tile chrome shared by Postgres /
// MySQL / Redis (and now Oracle by copy). status badge +
// optional secondary chip (Redis role) + instance label on
// the right. Centralised so all three panels read identically.
export function PanelHeader({ engineLabel, instance, status, color, extraBadge, range }: {
  engineLabel: string;
  instance: string;
  status: 'up' | 'down' | undefined;
  color: string;
  extraBadge?: string;
  // v0.9.968 — the panel's window, threaded purely for HostLink.
  range?: TimeRange;
}) {
  return (
    <div style={{
      display: 'flex', alignItems: 'center', gap: 8, marginBottom: 10,
      fontSize: 12, fontWeight: 700, color,
    }}>
      <span style={{ fontSize: 13 }}>⛁</span>
      {engineLabel}
      {status && (
        <span title={status === 'up'
          ? uiT('ui.m.receiverMetricPointsPresentInWindow')
          : uiT('ui.m.noReceiverMetricPointsSeenReceiver')}
          style={{
            fontSize: 9, padding: '1px 6px', borderRadius: 3,
            // v0.10.929 (K5) — UP sağlıklı durum: nötr hap; DOWN kırmızı kalır.
            background: status === 'up'
              ? 'var(--bg3)'
              : 'color-mix(in srgb, var(--err) 15%, transparent)',
            color: status === 'up' ? 'var(--text2)' : 'var(--err)',
            fontFamily: 'var(--font-mono)',
            textTransform: 'uppercase', letterSpacing: '.5px',
          }}>{status}</span>
      )}
      {extraBadge && (
        <span style={{
          fontSize: 9, padding: '1px 6px', borderRadius: 3,
          background: 'rgba(120,120,120,0.15)', color: 'var(--text2)',
          fontFamily: 'var(--font-mono)',
          textTransform: 'uppercase', letterSpacing: '.5px',
        }}>{extraBadge}</span>
      )}
      <span style={{
        marginLeft: 'auto', fontSize: 10, color: 'var(--text3)',
        fontWeight: 400, fontFamily: 'var(--font-mono)',
      }}>
        instance: {instance || uiT('ui.m.unknown2')}
      </span>
      {instance && <HostLink instance={instance} range={range} />}
    </div>
  );
}

// HostLink — unobtrusive cross-link from a receiver instance to
// the host/service infra view (/service?name=…). Yalnız bu adda bir servis
// varken çizilir (2027-01-02): receiver'ın adresi çoğu kurulumda servis adı
// değildir ve bağlantı her bölümü boş bir sayfa açıyordu. Adres başlıkta yazar.
export function HostLink({ instance, range }: { instance: string; range?: TimeRange }) {
  const known = useQuery({
    queryKey: ['service-name-known', instance],
    queryFn: async () => ((await api.serviceNames(instance))?.names ?? []).includes(instance),
    staleTime: 5 * 60_000,
  }).data;
  if (!known) return null;
  return (
    // v0.9.968 — the receiver panel's own window. Its metrics were read
    // over exactly this range; a host link that opens on the sticky one
    // shows a different machine-hour than the gauges beside it.
    <EntityLink to={{ kind: 'service', name: instance, opts: { range } }}
      onClick={e => e.stopPropagation()}
      title={uiT('ui.m.openThisHostServiceInThe')}
      style={{
        fontSize: 10, fontWeight: 500, color: 'var(--accent2)',
        fontFamily: 'var(--font-mono)',
      }}>
      host ↗
    </EntityLink>
  );
}

/** rangeSig — pencerenin İÇERİĞİ (kimliği değil). 2026-12-18 (Databases tur 1,
 *  D7): oto-yenileme tiki `range`e aynı içerikle yeni kimlik verir; paneller
 *  tikte veriyi silip Spinner'a düşmesin, yalnız gerçek değişimde silsin. */
export function rangeSig(r: TimeRange): string {
  return `${r.preset}|${r.fromMs ?? ''}|${r.toMs ?? ''}`;
}

export function PanelErr() {
  return (
    <div style={{ fontSize: 12, color: 'var(--err)' }}>{uiT('ui.m.receiverMetricsQueryFailed')}</div>
  );
}

export function SubHeader({ label }: { label: string }) {
  return (
    <div style={{
      fontSize: 11, fontWeight: 700, marginBottom: 6, color: 'var(--text2)',
      textTransform: 'uppercase', letterSpacing: 0.4,
    }}>{label}</div>
  );
}

// WaitClassesBar renders a wait-class distribution as a single
// stacked horizontal bar — at-a-glance "where is the DB spending
// its time". Mirrors the System Wait Classes panel in Oracle's
// reference Grafana dashboard. Sum of perSec across classes is the
// total wait pressure: a 1.0 result means one concurrent client
// fully blocked on the DB. Moved here from OraclePanel (v0.8.391,
// Stage-2 D3) so the cross-engine wait/lock strip could reuse it;
// o strip v0.9.852'de söküldü ve tek tüketici yeniden OraclePanel —
// dosya değiştirilmedi, taşımayı geri almak sebepsiz bir diff olurdu.
export function WaitClassesBar({ waits, onClickClass }: {
  waits: { name: string; perSec: number }[];
  onClickClass?: (cls: string) => void;
}) {
  const total = waits.reduce((a, w) => a + w.perSec, 0);
  // Stable, semantic colour-per-class. user_io is the heaviest
  // typical class so we give it the most-visible blue; commit
  // gets green (success-coded); concurrency red (where row
  // locks live).
  const CLASS_COLOR: Record<string, string> = {
    user_io:       '#388bfd',
    system_io:     '#5b8fb9',
    commit:        '#3fb950',
    network:       '#a371f7',
    concurrency:   '#f0703f',
    application:   '#f5b343',
    configuration: '#39c5cf',
    scheduler:     '#db61a2',
    cluster:       '#7d8590',
    other:         '#6dbf5b',
  };
  const colorOf = (n: string) => CLASS_COLOR[n.toLowerCase()] ?? '#7d8590';
  if (total <= 0) return null;
  return (
    <div style={{ marginBottom: 14 }}>
      <div style={{
        display: 'flex', alignItems: 'baseline', gap: 8,
        fontSize: 11, fontWeight: 700, marginBottom: 6, color: 'var(--text2)',
        textTransform: 'uppercase', letterSpacing: 0.4,
      }}>
        {uiT('ui.m.systemWaitClasses')}
        <span style={{
          fontWeight: 400, color: 'var(--text3)',
          fontFamily: 'var(--font-mono)',
          textTransform: 'none', letterSpacing: 0,
        }}>
          {uiT('ui.m.total')} {fmtFixed(total, 2)} s/s
        </span>
      </div>
      <div style={{
        display: 'flex', height: 18, borderRadius: 3, overflow: 'hidden',
        border: '1px solid var(--border)',
      }}>
        {waits.map(w => {
          const pct = (w.perSec / total) * 100;
          if (pct < 0.5) return null; // suppress sub-pixel slivers
          const handleClick = onClickClass ? () => onClickClass(w.name) : undefined;
          return (
            <div key={w.name}
              onClick={handleClick}
              title={`${w.name}: ${fmtFixed(w.perSec, 3)} s/s (${fmtPct(pct, 1)})${handleClick ? ' ' + uiT('ui.m.clickToChart') : ''}`}
              style={{
                width: `${pct}%`, background: colorOf(w.name),
                cursor: handleClick ? 'pointer' : 'help',
              }} />
          );
        })}
      </div>
      <div style={{
        display: 'flex', flexWrap: 'wrap', gap: 10, marginTop: 6, fontSize: 10,
      }}>
        {waits
          .filter(w => w.perSec > 0)
          .slice(0, 8)
          .map(w => {
            const handleClick = onClickClass ? () => onClickClass(w.name) : undefined;
            const labelInner = (
              <>
                <span style={{
                  width: 8, height: 8, borderRadius: 2,
                  background: colorOf(w.name),
                }} />
                <span style={{ fontFamily: 'var(--font-mono)' }}>
                  {w.name}
                </span>
                <span style={{ color: 'var(--text3)' }}>
                  {fmtFixed(w.perSec, 2)}
                </span>
              </>
            );
            if (handleClick) {
              // v0.10.924 — buton bütünlüğü Faz 2: `all: unset` lejant girdisi →
              // LinkButton muted/none (inline-flex · gap 4 · text2 atomdan).
              return (
                <LinkButton key={w.name} tone="muted" underline="none" onClick={handleClick}
                  title={uiT('ui.m.chartWaitTime', { a: w.name })}>
                  {labelInner}
                </LinkButton>
              );
            }
            return (
              <span key={w.name} style={{
                display: 'inline-flex', alignItems: 'center', gap: 4,
                color: 'var(--text2)',
              }}>
                {labelInner}
              </span>
            );
          })}
      </div>
    </div>
  );
}

/**
 * DegradedBand — "bu sayılar EKSİK" şeridi (v0.10.11).
 *
 * Neden ayrı bir durum: dört motor okuyucusu alt-sorgu hatalarını
 * yutuyor ve KOŞULSUZ başarı döndürüyordu. Bir ClickHouse hatasında
 * panel eksik değil, SIFIRLARLA DOLU çiziliyordu — yani hata, sakin
 * boştaki bir veritabanından ayırt edilemiyordu. Operatörün paged
 * olduğunda baktığı ilk gösterge yanlış YÖNDE yalan söylüyordu.
 *
 * Şerit ızgaranın ÜSTÜNDE ve ızgara yine çiziliyor: kısmi veri hâlâ
 * işe yarar, yeter ki eksik olduğu söylensin. Izgarayı gizlemek,
 * bugünkü sessizliği gürültülü bir boşlukla değiştirmek olurdu.
 *
 * `reason` backend'den geliyor ve SQL/host ayrıntısı taşımıyor
 * (chstore/engine_degraded.go sözleşmesi).
 */
export function DegradedBand({ reason }: { reason?: string }) {
  const lang = useLang(); // v0.10.2311
  if (!reason) return null;
  return (
    <div style={{
      border: '1px solid var(--warn)',
      background: 'color-mix(in srgb, var(--warn) 10%, transparent)',
      borderRadius: 6, padding: '7px 11px', marginBottom: 10,
      fontSize: 12, color: 'var(--text)', lineHeight: 1.45,
    }}>
      <strong>{t('deps.degraded.a', lang)}</strong>{' '}{reason}.{' '}
      {t('deps.degraded.b', lang)}
    </div>
  );
}
