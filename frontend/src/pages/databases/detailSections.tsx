import { ErrRate } from '@/components/coremetry/ErrRate';
import { lazy, Suspense, useMemo, useState, type ComponentProps, type KeyboardEvent } from 'react';
import { useT, useLang, tf, t as tKey, type Lang } from '@/lib/i18n';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); 2026-12-18 satır linki
import { rowClickHandlers } from '@/lib/utils';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { ChartHeadSlot, SeriesKey } from '@/components/coremetry/SeriesKey';
import { useChartExplore } from '@/lib/chart/useChartExplore';
import type { SpanChartAgg } from '@/pages/explore/spanChartHref';
import { Link, useLocation, useNavigate } from 'react-router';
import { backHref } from '@/lib/navHref';
import { Turtle } from 'lucide-react';
import { emitCosreQuestion } from '@/components/ai/aiEvents';
import { AskCosreButton } from '@/components/ai/AskCosreButton';
import { useCopilotEnabled } from '@/components/ai/useCopilotEnabled';
import { Card, PanelTitle, StatTile } from '@/components/ui';
import { Button } from '@/components/shadcn/button';
import { HelpTip } from '@/components/coremetry/HelpTip'; // 2026-12-19 (D4)
import { Spinner } from '@/components/Spinner';
import { QueryError } from '@/components/QueryError';
import { LazyMount } from '@/components/LazyMount';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { errorTone } from '@/lib/format/tone';
import { dbTracesHref } from '@/lib/pivotHref';
import { logsHref } from '@/lib/logsUrl';
import { fmtNum } from '@/lib/utils';
import { OraclePanel } from '@/features/dependencies/panels/OraclePanel';
import { PostgresPanel } from '@/features/dependencies/panels/PostgresPanel';
import { MySQLPanel } from '@/features/dependencies/panels/MySQLPanel';
import { RedisPanel } from '@/features/dependencies/panels/RedisPanel';
import type {
  DBCallerBreakdown, DBDetail, DBDetailTrend, SlowQueryRow, SpanMetricSeries, TimeRange,
  SecondTrend,
} from '@/lib/types';
import { RED_CHART_HEIGHT, redSeriesColor } from '@/lib/chart/redChart';
import { dbTrendPanelTitle } from './trendBucket';
import { secondSeries } from '@/lib/secondTrend';
import { dbTrendGrid, dbTrendBridgeBuckets, type DbTrendGrid } from './trendGrid';
import type { DatabaseRef } from './databaseParam';
import { encodeRange } from '@/lib/urlState';
import { addressScopeNotice } from './addressScope';
import { errRatePpDelta } from './errRateDelta';
import { TrendDelta } from '@/components/TrendDelta';
import type { PhysicalAddrs } from '@/lib/types';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// detailSections — the /database page's body (v0.9.1366).
//
// PROMOTED, not copied. `pages/endpoints/detailSections.tsx:24-31` is the
// working precedent and this file is its sibling: the sections that were
// inlined in `pages/DatabaseDetail.tsx` moved here whole. Behaviour is
// unchanged section by section; what changed is that there is now ONE body
// with a name, instead of a page-length return tree.
//
// ── "ÇEKMECE VE TAM SAYFA AYNI ANDA" — KARAR (denetim §5.3(3)) ───────────
//
// Soru: bir veritabanı hem çekmece hem sayfa olarak yaşarsa ne paylaşılır?
// CEVAP, DB İÇİN: yaşamıyor — ve bu HEAD'de yeniden ölçüldü, denetimin
// sözüne güvenilmedi. `features/dependencies/DetailDrawer.tsx`in
// `kind === 'db'` dalı ÇALIŞMA ZAMANINDA ERİŞİLEMEZ:
// `DependenciesTable` `isOpen = !rowHref && …` hesaplıyor (v0.10.1414'e dek
// `onRowNavigate`) ve
// /databases'in İKİ mount noktası da (`Databases.tsx:339`, `:381`)
// `rowHref` geçiyor. Geçen tek gerçek tüketici `/messaging`
// (`Messaging.tsx:214`, `kind="queue"`, kontrollü kip). Yani db tarafında
// çekmece v0.9.840'ta emekli oldu; ikisi AYNI ANDA açık OLAMAZ.
//
// Bu yüzden buradaki sözleşme KAPSAYICI değil, SÖZ DAĞARCIĞI:
//
//   · Bölümler `mode` prop'u TAŞIMAZ ve kabuk hakkında hiçbir şey bilmez.
//     Bir varlık ileride gerçekten iki yüzeyde birden yaşarsa (denetim
//     F4.4, /messaging'in tam sayfaya terfisi), aynı bölümler İKİ AYRI
//     kabuğa sarılır — çekmece kabuğu `onClose` + odak tuzağı + `?open=`
//     yazar, sayfa kabuğu başlık + breadcrumb + PageShell yazar. İki kabuğu
//     tek bileşende `mode` prop'uyla birleştirmek, §6.1'in DÖRT ısırığının
//     (v0.9.256 / 821 / 846 / 873) tam olarak geldiği yerdir.
//   · VERİ ÇEKİMİ SAYFADA DURUR. Bölüm saf çizer; sorgu durumları
//     (`pending`/`error`/`rows`) prop olarak iner. Denetimin §1.4(b)
//     çözümü — daraltılmış bir uç eklenirse değişen tek yer sayfa olur.
//   · URL SAHİPLİĞİ: ebeveyn AÇILIŞ parametresini sahiplenir (`?stmt=`),
//     bölüm yalnız KENDİ alt-eksenini. Bugün hiçbir bölümün alt-ekseni yok,
//     o yüzden hiçbiri `useSearchParams` çağırmıyor — ihtiyaç kanıtlanmadan
//     API büyütülmüyor (`coremetry/PageShell.tsx:35-38`).
//
// KAPSAM DIŞI, bilinçli: `Stat` üçlüsünün birleştirilmesi (üçü bayt-bayt
// DEĞİL — `slowqueries/StmtDetailDrawer.tsx:169`de `minWidth: 0` ve
// `textTransform` YOK, birleştirme onun görünümünü DEĞİŞTİRİR) ve dört
// `CallersTable` nüshasının tek gövdeye inmesi (kolonlar gerçekten farklı,
// `Impact` iki ayrı anlamda: burada istemci hesabı, endpoints'te sunucudan
// gelen `sharePct`). İkisi de mockup ister; buraya taşınırken AYNEN
// kopyalandılar.
const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

