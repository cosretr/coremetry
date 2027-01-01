// entityTrio/tabs — üç sayfanın paylaştığı sekme gövdeleri ve yan panel
// içerikleri: Problemler, Trace, Log, Değişiklikler (trace tıkı doğrudan /trace).
import { annotationsFailed } from '@/lib/annotationsFailed';
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { useQueries, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { SearchField } from '@/components/ui';
import { t, useLang, type Lang, stateText } from '@/lib/i18n';
import { Time } from '@/lib/format/TimeLabel';
import { absTime, clock, tsCompact } from '@/lib/format/time';
import { count } from '@/lib/format/number';
import { traceHref } from '@/lib/traceHref';
import type { AnnotationItem, LogRow, Problem, TraceRow } from '@/lib/types';
import type { Kind } from './model';
import type { TrioNav } from './nav';
import type { Health } from './health';
import { momentWindow } from './data';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { Card, Facts, Note, type PanelView } from './frame';
import { durText, RowLink } from './tables';
import { useS, type TrioKey } from './i18n';
import { QueryErrorInline } from '@/components/QueryError';

// ── Problemler ──
export function ProblemsTab({ health, kind }: { health: Health; kind: Kind }) {
  const s = useS();
  const rows = health.problems;
  // Üstlenilmiş Problem açık kalır; satır kimin ilgilendiğini söyler.
  const onIt = (r: Problem) => r.status !== 'acknowledged' ? '' : r.assignee ? s('pr.onIt', { who: r.assignee.split('@')[0] }) : s('pr.someoneOnIt');
  const cols: ColumnDef<Problem>[] = [
    { id: 'name', label: s('col.problem'), width: 360, sortValue: r => r.ruleName, naturalDir: 'asc' },
    { id: 'sev', label: s('col.sev'), width: 110, keepWidth: true, sortValue: r => r.severity },
    { id: 'svc', label: s('col.service'), width: 180, sortValue: r => r.service },
    { id: 'start', label: s('col.started'), width: 140, keepWidth: true, sortValue: r => r.startedAt },
  ];
  return (
    <Card title={s('tab.problem')} count={health.state === 'unknown' ? null : rows.length}>
      {health.state === 'inherited' && <Note>{s('pr.inherited', { kind: s(`kindl.${kind}` as TrioKey) })}</Note>}
      <DataTable<Problem> storageKey="trio-problems" columns={cols} rows={rows} getRowKey={r => r.id}
        sort={{ initial: { id: 'start', dir: 'desc' } }}
        // Okunamayan ya da henüz bilinmeyen liste "açık problem yok" diye çizilmez.
        state={health.state === 'unknown' ? { kind: 'empty', message: s('hd.unknown') } : { kind: 'empty', message: `${s('pr.empty')} — ${s('pr.emptyBody', { kind: s(`kindl.${kind}` as TrioKey) })}` }}
        // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
        renderCell={(r, c) => c.id === 'name' ? <><RowLink to={`/problems?problem=${encodeURIComponent(r.id)}`} className="trio-el">{r.ruleName}</RowLink>{onIt(r) && <span className="cell-faint"> · {onIt(r)}</span>}</>
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          : c.id === 'sev' ? <span className={r.severity === 'critical' ? 'badge b-err' : 'badge b-warn'}>{stateText(r.severity)}</span>
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          : c.id === 'svc' ? r.service : <Time ns={r.startedAt} />} />
    </Card>
  );
}

// ── Trace ──
export interface TraceScope { service?: string; cluster?: string; pod?: string; route?: string; /** HTTP fiili — adres bir method'a daralmışsa. */ method?: string; operation?: string }

function traceFilters(sc: TraceScope): string | undefined {
  const f: { k: string; op: string; v: string[] }[] = [];
  if (sc.pod) f.push({ k: 'k8s.pod.name', op: '=', v: [sc.pod] });
  if (sc.route) f.push({ k: 'http.route', op: '=', v: [sc.route] });
  if (sc.route && sc.method) f.push({ k: 'http.method', op: '=', v: [sc.method] });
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
    { id: 'time', label: s('col.time'), width: 150, keepWidth: true, sortValue: r => r.startTime },
    { id: 'id', label: s('col.trace'), width: 150, mono: true },
    { id: 'svc', label: s('col.service'), width: 160, sortValue: r => r.serviceName },
    { id: 'op', label: s('col.op'), width: 280, mono: true, truncate: 'middle', sortValue: r => r.rootName },
    { id: 'dur', label: s('col.dur'), width: 100, numeric: true, sortValue: r => r.durationMs },
    { id: 'spans', label: s('col.spans'), width: 70, numeric: true, sortValue: r => r.spanCount },
    { id: 'st', label: s('col.status'), width: 100, keepWidth: true, sortValue: r => (r.hasError ? 1 : 0) },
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
        state={q.isPending ? { kind: 'loading' } : q.isError ? { kind: 'error', error: q.error, onRetry: () => { void q.refetch(); } }
          : { kind: 'empty', message: `${s(podPage ? 'tr.emptyPod' : 'tr.empty')} — ${s('tr.emptyBody')}` }}
        // v0.10.2529 (operatör: "trace başında drawer açılmasın, gitsin o trace doğrudan") —
        // satır = gerçek /trace bağlantısı (tablo standardı T7); orta tık / ⌘-tık yeni sekme.
        getRowHref={r => traceHref(r.traceId, { pod: scope.pod })} // v0.10.2530 — ?pod=: trace sayfası bu pod'un span'lerini vurgular
        renderCell={(r, c) => {
          switch (c.id) {
            case 'time': return <time title={absTime(r.startTime)}>{tsCompact(r.startTime)}</time>;
            case 'id': return <span title={r.traceId}>{r.traceId.slice(0, 12)}…</span>;
            case 'svc': return r.serviceName;
            case 'op': return r.rootName;
            case 'dur': return <span className={r.hasError ? 'cell-err' : undefined}>{durText(r.durationMs, lang)}</span>;
            case 'spans': return count(r.spanCount, lang);
            default: return r.hasError ? <span className="badge b-err">{s('tr.err')}</span> : s('tr.ok');
          }
        }} />
      {q.data && <div className="trio-foot">{s('tr.count', { n: rows.length })}</div>}
    </>
  );
}

