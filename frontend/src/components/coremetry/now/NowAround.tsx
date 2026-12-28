// NowAround — bozuk listesinin çevresi: ilk kez görülen hatalar, yayınlar, düzelenler
// ve yalnız trafiği artanlar. Hepsi aynı cevaptan; ek istek yok.
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { t, tf, useLang } from '@/lib/i18n';
import { count, decimal } from '@/lib/format/number';
import { durationCoarse } from '@/lib/format/duration';
import { absTime } from '@/lib/format/time';
import { exceptionGroupWindow } from '@/lib/serviceHref';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { SectionHead } from '@/components/coremetry/SectionHead';
import type { NowError, NowPage, NowRelease, NowRow, NowTraffic } from '@/lib/types';
import { hhmm, nowRowKey, nowRowText, nowRowWindow } from './nowModel';

const At = ({ ns }: { ns: number }) => <span title={absTime(ns)}>{hhmm(ns)}</span>;

export function NowErrors({ page }: { page: NowPage }) {
  const lang = useLang();
  const cols = useMemo<ColumnDef<NowError>[]>(() => [
    { id: 'type', label: t('now.col.error', lang), width: 260, flex: true, sortValue: e => e.type, naturalDir: 'asc' },
    { id: 'service', label: t('now.col.service', lang), width: 160, sortValue: e => e.service, naturalDir: 'asc' },
    { id: 'first', label: t('now.col.first', lang), width: 80, numeric: true, sortValue: e => e.firstSeen },
    { id: 'n', label: t('now.col.count', lang), width: 80, numeric: true, sortValue: e => e.occurrences },
  ], [lang]);
  const failed = page.partial.includes('errors');
  return (
    <section className="card min-w-0">
      <SectionHead id="now-errors" title={t('now.sec.errors', lang)}
        meta={page.errorsTotal > page.errors.length ? tf('now.ofTotal', lang, { n: count(page.errors.length, lang), total: count(page.errorsTotal, lang) }) : undefined}
        actions={<Link to="/problems">{t('now.allErrors', lang)}</Link>} />
      <div className="table-wrap">
        <DataTable<NowError> storageKey="now-errors" ariaLabel={t('now.sec.errors', lang)} columns={cols} rows={page.errors}
          getRowKey={e => e.fingerprint}
          renderCell={(e, c) => {
            if (c.id === 'type') return <Link to={`/problems?exc=${encodeURIComponent(e.fingerprint)}`} title={e.type}>{e.type}</Link>;
            if (c.id === 'service') return <EntityLink to={{ kind: 'service', name: e.service, opts: { range: exceptionGroupWindow(e) } }}>{e.service}</EntityLink>;
            if (c.id === 'first') return <At ns={e.firstSeen} />;
            return count(e.occurrences, lang);
          }}
          state={failed ? { kind: 'error', message: t('now.errorsFailed', lang) } : { kind: 'empty', message: t('now.noErrors', lang) }} />
      </div>
    </section>
  );
}

export function NowReleases({ page }: { page: NowPage }) {
  const lang = useLang();
  const cols = useMemo<ColumnDef<NowRelease>[]>(() => [
    { id: 'service', label: t('now.col.service', lang), width: 180, sortValue: r => r.service || r.workload, naturalDir: 'asc' },
    { id: 'version', label: t('now.col.version', lang), width: 130, sortValue: r => r.version },
    { id: 'at', label: t('now.col.at', lang), width: 80, numeric: true, sortValue: r => r.startedAt },
    { id: 'after', label: t('now.col.after', lang), width: 220, flex: true },
  ], [lang]);
  if (!page.releasesOn) return null;
  const failed = page.partial.includes('releases');
  return (
    <section className="card min-w-0">
      <SectionHead id="now-releases" title={t('now.sec.releases', lang)}
        meta={page.releasesTotal > page.releases.length ? tf('now.ofTotal', lang, { n: count(page.releases.length, lang), total: count(page.releasesTotal, lang) }) : undefined}
        actions={<Link to="/rollouts">{t('now.allReleases', lang)}</Link>} />
      <div className="table-wrap">
        <DataTable<NowRelease> storageKey="now-releases" ariaLabel={t('now.sec.releases', lang)} columns={cols} rows={page.releases}
          getRowKey={(r, i) => `${r.namespace}/${r.workload}/${r.startedAt}/${i}`}
          renderCell={(r, c) => {
            if (c.id === 'service') return r.service
              ? <EntityLink to={{ kind: 'service', name: r.service, opts: { range: { fromNs: r.startedAt - 30 * 60 * 1e9, toNs: page.toNs } } }}>{r.service}</EntityLink>
              : <span title={r.namespace}>{r.workload}</span>;
            if (c.id === 'version') return r.version || '—';
            if (c.id === 'at') return <At ns={r.startedAt} />;
            if (!r.brokeAt) return <span className="cell-faint">—</span>;
            const d = durationCoarse((r.brokeAt - r.startedAt) / 1e9, lang);
            return r.brokeService && r.brokeService !== r.service
              ? tf('now.after.other', lang, { d, s: r.brokeService }) : tf('now.after.broke', lang, { d });
          }}
          state={failed ? { kind: 'error', message: t('now.releasesFailed', lang) } : { kind: 'empty', message: t('now.noReleases', lang) }} />
      </div>
    </section>
  );
}

