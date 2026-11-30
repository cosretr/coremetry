// entityTrio/tabs — üç sayfanın paylaştığı sekme gövdeleri ve yan panel
// içerikleri: Problemler, Trace (+ trace paneli), Log, Değişiklikler.
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { SearchField } from '@/components/ui';
import { Spinner } from '@/components/Spinner';
import { useLang } from '@/lib/i18n';
import { Time } from '@/lib/format/TimeLabel';
import { absTime, clock, tsCompact } from '@/lib/format/time';
import { count } from '@/lib/format/number';
import { traceHref } from '@/lib/traceHref';
import type { AnnotationItem, LogRow, Problem, TraceRow } from '@/lib/types';
import { epId, podId, type Kind } from './model';
import type { TrioNav } from './nav';
import type { Health } from './health';
import { momentWindow } from './data';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { Facts, Note, type PanelView } from './frame';
import { durText, RowLink } from './tables';
import { useS, type TrioKey } from './i18n';

// ── Problemler ──
export function ProblemsTab({ health, kind }: { health: Health; kind: Kind }) {
  const s = useS();
  const rows = health.problems;
  const cols: ColumnDef<Problem>[] = [
    { id: 'name', label: s('col.problem'), width: 360, sortValue: r => r.ruleName, naturalDir: 'asc' },
    { id: 'sev', label: s('col.sev'), width: 110, sortValue: r => r.severity },
    { id: 'svc', label: s('col.service'), width: 180, sortValue: r => r.service },
    { id: 'start', label: s('col.started'), width: 140, sortValue: r => r.startedAt },
  ];
  return (
    <>
      {health.state === 'inherited' && <Note>{s('pr.inherited', { kind: s(`kindl.${kind}` as TrioKey) })}</Note>}
      <DataTable<Problem> storageKey="trio-problems" columns={cols} rows={rows} getRowKey={r => r.id}
        sort={{ initial: { id: 'start', dir: 'desc' } }}
        state={{ kind: 'empty', message: `${s('pr.empty')} — ${s('pr.emptyBody', { kind: s(`kindl.${kind}` as TrioKey) })}` }}
        // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
        renderCell={(r, c) => c.id === 'name' ? <RowLink to={`/problems?problem=${encodeURIComponent(r.id)}`} className="trio-el">{r.ruleName}</RowLink>
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          : c.id === 'sev' ? <span className={r.severity === 'critical' ? 'badge b-err' : 'badge b-warn'}>{r.severity}</span>
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          : c.id === 'svc' ? r.service : <Time ns={r.startedAt} />} />
    </>
  );
}

// ── Trace ──
export interface TraceScope { service?: string; cluster?: string; pod?: string; route?: string; operation?: string }

function traceFilters(sc: TraceScope): string | undefined {
  const f: { k: string; op: string; v: string[] }[] = [];
  if (sc.pod) f.push({ k: 'k8s.pod.name', op: '=', v: [sc.pod] });
  if (sc.route) f.push({ k: 'http.route', op: '=', v: [sc.route] });
  if (sc.operation) f.push({ k: 'operation', op: '=', v: [sc.operation] });
  return f.length ? JSON.stringify(f) : undefined;
}

