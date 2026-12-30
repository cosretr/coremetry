import { useEffect, useState } from 'react';
import { windowText } from '@/lib/format/duration';
import { useKept } from '@/lib/useKept';
import { seriesColor } from '@/lib/chartFmt';
import { Link } from 'react-router';
import { Spinner } from './Spinner';
import { Button, DisclosureButton } from '@/components/ui';
import { api } from '@/lib/api';
import { fmtNum, type GoDuration, fmtMs, fmtPct, fmtFixed } from '@/lib/utils';
import type { NeighborStat, ServiceNeighborsResponse, TimeRange } from '@/lib/types';
import { serviceHref } from '@/lib/serviceHref';
import { encodeRange } from '@/lib/urlState';
import { nodeDetailHref } from '@/components/topology/nodeDetailHref';
import { uiT } from '@/lib/i18n';

// Service-level upstream / downstream summary. Renders as a compact
// arrow flow:
//
//   [caller-a] [caller-b] ──► <service> ──► [callee-x] [db oracle@…]
//
// v0.10.1408 (operatör: "Downstream düzgün çalışmıyor") — veri artık
// topology_edges_5m'den, Topology sekmesiyle AYNI okuma: DB / kuyruk / dış
// HTTP çağrıları da downstream sayılıyor (eski örneklemli ham-span yolu
// yalnız başka service_name'li çocuk span'ları görüyordu → "0 downstream").
// Chip'teki sayı KENARIN çağrı sayısı + ortalama süresi. Panel starts
// collapsed; the first open lazy-fetches the data.
export function ServiceNeighbors({ service, since = '10m', capped = false, defaultOpen = false, range }: {
  service: string;
  // v0.9.967 — the PAGE window the operator is reading, carried by every
  // neighbour chip.
  //
  // Deliberately NOT `since`. That is this panel's own sampling window (a
  // Go duration, default '10m') and '10m' is not a PRESET_SECONDS key —
  // decodeRange accepts any non-custom string as a preset, so emitting it
  // would silently land the destination on the 86400s fallback: a link
  // claiming ten minutes and rendering twenty-four hours. The honest
  // window for "open this neighbour" is the one the operator is looking
  // at, which is also the only one that can be a brushed `custom:`.
  range?: import('@/lib/types').TimeRange;
  since?: GoDuration;
  // v0.9.257 — true when the caller clamped `since` below the operator's
  // selected range (see NEIGHBORS_CAP_S in pages/service/Overview.tsx).
  // Surfaced in the header so a narrowed window is stated, not silent.
  capped?: boolean;
  // v0.5.294 — when true, the panel renders expanded on first
  // paint instead of waiting for the operator to click the
  // header. Used from the Service detail Details tab where
  // the operator has already signalled "show me everything"
  // by switching tabs.
  defaultOpen?: boolean;
}) {
  const [open, setOpen] = useState(defaultOpen);
  const { data, busy, begin } = useKept<ServiceNeighborsResponse>(service);
  // Bumped to force a refetch with refresh=1 (cache bypass).
  const [refreshTick, setRefreshTick] = useState(0);

  useEffect(() => {
    if (!open || !service) return;
    const run = begin();
    api.serviceNeighbors(service, since, refreshTick > 0)
      .then(run.done)
      .catch(() => run.done(null));
    return run.cancel;
  }, [open, service, since, refreshTick, begin]);

  const upstream = data?.upstream ?? [];
  const downstream = data?.downstream ?? [];
  const upTotal = data?.upstreamTotal ?? upstream.length;
  const downTotal = data?.downstreamTotal ?? downstream.length;
  const moreHref = serviceHref(service, { range, tab: 'topology' });

  return (
    <div style={{
      background: 'var(--bg1)', border: '1px solid var(--border)',
      borderRadius: 8, marginBottom: 14,
    }}>
      {/* v0.10.927 — "↻ Refresh" başlık düğmesinin İÇİNDEN çıktı (button
          içinde button olmaz): kardeş gerçek Button — Tab ile ulaşılır,
          Enter/Space yalnız yeniler, bölümü açıp kapamaz. DisclosureButton
          flex:1 ile kalan genişliği alır ve ARIA'ya bağlı ayracını kendisi
          çizer; Refresh hücresi yalnız AÇIKKEN var, o yüzden aynı ayracı sabit
          taşır — çizgi tam genişlikte kesintisiz. */}
      <div style={{ display: 'flex' }}>
        <DisclosureButton anatomy="section" expanded={open} onClick={() => setOpen(o => !o)}
          // Refresh hücresi varken sağ dolgu 8 + hücrenin sol 4'ü = eski 12px
          // aralık; o 4px başlığın odak halkasının (2px + 2px ofset) Refresh
          // düğmesinin altında kalmasını da önler.
          style={{ flex: 1, minWidth: 0, flexWrap: 'wrap', ...(open && data !== undefined ? { paddingRight: 8 } : null) }}>
          <span style={{ fontSize: 12, color: 'var(--text2)', fontWeight: 600 }}>
            {uiT('ui.m.upstreamDownstream')}
          </span>
          {open && data && (
            <span style={{ fontSize: 12, color: 'var(--text3)' }}>
              {uiT('ui.m.upDownN', { a: upTotal, b: downTotal })}
              {' · '}{uiT('ui.m.last2')} {windowText(since)}{capped && ' ' + uiT('ui.m.capped')}
              {' · '}{uiT('ui.m.topologyRollup5Min')}
            </span>
          )}
          <span style={{ flex: 1 }} />
          {!open && (
            <span style={{ fontSize: 11, color: 'var(--text3)', fontStyle: 'italic' }}>
              {uiT('ui.m.clickToExpand')}
            </span>
          )}
        </DisclosureButton>
        {open && data !== undefined && (
          // v0.10.928 — iç ayraç: `.btn-disclose.dsc-section[aria-expanded]`
          // alt çizgisiyle aynı token (--divider); ikisi birlikte değişir.
          <span style={{
            display: 'flex', alignItems: 'center', flex: 'none',
            paddingLeft: 4, paddingRight: 14, borderBottom: '1px solid var(--divider)',
          }}>
            <Button variant="secondary" size="xs"
              title={uiT('ui.m.bypassTheCachedResultAndRecompute')}
              onClick={() => setRefreshTick(t => t + 1)}>
              {uiT('ui.m.refresh')}
            </Button>
          </span>
        )}
      </div>

      {open && (
        <div className="soft-wait" aria-busy={busy} style={{ padding: 14, paddingTop: 10 }}>
          {data === undefined && (
            <div style={{ minHeight: 80, display: 'grid', placeItems: 'center' }}>
              <Spinner />
            </div>
          )}
          {data === null && (
            <div style={{ fontSize: 12, color: 'var(--text3)', fontStyle: 'italic', padding: '12px 4px' }}>
              {uiT('ui.m.failedToLoadUpstreamDownstream')}
            </div>
          )}
          {data && upstream.length === 0 && downstream.length === 0 && (
            <div style={{ fontSize: 12, color: 'var(--text3)', fontStyle: 'italic', padding: '12px 4px' }}>
              {uiT('ui.m.noUpstreamCallersOrDownstreamDependencie')}
              <code style={{ margin: '0 6px' }}>{service}</code>{' '}{uiT('ui.m.inThisWindow2')}
            </div>
          )}
          {data && (upstream.length > 0 || downstream.length > 0) && (
            <div className="svc-flow-wrap"><div className="svc-flow">
              <Side side="up" range={range} label={uiT('ui.m.upstream2', { a: upTotal })} items={upstream} total={upTotal}
                moreHref={moreHref} emptyText={uiT('ui.m.noUpstreamCallers')} />
              <div className="svc-flow__self" title={service}>
                <span className="svc-flow__dot" style={{ background: seriesColor(service) }} />
                <span className="svc-flow__name">{service}</span>
              </div>
              <Side side="down" range={range} label={uiT('ui.m.downstream2', { a: downTotal })} items={downstream} total={downTotal}
                moreHref={moreHref} emptyText={uiT('ui.m.noDownstreamDependencies')} />
            </div></div>
          )}
        </div>
      )}
    </div>
  );
}

