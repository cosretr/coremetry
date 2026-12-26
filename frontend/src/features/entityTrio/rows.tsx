// entityTrio/rows — kaynak satırlarını tek tablo şekline (columns.ts) çeviren
// SAF dönüştürücüler + satır yan panelleri (pod / endpoint / servis).
import { Link } from 'react-router';
import { useLang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import type { EndpointSplitValue, ServicePodRow } from '@/lib/types';
import { siblingRatio, type PodRowT, type RedRowT } from './columns';
import { podId, TABS_BY_KIND, type Kind, type TrioTab } from './model';
import { servicePodId } from './data';
import type { TrioNav } from './nav';
import type { EndpointRowT } from './data';
import { Facts, type PanelView } from './frame';
import { bytesText, durText, pctText, rateText, RatioBadge } from './tables';
import { useS, type TrioKey } from './i18n';

const lastNs = (iso: string | undefined) => { const t = iso ? Date.parse(iso) : NaN; return Number.isFinite(t) ? t * 1e6 : null; };

/** /api/services/{name}/pods satırları → pod tablosu (kardeş oranı aynı cluster+namespace).
 *  v0.10.2721 (H9) — istek, hata ve kıyas yalnız gelen istek; bütün span'ler `all`da.
 *  Sayı bilinmiyorsa null ("—"), 0 değil. */
export function podRowsFromService(rows: ServicePodRow[], windowSec: number, selfId?: string): PodRowT[] {
  const base: PodRowT[] = rows.map(r => ({
    id: servicePodId(r), name: r.pod, cluster: r.cluster, namespace: r.namespace,
    lastSeenNs: lastNs(r.lastSeen), phase: r.statusKnown && r.phase ? r.phase : null,
    rps: r.entryKnown ? (r.entrySpans ?? 0) / windowSec : null,
    errPct: r.entryKnown && r.entrySpans ? (100 * (r.entryErrors ?? 0)) / r.entrySpans : null,
    p95Ms: r.p95Ms ? r.p95Ms : null, avgMs: r.entryAvgMs || null,
    all: { rps: r.spans / windowSec, errPct: r.spans ? (100 * r.errors) / r.spans : null, avgMs: r.avgMs || null },
    memBytes: r.statusKnown && r.memBytes ? r.memBytes : null, ratio: null,
    self: !!selfId && servicePodId(r) === selfId,
  }));
  return base.map(r => ({ ...r, ratio: siblingRatio(base, r.id, x => x.avgMs) }));
}

/**
 * Endpoint × pod (split, yalnız pod ADI taşır) → pod tablosu. Cluster /
 * namespace / durum servisin pod listesinden ada göre birleşir; aynı ad iki
 * cluster'da varsa ilk satır seçilir (⓪ panelinde ilan). 95. yüzdelik yok.
 */
export function podRowsFromSplit(split: EndpointSplitValue[], svcPods: ServicePodRow[], windowSec: number): PodRowT[] {
  const byName = new Map<string, ServicePodRow>();
  for (const p of svcPods) if (!byName.has(p.pod)) byName.set(p.pod, p);
  const base: PodRowT[] = split.map(v => {
    const p = byName.get(v.value);
    return {
      id: p ? servicePodId(p) : podId({ cluster: '?', namespace: '', pod: v.value }), name: v.value,
      cluster: p?.cluster ?? '', namespace: p?.namespace ?? '',
      lastSeenNs: lastNs(p?.lastSeen), phase: p?.statusKnown && p.phase ? p.phase : null,
      rps: v.calls / windowSec, errPct: v.errorRate, p95Ms: null, avgMs: v.avgMs || null,
      memBytes: p?.statusKnown && p.memBytes ? p.memBytes : null, ratio: null,
    };
  });
  return base.map(r => ({ ...r, ratio: siblingRatio(base, r.id, x => x.avgMs) }));
}

export function redRowFromEndpoint(e: EndpointRowT): RedRowT {
  return { id: e.id, name: e.method ? `${e.method} ${e.path}` : e.path, rps: e.rps, errPct: e.errPct, avgMs: e.avgMs, p95Ms: e.p95Ms, trend: e.trend, ratio: e.ratio };
}

// ── satır yan panelleri ──
function opens(nav: TrioNav, kind: Kind, id: string, s: ReturnType<typeof useS>, hostTo?: string) {
  const tabs = ([['trace', 'tab.trace'], ['log', 'tab.log'], ['metrik', 'tab.metrik'], ['iliski', 'tab.iliski']] as [TrioTab, TrioKey][])
    .filter(([t]) => TABS_BY_KIND[kind].includes(t));
  return (
    <>
      <h3 className="trio-h3">{s('panel.openIn')}</h3>
      <div className="trio-links">
        <Link to={hostTo ?? nav.hopHref(kind, id)}>{s('panel.page', { kind: s(hostTo ? 'kind.host' : `kind.${kind}` as TrioKey) })}</Link>
        {tabs.map(([t, k]) => <Link key={t} to={nav.hopHref(kind, id, { tab: t })}>{s(k)}</Link>)}
      </div>
    </>
  );
}

function PodPanelBody({ nav, row, windowSec, hostTo }: { nav: TrioNav; row: PodRowT; windowSec: number; hostTo?: string }) {
  const s = useS();
  const lang = useLang();
  return (
    <>
      <Facts items={[
        { k: s('f.status'), v: row.phase },
        { k: s('f.cluster'), v: row.cluster, mono: true },
        { k: s('f.ns'), v: row.namespace, mono: true },
        { k: s('m.mem'), v: row.memBytes != null ? bytesText(row.memBytes, lang) : null },
      ]} />
      <h3 className="trio-h3">{s('panel.entry')}</h3>
      <Facts items={[
        { k: s('col.req'), v: rateText(row.rps, lang) },
        { k: s('f.calls'), v: row.rps != null ? count(row.rps * windowSec, lang) : null },
        { k: s('col.errPct'), v: pctText(row.errPct, lang) },
        { k: s('col.avg'), v: durText(row.avgMs, lang) },
        { k: s('col.p95'), v: durText(row.p95Ms, lang) },
        { k: s(hostTo ? 'col.ratioHost' : 'col.ratio'), v: <RatioBadge r={row.ratio} /> },
      ]} />
      {row.all && <>
        <h3 className="trio-h3">{s('panel.allSpans')}</h3>
        <Facts items={[
          { k: s('f.spans'), v: rateText(row.all.rps, lang) },
          { k: s('f.errSpans'), v: pctText(row.all.errPct, lang) },
        ]} />
      </>}
      {row.cluster ? opens(nav, 'pod', row.id, s, hostTo)
        : hostTo && <div className="trio-links"><Link to={hostTo}>{s('panel.page', { kind: s('kind.host') })}</Link></div>}
    </>
  );
}
/** `hostTo` — satır pod değil host ise host sayfası (K8s dışı servis). */
export function podPanel(nav: TrioNav, row: PodRowT, windowSec: number, label: string, hostTo?: string): PanelView {
  // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
  return { kind: label, title: <span className="mono">{row.name}</span>, body: <PodPanelBody nav={nav} row={row} windowSec={windowSec} hostTo={hostTo} /> };
}

function RedPanelBody({ nav, kind, row, windowSec }: { nav: TrioNav; kind: 'endpoint' | 'service'; row: RedRowT; windowSec: number }) {
  const s = useS();
  const lang = useLang();
  return (
    <>
      <Facts items={[
        { k: s('col.req'), v: rateText(row.rps, lang) },
        { k: s('f.calls'), v: row.rps != null ? count(row.rps * windowSec, lang) : null },
        { k: s('col.errPct'), v: pctText(row.errPct, lang) },
        { k: s('col.avg'), v: durText(row.avgMs, lang) },
        { k: s('col.p95'), v: durText(row.p95Ms, lang) },
        ...(row.ratio !== undefined ? [{ k: s('col.ratio'), v: <RatioBadge r={row.ratio} /> }] : []),
      ]} />
      {opens(nav, kind, row.id, s)}
    </>
  );
}
export function redPanel(nav: TrioNav, kind: 'endpoint' | 'service', row: RedRowT, windowSec: number, label: string): PanelView {
  // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
  return { kind: label, title: <span className={kind === 'endpoint' ? 'mono' : undefined}>{row.name}</span>, body: <RedPanelBody nav={nav} kind={kind} row={row} windowSec={windowSec} /> };
}