export function TracesTab({ nav, scope, from, to, podPage }: { nav: TrioNav; scope: TraceScope; from: number; to: number; podPage: boolean }) {
  const s = useS();
  const { state } = nav;
  const [env] = useUrlEnv();
  const w = useMemo(() => momentWindow(state.t, from, to), [state.t, from, to]);
  const base = useMemo(() => ({
    from: Math.round(w.from), to: Math.round(w.to), limit: 50, count: 'skip' as const, ...(env ? { env } : {}),
    ...(scope.service ? { service: scope.service } : {}), ...(scope.cluster ? { cluster: scope.cluster } : {}),
    ...(traceFilters(scope) ? { filters: traceFilters(scope) } : {}),
  }), [w, scope, env]);
  const errQ = useQuery({ queryKey: ['trio-traces', base, true], queryFn: ({ signal }) => api.traces({ ...base, hasError: true }, signal), enabled: state.f !== 'all', staleTime: 30_000, retry: 1 });
  const mode: 'err' | 'all' = state.f === 'all' || (state.f === '' && errQ.data && errQ.data.traces.length === 0) ? 'all' : 'err';
  const allQ = useQuery({ queryKey: ['trio-traces', base, false], queryFn: ({ signal }) => api.traces(base, signal), enabled: mode === 'all', staleTime: 30_000, retry: 1 });
  const q = mode === 'err' ? errQ : allQ;
  const rows: TraceRow[] = q.data?.traces ?? [];
  const cols: ColumnDef<TraceRow>[] = [
    // v0.10.2512 (operatör: "traces tabında gün tarih de yok") — saat tek başına hangi gün olduğunu söylemiyordu: gün.ay + saat.
    { id: 'time', label: s('col.time'), width: 150, sortValue: r => r.startTime },
    { id: 'id', label: s('col.trace'), width: 150, mono: true },
    { id: 'svc', label: s('col.service'), width: 160, sortValue: r => r.serviceName },
    { id: 'op', label: s('col.op'), width: 280, mono: true, truncate: 'middle', sortValue: r => r.rootName },
    { id: 'dur', label: s('col.dur'), width: 100, numeric: true, sortValue: r => r.durationMs },
    { id: 'spans', label: s('col.spans'), width: 70, numeric: true, sortValue: r => r.spanCount },
    { id: 'st', label: s('col.status'), width: 100, sortValue: r => (r.hasError ? 1 : 0) },
  ];
  const lang = useLang();
  return (
    <>
      <div className="trio-toolbar">
        <SegmentedControl<'err' | 'all'> aria-label={s('tr.filter')} size="sm" value={mode}
          options={[{ value: 'err', label: s('tr.errors') }, { value: 'all', label: s('tr.all') }]}
          onChange={v => nav.go(nav.href({ f: v, panel: '' }), true)} />
        {state.t != null && <span className="badge b-info">{s('lg.moment', { t: clock(state.t * 1000) })}</span>}
      </div>
      <DataTable<TraceRow> storageKey="trio-traces" columns={cols} rows={rows} getRowKey={r => r.traceId}
        sort={{ initial: { id: 'time', dir: 'desc' } }}
        state={q.isPending ? { kind: 'loading' } : q.isError ? { kind: 'error', message: String(q.error) }
          : { kind: 'empty', message: `${s(podPage ? 'tr.emptyPod' : 'tr.empty')} — ${s('tr.emptyBody')}` }}
        openRow={{ isOpen: r => state.panel === `trace:${r.traceId}`, onActivate: r => nav.go(nav.href({ panel: `trace:${r.traceId}` }), true) }}
        renderCell={(r, c) => {
          switch (c.id) {
            case 'time': return <time title={absTime(r.startTime)}>{tsCompact(r.startTime)}</time>;
            case 'id': return <RowLink to={nav.href({ panel: `trace:${r.traceId}` })} replace className="mono" title={r.traceId}>{r.traceId.slice(0, 12)}…</RowLink>;
            case 'svc': return r.serviceName;
            case 'op': return r.rootName;
            case 'dur': return <span className={r.hasError ? 'cell-err' : undefined}>{durText(r.durationMs, lang)}</span>;
            case 'spans': return count(r.spanCount, lang);
            default: return r.hasError ? <span className="badge b-err">{s('tr.err')}</span> : s('tr.ok');
          }
        }} />
      <div className="trio-foot">{s('tr.count', { n: rows.length })}</div>
    </>
  );
}

