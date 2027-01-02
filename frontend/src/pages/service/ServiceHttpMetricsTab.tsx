// ServiceHttpMetricsTab — v0.10.1244 (operatör): "OpenTelemetry HTTP Metrics"
// Grafana panosunun servis sekmesi hâli. Kaynak VictoriaMetrics'e SABİT
// (api.httpMetricsPromql, ?metricsrc=vm); sorgular panodakiyle aynı
// (lib/httpMetrics.ts). Pano → Coremetry eşlemesi: stat → StatTile, zaman
// serisi → MultiLineChart (uPlot), pasta → SVG donut (v0.10.1258: heatmap kaldırıldı), kova
// dağılımı (yalnız uPlot kuralı), tablo → useDataTable. Route / method
// süzgeçleri URL'de (?hroute, ?hmethod), seçenekler süzgeçsiz route serisinden.
// Yalnız sekme açıkken sorgu atılır (30 sn sunucu önbelleği).
// v0.10.1377 — env/cluster (Topbar) artık süzer: ortam adı VM'in ortam
// etiketine çözülür, eşleyici her sorguda service_name'den sonra; çözüm
// gelene dek sorgu atılmaz, uygulanamazsa bant söyler.
// v0.10.1429 (operatör: "gRPC metriklerini de HTTP Metrics altına
// ekleyebiliriz") — sekme ÖNCE servisin RED ailesini çözer (useRedFamily →
// GET /red-family; ortam eşleyicisi aile başına onun içinde). Yalnız gRPC
// sunan servis: AYNI karolar/grafikler/tablo rpc_server_duration_* ailesinden
// ("gRPC" rozeti; sütunlar Service / Method; hata = sunucu-hatası kodları).
// İkisi de varsa iki BÖLÜM: önce HTTP, altta gRPC — asla toplanmaz; gRPC
// bölümünün süzgeçleri ?groute/?gmethod. Downstream (http_client_*) yalnız HTTP.
import { readErrorMessage } from '@/lib/readError';
import { useMemo, type ReactNode } from 'react';
import { panelSeriesColors } from '@/lib/chart/seriesRole';
import { resolveVar } from '@/lib/chart/resolveVar';
import { useSearchParams } from 'react-router';
import { Badge, MethodBadge, SelectField } from '@/components/ui';
import { FlatTitle, PairGrid, RankBars, SubHead } from '@/components/coremetry/MetricSections';
import { InfraRoutesToggle } from '@/components/coremetry/InfraRoutesToggle';
import { useShowInfraRoutes, withInfraExclude } from '@/lib/infraRoutes';
import { HttpStat, HttpGauge, HttpChartPanel, HttpDonutPanel, NoSeries, HttpEnvScopeBand } from './httpMetricsViz';
import { Spinner, Empty } from '@/components/Spinner';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef,
} from '@/components/ui/DataTable';
import { useHttpPromql, useRedFamily, sectionEnvScope, useRouteExclusions } from '@/lib/queries/httpMetrics';
import { httpEnvScopeReady, type HttpEnvScopeView } from '@/lib/httpEnvScopeNote';
import { familySections, familyUnknownNote, familyPartialNote, statusCodeLabel, type RedFamilySpec } from '@/lib/redFamily';
import { timeRangeToNs, fmtMs } from '@/lib/utils';
import { fmtSmart } from '@/lib/chartFmt';
import { useUrlParams, strParam } from '@/lib/urlParams';
import {
  commonRoutePrefix, httpQueries, relabel, scalarOf, barsOf, mergeTable, filterOptions,
  HTTP_INSTANT_IDS, httpQuantileNote, stepSeconds, fmtCount, fmtRatio, fmtSeconds, fmtCompact, type BarRow, type LegendTpl,
  latencyTone, errorRatioTone, clientErrorTone, sliTone, sparkValues, statusCodeColorVar, methodRouteLegend, seriesLabels, largestFirst, inheritedColors,
} from '@/lib/httpMetrics';
import { statusClassOf, statusClassToken } from '@/lib/redFamily';
import type { TimeRange, SpanMetricSeries } from '@/lib/types';
import { useThemeTick } from '@/lib/useThemeTick';
import { useMetricsExpand } from '@/components/chart/useMetricsExpand'; // v0.10.2489 — tek açılış deseni
import { httpPanelLinks } from '@/lib/httpMetricsLinks';
import { t, tf, useLang, type Lang, uiT } from '@/lib/i18n'; // v0.10.2305 — sekme metinleri arayüz dilinde (TR aynı)

