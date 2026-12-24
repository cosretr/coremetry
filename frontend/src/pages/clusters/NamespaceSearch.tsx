import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link, useSearchParams } from 'react-router';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { FilterBar } from '@/components/coremetry/FilterBar';
import { useClusterNamespaceSearch } from '@/lib/queries';
import { count } from '@/lib/format/number';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { urlSpec, useUrlParams, z, zParam } from '@/lib/urlSchema';
import type { ClusterNamespaceMatch } from '@/lib/types';
import { clusterNamespaceHref } from './clusterSearch';
import { nsPatternOf } from './nsPattern';

// NamespaceSearch — v0.10.2691 (operatör: "tüm cluster'larda namespace araması").
// /clusters genel görünümünün üstündeki kutu: iki harften sonra kartların yerini
// bütün cluster'lardaki eşleşen namespace'ler alır. Satır o namespace'in
// detayına, Cluster hücresi o cluster'daki eşleşenlerin hepsine gider. Arama
// ?nsq='da (paylaşılır, geri tuşu sonuca döner); kaynak dakikada bir tazelenen
// envanter, okunamayan cluster adıyla yazılır.
const URL_SPEC = urlSpec({ nsq: zParam(z.string().check(z.maxLength(90)), '') });
const DEBOUNCE_MS = 300;

const cols = (lang: Lang): ColumnDef<ClusterNamespaceMatch>[] => [
  { id: 'namespace', label: 'Namespace', flex: true, minWidth: 180, priority: 1, mono: true, sortValue: r => r.namespace, naturalDir: 'asc' },
  { id: 'cluster', label: 'Cluster', width: 220, minWidth: 120, priority: 1, ownLink: true, sortValue: r => r.cluster, naturalDir: 'asc' },
  { id: 'pods', label: t('coverage.col.pods', lang), width: 90, minWidth: 56, numeric: true, priority: 2, sortValue: r => r.pods },
];

export function NamespaceSearch({ children }: { children: ReactNode }) {
  const lang = useLang();
  const [params] = useSearchParams();
  const [{ nsq }, setU] = useUrlParams(URL_SPEC);
  const [draft, setDraft] = useState(nsq);
  useEffect(() => { setDraft(prev => (prev.trim() === nsq ? prev : nsq)); }, [nsq]);
  useEffect(() => {
    if (draft.trim() === nsq) return;
    const id = window.setTimeout(() => setU({ nsq: draft.trim() }), DEBOUNCE_MS);
    return () => window.clearTimeout(id);
  }, [draft, nsq, setU]);

  const pattern = nsPatternOf(nsq);
  const q = useClusterNamespaceSearch(pattern);
  const columns = useMemo(() => cols(lang), [lang]);
  const data = pattern ? q.data : undefined;
  const state: DataTableStateInput<ClusterNamespaceMatch> =
    q.isPending ? { kind: 'loading' }
    : q.isError ? { kind: 'error', message: t('clusters.err.ns', lang) }
    : { kind: 'no-match', message: tf('clusters.nsPick.none', lang, { q: nsq }), onClearFilters: () => setU({ nsq: '' }) };

  return (
    <>
      <div className="cl-filter-row">
        <FilterBar chips={[]} onChange={() => {}}
          query={{ value: draft, onChange: setDraft, placeholder: t('clusters.nsSearch.ph', lang) }} />
      </div>
      {!pattern ? children : (
        <>
          {data && data.unread.length > 0 && (
            <div className="cl-cut-note" role="status">
              {t('clusters.nsSearch.unread', lang)}{' '}
              {data.unread.map((c, i) => (
                <span key={c}>{i > 0 && ', '}<Link to={clusterNamespaceHref(params, c, pattern)}>{c}</Link></span>
              ))}
            </div>
          )}
          {data && data.total > data.rows.length && (
            <div className="cl-cut-note" role="status">
              {tf('clusters.nsSearch.cut', lang, { n: count(data.rows.length, lang), total: count(data.total, lang) })}
            </div>
          )}
          <div className="table-wrap">
            <DataTable<ClusterNamespaceMatch> storageKey="cluster-namespace-search" columns={columns} rows={data?.rows ?? []}
              state={state} contentVisibility={(data?.rows.length ?? 0) > 100}
              getRowKey={r => `${r.cluster}|${r.namespace}`} ariaLabel={t('clusters.nsSearch.aria', lang)}
              getRowHref={r => clusterNamespaceHref(params, r.cluster, r.namespace)}
              renderCell={(r, c) => {
                switch (c.id) {
                  case 'namespace': return r.namespace;
                  case 'cluster': return (
                    <Link to={clusterNamespaceHref(params, r.cluster, pattern)}
                      title={tf('clusters.nsSearch.allIn', lang, { q: nsq, cluster: r.cluster })}>{r.cluster}</Link>
                  );
                  default: return count(r.pods, lang);
                }
              }} />
          </div>
        </>
      )}
    </>
  );
}