/** Trace yan paneli: özet + ilk 14 span'lık şelale + geçişler. */
export function tracePanel(nav: TrioNav, id: string, label: string, podName?: string): PanelView {
  // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
  return { kind: label, title: <span className="mono">{id}</span>, body: <TracePanelBody nav={nav} id={id} podName={podName} />, pageHref: traceHref(id) };
}
function TracePanelBody({ nav, id, podName }: { nav: TrioNav; id: string; podName?: string }) {
  const s = useS();
  const lang = useLang();
  const q = useQuery({ queryKey: ['trio-trace', id], queryFn: ({ signal }) => api.trace(id, signal), enabled: !!id, staleTime: 60_000, retry: 1 });
  const spans = q.data?.spans ?? [];
  // Odak span: bu pod'un ilk span'i (pod sayfası / pod çipi), yoksa kök.
  const mine = podName ? spans.filter(x => x.resourceAttributes?.['k8s.pod.name'] === podName).sort((a, b) => a.startTime - b.startTime) : [];
  const root = mine[0] ?? spans.find(x => !x.parentSpanId) ?? spans[0];
  const t0 = spans.length ? Math.min(...spans.map(x => x.startTime)) : 0;
  const t1 = spans.length ? Math.max(...spans.map(x => x.endTime)) : 0;
  const total = Math.max(1, t1 - t0);
  const shown = [...spans].sort((a, b) => a.startTime - b.startTime).slice(0, 14);
  const pod = root?.resourceAttributes?.['k8s.pod.name'] ?? '';
  const cluster = root?.resourceAttributes?.['k8s.cluster.name'] ?? '';
  const ns = root?.resourceAttributes?.['k8s.namespace.name'] ?? '';
  const route = root?.httpRoute ?? root?.attributes?.['http.route'] ?? '';
  const method = root?.httpMethod ?? root?.attributes?.['http.request.method'] ?? '';
  // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
  const body = q.isPending ? <Spinner /> : !root ? <Note>{s('e.nodata')}</Note> : (
    <>
      <Facts items={[
        { k: s('f.service'), v: root.serviceName },
        { k: s('f.op'), v: root.name, mono: true },
        { k: s('col.pod'), v: pod || null, mono: true },
        { k: s('f.start'), v: <time title={absTime(t0)}>{tsCompact(t0)}</time> },
        { k: s('col.dur'), v: durText(total / 1e6, lang) },
        { k: s('col.spans'), v: count(spans.length, lang) },
        // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
        { k: s('col.status'), v: spans.some(x => x.statusCode === 'error') ? <span className="badge b-err">{s('tr.err')}</span> : s('tr.ok') },
      ]} />
      <h3 className="trio-h3">{s('tr.selected')} <span className="trio-faint">{s('tr.spansOf', { n: shown.length, total: spans.length })}</span></h3>
      <div className="trio-wf" role="img" aria-label={s('tr.selected')}>
        {shown.map(x => {
          const me = !!podName && x.resourceAttributes?.['k8s.pod.name'] === podName;
          return (
            <div key={x.spanId} className={me ? 'trio-wf__r trio-wf__r--me' : 'trio-wf__r'}>
              <span className="trio-wf__n" title={`${x.serviceName} · ${x.name}`}>{x.serviceName}{me && <span className="trio-wf__me"> {s('tr.thisPod')}</span>}</span>
              <span className="trio-wf__t"><i className={x.statusCode === 'error' ? 'trio-wf__b trio-wf__b--e' : 'trio-wf__b'}
                style={{ left: `${((x.startTime - t0) / total) * 100}%`, width: `${Math.max(0.5, ((x.endTime - x.startTime) / total) * 100)}%` }} /></span>
              <span className="trio-wf__d">{durText(x.durationMs, lang)}</span>
            </div>
          );
        })}
      </div>
      <h3 className="trio-h3">{s('panel.openIn')}</h3>
      <div className="trio-links">
        {route && <Link to={nav.hopHref('endpoint', epId({ service: root.serviceName, method, path: route }))}>{s('panel.page', { kind: s('kind.endpoint') })}</Link>}
        {pod && cluster && <Link to={nav.hopHref('pod', podId({ cluster, namespace: ns, pod }))}>{s('panel.page', { kind: s('kind.pod') })}</Link>}
        <Link to={nav.href({ tab: 'log', t: Math.round(t0 / 1e9), panel: '' })}>{s('mt.toLog')}</Link>
        <Link to={traceHref(id)}>{s('tr.openFull')}</Link>
      </div>
    </>
  );
  return body;
}

// ── Log ──
export interface LogScope { entity?: string; service?: string; note?: string; podPage?: boolean }
const LV_SEV: Record<string, number> = { error: 17, warn: 13 };

