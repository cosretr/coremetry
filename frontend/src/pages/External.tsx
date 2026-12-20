import { useEffect, useMemo, useState } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router';
import { useQuery, keepPreviousData } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { Sparkline } from '@/components/Sparkline';
import { ListPage } from '@/components/coremetry/ListPage';
import { DataTable } from '@/components/coremetry/DataTable';
import type { ColumnDef, DataTableStateInput } from '@/components/coremetry/DataTable';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { Input } from '@/components/shadcn/input';
import { FIELD_SURFACE, FIELD_SM } from '@/components/coremetry/Field/fieldSurface';
import { api } from '@/lib/api';
import { timeRangeToNs } from '@/lib/utils';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useUrlParams } from '@/lib/urlSchema';
import { entityTargetHref } from '@/lib/entityKinds';
import { count, fixed } from '@/lib/format/number';
import { errorTone } from '@/lib/format/tone';
import { useT, useLang, t, tf, type Lang } from '@/lib/i18n';
import type { ExternalHost, OutboundScope } from '@/lib/types';
import { externalDrawerRedirect } from '@/pages/external/externalHostHref';
import { EXTERNAL_LIST_CAP, EXTERNAL_LIST_URL_SPEC } from '@/pages/external/externalParams';
import { sparkValues } from '@/pages/external/externalSeries';
import { HostStrip } from '@/pages/external/hostSections';
import { dbTrendBucketLabel } from '@/pages/databases/trendBucket';
import './external/ExternalHostDetail.css';

// /external — third-party API inventory (v0.8.446, SigNoz/Uptrace
// gap-closure Wave 3 / A1). One row per external destination the
// instrumented services called in the window: category badge from
// the server-side vendor catalogue, RED metrics, and which services
// depend on it. Row click opens the host's full page (/external/host;
// 2026-12-20 the right-side ?host= drawer retired, old links redirect).
//
// v0.10.2671 (External / giden çağrı audit'i Dilim 4, docs/audit/
// external-outbound-audit.md §A "UI"): veri outbound MV'lerinden
// (/api/external zarfı, Dilim 3); p50/p95/p99 sütunları + satır
// sparkline'ı, ortam süzgeci (Topbar, useUrlEnv), sunucu tarafı host
// araması (?q=, 300 ms debounce), "Dış / Tümü" kapsam düğmesi (?scope=all;
// operatör kararı soru 3, varsayılan Dış). Tablo coremetry/DataTable
// (useDataTable gövdesi; kayıt listesi türü). İşlev eşlemesi
// pages/external/functionMap.ts.
//
// Kaynak dürüstlüğü: MV pencere başını kapsamıyorsa sunucu eski topoloji
// okumasına düşer (`source`), ortamı / "Tümü"nü ifade edemezse
// `envIgnored` / `scopeIgnored` der — şerit bunu yazar; süzgeç sessizce
// genişlemez. Polling yok: rota global saat listesinde değil.

// v0.10.929 (K5) — kategori renk almaz (adım 1 KindBadge emsali): ayrımı
// kategorinin kelimesi taşır. v0.10.943 — hücre görünümü kolon bayraklarında
// (mono / numeric / tone); sayılar arayüz fontunda (S2).
function extCols(lang: Lang): ColumnDef<ExternalHost>[] {
  return [
    { id: 'host',      label: t('outb.col.host', lang),     sortValue: r => r.display || r.host, naturalDir: 'asc', flex: true, minWidth: 220, mono: true, priority: 1 },
    { id: 'category',  label: t('outb.col.category', lang), sortValue: r => r.category ?? '',    naturalDir: 'asc', width: 110, minWidth: 70, priority: 3 },
    { id: 'calls',     label: t('extd.col.calls', lang),    sortValue: r => r.calls,     numeric: true, width: 96, minWidth: 64, priority: 2 },
    { id: 'rpm',       label: t('extd.tile.reqMin', lang),  sortValue: r => r.calls,     numeric: true, width: 84, minWidth: 60, priority: 3 },
    { id: 'errorRate', label: t('extd.col.errRate', lang),  sortValue: r => r.errorRate, numeric: true, width: 80, minWidth: 60, priority: 2,
      tone: r => errorTone(r.errorRate) ?? 'faint' },
    { id: 'avgMs',     label: t('extd.col.avg', lang),      sortValue: r => r.avgMs,     numeric: true, width: 80, minWidth: 60, priority: 3 },
    { id: 'p50Ms',     label: 'P50 ms',                     sortValue: r => r.p50Ms ?? 0, numeric: true, width: 76, minWidth: 60, priority: 3 },
    { id: 'p95Ms',     label: 'P95 ms',                     sortValue: r => r.p95Ms ?? 0, numeric: true, width: 76, minWidth: 60, priority: 3 },
    { id: 'p99Ms',     label: t('extd.col.p99', lang),      sortValue: r => r.p99Ms,     numeric: true, width: 80, minWidth: 60, priority: 2,
      tone: r => (r.p99Ms > 1000 ? 'err' : r.p99Ms > 200 ? 'warn' : undefined) },
    // Sparkline (SVG + üzerine gelince okuma) bağlantıya sarılmaz.
    { id: 'trend',     label: t('outb.col.trend', lang),    width: 96, minWidth: 70, priority: 3, ownLink: true },
    { id: 'callers',   label: t('outb.col.callers', lang),  sortValue: r => r.callers,   numeric: true, width: 220, minWidth: 120, priority: 2, ownLink: true },
  ];
}