const names = (xs: readonly { service: string }[]) => xs.slice(0, 5).map(x => x.service).join(', ') + (xs.length > 5 ? ' …' : '');

export function NowRecovered({ page }: { page: NowPage }) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const cols = useMemo<ColumnDef<NowRow>[]>(() => [
    { id: 'service', label: t('now.col.service', lang), width: 200, sortValue: r => r.service, naturalDir: 'asc' },
    { id: 'what', label: t('now.col.was', lang), width: 220, flex: true },
    { id: 'from', label: t('now.col.started', lang), width: 90, numeric: true, sortValue: r => r.sinceNs },
    { id: 'to', label: t('now.col.ended', lang), width: 90, numeric: true, sortValue: r => r.endedNs },
    { id: 'dur', label: t('now.col.lasted', lang), width: 90, numeric: true, sortValue: r => (r.endedNs ?? 0) - (r.sinceNs ?? 0) },
  ], [lang]);
  if (page.recovered.length === 0) return null;
  return (
    <section className="card">
      <CollapsedSection id="now-recovered" title={tf('now.sec.recovered', lang, { n: count(page.recovered.length, lang) })}
        summary={names(page.recovered)} open={open} onOpenChange={setOpen}>
        <DataTable<NowRow> storageKey="now-recovered" ariaLabel={t('now.recovered.aria', lang)} columns={cols} rows={page.recovered} getRowKey={nowRowKey}
          renderCell={(r, c) => {
            if (c.id === 'service') return <EntityLink to={{ kind: 'service', name: r.service, opts: { range: nowRowWindow(r, page) } }}>{r.service}</EntityLink>;
            if (c.id === 'what') return nowRowText(r, lang);
            if (c.id === 'from') return <At ns={r.sinceNs ?? 0} />;
            if (c.id === 'to') return <At ns={r.endedNs ?? 0} />;
            return durationCoarse(((r.endedNs ?? 0) - (r.sinceNs ?? 0)) / 1e9, lang);
          }}
          state={{ kind: 'empty' }} />
      </CollapsedSection>
    </section>
  );
}

export function NowTrafficUp({ page }: { page: NowPage }) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const cols = useMemo<ColumnDef<NowTraffic>[]>(() => [
    { id: 'service', label: t('now.col.service', lang), width: 220, flex: true, sortValue: r => r.service, naturalDir: 'asc' },
    { id: 'before', label: t('now.col.before', lang), width: 140, numeric: true, sortValue: r => r.before },
    { id: 'now', label: t('now.col.now', lang), width: 140, numeric: true, sortValue: r => r.now },
  ], [lang]);
  if (page.trafficUp.length === 0) return null;
  return (
    <section className="card">
      <CollapsedSection id="now-traffic" title={tf('now.sec.traffic', lang, { n: count(page.trafficUp.length, lang) })}
        summary={names(page.trafficUp)} open={open} onOpenChange={setOpen}>
        <DataTable<NowTraffic> storageKey="now-traffic" ariaLabel={t('now.traffic.aria', lang)} columns={cols} rows={page.trafficUp} getRowKey={r => r.service}
          renderCell={(r, c) => {
            if (c.id === 'service') return <EntityLink to={{ kind: 'service', name: r.service, opts: { range: { fromNs: page.fromNs, toNs: page.toNs } } }}>{r.service}</EntityLink>;
            return decimal(c.id === 'before' ? r.before : r.now, lang);
          }}
          state={{ kind: 'empty' }} />
      </CollapsedSection>
    </section>
  );
}