export function LogsTab({ nav, scope, from, to }: { nav: TrioNav; scope: LogScope; from: number; to: number }) {
  const s = useS();
  const { state } = nav;
  const [text, setText] = useState('');
  const [env] = useUrlEnv();
  const w = useMemo(() => momentWindow(state.t, from, to), [state.t, from, to]);
  const params = useMemo(() => ({
    from: Math.round(w.from), to: Math.round(w.to), limit: 100, ...(env ? { env } : {}),
    ...(scope.entity ? { entity: scope.entity } : scope.service ? { service: scope.service } : {}),
    ...(state.lv ? { severity: LV_SEV[state.lv] } : {}),
  }), [w, scope.entity, scope.service, state.lv, env]);
  const q = useQuery({ queryKey: ['trio-logs', params], queryFn: ({ signal }) => api.logs(params, signal), enabled: !!(scope.entity || scope.service), staleTime: 30_000, retry: 1 });
  const all: LogRow[] = useMemo(() => q.data?.logs ?? [], [q.data]);
  const containers = useMemo(() => [...new Set(all.map(l => l.resourceAttributes?.['k8s.container.name'] ?? '').filter(Boolean))].sort(), [all]);
  const tl = text.trim().toLocaleLowerCase();
  const rows = all.filter(l => (!state.c || l.resourceAttributes?.['k8s.container.name'] === state.c) && (!tl || l.body.toLocaleLowerCase().includes(tl)));
  const hl = useMemo(() => {
    if (state.t == null || !rows.length) return '';
    const c = state.t * 1e9;
    const near = rows.reduce((a, l) => (Math.abs(l.timestamp - c) < Math.abs(a.timestamp - c) ? l : a));
    return Math.abs(near.timestamp - c) <= 60e9 ? String(near.id) : '';
  }, [rows, state.t]);
  const cols: ColumnDef<LogRow>[] = [
    { id: 'time', label: s('col.time'), width: 150, sortValue: r => r.timestamp }, // v0.10.2512 — gün.ay + saat
    { id: 'lv', label: s('col.level'), width: 80, sortValue: r => r.severity },
    { id: 'ctr', label: s('col.container'), width: 140, mono: true },
    { id: 'msg', label: s('col.msg'), width: 520, truncate: 'wrap' },
    { id: 'tr', label: s('col.trace'), width: 130, mono: true },
  ];
  return (
    <>
      {scope.note && <Note>{scope.note}</Note>}
      <div className="trio-toolbar">
        {containers.length > 0 && (
          <SegmentedControl<string> aria-label={s('lg.container')} size="sm" value={state.c}
            options={[{ value: '', label: s('lg.all') }, ...containers.map(c => ({ value: c, label: c }))]}
            onChange={v => nav.go(nav.href({ c: v, panel: '' }), true)} />
        )}
        <SegmentedControl<'' | 'error' | 'warn'> aria-label={s('lg.level')} size="sm" value={state.lv}
          options={[{ value: '', label: s('lg.all') }, { value: 'error', label: 'ERROR' }, { value: 'warn', label: s('lg.warn') }]}
          onChange={v => nav.go(nav.href({ lv: v, panel: '' }), true)} />
        <SearchField value={text} onChange={setText} width={240} placeholder={s('lg.search')} aria-label={s('lg.search')} />
        {state.t != null && <><span className="badge b-info">{s('lg.moment', { t: clock(state.t * 1000) })}</span><Link to={nav.href({ t: null, panel: '' })} replace>{s('lg.clear')}</Link></>}
      </div>
      <DataTable<LogRow> storageKey="trio-logs" columns={cols} rows={rows} getRowKey={r => String(r.id)}
        sort={{ initial: { id: 'time', dir: 'desc' } }}
        state={q.isPending ? { kind: 'loading' } : q.isError ? { kind: 'error', message: String(q.error) }
          : { kind: 'empty', message: scope.podPage ? `${s('lg.emptyPod')} — ${s('lg.emptyPodBody')}` : `${s('lg.empty')} — ${s('lg.emptyBody')}` }}
        openRow={{ isOpen: r => String(r.id) === hl || state.panel === `log:${r.id}`, onActivate: r => nav.go(nav.href({ panel: `log:${r.id}` }), true) }}
        renderCell={(r, c) => {
          switch (c.id) {
            case 'time': return <time title={absTime(r.timestamp)}>{String(r.id) === hl && <span className="sr-only">{s('lg.selected')}</span>}{tsCompact(r.timestamp)}</time>;
            case 'lv': return <span className={`trio-lv trio-lv--${(r.severityText || '').toLowerCase()}`}>{r.severityText || '—'}</span>;
            case 'ctr': return r.resourceAttributes?.['k8s.container.name'] ?? '—';
            case 'msg': return r.body;
            default: return r.traceId ? <RowLink to={nav.href({ panel: `trace:${r.traceId}` })} replace className="mono" title={r.traceId}>{r.traceId.slice(0, 12)}…</RowLink> : '—';
          }
        }} />
      {rows.length > 0 && <div className="trio-foot">{s('lg.count', { n: rows.length })}</div>}
    </>
  );
}