// v0.10.1247 — sabit seri renkleri tema token'ından (tema değişince yeniden).
// 2027-01-02 (operatör onaylı örnek) — eşiği aşan hücre renkli YAZI; aşmayan renksiz. Toplam çubuğu nötr.
function ToneCell({ tone, children }: { tone: 'ok' | 'warn' | 'err' | undefined; children: ReactNode }) {
  return <span className={tone === 'err' ? 'cell-err' : tone === 'warn' ? 'cell-warn' : undefined}>{children}</span>;
}
function GaugeCell({ value, max, text }: { value: unknown; max: number; text: string }) {
  const v = typeof value === 'number' && Number.isFinite(value) ? value : 0;
  return (
    <span style={{ display: 'flex', alignItems: 'center', gap: 6, justifyContent: 'flex-end' }}>
      <span aria-hidden="true" style={{ flex: '1 1 auto', maxWidth: 90, height: 8, borderRadius: 2, background: 'var(--bg2)' }}>
        <span style={{ display: 'block', height: 8, borderRadius: 2, width: `${max > 0 ? (v / max) * 100 : 0}%`,
          background: 'var(--text3)' }} />
      </span>
      <span style={{ minWidth: 44, textAlign: 'right' }}>{text}</span>
    </span>
  );
}
const maxOf = (rows: Row[], k: string) => rows.reduce((m, r) => (typeof r[k] === 'number' && (r[k] as number) > m ? (r[k] as number) : m), 0);

// Grafana "short" birimi: 19 Mn, 2 B (sayı tam haliyle title'da).
const compact = (v: number | null | undefined) => fmtCompact(v);

// HTTP: ?hroute/?hmethod (v0.10.1244); gRPC bölümü: ?groute/?gmethod (v0.10.1429 — iki bölüm aynı sekmede).
const FILTER_SPEC = { hroute: strParam(), hmethod: strParam(), groute: strParam(), gmethod: strParam() };

const ROLE_COLORS: Record<string, string> = {
  '2xx': 'var(--info)', ok: 'var(--info)', '3xx': 'var(--teal)', '4xx': 'var(--orange)', client: 'var(--orange)', '5xx': 'var(--err)', server: 'var(--err)',
  p50: 'var(--text3)', p90: 'var(--teal)', p95: 'var(--orange)', p99: 'var(--purple)',
};

type Row = Record<string, string | number | null>;

// v0.10.1245 — eksik hücre (undefined) / NaN güvenli (lib/httpMetrics fmt*).
type Cell = number | string | null | undefined;
const sec = (v: Cell) => fmtSeconds(v, n => fmtSmart(n, 's'));