// ── Log ──
export interface LogScope { entity?: string; service?: string; note?: string; podPage?: boolean; /** v0.10.2530 — pod kapsamı: trace bağlantısı ?pod= taşır */ pod?: string }
const LV_SEV: Record<string, number> = { error: 17, warn: 13 };

export function LogsTab({ nav, scope, from, to }: { nav: TrioNav; scope: LogScope; from: number; to: number }) {
  const s = useS();
  const lang = useLang();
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
    { id: 'time', label: s('col.time'), width: 150, keepWidth: true, sortValue: r => r.timestamp }, // v0.10.2512 — gün.ay + saat
    { id: 'lv', label: s('col.level'), width: 80, keepWidth: true, sortValue: r => r.severity },
    { id: 'ctr', label: s('col.container'), width: 140, mono: true },
    { id: 'msg', label: s('col.msg'), width: 520, truncate: 'wrap' },
    { id: 'tr', label: s('col.trace'), width: 130, keepWidth: true, mono: true },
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
        state={q.isPending ? { kind: 'loading' } : q.isError ? { kind: 'error', error: q.error, onRetry: () => { void q.refetch(); } }
          // Sunucu yavaş log deposunda 200 + boş liste döner: "log yok" değil.
          : q.data?.degraded ? { kind: 'error', message: t('podpage.logs.degraded', lang), onRetry: () => { void q.refetch(); } }
          : { kind: 'empty', message: scope.podPage ? `${s('lg.emptyPod')} — ${s('lg.emptyPodBody')}` : `${s('lg.empty')} — ${s('lg.emptyBody')}` }}
        openRow={{ isOpen: r => String(r.id) === hl || state.panel === `log:${r.id}`, onActivate: r => nav.go(nav.href({ panel: `log:${r.id}` }), true) }}
        renderCell={(r, c) => {
          switch (c.id) {
            case 'time': return <time title={absTime(r.timestamp)}>{String(r.id) === hl && <span className="sr-only">{s('lg.selected')}</span>}{tsCompact(r.timestamp)}</time>;
            case 'lv': return <span className={`trio-lv trio-lv--${(r.severityText || '').toLowerCase()}`}>{r.severityText || '—'}</span>;
            case 'ctr': return r.resourceAttributes?.['k8s.container.name'] ?? '—';
            case 'msg': return r.body;
            default: return r.traceId ? <RowLink to={traceHref(r.traceId, { pod: scope.pod })} className="mono" title={r.traceId}>{r.traceId.slice(0, 12)}…</RowLink> : '—';
          }
        }} />
      {rows.length > 0 && <div className="trio-foot">{s('lg.count', { n: rows.length })}</div>}
    </>
  );
}