/** Log satırı paneli (Log sekmesinin önbellekteki satırlarından). */
export function logPanel(nav: TrioNav, id: string, label: string): PanelView {
  return { kind: label, title: label, body: <LogPanelBody nav={nav} id={id} /> };
}
function LogPanelBody({ nav, id }: { nav: TrioNav; id: string }) {
  const s = useS();
  const qc = useQueryClient();
  const l = qc.getQueriesData<{ logs?: LogRow[] }>({ queryKey: ['trio-logs'] })
    .flatMap(([, d]) => d?.logs ?? []).find(x => String(x.id) === id);
  if (!l) return <Note>{s('e.nodata')}</Note>;
  return (
      <>
        <h3 className="trio-h3">{l.severityText} · <time title={absTime(l.timestamp)}>{clock(l.timestamp / 1e6)}</time></h3>
        <pre className="trio-msg">{l.body}</pre>
        <Facts items={[
          { k: s('col.time'), v: absTime(l.timestamp) },
          { k: s('col.level'), v: l.severityText },
          { k: s('col.container'), v: l.resourceAttributes?.['k8s.container.name'] ?? null, mono: true },
          { k: s('col.pod'), v: l.resourceAttributes?.['k8s.pod.name'] ?? null, mono: true },
          { k: s('col.trace'), v: l.traceId ? <Link to={nav.href({ panel: `trace:${l.traceId}` })} replace className="mono">{l.traceId}</Link> : null },
        ]} />
        <div className="trio-links"><Link to={nav.href({ t: Math.round(l.timestamp / 1e9), tab: 'metrik', panel: '' })}>{s('lg.metrics')}</Link></div>
      </>
  );
}

// ── Değişiklikler ──
export function useAnnotations(services: string[], from: number, to: number) {
  const qs = useQueries({
    queries: services.map(sv => ({
      queryKey: ['trio-ann', sv, Math.floor(from / 60e9), Math.floor(to / 60e9)],
      queryFn: () => api.annotations(sv, Math.round(from), Math.round(to)),
      staleTime: 60_000, retry: 1, enabled: !!sv,
    })),
  });
  const items: AnnotationItem[] = qs.flatMap(q => q.data?.items ?? []);
  return { items, pending: qs.some(q => q.isPending) };
}

export function ChangesTab({ items, pending }: { items: AnnotationItem[]; pending: boolean }) {
  const s = useS();
  const cols: ColumnDef<AnnotationItem>[] = [
    { id: 'time', label: s('col.time'), width: 140, sortValue: r => r.ts },
    { id: 'title', label: s('col.change'), width: 420, truncate: 'wrap', sortValue: r => r.title },
    { id: 'svc', label: s('col.service'), width: 180, sortValue: r => r.service ?? '' },
    { id: 'kind', label: s('col.kind'), width: 120, sortValue: r => r.kind },
  ];
  return (
    <DataTable<AnnotationItem> storageKey="trio-changes" columns={cols} rows={items} getRowKey={(r, i) => `${r.ts}-${i}`}
      sort={{ initial: { id: 'time', dir: 'desc' } }}
      state={pending ? { kind: 'loading' } : { kind: 'empty', message: `${s('ch.empty')} — ${s('ch.emptyBody')}` }}
      // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
      renderCell={(r, c) => c.id === 'time' ? <Time ns={r.ts} /> : c.id === 'title' ? r.title : c.id === 'svc' ? (r.service ?? '—') : r.kind} />
  );
}

/** Rollout / deploy işaretleri (RED şeridi + Metrik panelleri). */
export function rolloutRegions(items: AnnotationItem[], label: string) {
  return items.filter(a => a.kind === 'deploy' || a.kind === 'rollout')
    .map(a => ({ fromSec: a.ts / 1e9, toSec: a.ts / 1e9 + 1, color: 'var(--text2)', label }));
}