/** "Tüm sorgular" adresi: başlıktaki düğme ve karttaki bağlantı aynı yere, aynı aralıkla gider. */
const allStatementsHref = (refObj: DatabaseRef, search: string) => backHref(
  `/databases/slow-queries?dbsys=${encodeURIComponent(refObj.system)}${refObj.dbName ? `&dbname=${encodeURIComponent(refObj.dbName)}` : ''}`,
  search);

// ── kimlik başlığı ───────────────────────────────────────────────────────

/**
 * DatabaseIdentityHeader — engine rozeti, ad, instance, pivotlar ve KAPSAM
 * satırı. Kapsam satırı v0.9.821'in dürüstlüğü: boş bir `db.name` GERÇEK
 * bir hâl ("bu instance üzerindeki her veritabanı"), eksik bir değer değil.
 */
export function DatabaseIdentityHeader({ refObj, env, range, physicalAddrs }: {
  refObj: DatabaseRef;
  env: string;
  range: TimeRange;
  /** v0.10.19 (F0.8) — ölçülmüş fiziksel adres kümesi; yoksa beyan yok. */
  physicalAddrs?: PhysicalAddrs;
}) {
  const tr = useT(); // v0.10.1525 — "All statements" / "Tüm sorgular"
  const lang = useLang();
  const cosreOn = useCopilotEnabled();
  // v0.10.19 — `instance` bir MAKİNE DEĞİL, peer.service etiketi. Aynı
  // etiketi paylaşan adresler MV'de tek satıra çöküyor ve Scope satırı
  // bunu söylemiyordu (addressScope.ts).
  const addrNotice = addressScopeNotice(physicalAddrs, refObj.instance);
  const { search } = useLocation();
  return (
    <>
      <div style={{
        display: 'flex', alignItems: 'center', gap: 10,
        flexWrap: 'wrap', marginBottom: 4,
      }}>
        {/* 2026-12-18 (tur 2, madde 1) — sistem rozeti nötr (b-info mavi
            teknoloji adına renk veriyordu; renk yalnız sapan değerde). */}
        <span className="badge b-gray" style={{ fontSize: 10, textTransform: 'uppercase' }}>
          {refObj.system}
        </span>
        <span className="mono" style={{ fontSize: 15, fontWeight: 600 }}>
          {refObj.dbName || refObj.instance}
        </span>
        <span className="badge b-gray mono" style={{ fontSize: 10 }}
          title={tKey('dbDetail.instanceTip', lang)}>
          {refObj.instance}
        </span>
        {refObj.source === 'receiver' && (
          <span className="badge b-gray" style={{ fontSize: 10 }}
            title={tKey('dbDetail.viaReceiverTip', lang)}>
            {tKey('deps.viaReceiver', lang)}
          </span>
        )}
        {/* 2026-12-18 (D2) — sayfa env'e göre DARALMAZ; rozet bunu söyler
            (eski "env=X" daraltılmış sayfa gibi okunuyordu). */}
        {env && (
          <span className="badge b-gray" style={{ fontSize: 10 }}
            title={tf('dbDetail.envTip', lang, { env })}>
            {tf('dbDetail.envBadge', lang, { env })}
          </span>
        )}
        {/* Bağlantı düğmeleri EndpointDetail ile aynı ve CoSRE düğmesiyle aynı boyda. */}
        <span style={{ marginLeft: 'auto', display: 'flex', alignItems: 'center', gap: 8, fontSize: 12 }}>
          {/* Operatör, 2026-12-31: veritabanı için hazır açıklama türü yok; soru sohbete yazılır, operatör gönderir (pod emsali). */}
          {cosreOn === true && (
            <AskCosreButton title={tr('ai.askCosreDatabaseHint')}
              onClick={() => emitCosreQuestion(l => tf('dbDetail.ask.q', l, { db: refObj.dbName || refObj.instance, system: refObj.system, instance: refObj.instance }))} />
          )}
          <Button asChild variant="secondary" size="sm"><Link
            to={allStatementsHref(refObj, search)}>
            <Turtle size={13} strokeWidth={1.75} /> {tr('stmt.allStatements')} →
          </Link></Button>
          <Button asChild variant="secondary" size="sm"><Link
            to={dbTracesHref({
              window: range, system: refObj.system,
              instance: refObj.instance, dbName: refObj.dbName || undefined,
            })}>{tKey('dbDetail.traces', lang)} →</Link></Button>
        </span>
      </div>

      {/* SCOPE LINE — the drawer's v0.9.821 honesty, carried over. An
          empty db.name is a real state, not a missing value, and it
          means something much wider than the row label suggests. */}
      <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 12 }}>
        {tKey('dbDetail.scope', lang)}{' '}
        <span className="mono" style={{ color: 'var(--text2)' }}>
          {refObj.system} / {refObj.instance}
        </span>
        {refObj.dbName
          ? <> · {tKey('dbDetail.scopeDb', lang)} <span className="mono" style={{ color: 'var(--text2)' }}>{refObj.dbName}</span></>
          : <> · {tKey('dbDetail.scopeAll', lang)}</>}
        {/* v0.10.19 (F0.8) — ADRES KAPSAMI. Yalnız ÖLÇÜLDÜYSE çıkar;
            ölçülmemiş bir sonucu "tek adres" diye okumak tekilliği
            yanlış yere iddia etmek olurdu. */}
        {addrNotice && (
          <> · <span
            className={addrNotice.multiple ? 'badge b-warn' : 'badge b-gray'}
            style={{ fontSize: 10 }}
            title={addrNotice.detail}>
            {addrNotice.label}
          </span></>
        )}
      </div>
    </>
  );
}

// ── altın-sinyal şeridi ──────────────────────────────────────────────────

/**
 * DatabaseSignalStrip — sekiz karo, `/api/databases/detail` payload'ından.
 *
 * v0.10.1025 (Databases dilim 3, Dynatrace "compare with previous period"
 * karşılığı) — `d.hasPrior` iken karolar bir önceki pencereye (aynı sayıda
 * 5 dk kova; canlı pencerede prior SAYAÇLARI sunucuda dolu kısma oranlı —
 * priorScale) göre fark taşır. Prior sunucuda her istekte hesaplanır
 * (toggle / URL paramı yok); hasPrior false (prior okunamadı, MV ufkunun ya
 * da MV kapsamasının dışında, o pencerede çağrı yok) iken karolar bugünküyle
 * BİREBİR aynı çizilir.
 *
 * Tür kuralı Endpoints/ifade detayıyla aynı: çağrı ve toplam süre neutral
 * (fazla trafik kendi başına kötü değil), hata ve gecikme lowerBetter.
 * Err rate YÜZDE PUAN farkı gösterir (errRateDelta.ts gerekçesi). Bütün
 * karolar `zeroPrior="was-zero"`: burada kıyaslanan bir TOP-N listesi yok,
 * "listede yeni" cümlesi yanlış olurdu. Renk yalnız kötüleşen değerde
 * (K5/T9) — TrendDelta ve PpDelta bu kuralı kendileri uygular.
 */