export default function ExternalPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const lang = useLang();
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  // Memoized on range identity — the v0.5.184 incident shape.
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const windowMin = Math.max((to - from) / 60e9, 1);
  const [env] = useUrlEnv();
  const [{ scope, q }, setP] = useUrlParams(EXTERNAL_LIST_URL_SPEC);
  const { search } = useLocation();
  const navigate = useNavigate();

  // Sunucu tarafı host araması: taslak yerel, 300 ms sonra URL'e (?q=).
  const [qDraft, setQDraft] = useState(q);
  useEffect(() => { setQDraft(q); }, [q]);
  useEffect(() => {
    if (qDraft.trim() === q) return;
    const id = window.setTimeout(() => setP({ q: qDraft.trim() }), 300);
    return () => window.clearTimeout(id);
  }, [qDraft, q, setP]);

  const listQ = useQuery({
    queryKey: ['external', from, to, env, scope, q],
    queryFn: ({ signal }) => api.external({ from, to, env: env || undefined, scope, q: q || undefined }, signal),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
  });
  const page = listQ.data;
  const rows = page?.hosts ?? [];
  const columns = useMemo(() => extCols(lang), [lang]);

  // 2026-12-20 — satır tıkı tek hostun TAM SAYFASI (/external/host). Hedef
  // entity modelinden (`ext:<host>` → entityTargetHref); pencere + env +
  // kapsam taşınır (liste araması taşınmaz — listenin görünümü).
  // Eski çekmece adresi (`/external?host=`) aynı sorgu dizesiyle oraya yönlenir:
  // paylaşılmış bağlantılar ve sunucunun CoSRE yanıt linkleri kırılmaz.
  const sp = new URLSearchParams(search);
  const hostHref = (h: string) => entityTargetHref({
    kind: 'external', host: h, opts: { range: sp.get('range'), env: sp.get('env'), scope },
  }) ?? '/external';
  const legacyTarget = externalDrawerRedirect(search);

  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Boş satır hangi özniteliklerin okunduğunu söyler.
  const state: DataTableStateInput<ExternalHost> =
    listQ.isPending ? { kind: 'loading', skeletonRows: 8 }
    : listQ.isError ? { kind: 'error', message: t('outb.loadFailed', lang) }
    : q ? { kind: 'no-match', message: t('outb.noMatch', lang), onClearFilters: () => { setQDraft(''); setP({ q: '' }); } }
    : { kind: 'empty', message: t('outb.empty', lang) };

  if (legacyTarget) return <Navigate to={legacyTarget} replace />;

  const fromSec = from / 1e9;
  const toSec = to / 1e9;
  const isLegacySource = page?.source === 'topology_edges_5m';

  return (
    <>
      <Topbar title={tn('nav.external')} range={range} onRangeChange={setRange} envApplies />
      <ListPage
        search={(
          <Input type="search" className={`${FIELD_SURFACE} ${FIELD_SM} ext-list-q`} value={qDraft}
            onChange={e => setQDraft(e.target.value)}
            placeholder={t('outb.search', lang)} aria-label={t('outb.search', lang)} />
        )}
        filters={(
          <SegmentedControl<OutboundScope> size="sm" aria-label={t('outb.scope.aria', lang)}
            value={scope} onChange={v => setP({ scope: v })}
            options={[
              { value: 'external', label: t('outb.scope.external', lang), title: t('outb.scope.externalTitle', lang) },
              { value: 'all', label: t('outb.scope.all', lang), title: t('outb.scope.allTitle', lang) },
            ]} />
        )}
        filtersActive={scope === 'all' ? 1 : 0}
        resultInfo={page && (
          <>
            <span>{rows.length >= EXTERNAL_LIST_CAP
              ? tf('outb.capped', lang, { n: count(EXTERNAL_LIST_CAP, lang) })
              : tf('outb.rows', lang, { n: count(rows.length, lang) })}</span>
            <HelpTip text={isLegacySource ? `${t('outb.help', lang)} ${t('outb.src.legacyHelp', lang)}`
              : `${t('outb.help', lang)} ${tf('outb.src.mvHelp', lang, { b: dbTrendBucketLabel(page.bucketSec, lang) })}`} />
          </>
        )}>
        {isLegacySource && <HostStrip help={t('outb.src.legacyHelp', lang)}>{t('outb.src.legacy', lang)}</HostStrip>}
        {page?.envIgnored && <HostStrip>{tf('outb.envIgnored', lang, { env })}</HostStrip>}
        {page?.scopeIgnored && <HostStrip>{t('outb.scopeIgnored', lang)}</HostStrip>}
        <div className="card">
          <DataTable<ExternalHost>
            storageKey="external"
            columns={columns}
            rows={rows}
            sort={{ initial: { id: 'calls', dir: 'desc' } }}
            getRowKey={r => r.host}
            // v0.10.1414 deseni: satır GERÇEK bağlantı (yeni sekme / kopyala çalışır).
            getRowHref={r => hostHref(r.host)}
            // mT3 — klavye j/k/Enter satır açma.
            onOpen={r => navigate(hostHref(r.host))}
            // >100 satır kuralı: 500 satıra kadar content-visibility.
            contentVisibility
            state={state}
            ariaLabel={tn('nav.external')}
            renderCell={(r, col) => {
              switch (col.id) {
                case 'host':
                  return (
                    <span className="ext-list-host"
                      title={r.topLabels.length ? `${t('outb.topOps', lang)}:\n${r.topLabels.join('\n')}` : r.host}>
                      {r.display
                        ? <>{r.display} <span className="ext-list-host__raw">({r.host})</span></>
                        : r.host}
                    </span>
                  );
                case 'category': return r.category ? <span className="badge b-gray">{r.category}</span> : null;
                case 'calls': return count(r.calls, lang);
                case 'rpm': return fixed(r.calls / windowMin, 1, lang);
                case 'errorRate': return fixed(r.errorRate, 2, lang);
                case 'avgMs': return fixed(r.avgMs, 1, lang);
                case 'p50Ms': return r.p50Ms ? fixed(r.p50Ms, 0, lang) : null;
                case 'p95Ms': return r.p95Ms ? fixed(r.p95Ms, 0, lang) : null;
                case 'p99Ms': return fixed(r.p99Ms, 0, lang);
                case 'trend': {
                  const v = sparkValues(r.spark, page?.sparkStepSec, fromSec, toSec);
                  return v.length ? <Sparkline values={v} width={80} height={18} color="var(--text3)" title={t('extd.col.calls', lang)} /> : null;
                }
                case 'callers':
                  return (
                    <span className="cell-muted" title={r.callerNames.join(', ')}>
                      {count(r.callers, lang)}{' · '}
                      {r.callerNames.slice(0, 3).map((c, i) => (
                        <span key={c}>
                          {i > 0 && ', '}
                          <EntityLink to={{ kind: 'service', name: c, opts: { range, env: env || undefined } }}>{c}</EntityLink>
                        </span>
                      ))}
                      {r.callers > 3 && ` +${r.callers - 3}`}
                    </span>
                  );
              }
              return null;
            }} />
        </div>
      </ListPage>
    </>
  );
}