/** Log satırı paneli (Log sekmesinin önbellekteki satırlarından). */
export function logPanel(nav: TrioNav, id: string, label: string, pod?: string): PanelView {
  return { kind: label, title: label, body: <LogPanelBody nav={nav} id={id} pod={pod} /> };
}
function LogPanelBody({ nav, id, pod }: { nav: TrioNav; id: string; pod?: string }) {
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
          { k: s('col.trace'), v: l.traceId ? <Link to={traceHref(l.traceId, { pod })} className="mono">{l.traceId}</Link> : null },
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
      queryFn: ({ client, queryKey }: { client: QueryClient; queryKey: readonly unknown[] }) =>
        api.annotations(sv, Math.round(from), Math.round(to), ...(annotationsFailed(client.getQueryData(queryKey)) ? [true] : [])),
      staleTime: 60_000, retry: 1, enabled: !!sv,
    })),
  });
  const unread = (q: (typeof qs)[number]) => q.isError || annotationsFailed(q.data);
  const items: AnnotationItem[] = qs.flatMap(q => q.data?.items ?? []);
  return { items, pending: qs.some(q => q.isPending), error: qs.some(unread), refetch: () => qs.forEach(q => { if (unread(q)) void q.refetch(); }) };
}

// Sunucu başlığı "çözüldü · <kural>" (annotation_routes.go); tür kimliği alert_resolved.
export const changeTitle = (r: AnnotationItem, lang: Lang): string =>
  lang !== 'tr' && r.kind === 'alert_resolved' ? r.title.replace(/^çözüldü · /, 'resolved · ') : r.title;

export function ChangesTab({ items, pending, error, refetch }: { items: AnnotationItem[]; pending: boolean; error?: boolean; refetch?: () => void }) {
  const lang = useLang();
  const s = useS();
  const cols: ColumnDef<AnnotationItem>[] = [
    { id: 'time', label: s('col.time'), width: 140, keepWidth: true, sortValue: r => r.ts },
    { id: 'title', label: s('col.change'), width: 420, truncate: 'wrap', sortValue: r => r.title },
    { id: 'svc', label: s('col.service'), width: 180, sortValue: r => r.service ?? '' },
    { id: 'kind', label: s('col.kind'), width: 120, keepWidth: true, sortValue: r => r.kind },
  ];
  return (
    <DataTable<AnnotationItem> storageKey="trio-changes" columns={cols} rows={items} getRowKey={(r, i) => `${r.ts}-${i}`}
      sort={{ initial: { id: 'time', dir: 'desc' } }}
      state={pending ? { kind: 'loading' } : error ? { kind: 'error', onRetry: refetch } : { kind: 'empty', message: `${s('ch.empty')} — ${s('ch.emptyBody')}` }}
      // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
      renderCell={(r, c) => c.id === 'time' ? <Time ns={r.ts} /> : c.id === 'title' ? changeTitle(r, lang) : c.id === 'svc' ? (r.service ?? '—') : r.kind} />
  );
}

/**
 * Rollout / deploy işaretleri (RED şeridi + Metrik panelleri). v0.10.2721 (H14):
 * bir sürüm bir işaret, etiketinde sürüm adı. Aynı sürüm deploy ve rollout
 * satırı olarak (cluster başına da) gelir; ilki kalır. Eski sürüme dönüş yeni
 * işarettir. Sürümü olmayan satır (yeniden başlatma) `label` ile çizilir.
 */
export function rolloutRegions(items: AnnotationItem[], label: string) {
  const last = new Map<string, string>(); // servis başına: pod sayfası birden çok servisin satırlarını verir
  return items.filter(a => a.kind === 'deploy' || a.kind === 'rollout').sort((a, b) => a.ts - b.ts)
    .filter(a => { if (!a.version) return true; const svc = a.service ?? ''; const same = a.version === last.get(svc); last.set(svc, a.version); return !same; })
    .map(a => ({ fromSec: a.ts / 1e9, toSec: a.ts / 1e9 + 1, color: 'var(--text2)', label: a.version ? `▼ ${a.version}` : label }));
}
