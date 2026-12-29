import { lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { FilterBar } from '@/components/coremetry/FilterBar';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { CheckboxField } from '@/components/coremetry/Field';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { Empty } from '@/components/Spinner';
import { useCoverageSummary, useCoverageWorkloads } from '@/lib/queries';
import { entityHref } from '@/lib/entityHref';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { tsCompact, tsLong } from '@/lib/format/time';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { urlSpec, useUrlParams, z, zInt, zParam } from '@/lib/urlSchema';
import type { Status } from '@/lib/statusTone';
import type { CoverageGroup, CoverageGroupBy, CoverageSignal, CoverageSource, CoverageStatus, CoverageWorkload } from '@/lib/types';
import { INSTRUMENT_LANGS, type InstrumentLang } from '@/components/coremetry/coverage/instrumentGuide';
import { canInstrument, clusterNames, coveredRatio, groupFilter, groupLabel, signalGlyph } from './coverageModel';

// CoveragePanel — kapsama haritası dilim 1 (docs/specs/coverage-map-spec.md,
// operatör onayı 2026-12-16): Clusters → "Kapsama". KSM'nin gördüğü iş
// yükleri Yok / Kısmi / Tam / Bilinmiyor; üstte sayı kutuları + kaynak
// satırı, solda kırılım (istemci sıralı DataTable), sağda iş yükü listesi
// (SUNUCU sayfalı → resize-only). Bütün seçimler URL'de (lib/urlSchema):
// cvBy kırılım, cvGroup tıklanan grup, cvStatus durum, cvSys sistem ns,
// cvPage sayfa; arama sayfanın ?q='su (detayda sayfanın FilterBar'ı yazar,
// filo görünümünde panelin kendi FilterBar'ı). Satır → /entity?id=wl:…
// (ayrı sayfa, çekmece yok). Yoklama yok: global refresh saatine bağlı;
// staleTime = sunucu TTL'i. İz göndermeyen satırda "Nasıl izlenir" (?cvHow=
// iş yükü id'si, ?cvLang= dil) kurulum panelini açar. pages/clusters Tailwind kaynağı DEĞİL →
// yerleşim globals.css Clusters bölümündeki `.cl-cov*` sınıflarıyla.

const InstrumentSheet = lazy(() => import('@/components/coremetry/coverage/InstrumentSheet').then(m => ({ default: m.InstrumentSheet })));

const PAGE_SIZE = 50;
const DEBOUNCE_MS = 300;
const STATUSES: CoverageStatus[] = ['none', 'partial', 'full', 'unknown'];
// Renk yalnız sapmada (tablo standardı T9, Clusters K5): Tam nötr metin.
const STATUS_TONE: Partial<Record<CoverageStatus, Status>> = { none: 'critical', partial: 'warn', unknown: 'unknown' };

function zPick<const T extends string>(values: readonly T[]) {
  return z.pipe(z.string(), z.transform(s => s as T)).check(z.refine(s => (values as readonly string[]).includes(s)));
}

interface UrlVals {
  cvBy: CoverageGroupBy; cvGroup: string; cvStatus: '' | CoverageStatus; cvSys: number; cvPage: number; q: string;
  cvHow: string; cvLang: '' | InstrumentLang;
}

const URL_SPEC = urlSpec<UrlVals>({
  cvBy: zParam(zPick<CoverageGroupBy>(['cluster', 'namespace', 'team']), 'cluster'),
  cvGroup: zParam(z.string().check(z.maxLength(512)), ''),
  cvStatus: zParam(zPick<'' | CoverageStatus>(['', ...STATUSES]), ''),
  cvSys: zParam(zInt({ min: 0, max: 1 }), 0),
  cvPage: zParam(zInt({ min: 0, max: 1000 }), 0),
  q: zParam(z.string().check(z.maxLength(128)), ''),
  cvHow: zParam(z.string().check(z.maxLength(1024)), ''),
  cvLang: zParam(zPick<'' | InstrumentLang>(['', ...INSTRUMENT_LANGS]), ''),
});

function statusLabel(s: CoverageStatus, lang: Lang) { return t(`coverage.status.${s}`, lang); }

function groupCols(lang: Lang): ColumnDef<CoverageGroup>[] {
  return [
    { id: 'group', label: t('coverage.col.group', lang), flex: true, minWidth: 140, priority: 1, sortValue: g => g.key, naturalDir: 'asc' },
    { id: 'total', label: t('coverage.col.total', lang), width: 72, minWidth: 56, numeric: true, priority: 2, sortValue: g => g.total },
    { id: 'none', label: t('coverage.status.none', lang), width: 64, minWidth: 52, numeric: true, priority: 1, sortValue: g => g.none, tone: g => (g.none > 0 ? 'err' : undefined) },
    { id: 'partial', label: t('coverage.status.partial', lang), width: 64, minWidth: 52, numeric: true, priority: 2, sortValue: g => g.partial },
    { id: 'full', label: t('coverage.status.full', lang), width: 64, minWidth: 52, numeric: true, priority: 2, sortValue: g => g.full },
    { id: 'pct', label: t('coverage.col.pct', lang), width: 64, minWidth: 52, numeric: true, priority: 2, sortValue: g => coveredRatio(g) ?? -1 },
  ];
}

function workloadCols(lang: Lang, singleCluster: boolean): ColumnDef<CoverageWorkload>[] {
  const cols: ColumnDef<CoverageWorkload>[] = [
    { id: 'status', label: t('coverage.col.status', lang), width: 104, minWidth: 92, priority: 1 },
    { id: 'name', label: t('coverage.col.name', lang), flex: true, minWidth: 160, priority: 1, ownLink: true },
    { id: 'namespace', label: t('coverage.col.namespace', lang), width: 150, minWidth: 100, priority: 2 },
    { id: 'kind', label: t('coverage.col.kind', lang), width: 110, minWidth: 84, priority: 3 },
    { id: 'pods', label: t('coverage.col.pods', lang), width: 60, minWidth: 48, numeric: true, priority: 2 },
    { id: 'trace', label: t('coverage.col.trace', lang), width: 60, minWidth: 48, priority: 1 },
    { id: 'metric', label: t('coverage.col.metric', lang), width: 64, minWidth: 48, priority: 1 },
    { id: 'log', label: t('coverage.col.log', lang), width: 52, minWidth: 44, priority: 3 },
    { id: 'service', label: t('coverage.col.service', lang), width: 160, minWidth: 100, priority: 2 },
    { id: 'team', label: t('coverage.col.team', lang), width: 120, minWidth: 84, priority: 3 },
    { id: 'lastTrace', label: t('coverage.col.lastTrace', lang), width: 120, minWidth: 96, priority: 3, tone: () => 'muted' },
    { id: 'actions', label: t('coverage.how.col', lang), kind: 'actions', width: 112, minWidth: 104 },
  ];
  // Filo görünümünde cluster sütunu: namespace'in önünde.
  if (!singleCluster) cols.splice(2, 0, { id: 'cluster', label: t('coverage.by.cluster', lang), width: 130, minWidth: 90, priority: 2 });
  return cols;
}

function signalCell(s: CoverageSignal, lang: Lang): ReactNode {
  const g = signalGlyph(s);
  if (g === 'stale') return <span className="cell-warn">{t('coverage.sig.stale', lang)}</span>;
  return <span className={g === '✓' ? undefined : 'cell-faint'}>{g}</span>;
}

function sourceLine(s: CoverageSource, lang: Lang): string {
  const d = percent(s.derivedRatio, lang, { from: 'ratio' });
  switch (s.state) {
    case 'no-data': return tf('coverage.src.noData', lang, { cluster: s.cluster });
    case 'no-ksm': return tf('coverage.src.noKsm', lang, { cluster: s.cluster });
    case 'span-only': return tf('coverage.src.spanOnly', lang, { cluster: s.cluster });
  }
  if (!s.ksm) return tf('coverage.src.okLegacy', lang, { cluster: s.cluster, d });
  return tf('coverage.src.ok', lang, {
    cluster: s.cluster, pi: count(s.ksm.pi, lang), po: count(s.ksm.po, lang), rs: count(s.ksm.rs, lang), d,
  });
}

interface Props {
  /** Detay sayfasının Remote Cluster adı; boş = tüm filo. */
  cluster?: string;
  /** Detay sayfasının ?namespace= süzgeci (FilterBar çipi). */
  namespace?: string;
  /** Filo görünümü: panel kendi arama çubuğunu çizer. */
  ownSearch?: boolean;
}

export function CoveragePanel({ cluster = '', namespace = '', ownSearch = false }: Props) {
  const lang = useLang();
  const [u, setU] = useUrlParams(URL_SPEC);
  const single = cluster !== '';
  const sys = u.cvSys === 1 ? '1' as const : undefined;

  // Filo görünümünün kendi araması (detayda sayfanın FilterBar'ı ?q= yazar).
  const [qDraft, setQDraft] = useState(u.q);
  useEffect(() => {
    if (!ownSearch) return;
    const id = window.setTimeout(() => { if (qDraft.trim() !== u.q) setU({ q: qDraft.trim(), cvPage: 0 }); }, DEBOUNCE_MS);
    return () => window.clearTimeout(id);
  }, [ownSearch, qDraft, u.q, setU]);
  useEffect(() => { setQDraft(prev => (prev.trim() === u.q ? prev : u.q)); }, [u.q]);

  const summaryQ = useCoverageSummary({ cluster: cluster || undefined, namespace: namespace || undefined, groupBy: u.cvBy, includeSystem: sys });
  const gf = groupFilter(u.cvBy, u.cvGroup, cluster);
  const page = u.cvPage;
  const listQ = useCoverageWorkloads({
    cluster: gf.cluster, namespace: gf.namespace || namespace || undefined, team: gf.team, status: u.cvStatus || undefined,
    q: u.q || undefined, includeSystem: sys, offset: page * PAGE_SIZE, limit: PAGE_SIZE,
  });

  const names = useMemo(() => clusterNames(summaryQ.data?.sources ?? []), [summaryQ.data]);
  const gCols = useMemo(() => groupCols(lang), [lang]);
  const wCols = useMemo(() => workloadCols(lang, single), [lang, single]);
  const teamless = t('coverage.teamless', lang);

  const totals = summaryQ.data?.totals;
  const ratio = totals ? coveredRatio(totals) : null;
  const rows = listQ.data?.items ?? [];
  const total = listQ.data?.total ?? 0;
  const hasMore = (page + 1) * PAGE_SIZE < total;
  const filtered = u.cvGroup !== '' || u.cvStatus !== '' || u.q !== '';
  const clear = () => { setQDraft(''); setU({ cvGroup: '', cvStatus: '', q: '', cvPage: 0 }); };

  if (summaryQ.data && summaryQ.data.sources.length === 0) {
    return (
      <Empty icon="◇" title={t('coverage.empty.noClusters', lang)}>
        <Link to="/settings/clusters">{t('coverage.empty.settings', lang)}</Link>
      </Empty>
    );
  }

  const groupState: DataTableStateInput<CoverageGroup> =
    summaryQ.isPending ? { kind: 'loading' }
    : summaryQ.isError ? { kind: 'error', message: t('coverage.err', lang), onRetry: () => { void summaryQ.refetch(); } }
    : { kind: 'empty', message: t('coverage.empty', lang) };
  const listState: DataTableStateInput<CoverageWorkload> =
    listQ.isPending ? { kind: 'loading' }
    : listQ.isError ? { kind: 'error', message: t('coverage.err', lang), onRetry: () => { void listQ.refetch(); } }
    : filtered ? { kind: 'no-match', onClearFilters: clear }
    : { kind: 'empty', message: t('coverage.empty', lang) };

  const groupCell = (g: CoverageGroup, col: ColumnDef<CoverageGroup>): ReactNode => {
    switch (col.id) {
      case 'group': { const l = groupLabel(g, u.cvBy, names, teamless, single); return <span className="dt-trunc" title={l}>{l}</span>; }
      case 'total': return count(g.total, lang);
      case 'none': return count(g.none, lang);
      case 'partial': return count(g.partial, lang);
      case 'full': return count(g.full, lang);
      case 'pct': return percent(coveredRatio(g), lang, { from: 'ratio' });
      default: return null;
    }
  };

  const wlHref = (r: CoverageWorkload) => entityHref({ type: 'workload', id: r.id, name: r.name, clusterId: r.clusterId });
  const workloadCell = (r: CoverageWorkload, col: ColumnDef<CoverageWorkload>): ReactNode => {
    switch (col.id) {
      case 'status': {
        const tone = STATUS_TONE[r.status];
        return tone ? <StatusBadge status={tone} dot>{statusLabel(r.status, lang)}</StatusBadge> : statusLabel(r.status, lang);
      }
      case 'name': return (
        <EntityLink to={{ kind: 'record', rec: { type: 'workload', id: r.id, name: r.name, clusterId: r.clusterId } }} card={false}
          className="dt-trunc" title={r.id}>{r.name}</EntityLink>
      );
      case 'cluster': return <span className="dt-trunc" title={r.cluster}>{r.cluster}</span>;
      case 'namespace': return <span className="dt-trunc" title={r.namespace}>{r.namespace}</span>;
      case 'kind': return r.kind;
      case 'pods': return count(r.pods, lang);
      case 'trace': return signalCell(r.signals.trace, lang);
      case 'metric': return signalCell(r.signals.metric, lang);
      case 'log': return signalCell(r.signals.log, lang);
      case 'service': { const s = r.services.join(', '); return s ? <span className="dt-trunc" title={s}>{s}</span> : null; }
      case 'team': return r.team ? <span className="dt-trunc" title={r.team}>{r.team}</span> : null;
      case 'lastTrace': return r.lastTraceAt ? <span title={tsLong(r.lastTraceAt * 1e6)}>{tsCompact(r.lastTraceAt * 1e6)}</span> : null;
      case 'actions': return canInstrument(r) && (
        <Button variant="ghost" size="xs" aria-label={tf('coverage.how.openAria', lang, { name: r.name })}
          onClick={e => { e.stopPropagation(); setU({ cvHow: r.id }); }}>{t('coverage.how.open', lang)}</Button>
      );
      default: return null;
    }
  };

  const tiles: Array<{ label: string; value: number | undefined; err?: boolean }> = [
    { label: t('coverage.total', lang), value: totals?.total },
    { label: statusLabel('none', lang), value: totals?.none, err: (totals?.none ?? 0) > 0 },
    { label: statusLabel('partial', lang), value: totals?.partial },
    { label: statusLabel('full', lang), value: totals?.full },
  ];
  const selectedGroup = summaryQ.data?.groups.find(g => g.key === u.cvGroup);
  const serveH = Math.round((summaryQ.data?.window.serveFreshSeconds ?? 93600) / 3600);
  const sources = summaryQ.data?.sources ?? [];

  return (
    <div className="cl-cov" data-testid="coverage-panel">
      <div className="card cl-cov__tiles" data-testid="coverage-tiles">
        {tiles.map(x => (
          <div key={x.label} className="cl-cov__tile">
            <span className="cl-cov__label">{x.label}</span>
            <span className={x.err ? 'cl-cov__val cl-cov__val--err' : 'cl-cov__val'}>{x.value == null ? '—' : count(x.value, lang)}</span>
          </div>
        ))}
        <div className="cl-cov__tile">
          <span className="cl-cov__label">{t('coverage.covered', lang)}</span>
          <span className="cl-cov__val">{percent(ratio, lang, { from: 'ratio' })}</span>
        </div>
        <span className="cl-cov__help"><HelpTip text={tf('coverage.sig.tip', lang, { h: serveH })} /></span>
      </div>

      {sources.length > 0 && (
        <ul className="cl-cov__src" data-testid="coverage-sources">
          {sources.map(s => (
            <li key={s.clusterId} className={s.state === 'ok' ? undefined : 'cl-cov__src--warn'}>{sourceLine(s, lang)}</li>
          ))}
        </ul>
      )}

      {ownSearch && (
        <FilterBar chips={[]} onChange={() => {}}
          query={{ value: qDraft, onChange: setQDraft, placeholder: t('coverage.searchPh', lang) }} />
      )}

      <div className="cl-cov__bar">
        <SegmentedControl<CoverageGroupBy> aria-label={t('coverage.by.aria', lang)} size="sm" value={u.cvBy}
          options={[
            { value: 'cluster', label: t('coverage.by.cluster', lang) },
            { value: 'namespace', label: t('coverage.by.namespace', lang) },
            { value: 'team', label: t('coverage.by.team', lang) },
          ]}
          onChange={v => setU({ cvBy: v, cvGroup: '', cvPage: 0 })} />
        <SegmentedControl<'' | CoverageStatus> aria-label={t('coverage.status.aria', lang)} size="sm" value={u.cvStatus}
          options={[{ value: '', label: t('coverage.status.all', lang) }, ...STATUSES.map(s => ({ value: s, label: statusLabel(s, lang) }))]}
          onChange={v => setU({ cvStatus: v, cvPage: 0 })} />
        <CheckboxField label={t('coverage.showSystem', lang)} checked={u.cvSys === 1}
          onCheckedChange={v => setU({ cvSys: v ? 1 : 0, cvPage: 0 })} />
        {u.cvGroup !== '' && (
          <Button variant="outline" size="xs" aria-label={t('coverage.clearGroup', lang)} onClick={() => setU({ cvGroup: '', cvPage: 0 })}>
            {tf('coverage.groupChip', lang, { g: selectedGroup ? groupLabel(selectedGroup, u.cvBy, names, teamless, single) : u.cvGroup })}
            <X aria-hidden="true" />
          </Button>
        )}
      </div>

      <div className="cl-cov__grid">
        <div className="table-wrap">
          <DataTable<CoverageGroup> storageKey="coverage.groups" columns={gCols} rows={summaryQ.data?.groups ?? []}
            sort={{ initial: { id: 'none', dir: 'desc' } }} state={groupState} renderCell={groupCell}
            ariaLabel={t('coverage.groups.aria', lang)} getRowKey={g => g.key}
            openRow={{ isOpen: g => g.key === u.cvGroup, onActivate: g => setU({ cvGroup: g.key === u.cvGroup ? '' : g.key, cvPage: 0 }) }} />
        </div>
        <div className="cl-cov__list">
          <span className="cl-cov__count" data-testid="coverage-count">
            {listQ.data && total > PAGE_SIZE
              ? tf('coverage.range', lang, { a: count(page * PAGE_SIZE + 1, lang), b: count(Math.min(total, (page + 1) * PAGE_SIZE), lang), n: count(total, lang) })
              : listQ.data ? tf('coverage.count', lang, { n: count(total, lang) }) : ''}
          </span>
          <div className="table-wrap">
            <DataTable<CoverageWorkload> storageKey="coverage.workloads" columns={wCols} rows={rows}
              ariaLabel={t('coverage.list.aria', lang)} getRowKey={r => r.id} renderCell={workloadCell} state={listState}
              getRowHref={wlHref}
              sort={{ server: { page, pageSize: PAGE_SIZE, hasMore, onPage: p => setU({ cvPage: p }) } }} />
          </div>
          {(page > 0 || hasMore) && (
            <div className="cl-cov__pager">
              <Button variant="outline" size="sm" disabled={page === 0} onClick={() => setU({ cvPage: Math.max(0, page - 1) })}>{t('coverage.prev', lang)}</Button>
              <Button variant="outline" size="sm" disabled={!hasMore} onClick={() => setU({ cvPage: page + 1 })}>{t('coverage.next', lang)}</Button>
            </div>
          )}
        </div>
      </div>

      {u.cvHow !== '' && (
        <Suspense fallback={null}>
          <InstrumentSheet id={u.cvHow} appLang={u.cvLang} onAppLang={v => setU({ cvLang: v })}
            sources={sources} onClose={() => setU({ cvHow: '', cvLang: '' })} />
        </Suspense>
      )}
    </div>
  );
}