function cols(keyCols: Array<{ id: string; label: string }>, prefix: string, errLabels: [string, string], lang: Lang = 'tr'): ColumnDef<Row>[] {
  const n = (r: Row, k: string) => (typeof r[k] === 'number' ? (r[k] as number) : -1);
  return [
    ...keyCols.map((c, i) => ({
      id: c.id, label: c.label, sortValue: (r: Row) => String(r[c.id] ?? ''), naturalDir: 'asc' as const,
      mono: true, minWidth: i === 0 ? 70 : 180, priority: 1, ...(i === keyCols.length - 1 ? { flex: true } : { width: c.id === 'http_request_method' ? 90 : 160 }),
    })),
    { id: `${prefix}Total`, label: t('hm.total', lang), numeric: true, width: 120, minWidth: 90, priority: 2, sortValue: r => n(r, `${prefix}Total`) },
    { id: `${prefix}Rps`, label: 'RPS', numeric: true, width: 90, minWidth: 70, priority: 2, sortValue: r => n(r, `${prefix}Rps`) },
    { id: `${prefix}Avg`, label: t('hm.avg', lang), numeric: true, width: 100, minWidth: 80, priority: 2, sortValue: r => n(r, `${prefix}Avg`) },
    { id: `${prefix}P95`, label: 'P95', numeric: true, width: 90, minWidth: 70, priority: 2, sortValue: r => n(r, `${prefix}P95`) },
    { id: `${prefix}P99`, label: 'P99', numeric: true, width: 90, minWidth: 70, priority: 3, sortValue: r => n(r, `${prefix}P99`) },
    { id: `${prefix}Err5`, label: errLabels[0], numeric: true, width: errLabels[0].length > 6 ? 130 : 90, minWidth: 70, priority: 2, sortValue: r => n(r, `${prefix}Err5`) },
    { id: `${prefix}Err4`, label: errLabels[1], numeric: true, width: errLabels[1].length > 6 ? 130 : 90, minWidth: 70, priority: 3, sortValue: r => n(r, `${prefix}Err4`) },
  ];
}
const OUT_COLS = (lang: Lang) => cols([{ id: 'http_request_method', label: uiT('ui.m.method') }, { id: 'server_address', label: uiT('ui.m.downstream3') }], 'dt', ['5xx %', '4xx %'], lang);

/** v0.10.1429 — aile başına metin/sütun sözlüğü (HTTP metinleri bayt bayt eski). */
function famText(F: RedFamilySpec, lang: Lang = 'tr') {
  const grpc = F.kind === 'grpc';
  const k = (x: string) => t(`hm.${grpc ? 'grpc' : 'http'}.${x}`, lang); // v0.10.2305 — katalogdan
  return {
    RT: F.routeTitle,                                  // "Route" | "Method"
    err5: k('err5'),
    err4: k('err4'),
    errCols: (grpc ? [t('hm.grpc.col5', lang), t('hm.grpc.col4', lang)] : ['5xx %', '4xx %']) as [string, string],
    cls: k('cls'),
    err5Chart: k('err5By'),
    err4Chart: k('err4By'),
    source: k('source'),
    detail: k('detail'),
  };
}

export function ServiceHttpMetricsTab({ service, range, env = '', cluster = '', onZoom, onZoomReset }: { service: string; range: TimeRange; env?: string; cluster?: string; onZoom?: (fromUnixSec: number, toUnixSec: number) => void; onZoomReset?: () => void }) {
  const win = useMemo(() => timeRangeToNs(range), [range]);
  // v0.10.1429 — aile çözümü (HTTP / gRPC) + aile başına ortam eşleyicisi; çözüm gelene dek sorgu yok.
  const lang = useLang();
  const fam = useRedFamily(service, env, cluster, win.to);
  if (!fam.ready) return <section className="trio-card"><Spinner /></section>;
  const sections = familySections(fam);
  const note = familyUnknownNote(fam, lang) ?? familyPartialNote(fam); // v0.10.1559 — kısmi okuma da söylenir
  return (
    <div className="trio-tb">
      {note && <div className="field-hint">{note}</div>}
      {sections.map(sec => (
        <FamilySection key={sec.family.id} onZoom={onZoom} onZoomReset={onZoomReset} service={service} win={win} range={range} family={sec.family}
          envScope={sectionEnvScope(sec, fam, env, cluster)}
          head={sections.length > 1 || sec.family.kind === 'grpc'} tried={fam.tried} />
      ))}
    </div>
  );
}