// Side — bir yön: başlık, kutular, "+N daha". Oklar kutulardan çıkar: her satır
// kendi yatay çizgisini, liste ortak dikey çizgiyi taşır; yukarı akışta ok servisin
// kenarında, aşağı akışta her komşunun kenarında biter (.svc-flow, globals.css).
function Side({ side, label, items, total, moreHref, emptyText, range }: {
  side: 'up' | 'down';
  label: string;
  items: NeighborStat[];
  total: number;
  moreHref: string;
  emptyText: string;
  range?: TimeRange;
}) {
  return (
    <>
      <div className={`svc-flow__h svc-flow__h--${side}`}>
        {label}
        {total > items.length && <Link to={moreHref}>+{total - items.length} {uiT('ui.m.moreTopology')}</Link>}
      </div>
      {items.length === 0
        ? <div className={`svc-flow__empty svc-flow__empty--${side}`}>{emptyText}</div>
        : (
          <ul className={`svc-flow__list svc-flow__list--${side}`}>
            {items.map(n => <li key={n.id}><Chip stat={n} range={range} /></li>)}
          </ul>
        )}
    </>
  );
}

// KIND_TAG — servis olmayan düğümün kısa türü (Topology sözlüğü).
const KIND_TAG: Partial<Record<NeighborStat['kind'], string>> = {
  database: 'db', queue: 'queue', external: 'ext', internal: 'int',
};

// neighborHref — chip hedefi. Servis → serviceHref (pencere taşır); diğer
// türler Topology'nin nodeDetailHref'i (db → /database, kuyruk →
// /messaging, dış host → /external/host — 2026-12-20); hedefi olmayan
// düğüm (internal) link çizmez.
function neighborHref(stat: NeighborStat, range?: TimeRange): string | null {
  if (stat.kind === 'service') return serviceHref(stat.name, { range });
  return nodeDetailHref({ ...stat, rate: 0 }, range ? { range: encodeRange(range) } : {});
}

function Chip({ stat, range }: { stat: NeighborStat; range?: TimeRange }) {
  const color = seriesColor(stat.name);
  const tag = KIND_TAG[stat.kind];
  const href = neighborHref(stat, range);
  const title = `${stat.name}${stat.system ? ` (${stat.system})` : ''}\n`
    + uiT('ui.m.neighborStat', { n: fmtNum(stat.calls), a: fmtMs(stat.avgMs), b: fmtMs(stat.p99Ms), c: fmtPct(stat.errorRate, 2) })
    + (stat.protocols?.length ? `\n${stat.protocols.join(', ')}` : '');
  const body = (
    <>
      <span className="svc-flow__dot" style={{ background: color }} />
      {tag && <span className="svc-flow__tag">{tag}</span>}
      <span className="svc-flow__body">
        <span className="svc-flow__name">{stat.name}</span>
        <span className="svc-flow__stat">{fmtNum(stat.calls)} · {fmtMs(stat.avgMs)}</span>
      </span>
    </>
  );
  return href
    ? <Link to={href} className="svc-flow__box" title={title}>{body}</Link>
    : <span className="svc-flow__box" title={title}>{body}</span>;
}