export function DatabaseSignalStrip({ d, refObj, range }: {
  d: DBDetail;
  /** 2026-12-18 (tur 2, madde 5) — karo içi trace bağlantıları için kimlik + pencere. */
  refObj?: DatabaseRef;
  range?: TimeRange;
}) {
  const lang = useLang();
  // 2026-12-18 (tur 2, madde 5) — "P99'dan yavaş çağrılar": bu DB'nin span'i
  // P99'un altına inmeyen trace'ler (süre yüklemi span düzeyinde, en yavaş
  // önce). Yalnız ölçülmüş bir P99 ve çağrı varken: aksi hâlde bağlantı boş
  // bir listeye inerdi. Hata karosu aynı yoldan hasError ile.
  const p99Floor = Math.floor(d.p99DurationMs);
  const slowHref = refObj && range && d.spanCount > 0 && p99Floor > 0
    ? dbTracesHref({ window: range, system: refObj.system, instance: refObj.instance,
        dbName: refObj.dbName || undefined, minMs: p99Floor, sort: 'duration' })
    : null;
  const errHref = refObj && range && d.errorCount > 0
    ? dbTracesHref({ window: range, system: refObj.system, instance: refObj.instance,
        dbName: refObj.dbName || undefined, hasError: true })
    : null;
  const cmp = d.hasPrior === true;
  // v0.10.1025 (inceleme R5) — current pencerede HİÇ çağrı yoksa gecikme
  // ölçülmemiştir: "0.0 ms" bir ölçüm değil, yokluk. Ona karşı çizilen
  // "↓100%" bir iyileşme gibi okunuyordu. Gecikme farkları (Avg/P50/P95/P99)
  // o hâlde çizilmez; Calls / Errors farkı (trafik kesildi) kalır.
  const measured = d.spanCount > 0;
  // Aynı gerekçe değerin kendisine de uygulanır: çağrı yokken oran ve süre "—", 0 değil.
  const ms = (v: number | undefined) => (measured ? duration(v, lang) : '—');
  const cmpLatency = cmp && measured;
  const priorTotal = (d.priorSpanCount ?? 0) * (d.priorAvgDurationMs ?? 0);
  // R1 — sayaçlar canlı pencerenin dolu kısmına oranlandıysa açıklama
  // satırı bunu SÖYLER (sunucu priorScale < 1 gönderir).
  const scaled = cmp && d.priorScale !== undefined && d.priorScale > 0 && d.priorScale < 1;
  return (
    <>
      <div style={{
        display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(104px, 1fr))',
        gap: 8, marginBottom: cmp ? 6 : 14,
      }}>
        <StatTile label={tKey('dbDetail.tile.calls', lang)}>
          {fmtNum(d.spanCount)}
          {cmp && <TrendDelta cur={d.spanCount} prior={d.priorSpanCount} kind="neutral" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label={tKey('dbDetail.tile.errors', lang)}>
          {fmtNum(d.errorCount)}
          {cmp && <TrendDelta cur={d.errorCount} prior={d.priorErrorCount} kind="lowerBetter" zeroPrior="was-zero" />}
          {errHref && <Link className="dep-tile-link" data-testid="db-err-traces" to={errHref}>{tKey('dbDetail.errTraces', lang)} →</Link>}
        </StatTile>
        <StatTile label={tKey('dbDetail.tile.errRate', lang)}
          tone={measured ? errorTone(d.errorRate) : undefined}>
          {measured ? percent(d.errorRate, lang, { from: 'pct' }) : '—'}
          {cmpLatency && d.priorErrorRate !== undefined && <PpDelta cur={d.errorRate} prior={d.priorErrorRate} />}
        </StatTile>
        <StatTile label={tKey('dbDetail.tile.avg', lang)}>
          {ms(d.avgDurationMs)}
          {cmpLatency && <TrendDelta cur={d.avgDurationMs} prior={d.priorAvgDurationMs} kind="lowerBetter" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label="P50">
          {ms(d.p50DurationMs)}
          {cmpLatency && d.p50DurationMs !== undefined
            && <TrendDelta cur={d.p50DurationMs} prior={d.priorP50DurationMs} kind="lowerBetter" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label="P95">
          {ms(d.p95DurationMs)}
          {cmpLatency && d.p95DurationMs !== undefined
            && <TrendDelta cur={d.p95DurationMs} prior={d.priorP95DurationMs} kind="lowerBetter" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label="P99">
          {ms(d.p99DurationMs)}
          {cmpLatency && <TrendDelta cur={d.p99DurationMs} prior={d.priorP99DurationMs} kind="lowerBetter" zeroPrior="was-zero" />}
          {slowHref && <Link className="dep-tile-link" data-testid="db-slow-traces" to={slowHref}
            title={tf('dbDetail.slowTracesTip', lang, { ms: duration(p99Floor, lang) })}>{tKey('dbDetail.slowTraces', lang)} →</Link>}
        </StatTile>
        {/* Total time — the mockup's extra tile, and the number
            that actually ranks a database against its siblings:
            calls × avg is the wall-clock this DB cost the fleet
            inside the window. v0.10.1025 — prior aynı çarpım, neutral:
            daha çok toplam süre daha çok iş de olabilir. */}
        <StatTile label={tKey('dbDetail.tile.total', lang)}>
          {duration(d.spanCount * d.avgDurationMs, lang)}
          {cmp && <TrendDelta cur={d.spanCount * d.avgDurationMs} prior={priorTotal} kind="neutral" zeroPrior="was-zero" />}
        </StatTile>
      </div>
      {/* Karşılaştırmanın NEYE karşı olduğu tek satır; yeni kart yok.
          hasPrior yokken hiçbir şey basılmaz — her zaman duran bir
          açıklama, delta'sız karoların yanında yalan olurdu.
          v0.10.1025 (R1) — "eşit uzunluktaki" iddiası kalktı: prior N tam
          kovadır, canlı current ise son kovası dolmamış bir pencere. Doğru
          cümle "bir önceki pencere"; sayaçlar oranlandıysa o da yazılır. */}
      {cmp && (
        <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 14 }}>
          {tKey('dbDetail.cmp', lang)}
          {scaled && tKey('dbDetail.cmpScaled', lang)}
        </div>
      )}
    </>
  );
}

/**
 * PpDelta — Err rate karosunun yüzde-puan farkı (v0.10.1025). Karar
 * errRatePpDelta'da (saf, testli); burası yalnız çizer. Renk yalnız
 * kötüleşmede (--err), diğer her durum nötr.
 */
function PpDelta({ cur, prior }: { cur: number; prior: number }) {
  const lang = useLang();
  const pp = errRatePpDelta(cur, prior);
  if (!pp) return null;
  return (
    <span data-pp-delta={pp.worse ? 'worse' : 'neutral'} style={{
      marginLeft: 4, fontSize: 9,
      color: pp.worse ? 'var(--err)' : 'var(--text2)',
      fontFamily: 'var(--font-mono)',
      // R6b — 104 px'lik karoda "pp" tek başına alt satıra düşmesin.
      whiteSpace: 'nowrap',
    }}
      title={tf('dbDetail.ppTip', lang, { prior: percent(prior, lang, { from: 'pct' }) })}>
      {pp.text}
    </span>
  );
}

// ── üç seri kartı ────────────────────────────────────────────────────────

/** v0.10.2689 — RED kartı: eksen 0'dan, tek seride lejant düğmesi yok, çok seride renk anahtarı başlıkta, tık → Explore. */
function TrendCard({ exploreHref, ...p }: ComponentProps<typeof CorePanelMultiLazy> & { exploreHref?: string }) {
  const many = p.items.length > 1;
  return (
    <div className="red-card">
      <CorePanelMultiLazy {...p} zeroBase hideLegend={!many} {...useChartExplore(exploreHref)} />
      {many && <ChartHeadSlot><SeriesKey items={p.items.map(i => ({ name: i.name, color: i.color }))} /></ChartHeadSlot>}
    </div>
  );
}

/**
 * DatabaseTrendCards — Calls/s · Error % · süre (Avg · P99).
 *
 * v0.10.1095 — kaynak artık TEK veritabanının trend ucu
 * (`/api/databases/detail/trend`): ≤ 3 sa pencerede db_summary_1m'den 1 dk
 * kova, üstünde db_summary_5m'den 5 dk (operatör kararı, DECISIONS
 * 2026-10-04). Eskiden filo geneli `/api/databases/trends` yükünün bu kimliğe
 * düşen satırıydı — 5 dk ızgarada 10 dakikalık bir olay tek nokta oluyordu.
 * Fetch hâlâ SAYFADA; başlık kova genişliğini söyler ("· 1 dk" / "· 5 dk").
 *
 * 2026-12-18 — kovalar pencere ızgarasına oturur (trendGrid.ts: çağrısız
 * kova Çağrı/s'te 0, Hata % ve sürede değersiz); Hata % ve süre panelleri
 * ≤ dbTrendBridgeBuckets(bucketSec) kovalık sessizliği köprüler (CorePanel
 * bridgeNullRuns; SIKI doktrinin bu iki panele özgü gevşetmesi, DECISIONS
 * 2026-12-18). Süre paneli Avg · P99.
 */
export function DatabaseTrendCards({ trend, seconds, pending, error, xRange, onZoom, onZoomReset, exploreHref }: {
  trend: DBDetailTrend | null | undefined;
  /** ≤ 10 dk pencerenin 1 saniyelik istek / hata sayısı; yoksa trend çizilir. */
  seconds?: SecondTrend | null;
  pending: boolean;
  /** Okuma düştü: "veri yok" değil, hata yazılır. */
  error?: string;
  xRange: { from: number; to: number };
  /** 2026-12-21 (operatör) — alan seçimi sayfanın aralığını daraltır, çift tık bir adım geri (Overview ile aynı). */
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  /** v0.10.2689 — grafiğe tık → aynı ölçü Explore'da. */
  exploreHref?: (aggs: readonly SpanChartAgg[]) => string;
}) {
  const lang = useLang();
  const grid = useMemo(
    () => dbTrendGrid(trend?.points, trend?.bucketSec, xRange.from, xRange.to, trend?.settledToSec),
    [trend, xRange.from, xRange.to]);
  const bucketSec = trend?.bucketSec;
  const sec = useMemo(() => secondSeries(seconds), [seconds]);
  const panels = useMemo(() => {
    const one = (name: string, pts: DbTrendGrid['calls']): SpanMetricSeries[] =>
      [{ groupKey: [name], points: pts }];
    const calls = tKey('dbDetail.chart.calls', lang);
    const errors = tKey('dbDetail.chart.errors', lang);
    const bridge = dbTrendBridgeBuckets(bucketSec); // v0.10.2672 — 10 sn kovada 5 dk köprü
    return [
      { k: 'calls', title: calls, bucket: sec ? 1 : bucketSec, unit: 'reqps', bridge: undefined, aggs: ['rate'] as SpanChartAgg[],
        items: [{ name: calls, role: 'data' as const, color: redSeriesColor('calls'), series: one(calls, sec?.calls ?? grid.calls) }] },
      { k: 'errors', title: errors, bucket: sec?.errorPct ? 1 : bucketSec, unit: 'percent', bridge: sec?.errorPct ? undefined : bridge, aggs: ['error_rate'] as SpanChartAgg[],
        items: [{ name: errors, role: 'error' as const, series: one(errors, sec?.errorPct ?? grid.errors) }] },
      { k: 'duration', title: tKey('dbDetail.chart.duration', lang), bucket: bucketSec, unit: 'ms', bridge, aggs: ['avg', 'p99'] as SpanChartAgg[],
        // Avg · P99 (v0.10.2689, operatör: "P50 yerine average olsun"); P50 karoda ve tablolarda.
        items: ([[tKey('dbDetail.tile.avg', lang), 'avg', grid.avg], ['P99', 'p99', grid.p99]] as const)
          .map(([name, key, pts]) => ({ name, role: 'data' as const, color: redSeriesColor(key), series: one(name, pts) })) },
    ];
  }, [grid, lang, bucketSec, sec]);
  const empty = grid.calls.length === 0;
  return (
    <div className="ov-grid ov-charts-3 ov-mb red-cards">
      {panels.map(p => (
        <LazyMount key={p.k} minHeight={220}>
          <Suspense fallback={<div style={{ height: 220, display: 'grid', placeItems: 'center' }}><Spinner /></div>}>
            <TrendCard exploreHref={exploreHref?.(p.aggs)}
              title={dbTrendPanelTitle(p.title, p.bucket, lang)}
              storageKey={`database-detail-${p.k}`}
              height={RED_CHART_HEIGHT}
              unit={p.unit}
              xRange={xRange}
              bridgeNullRuns={p.bridge}
              onZoom={onZoom} onZoomReset={onZoomReset}
              // '-ms' = engine namespace (v0.9.789); one group so
              // the crosshair correlates the three.
              syncKey={msSyncKey('database-detail')}
              loading={empty && pending}
              error={empty ? error : undefined}
              emptyReason={empty ? tKey('dbDetail.chart.empty', lang) : undefined}
              items={p.items} />
          </Suspense>
        </LazyMount>
      ))}
    </div>
  );
}

// ── "Who calls this" ─────────────────────────────────────────────────────

/**
 * DatabaseCallersSection — "who calls this database", the panel /endpoint
 * copied in v0.9.839. Impact = calls × avg, the Elastic-APM reading the
 * drawer sorted by: a 200ms call made 10k times outweighs a 5s call made
 * twice for cumulative load on the backend.
 *
 * ── LOG PİVOTU NEDEN BURADA, BAŞLIKTA DEĞİL (v0.9.1367) ─────────────────
 *
 * Brief başlıkta, `dbTracesHref`in yanında bir "Logs →" istiyordu. Kod buna
 * itiraz ediyor ve itiraz ÖLÇÜLDÜ:
 *
 *   1. Bir veritabanının KENDİ logu YOK. Coremetry motor logu ingest etmiyor
 *      (waits & locks paneli tam bu yüzden v0.9.852'de söküldü). "Bu DB'nin
 *      logları" ancak "ona konuşanların logları" demek olabilir, ve bunu
 *      hangi çağırana atfettiğini SÖYLEMEYEN bir link yalan söyler.
 *   2. Çoklu çağıranı taşıyan taşınabilir bir log kapsamı YOK.
 *      `logstore.Filter` (internal/logstore/logstore.go:36) TEK bir
 *      `Service` alanı taşıyor — çoklu-servis kapsamı iki backend'de de
 *      ifade edilemiyor.
 *   3. ⚠ `q` ALAN SÖZDİZİMİ ES'E ÖZGÜ. ClickHouse tarafında serbest metin
 *      `multiSearchAnyCaseInsensitive(body, [?])` (clickhouse.go:310) —
 *      yani DÜZ BİR ALT DİZE. `q=service.name:"foo"` CH backend'inde
 *      body'de o literal metni arar ve boş döner. Instance adını `q`ya
 *      koyan bir başlık linki de aynı sınıfa girer: uygulama o adı log
 *      satırına yazmıyorsa link ÖLÜDÜR — v0.9.256/268'in iki kez ödenmiş
 *      hatası.
 *
 * Geriye kapsamı BELİRSİZ olmayan tek yer kalıyor: çağıranın kendi satırı.
 * `service` her iki backend'de de YAPISAL bir kolon yüklemi
 * (CH `service_name = ?`, ES servis alan fan-out'u), yani link taşınabilir.
 * Üstelik satır MV'den geliyor (`db_caller_summary_5m`) — tahmin değil,
 * ölçüm; yeni sorgu yok, ham `spans` yok, G6'ya dokunulmuyor.
 *
 * ⚠ Zaman payı BURADA İSTEMCİ HESABI (satırın payı, YÜKLENMİŞ satırların
 * toplamına göre); endpoints tarafında aynı kolon SUNUCUDAN gelen
 * `sharePct` ve paydası rotanın kendi toplamı. v0.9.1376'ya dek ikisinin
 * de başlığı `Impact`ti — aynı kelime iki ayrı büyüklüğün üstünde ve
 * hiçbirinin hangi büyüklük olduğunu söylemeden. Şimdi ikisi de `Time %`
 * ve PAYDALARI hücre başlıklarında yazılı; dört `CallersTable` nüshasının
 * tek gövdeye inmesi yine de bir mockup kararı, mekanik birleştirme
 * değil.
 */
export function DatabaseCallersSection({ callers, failed, onRetry, range, env, refObj }: {
  callers: DBCallerBreakdown[];
  /** Çağıran okuması düştü: boş tablo "çağıran yok" demez. */
  failed?: boolean;
  onRetry?: () => unknown;
  /** 2026-12-18 (tur 2, madde 5) — satırın trace pivotu bu kimlikle süzer. */
  refObj?: DatabaseRef;
  // v0.9.967 — the page window, so a caller pill opens the service on the
  // same slice these impact numbers were computed over.
  range: TimeRange;
  /** v0.9.1367 — paylaşılan log linkini dürüst tutar (env kapsamı taşınır). */
  env?: string;
}) {
  const lang = useLang();
  const total = useMemo(
    () => callers.reduce((s, c) => s + c.spanCount * c.avgDurationMs, 0),
    [callers]);
  const callerCols = useMemo(() => callerColsFor(lang), [lang]);
  const [all, setAll] = useState(false);
  const dt = useDataTable<DBCallerBreakdown>({
    storageKey: 'database-detail-callers',
    columns: callerCols,
    rows: callers,
    initialSort: { id: 'impact', dir: 'desc' },
  });
  return (
    <Card header={<PanelTitle sub={tKey('dbDetail.callers.sub', lang)}>{tKey('dbDetail.callers.title', lang)}</PanelTitle>}>
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {/* v0.10.954 — tablo standardı T12: boş durum tablonun İÇİNDE, başlık durur. */}
            {dt.sortedRows.length === 0 ? (
              <DataTableState dt={dt} {...(failed ? { kind: 'error', onRetry: () => { void onRetry?.(); } } as const
                : { kind: 'empty', message: tKey('dbDetail.callers.empty', lang) } as const)} />
            ) : (all ? dt.sortedRows : dt.sortedRows.slice(0, CALLERS_SHOW)).map((c, i) => {
              const impact = c.spanCount * c.avgDurationMs;
              return (
                <tr key={`${c.service}|${c.pod}|${i}`} className="cv-row">
                  <td title={c.service}>
                    <EntityLink to={{ kind: 'service', name: c.service, opts: { range, env } }} className="mono">
                      {c.service}
                    </EntityLink>
                    {/* v0.9.1367 — LOG PİVOTU. Trace pivotu sayfanın
                        başlığında zaten vardı (dbTracesHref); eksik olan
                        buydu. Kolon EKLENMİYOR: glif, v0.9.257'nin
                        emsali ("bir tık ötedeki eylem, bir kolon
                        harcamadan görünür olur"). */}
                    <Link to={logsHref({ window: range, service: c.service, env })}
                      aria-label={tf('dbDetail.callers.logsAria', lang, { svc: c.service })}
                      title={tf('dbDetail.callers.logsTip', lang, { svc: c.service })}
                      className="dep-row-pivot">
                      ≡ {tKey('dbDetail.callers.logs', lang)}
                    </Link>
                    {/* 2026-12-18 (tur 2, madde 5) — bu çağıranın BU veritabanına
                        yaptığı çağrıların trace'leri (service = çağıran, DB
                        kimliği süzgeçte; DB span'i çağıranın client span'i). */}
                    {refObj && (
                      <Link to={dbTracesHref({ window: range, system: refObj.system, instance: refObj.instance,
                          dbName: refObj.dbName || undefined, service: c.service })}
                        data-testid="caller-traces"
                        aria-label={tf('dbDetail.callers.tracesAria', lang, { svc: c.service })}
                        title={tf('dbDetail.callers.tracesAria', lang, { svc: c.service })}
                        className="dep-row-pivot">
                        ↗ {tKey('dbDetail.callers.traces', lang)}
                      </Link>
                    )}
                  </td>
                  {c.cluster && c.namespace ? (
                    <DataTableCell dt={dt} col="pod" row={c} title={c.pod}>
                      <EntityLink to={{ kind: 'pod', ref: { pod: c.pod, cluster: c.cluster, namespace: c.namespace, service: c.service, range: encodeRange(range) } }}>{c.pod}</EntityLink>
                    </DataTableCell>
                  ) : <DataTableCell dt={dt} col="pod" row={c} value={c.pod} />}
                  <DataTableCell dt={dt} col="calls" row={c} value={fmtNum(c.spanCount)} />
                  <DataTableCell dt={dt} col="errRate" row={c}>
                    <ErrRate pct={c.errorRate}>
                      {percent(c.errorRate, lang, { from: 'pct' })}
                    </ErrRate>
                  </DataTableCell>
                  <DataTableCell dt={dt} col="p95" row={c}
                    value={c.p95DurationMs === undefined ? null : duration(c.p95DurationMs, lang)} />
                  <DataTableCell dt={dt} col="impact" row={c}
                    title={tKey('dbDetail.callers.shareTip', lang)}
                    value={total > 0 ? percent(impact / total, lang, { from: 'ratio' }) : '—'} />
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {dt.sortedRows.length > CALLERS_SHOW && (
        <Button variant="link" size="xs" onClick={() => setAll(v => !v)}>
          {all ? tKey('pods.less', lang) : tf('pods.all', lang, { n: dt.sortedRows.length })}
        </Button>
      )}
    </Card>
  );
}

// ── "Top statements" ─────────────────────────────────────────────────────

/**
 * DatabaseStatementsSection — bu DB'ye daraltılmış ifade listesi.
 *
 * Sorgu durumu prop olarak iniyor (fetch sayfada); satırın adresi
 * `hrefOf`tan geliyor çünkü ifade adresinin (pencere dahil) sahibi ebeveyn
 * (denetim §5.3(2)). 2026-12-18 (D4) — liste sayfası gibi gerçek bağlantı:
 * ifade hücresi <Link>, satırın boş yeri rowClickHandlers (Ctrl/⌘/orta tık
 * yeni sekme), klavye Enter/boşluk aynı adrese.
 */
interface StatementsProps {
  refObj: DatabaseRef;
  /** 2026-12-18 (tur 2, madde 4) — sıralama merceği (?stmtLens): toplam süre /
   *  hata / P99. Satırlar sayfadan, merceğe göre sunucu sırasıyla iner. */
  lens?: DbStmtLens;
  onLensChange?: (l: DbStmtLens) => void;
  rows: SlowQueryRow[] | undefined;
  pending: boolean;
  error: boolean;
  /**
   * `undefined` HATA YOKLUĞU DEĞİL: hata Error değilse (bir string
   * fırlatıldıysa) mesaj gerçekten yok ve `QueryError` kendi genel
   * metnini yazar. İki alanı tek bir `Error | null`a katlamak, o dalda
   * uydurma bir mesaj basmak olurdu — çıktı bugünküyle aynı kalmıyordu.
   */
  err?: unknown;
  onRetry: () => void;
  hrefOf: (r: SlowQueryRow) => string | null;
}

export function DatabaseStatementsSection(p: StatementsProps) {
  const { refObj, rows, error, err, onRetry, lens = 'total', onLensChange } = p;
  const lang = useLang();
  const { search } = useLocation();
  const title = tKey('dbDetail.stmt.title', lang);
  return (
    // v0.9.961 (UX denetimi G6/Ö11) — KAPSAM BEYANI. Bu panel instance'ı
    // HİÇ filtrelemiyor: sorgu yalnız (db_system, db_name) ile gidiyor ve
    // API imzasında instance yok. Sayfanın Scope satırı ise instance
    // vadediyor. Aynı motordan iki instance'lı bir kurulumda operatör DİĞER
    // makinenin ifadesini bu makineye atfediyordu. Tam düzeltme (uca
    // opsiyonel instance) OPERATÖR KARARIYLA kapsam dışı — G6, "bugünkü
    // kapsamla yaşa" (MV cerrahisi = 90g statement geçmişi feda). v0.9.821'in
    // aynı sayfadaki emsali gibi, kapsam ÖNCE söyleniyor.
    // 2026-12-19 (tasarım turu D4) — kapsam cümlesi başlığın yanında iki satıra taşıyordu; içerik aynen
    // HelpTip balonunda (ekran okuyucu düğmenin adı olarak okur).
    // 2027-01-02 — veritabanı adı yokken liste motorun tamamı: bunu başlık da söyler.
    <Card header={
      <PanelTitle sub={<HelpTip text={tf('dbStmt.detailSub', lang, { db: refObj.dbName || tKey('dbStmt.everyDb', lang), sys: refObj.system })} />}>
        {refObj.dbName ? title : `${title} · ${tf('dbDetail.stmt.allOf', lang, { sys: refObj.system })}`}
      </PanelTitle>
    }>
      {/* v0.9.865 (tutarlılık denetimi MT1) — hata dalı HİÇ YOKTU:
          sorgu 500'lediğinde kart gövdesi bomboş kalıyordu (ne
          iskelet, ne mesaj), yani "bu pencerede pahalı ifade yok"
          diye okunuyordu. v0.10.954 — satır yokken hata tablonun
          içinde (tableState); bu kutu yalnız eski satırların üstünde. */}
      {error && (dbStmtLensRows(rows, lens) ?? []).length > 0 && (
        <QueryError onRetry={onRetry} error={err}>
          {tKey('dbDetail.stmt.failed', lang)}
        </QueryError>
      )}
      {/* v0.10.1162 — bu liste ilk 10; tamamı (aranabilir, sayfalı, satır
          başına Traces bağlantılı) ifade sayfasında, aynı kapsamla. */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12, marginBottom: 6 }}>
        {onLensChange && (
          <SegmentedControl<DbStmtLens> size="sm" value={lens} onChange={onLensChange}
            aria-label={tKey('dbDetail.stmt.lens', lang)}
            options={[
              { value: 'total', label: tKey('dbDetail.stmt.lens.total', lang) },
              { value: 'errors', label: tKey('dbDetail.stmt.lens.errors', lang) },
              { value: 'p99', label: 'P99' },
            ]} />
        )}
        <Link to={allStatementsHref(refObj, search)} style={{ marginLeft: 'auto' }}>{tKey('stmt.allStatements', lang)} →</Link>
      </div>
      {/* `key`: tablo sırasını açılışta bir kez okur. Mercek değişince yeniden
          kurulmazsa eski merceğin sırasında kalır (P99 seçili, liste Toplam'a göre). */}
      <StatementsTable key={lens} {...p} lens={lens} />
    </Card>
  );
}

function StatementsTable({ refObj, rows, pending, error, err, onRetry, hrefOf, lens }: StatementsProps & { lens: DbStmtLens }) {
  const lang = useLang();
  const navigate = useNavigate();
  const allDbs = !refObj.dbName;
  // v0.9.874 (tutarlılık denetimi BT18) — kardeşi CallersCard primitifteydi,
  // bu tablo elle <thead>'liydi. Genişlikler eski <th style={{width}}>
  // değerlerinden AYNEN alındı; Statement kolonu esner.
  // Kolon kümesi merceğe göre: P95 ve Toplam hep durur; Hata ve P99 yalnız
  // kendi merceğinde (dar 340 px hücrede ifade metni sıkışmasın). Sıra kaydı
  // mercek başına ayrı (bir merceğin sırası öbürünü ezmesin).
  const cols = useMemo(() => dbDetailStmtCols(lang, lens, allDbs), [lang, lens, allDbs]);
  const lensRows = useMemo(() => dbStmtLensRows(rows, lens), [rows, lens]);
  const dt = useDataTable<SlowQueryRow>({
    // Veritabanı sütunlu hali ayrı anahtar: o sütuna göre sıra, sütunu olmayan sayfaya taşınmasın.
    storageKey: `database-detail-statements${allDbs ? '-alldb' : ''}${lens === 'total' ? '' : `-${lens}`}`, columns: cols,
    rows: lensRows ?? [], initialSort: { id: DB_STMT_LENS_SORT[lens], dir: 'desc' },
  });
  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur (eski üç kardeş dal, aynı öncelikle). Sunucu hata
  // metni satırda kalır; yeniden dene aynı onRetry. Satır VARKEN hata (eski
  // veriyle başarısız yenileme) eskisi gibi tablonun üstünde kutu — satırlar
  // kalır, hata gizlenmez.
  const tableState: Omit<DataTableStateProps<SlowQueryRow>, 'dt'> =
    pending ? { kind: 'loading', skeletonRows: 5 }
    : error ? { kind: 'error', onRetry, error: err }
    : {
        kind: 'empty',
        message: lens === 'errors'
          ? tKey('dbDetail.stmt.noErrors', lang)
          : tf('dbDetail.stmt.empty', lang, { scope: `${refObj.system}${refObj.dbName ? ` / ${refObj.dbName}` : ''}` }),
      };
  return (
    <div className="table-wrap">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} />
        <tbody>
          {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map((r, i) => {
            /* v0.10.933 (tablo standardı T2) — adressiz (stmtHash'siz) satır açılmaz:
               işaret yalnız açılan satıra; koşullu cursor yok.
               v0.10.943 (T7) — tam ifade ipucu satırdan onu gösteren hücreye.
               2026-12-18 (D4) — açılan satır gerçek link; klavye (Enter/boşluk) korunur. */
            const href = hrefOf(r);
            const go = () => { if (href) navigate(href); };
            return (
            <tr key={r.stmtHash ?? i}
              {...(href ? { ...rowClickHandlers(href, go), tabIndex: 0, onKeyDown: (e: KeyboardEvent<HTMLTableRowElement>) => {
                if (e.target !== e.currentTarget) return;
                if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); go(); }
              } } : {})}>
              <td className="mono"
                title={tf('dbDetail.stmt.rowTip', lang, { stmt: r.sampleStatement || r.statement, svc: r.service })}>
                {href
                  ? <Link to={href} onClick={stopRowClick} className="cell-link cell-link--block">{r.statement}</Link>
                  : r.statement}
              </td>
              {allDbs && (
                <DataTableCell dt={dt} col="dbName" row={r} title={r.dbName}>
                  {r.dbName || '—'}
                  {r.dbNameCount > 1 && (
                    <span className="dep-sec-note" title={tf('dbList.stmt.multiDb', lang, { n: r.dbNameCount })}> +{r.dbNameCount - 1}</span>
                  )}
                </DataTableCell>
              )}
              <DataTableCell dt={dt} col="calls" row={r} value={fmtNum(r.count)} />
              {lens === 'errors' && <DataTableCell dt={dt} col="errors" row={r} value={fmtNum(r.errorCount)} />}
              <DataTableCell dt={dt} col="p95" row={r} value={duration(r.p95Ms, lang)} />
              {lens === 'p99' && <DataTableCell dt={dt} col="p99" row={r} value={duration(r.p99Ms, lang)} />}
              <DataTableCell dt={dt} col="total" row={r}><b>{duration(r.totalMs, lang)}</b></DataTableCell>
            </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

// ── motor paneli ─────────────────────────────────────────────────────────

/**
 * DatabaseEnginePanels — receiver rows ONLY. A span-derived row has no
 * receiver behind it, and rendering the panel anyway would bleed another
 * instance's engine metrics into a row that never had any (the drawer's
 * `source` gate, kept).
 */
export function DatabaseEnginePanels({ refObj, range, onZoom, onZoomReset }: {
  refObj: DatabaseRef;
  range: TimeRange;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  if (refObj.source !== 'receiver') return null;
  const engine = refObj.system.toLowerCase();
  return (
    <>
      {engine === 'oracle' && <OraclePanel instance={refObj.instance} range={range} onZoom={onZoom} onZoomReset={onZoomReset} />}
      {(engine === 'postgresql' || engine === 'postgres') && (
        <PostgresPanel instance={refObj.instance} range={range} onZoom={onZoom} onZoomReset={onZoomReset} />
      )}
      {(engine === 'mysql' || engine === 'mariadb') && (
        <MySQLPanel instance={refObj.instance} system={engine} range={range} onZoom={onZoom} onZoomReset={onZoomReset} />
      )}
      {engine === 'redis' && <RedisPanel instance={refObj.instance} range={range} onZoom={onZoom} onZoomReset={onZoomReset} />}
    </>
  );
}

// ── dosya-yerel atomlar ve sabitler ──────────────────────────────────────
//
// AYNEN taşındı. `Stat` bilinçli olarak yerel kalıyor: repo genelindeki
// sekiz nüsha bayt-bayt DEĞİL (`slowqueries/StmtDetailDrawer.tsx:169`de
// `minWidth: 0` ve `textTransform` yok), birleştirme görünür bir değişiklik
// + bir prop yüzeyi kararı (`value` mü `children` mi) ister. Mockup şartı.


// v0.9.874 (tutarlılık denetimi BT18). Genişlikler eski elle yazılmış
// <th style={{width}}> değerlerinden AYNEN alındı.
// 2026-12-18 (tur 2) — başlıklar katalogdan; Hata / P99 kolonu yalnız kendi merceğinde.
export type DbStmtLens = 'total' | 'errors' | 'p99';
/** Merceğin sunucu sıra anahtarı (/api/databases/statements ?sort=, beyaz liste). */
export const DB_STMT_LENS_SERVER_SORT: Record<Exclude<DbStmtLens, 'total'>, 'errorCount' | 'p99Ms'> = { errors: 'errorCount', p99: 'p99Ms' };
const DB_STMT_LENS_SORT: Record<DbStmtLens, string> = { total: 'total', errors: 'errors', p99: 'p99' };
/** SAF: merceğin gösterdiği satırlar — hata merceğinde hatasız ifade "ilk 10"a girmez. */
export function dbStmtLensRows(rows: SlowQueryRow[] | undefined, lens: DbStmtLens): SlowQueryRow[] | undefined {
  if (!rows || lens !== 'errors') return rows;
  return rows.filter(r => r.errorCount > 0);
}
export function dbDetailStmtCols(lang: Lang, lens: DbStmtLens, allDbs: boolean): ColumnDef<SlowQueryRow>[] {
  const cols: ColumnDef<SlowQueryRow>[] = [
    { id: 'statement', label: tKey('dbList.stmt.col.statement', lang), sortValue: r => r.statement, naturalDir: 'asc', flex: true },
    ...(allDbs ? [{ id: 'dbName', label: tKey('dbDetail.stmt.col.db', lang), sortValue: (r: SlowQueryRow) => r.dbName, naturalDir: 'asc' } as ColumnDef<SlowQueryRow>] : []),
    { id: 'calls',     label: tKey('dbList.stmt.col.calls', lang),     sortValue: r => r.count,     numeric: true, width: 80 },
    ...(lens === 'errors' ? [{ id: 'errors', label: tKey('dbDetail.stmt.col.errors', lang), sortValue: (r: SlowQueryRow) => r.errorCount, numeric: true, width: 80 } as ColumnDef<SlowQueryRow>] : []),
    { id: 'p95',       label: 'P95',       sortValue: r => r.p95Ms,     numeric: true, width: 90 },
    ...(lens === 'p99' ? [{ id: 'p99', label: 'P99', sortValue: (r: SlowQueryRow) => r.p99Ms, numeric: true, width: 90 } as ColumnDef<SlowQueryRow>] : []),
    { id: 'total',     label: tKey('dbList.stmt.col.total', lang),     sortValue: r => r.totalMs,   numeric: true, width: 90 },
  ];
  // Eklenen sütun 1280'de (464 px kart) Çağrı ve P95'i katlıyordu: öteki sütunlar
  // içeriği kadar yer tutar, kalan ifadenindir; tabanlarda altı sütun da sığar.
  return allDbs ? cols.map(c => ({ ...c, ...ALL_DB_PX[c.id] })) : cols;
}
const ALL_DB_PX: Record<string, { width?: number; minWidth: number }> = {
  statement: { minWidth: 100 }, dbName: { width: 96, minWidth: 88 }, calls: { width: 66, minWidth: 64 },
  errors: { width: 66, minWidth: 64 }, p95: { width: 72, minWidth: 64 }, p99: { width: 72, minWidth: 64 }, total: { width: 84, minWidth: 82 },
};

// v0.10.943 (tablo standardı dilim 3) — hücre görünümü kolon bayraklarında;
// pod 11px yerine renkle ikincil (S3), sayılar arayüz fontunda (S2).
// 2026-12-19 (tasarım turu D4) — ~555 px'lik kartta 718 px'lik tanım orantılı eziliyor, "Err %" ve "Time %"
// başlıkları "Err…" / "Ti…" okunuyordu; kısa servis / pod değerlerinin yanında boşluk kalıyordu. Sayı
// kolonlarına başlık tabanı (metin + sıralama oku yeri + dolgu), Service ve Pod daha dar tercih.
/** Açılışta çizilen çağıran satırı; kalanı "tümü" bağlantısı açar. */
const CALLERS_SHOW = 10;

export const callerColsFor = (lang: Lang): ColumnDef<DBCallerBreakdown>[] => [
  { id: 'service', label: tKey('dbList.stmt.col.service', lang), sortValue: r => r.service, naturalDir: 'asc', width: 190, minWidth: 148 },
  { id: 'pod',     label: tKey('dbDetail.callers.col.pod', lang), sortValue: r => r.pod,    naturalDir: 'asc', width: 130, minWidth: 89, mono: true, tone: () => 'muted' },
  { id: 'calls',   label: tKey('dbList.stmt.col.calls', lang),   sortValue: r => r.spanCount, numeric: true, width: 92, minWidth: 80 },
  { id: 'errRate', label: tKey('deps.col.errorRate', lang),      sortValue: r => r.errorRate, numeric: true, width: 80, minWidth: 76 },
  { id: 'p95',     label: 'P95',        sortValue: r => r.p95DurationMs ?? 0, numeric: true, width: 72, minWidth: 64 },
  // v0.9.1376 — 'Impact' → 'Time %'. Eski başlık hangi büyüklüğü
  // gösterdiğini SÖYLEMİYORDU ve aynı kelime endpoints'te BAŞKA bir
  // sayının üstünde duruyordu. Hücre zaten yüzde basıyor
  // (impact / total × 100); değer DEĞİŞMEDİ, yalnız adı doğru oldu.
  { id: 'impact',  label: tKey('dbDetail.callers.col.share', lang), sortValue: r => r.spanCount * r.avgDurationMs, numeric: true, width: 100, minWidth: 96 }, // "▼ Time %" + kolon menüsü: 80 px'te "Time …"
];