/** Bir ailenin panoları — HTTP için v0.10.1244'ün gövdesi aynen; gRPC aynı paneller rpc ailesinden (downstream yok). */
function FamilySection({ service, win, range, family, envScope, head, tried, onZoom, onZoomReset }: {
  service: string; win: { from: number; to: number }; range: TimeRange; family: RedFamilySpec; envScope: HttpEnvScopeView; head: boolean; tried: string[]; onZoom?: (fromUnixSec: number, toUnixSec: number) => void; onZoomReset?: () => void;
}) {
  const [f, setF] = useUrlParams(FILTER_SPEC);
  useThemeTick();
  const lang = useLang();
  const pct = (v: Cell) => fmtRatio(v, lang);
  const num = (v: Cell, d = 0) => fmtCount(v, d, lang);
  const grpc = family.kind === 'grpc';
  const T = famText(family, lang);
  const FL = family.labels;
  const fRoute = grpc ? f.groute : f.hroute;
  const fMethod = grpc ? f.gmethod : f.hmethod;
  const setRoute = (v: string) => setF(grpc ? { groute: v } : { hroute: v });
  const setMethod = (v: string) => setF(grpc ? { gmethod: v } : { hmethod: v });
  const windowSec = Math.max(60, (win.to - win.from) / 1e9);
  // v0.10.1377 — ortam eşleyicisi; env/cluster yoksa envSel undefined → sorgular bayt bayt eski.
  const envSel = envScope.envSel;
  // v0.10.1976 — healthcheck (ve operatörün diğer "her metrik" route dışlamaları) varsayılan düşer.
  const adminExclude = useRouteExclusions();
  // v0.10.2434 (operatör onaylı) — + tesisat rotaları (health / scrape / ping) varsayılan dışlanır; ?infra=1 gösterir.
  const [showInfra] = useShowInfraRoutes();
  const routeExclude = useMemo(() => withInfraExclude(adminExclude, showInfra), [adminExclude, showInfra]);
  const scope = { app: service, envSel, route: fRoute || undefined, method: fMethod || undefined, family, routeExclude };
  const queries = useMemo(() => httpQueries(scope, windowSec), [service, envSel, fRoute, fMethod, windowSec, family, routeExclude]); // eslint-disable-line react-hooks/exhaustive-deps
  const optsExpr = useMemo(() => httpQueries({ app: service, envSel, family, routeExclude }, windowSec).rateByRoute, [service, envSel, windowSec, family, routeExclude]);
  // gRPC: downstream (http_client_*) sorguları yok — o aile HTTP'nin (rpc.client.duration kapsam dışı).
  const ids = Object.keys(queries).filter(id => !grpc || !id.startsWith('d'));
  const all = [...ids.map(id => ({ id, expr: queries[id], instant: HTTP_INSTANT_IDS.has(id) })), { id: 'opts', expr: optsExpr, instant: false }];
  const res = useHttpPromql(all, win, httpEnvScopeReady(envScope));
  // v0.10.2346 (operatör: "grafiğe tıklayınca Overview'daki gibi tam grafiğe
  // gitsin") — panel id → Metrics açılışı; panelin çizdiği aile / kırılım /
  // süzgeçlerle (lib/httpMetricsLinks). Tık Overview'la aynı yol: navigate (v0.10.2489: useMetricsExpand).
  const [searchParams] = useSearchParams();
  const links = useMemo(() => httpPanelLinks(scope, queries), [queries]); // eslint-disable-line react-hooks/exhaustive-deps
  const rangeParam = searchParams.get('range');
  const expand = useMetricsExpand({ service, rangeParam, range, src: 'vm' });
  const expandOf = (id: string) => expand(links[id]);
  const data: Record<string, SpanMetricSeries[] | null | undefined> = res.data;
  const optsErr = res.error('opts');
  const opts = filterOptions(data.opts, family);
  // v0.10.1352 — route etiketsiz seri "GET (route yok)", çıplak "GET" değil; gRPC "pkg.Service/Method" (v0.10.1429).
  const MR: LegendTpl = l => methodRouteLegend(l, false, family, lang);
  const SMR: LegendTpl = l => methodRouteLegend(l, true, family, lang);
  const statusCodeColor = (code: string) => ROLE_COLORS[statusClassToken(statusClassOf(family, code))] ?? statusCodeColorVar(code, family);
  const IN_COLS = useMemo(() => cols([{ id: FL.method, label: family.methodTitle }, { id: FL.route, label: family.routeTitle }], 't', T.errCols, lang),
    [FL.method, FL.route, family.methodTitle, family.routeTitle, T.errCols[0], T.errCols[1], lang]); // eslint-disable-line react-hooks/exhaustive-deps
  const outCols = useMemo(() => OUT_COLS(lang), [lang]);

  const inRows = useMemo(() => mergeTable({
    tTotal: data.tTotal, tRps: data.tRps, tAvg: data.tAvg, tP95: data.tP95, tP99: data.tP99, tErr5: data.tErr5, tErr4: data.tErr4,
  }, [FL.method, FL.route]), [data.tTotal, data.tRps, data.tAvg, data.tP95, data.tP99, data.tErr5, data.tErr4, FL.method, FL.route]);
  const outRows = useMemo(() => mergeTable({
    dtTotal: data.dtTotal, dtRps: data.dtRps, dtAvg: data.dtAvg, dtP95: data.dtP95, dtP99: data.dtP99, dtErr5: data.dtErr5, dtErr4: data.dtErr4,
  }, ['server_address', 'http_request_method']), [data.dtTotal, data.dtRps, data.dtAvg, data.dtP95, data.dtP99, data.dtErr5, data.dtErr4]);
  const xRange = useMemo(() => ({ from: win.from / 1e9, to: win.to / 1e9 }), [win]);
  const inDt = useDataTable<Row>({ storageKey: grpc ? 'svc-grpc-methods' : 'svc-http-endpoints', columns: IN_COLS, rows: inRows, initialSort: { id: 'tTotal', dir: 'desc' } });
  const outDt = useDataTable<Row>({ storageKey: 'svc-http-downstream', columns: outCols, rows: outRows, initialSort: { id: 'dtTotal', dir: 'desc' } });

  // Kart başlığı: "Gelen istekler  HTTP" / "gRPC"; iki aile varsa ya da gRPC'de okunan metrik ailesi sağda.
  const header = (
    <h2 className="trio-card__h">
      {t('hm.in', lang)}<span className="trio-card__n">{family.label}</span>
      {head && <span className="trio-card__r mono">{family.names.count.replace(/_count$/, '_*')}</span>}
    </h2>
  );
  if (res.pending('opts')) return <section className="trio-card">{header}<Spinner /></section>; // v0.10.1377 — ortam çözülürken de (sorgu bekler)
  if (optsErr) {
    return (
      <section className="trio-card">
        {header}
        <Empty icon="!" title={tf('hm.famErr', lang, { f: family.label })}>
          {tf('hm.famErr.tab', lang, { e: readErrorMessage(optsErr, lang, false, true), m: `${family.names.count.replace(/_count$/, '_*')}${grpc ? '' : ' / http_client_request_duration_seconds_*'}` })}
        </Empty>
      </section>
    );
  }
  if (!data.opts?.length && !fRoute && !fMethod) {
    return (
      <section className="trio-card">
        {header}
        <Empty icon="∿" title={tf('hm.noFam', lang, { f: family.label })}>
          {tf('hm.noFam.body', lang, { s: service, env: envSel ? `, ${envSel}` : '', m: family.names.count.replace(/_count$/, '') })}
          {tried.length > 0 && <>{tf('hm.tried', lang, { v: tried.join('; ') })}</>}
        </Empty>
      </section>
    );
  }

  const pending = res.pending;
  // v0.10.1355 — stepSec: boşluk dolgusu (sorgunun adımı); note: panel altı tek satır.
  const step = stepSeconds(windowSec);
  // Ortak "/api/v1" gibi baş kısım lejantta gizli, ipucunda tam; pasta ve çubuk rengi çizginin rengi.
  const namePrefix = grpc ? '' : commonRoutePrefix(opts.routes);
  const lineColors = (names: string[]) => { const c = panelSeriesColors(names); return new Map(names.map((n, i) => [n, resolveVar(c[i])])); };
  const rateNames = relabel(data.rateByRoute, MR).map(x => x.groupKey[0]);
  const rateColors = lineColors(rateNames);
  const routeColors = new Map((data.rateByRoute ?? []).map((x, i) => [seriesLabels(x)[FL.route], rateColors.get(rateNames[i])] as const).reverse());
  const downColors = lineColors(relabel(data.dRateByAddr, '{{server_address}}').map(x => x.groupKey[0]));
  // Sabit roller: yeşil dolgu yok (sağlıklı nötr mavi), kırmızı yalnız 5xx; yüzdelikler birbirinden ayrı tonlar.
  const fixedColors = new Map(Object.entries(ROLE_COLORS).map(([n, c]) => [n, resolveVar(c)]));
  const inboundName = `Inbound (${service})`;
  const chart = (title: string, id: string, tpl: LegendTpl, unit: string, scale = 1, extra?: { id: string; tpl: LegendTpl }[], note?: string, ref?: string) => {
    // Rol grafikleri (2xx…, p50…) ve karşılaştırma çizgisi kendi sırasında; route / downstream serileri büyükten küçüğe.
    const own = relabel(data[id], tpl, scale);
    const series = [
      ...(/By|^dErr/.test(id) ? largestFirst(own) : own),
      ...(extra ?? []).flatMap(e => largestFirst(relabel(data[e.id], e.tpl, scale))),
    ];
    const names = series.map(x => x.groupKey[0]);
    const inherited = /^err[45]/.test(id) ? inheritedColors(names, rateColors, n => n.replace(/^\d+ /, ''))
      : id === 'dErrTypes' ? inheritedColors(names, downColors, n => n.split(' · ')[0]) : null;
    return <HttpChartPanel title={title} series={series} unit={unit} stepSec={step} loading={pending(id)} failed={!!res.error(id)} syncKey="svc-http" xRange={xRange} onZoom={onZoom} onZoomReset={onZoomReset} legendKey={`svc-http:${family.kind}:${id}`} note={note} onExpandClick={expandOf(id)}
      flat namePrefix={namePrefix} dashedNames={ref ? new Set([ref]) : undefined} seriesColors={ref ? new Map([[ref, resolveVar('var(--text)')]]) : inherited?.size ? inherited : fixedColors} />;
  };
  const bars = (title: string, rows: BarRow[], fmt: (v: number) => string, loading: boolean, failed: boolean) => (
    <div>
      <FlatTitle>{title}</FlatTitle>
      {loading ? <Spinner /> : rows.length === 0 ? <NoSeries failed={failed} /> : <RankBars rows={rows} fmt={fmt} colorOf={l => downColors.get(l)} />}
    </div>
  );
  const table = (dt: typeof inDt, prefix: string, keys: string[], loadingId: string) => (
    <div className="table-wrap">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} />
        <tbody>
          {dt.sortedRows.length === 0
            ? <DataTableState dt={dt} {...(pending(loadingId) ? { kind: 'loading' as const } : res.error(loadingId) ? { kind: 'error' as const, error: res.error(loadingId), onRetry: res.retry } : { kind: 'empty' as const, message: t('hm.noData', lang) })} />
            : dt.sortedRows.map(r => (
              <tr key={keys.map(k => r[k]).join('|')}>
                {/* v0.10.1425 — method hücresi atomdan (renk method'a göre); boş → soluk "—". gRPC: rpc_service düz mono (HTTP fiili değil). */}
                {keys.map(k => <DataTableCell key={k} dt={dt} col={k} row={r} value={String(r[k] ?? '')}>
                  {k === 'http_request_method'
                    ? (String(r[k] ?? '') ? <MethodBadge method={String(r[k])} neutral /> : <span className="cell-empty">—</span>)
                    : <span className="dt-trunc">{String(r[k] ?? '') || '—'}</span>}
                </DataTableCell>)}
                <DataTableCell dt={dt} col={`${prefix}Total`} row={r}>
                  <GaugeCell value={r[`${prefix}Total`]} max={maxOf(dt.sortedRows, `${prefix}Total`)} text={compact(r[`${prefix}Total`] as number)} />
                </DataTableCell>
                <DataTableCell dt={dt} col={`${prefix}Rps`} row={r}>{num(r[`${prefix}Rps`] as number | null, 2)}</DataTableCell>
                <DataTableCell dt={dt} col={`${prefix}Avg`} row={r}>{sec(r[`${prefix}Avg`] )}</DataTableCell>
                <DataTableCell dt={dt} col={`${prefix}P95`} row={r}><ToneCell tone={latencyTone(r[`${prefix}P95`])}>{sec(r[`${prefix}P95`] )}</ToneCell></DataTableCell>
                <DataTableCell dt={dt} col={`${prefix}P99`} row={r}><ToneCell tone={latencyTone(r[`${prefix}P99`])}>{sec(r[`${prefix}P99`] )}</ToneCell></DataTableCell>
                <DataTableCell dt={dt} col={`${prefix}Err5`} row={r}><ToneCell tone={errorRatioTone(r[`${prefix}Err5`])}>{pct(r[`${prefix}Err5`] )}</ToneCell></DataTableCell>
                <DataTableCell dt={dt} col={`${prefix}Err4`} row={r}><ToneCell tone={errorRatioTone(r[`${prefix}Err4`])}>{pct(r[`${prefix}Err4`] )}</ToneCell></DataTableCell>
              </tr>
            ))}
        </tbody>
      </table>
    </div>
  );
  // v0.10.1258 — onSelect: dilim/lejant tıkı (route pastası route süzgecini uygular).
  const donut = (title: string, rows: BarRow[], id: string, colorOf?: (l: string) => string | undefined, onSelect?: (label: string) => void) => (
    <HttpDonutPanel title={title} rows={rows} loading={pending(id)} failed={!!res.error(id)} fmt={v => compact(v)} colorOf={colorOf} onSelect={onSelect} flat namePrefix={namePrefix} />
  );
  const tiles = { display: 'grid', gap: 12, gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))' };
  const sub = (title: string, body: ReactNode) => <><SubHead title={title} /><PairGrid>{body}</PairGrid></>;
  const tableHead = (title: string) => <SubHead title={title} right={t('hm.selRange', lang)} />;
  const by = (c: string, rt: string) => tf('hm.byRt', lang, { c, rt });
  const rt = T.RT.toLowerCase();
  // gRPC durum kodu dilimleri "14 UNAVAILABLE" adıyla (renk sınıftan).
  const statusRows = barsOf(data.statusCodes, FL.status, 20, lang).map(r => (grpc ? { ...r, label: statusCodeLabel(family, r.label) } : r));

  return (<>
    <section className="trio-card">
      {header}
      <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'flex-end', marginBottom: 12 }}>
        <SelectField label={family.routeTitle} value={fRoute} onChange={e => setRoute(e.target.value)}>
          <option value="">{t('podpage.all', lang)}</option>
          {opts.routes.map(r => <option key={r} value={r}>{r}</option>)}
        </SelectField>
        <SelectField label={family.methodTitle} value={fMethod} onChange={e => setMethod(e.target.value)}>
          <option value="">{t('podpage.all', lang)}</option>
          {opts.methods.map(m => <option key={m} value={m}>{m}</option>)}
        </SelectField>
        {!grpc && <InfraRoutesToggle />}
        {grpc && <Badge tone="info" title={tf('hm.grpcTitle', lang, { m: family.names.count.replace(/_count$/, '_*'), p: family.probe, u: family.unit, s: family.serverErr, c: family.clientErr })}>gRPC</Badge>}
        <HttpEnvScopeBand view={envScope} />
        <span className="field-hint trio-card__r">{T.source}</span>
      </div>

      <section aria-label={t('hm.sec.overview', lang)} style={tiles}>
        <HttpStat label={t('hm.total', lang)} value={compact(scalarOf(data.total))} title={num(scalarOf(data.total))} />
        <HttpStat label={uiT('ui.m.throughput')} value={`${num(scalarOf(data.rps), 2)} req/s`} accent="var(--text3)" spark={sparkValues(data.rps)} />
        <HttpStat label={T.err5} value={pct(scalarOf(data.err5))} tone={errorRatioTone(scalarOf(data.err5)) ?? 'ok'} accent="var(--text3)" spark={sparkValues(data.err5)} />
        <HttpStat label={T.err4} value={pct(scalarOf(data.err4))} tone={clientErrorTone(scalarOf(data.err4)) ?? 'ok'} accent="var(--text3)" spark={sparkValues(data.err4)} />
        <HttpStat label={uiT('ui.m.p95Latency')} value={sec(scalarOf(data.p95))} tone={latencyTone(scalarOf(data.p95)) ?? 'ok'} accent="var(--text3)" spark={sparkValues(data.p95)} />
        <HttpGauge label={`SLI: < ${fmtMs(500)}`} ratio={scalarOf(data.sli)} text={pct(scalarOf(data.sli))} tone={sliTone(scalarOf(data.sli)) ?? 'ok'} quiet />
      </section>
      <div className="field-hint">{t('hm.tileNote', lang)}</div>

      {tableHead(T.detail)}
      {table(inDt, 't', [FL.method, FL.route], 'tTotal')}

      {sub(t('hm.sec.traffic', lang), <>
        {chart(by(t('ep.chart.rate', lang), rt), 'rateByRoute', MR, 'req/s')}
        {donut(tf('hm.reqDist', lang, { rt }), barsOf(data.topRoutes, FL.route, 10, lang), 'topRoutes', l => routeColors.get(l),
          r => setRoute(fRoute === r ? '' : r))}
        {chart(T.cls, 'statusClass', '{{cls}}', 'req/s')}
        {donut(t('hm.statusCodes', lang), statusRows, 'statusCodes', statusCodeColor)}
      </>)}
      {sub(t('hm.sec.latency', lang), <>
        {chart(t('hm.latPct', lang), 'p50', 'p50', 's', 1,
          [{ id: 'p90', tpl: 'p90' }, { id: 'p95', tpl: 'p95' }, { id: 'p99', tpl: 'p99' }], httpQuantileNote(lang))}
        {chart(by(uiT('ui.m.p95Latency'), rt), 'p95ByRoute', MR, 's')}
      </>)}
      {sub(t('hm.sec.errors', lang), <>
        {chart(by(T.err5Chart, rt), 'err5ByRoute', SMR, 'req/s')}
        {chart(by(T.err4Chart, rt), 'err4ByRoute', SMR, 'req/s')}
      </>)}
    </section>

    {!grpc && (
      <section className="trio-card">
        <h2 className="trio-card__h">{t('hm.down', lang)}<span className="trio-card__n">{tf('hm.downDeps', lang, { s: service })}</span></h2>
        <div style={tiles}>
          <HttpStat label={uiT('ui.m.downstreamRps')} value={`${num(scalarOf(data.dRps), 2)} req/s`} accent="var(--text3)" spark={sparkValues(data.dRps)} />
          <HttpStat label={t('hm.downErr', lang)} value={pct(scalarOf(data.dErr))} tone={errorRatioTone(scalarOf(data.dErr)) ?? 'ok'} accent="var(--text3)" spark={sparkValues(data.dErr)} />
          <HttpStat label={uiT('ui.m.downstreamP95')} value={sec(scalarOf(data.dP95))} tone={latencyTone(scalarOf(data.dP95)) ?? 'ok'} accent="var(--text3)" spark={sparkValues(data.dP95)} />
          <HttpStat label={t('hm.connErr', lang)} value={num(scalarOf(data.dConnErr))} tone={(scalarOf(data.dConnErr) ?? 0) > 0 ? 'err' : 'ok'} />
        </div>
        {tableHead(t('hm.downSum', lang))}
        {table(outDt, 'dt', ['http_request_method', 'server_address'], 'dtTotal')}
        {sub(t('hm.sec.traffic', lang), <>
          {chart(by(t('ep.chart.rate', lang), 'downstream'), 'dRateByAddr', '{{server_address}}', 'req/s')}
          {bars(t('hm.downSvcs', lang), barsOf(data.dBars, 'server_address', 30, lang), v => `${num(v, 2)} req/s`, pending('dBars'), !!res.error('dBars'))}
        </>)}
        {sub(t('hm.sec.latency', lang), <>
          {chart(by(uiT('ui.m.p95Latency'), 'downstream'), 'dP95ByAddr', '{{server_address}}', 's')}
          {chart(t('hm.inVsDown', lang), 'p95', inboundName, 's', 1, [{ id: 'dP95ByAddr', tpl: '{{server_address}}' }], undefined, inboundName)}
        </>)}
        {sub(t('hm.sec.errors', lang), <>
          {chart(by(t('hm.errRate', lang), 'downstream'), 'dErrByAddr', '{{server_address}}', '%', 100)}
          {chart(t('hm.errTypes', lang), 'dErrTypes', '{{server_address}} · {{error_type}}', 'req/s')}
        </>)}
      </section>
    )}
  </>);
}
