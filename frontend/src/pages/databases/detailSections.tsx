import { lazy, Suspense, useMemo, type KeyboardEvent } from 'react';
import { useT, useLang, tf, t as tKey } from '@/lib/i18n';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); 2026-12-18 satır linki
import { rowClickHandlers } from '@/lib/utils';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { Link, useLocation, useNavigate } from 'react-router';
import { navHref } from '@/lib/navHref';
import { Turtle } from 'lucide-react';
import { Card, PanelTitle, StatTile } from '@/components/ui';
import { Spinner } from '@/components/Spinner';
import { QueryError } from '@/components/QueryError';
import { LazyMount } from '@/components/LazyMount';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { dbTracesHref } from '@/lib/pivotHref';
import { logsHref } from '@/lib/logsUrl';
import { fmtNum } from '@/lib/utils';
import { OraclePanel } from '@/features/dependencies/panels/OraclePanel';
import { PostgresPanel } from '@/features/dependencies/panels/PostgresPanel';
import { MySQLPanel } from '@/features/dependencies/panels/MySQLPanel';
import { RedisPanel } from '@/features/dependencies/panels/RedisPanel';
import type {
  DBCallerBreakdown, DBDetail, DBDetailTrend, DBTrendPoint, SlowQueryRow, SpanMetricSeries, TimeRange,
} from '@/lib/types';
import { dbTrendPanelTitle } from './trendBucket';
import type { DatabaseRef } from './databaseParam';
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
  // v0.10.19 — `instance` bir MAKİNE DEĞİL, peer.service etiketi. Aynı
  // etiketi paylaşan adresler MV'de tek satıra çöküyor ve Scope satırı
  // bunu söylemiyordu (addressScope.ts).
  const addrNotice = addressScopeNotice(physicalAddrs, refObj.instance);
  return (
    <>
      <div style={{
        display: 'flex', alignItems: 'center', gap: 10,
        flexWrap: 'wrap', marginBottom: 4,
      }}>
        <span className="badge b-info" style={{ fontSize: 10, textTransform: 'uppercase' }}>
          {refObj.system}
        </span>
        <span className="mono" style={{ fontSize: 15, fontWeight: 600 }}>
          {refObj.dbName || refObj.instance}
        </span>
        <span className="badge b-gray mono" style={{ fontSize: 10 }}
          title="db_summary_5m resolves the instance through six rungs (peer.service → server.address → net.peer.name → db.host → db.name → service.name); this is whichever one it found.">
          {refObj.instance}
        </span>
        {refObj.source === 'receiver' && (
          <span className="badge b-info" style={{ fontSize: 10 }}
            title="Discovered via an OpenTelemetry database receiver — the engine panel below reads its metrics directly.">
            via receiver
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
        {/* v0.9.1210 — EndpointDetail ile aynı bağlantı-düğme tedavisi
            (kardeş detay sayfası; operatör bildirimi "belli olmuyor").
            v0.9.1372 — operatör isteği ("Traces top statements mavi
            olsun"), yine EndpointDetail ile aynı adımda: `.sec` → `.accent`.
            İki sayfa aynı anda taşınıyor; birini bırakmak, kardeş detay
            sayfalarını farklı görsel dile ayırırdı. */}
        <span style={{ marginLeft: 'auto', display: 'flex', gap: 8, fontSize: 12 }}>
          <Link className="accent" style={{ fontSize: 12, padding: '3px 10px' }}
            to={dbTracesHref({
              window: range, system: refObj.system,
              instance: refObj.instance, dbName: refObj.dbName || undefined,
            })}>Traces →</Link>
          <Link className="accent" style={{ fontSize: 12, padding: '3px 10px', gap: 5 }}
            to={`/databases/slow-queries?dbsys=${encodeURIComponent(refObj.system)}`
              + (refObj.dbName ? `&dbname=${encodeURIComponent(refObj.dbName)}` : '')}>
            <Turtle size={13} strokeWidth={1.75} /> {tr('stmt.allStatements')} →
          </Link>
        </span>
      </div>

      {/* SCOPE LINE — the drawer's v0.9.821 honesty, carried over. An
          empty db.name is a real state, not a missing value, and it
          means something much wider than the row label suggests. */}
      <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 12 }}>
        Scope:{' '}
        <span className="mono" style={{ color: 'var(--text2)' }}>
          {refObj.system} / {refObj.instance}
        </span>
        {refObj.dbName
          ? <> · database <span className="mono" style={{ color: 'var(--text2)' }}>{refObj.dbName}</span></>
          : <> · <b>every database</b> on this instance (all db.name values)</>}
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
export function DatabaseSignalStrip({ d }: { d: DBDetail }) {
  const lang = useLang();
  const cmp = d.hasPrior === true;
  // v0.10.1025 (inceleme R5) — current pencerede HİÇ çağrı yoksa gecikme
  // ölçülmemiştir: "0.0 ms" bir ölçüm değil, yokluk. Ona karşı çizilen
  // "↓100%" bir iyileşme gibi okunuyordu. Gecikme farkları (Avg/P50/P95/P99)
  // o hâlde çizilmez; Calls / Errors farkı (trafik kesildi) kalır.
  const cmpLatency = cmp && d.spanCount > 0;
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
        <StatTile label="Calls">
          {fmtNum(d.spanCount)}
          {cmp && <TrendDelta cur={d.spanCount} prior={d.priorSpanCount} kind="neutral" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label="Errors">
          {fmtNum(d.errorCount)}
          {cmp && <TrendDelta cur={d.errorCount} prior={d.priorErrorCount} kind="lowerBetter" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label="Err rate"
          tone={d.errorRate > 5 ? 'err' : d.errorRate > 0 ? 'warn' : undefined}>
          {percent(d.errorRate, lang, { from: 'pct' })}
          {cmp && d.priorErrorRate !== undefined && <PpDelta cur={d.errorRate} prior={d.priorErrorRate} />}
        </StatTile>
        <StatTile label="Avg">
          {duration(d.avgDurationMs, lang)}
          {cmpLatency && <TrendDelta cur={d.avgDurationMs} prior={d.priorAvgDurationMs} kind="lowerBetter" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label="P50">
          {duration(d.p50DurationMs, lang)}
          {cmpLatency && d.p50DurationMs !== undefined
            && <TrendDelta cur={d.p50DurationMs} prior={d.priorP50DurationMs} kind="lowerBetter" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label="P95">
          {duration(d.p95DurationMs, lang)}
          {cmpLatency && d.p95DurationMs !== undefined
            && <TrendDelta cur={d.p95DurationMs} prior={d.priorP95DurationMs} kind="lowerBetter" zeroPrior="was-zero" />}
        </StatTile>
        <StatTile label="P99">
          {duration(d.p99DurationMs, lang)}
          {cmpLatency && <TrendDelta cur={d.p99DurationMs} prior={d.priorP99DurationMs} kind="lowerBetter" zeroPrior="was-zero" />}
        </StatTile>
        {/* Total time — the mockup's extra tile, and the number
            that actually ranks a database against its siblings:
            calls × avg is the wall-clock this DB cost the fleet
            inside the window. v0.10.1025 — prior aynı çarpım, neutral:
            daha çok toplam süre daha çok iş de olabilir. */}
        <StatTile label="Total time">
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
          Karşılaştırma: bir önceki pencere
          {scaled && ' · sayılar, süren pencerenin dolu kısmına oranlandı'}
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
      title={`Önceki pencere: ${percent(prior, lang, { from: 'pct' })} — fark yüzde PUAN (pp), göreli oran değil`}>
      {pp.text}
    </span>
  );
}

// ── üç seri kartı ────────────────────────────────────────────────────────

/**
 * DatabaseTrendCards — Calls/s · Error % · P99.
 *
 * v0.10.1095 — kaynak artık TEK veritabanının trend ucu
 * (`/api/databases/detail/trend`): ≤ 3 sa pencerede db_summary_1m'den 1 dk
 * kova, üstünde db_summary_5m'den 5 dk (operatör kararı, DECISIONS
 * 2026-10-04). Eskiden filo geneli `/api/databases/trends` yükünün bu kimliğe
 * düşen satırıydı — 5 dk ızgarada 10 dakikalık bir olay tek nokta oluyordu.
 * Fetch hâlâ SAYFADA; başlık kova genişliğini söyler ("· 1 dk" / "· 5 dk").
 */
export function DatabaseTrendCards({ trend, pending, xRange }: {
  trend: DBDetailTrend | null | undefined;
  pending: boolean;
  xRange: { from: number; to: number };
}) {
  const series = useMemo(() => trendSeries(trend?.points), [trend]);
  const bucketSec = trend?.bucketSec;
  return (
    <div className="ov-grid ov-charts-3 ov-mb">
      {(['calls', 'errors', 'p99'] as const).map(k => (
        <LazyMount key={k} minHeight={170}>
          <Suspense fallback={<div style={{ height: 170, display: 'grid', placeItems: 'center' }}><Spinner /></div>}>
            <CorePanelMultiLazy
              title={dbTrendPanelTitle(SERIES_TITLE[k], bucketSec)}
              storageKey={`database-detail-${k}`}
              height={150}
              unit={SERIES_UNIT[k]}
              xRange={xRange}
              // '-ms' = engine namespace (v0.9.789); one group so
              // the crosshair correlates the three.
              syncKey={msSyncKey('database-detail')}
              emptyReason={series[k].length ? undefined
                : (pending ? 'Yükleniyor…'
                  : 'Bu pencerede bu veritabanı için kova yok')}
              items={[{
                name: SERIES_TITLE[k],
                role: k === 'errors' ? 'error' : 'data',
                series: series[k],
              }]} />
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
export function DatabaseCallersSection({ callers, range, env }: {
  callers: DBCallerBreakdown[];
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
  const dt = useDataTable<DBCallerBreakdown>({
    storageKey: 'database-detail-callers',
    columns: CALLER_COLS,
    rows: callers,
    initialSort: { id: 'impact', dir: 'desc' },
  });
  return (
    <Card header={<PanelTitle sub="service · pod, by time share">Who calls this</PanelTitle>}>
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {/* v0.10.954 — tablo standardı T12: boş durum tablonun İÇİNDE, başlık durur. */}
            {dt.sortedRows.length === 0 ? (
              <DataTableState dt={dt} kind="empty"
                message="Bu pencerede çağıran yok — seçili aralıkta bu veritabanına hiçbir uygulama span'i ulaşmadı: ya kimse çağırmadı ya da çağıranlar enstrümante değil." />
            ) : dt.sortedRows.map((c, i) => {
              // v0.10.929 (K5) — %0 hata nötr (b-gray); eşikler aynı.
              const errCls = c.errorRate > 5 ? 'b-err' : c.errorRate > 0 ? 'b-warn' : 'b-gray';
              const impact = c.spanCount * c.avgDurationMs;
              return (
                <tr key={`${c.service}|${c.pod}|${i}`} className="cv-row">
                  <td title={c.service}>
                    <EntityLink to={{ kind: 'service', name: c.service, opts: { range } }} className="mono">
                      {c.service}
                    </EntityLink>
                    {/* v0.9.1367 — LOG PİVOTU. Trace pivotu sayfanın
                        başlığında zaten vardı (dbTracesHref); eksik olan
                        buydu. Kolon EKLENMİYOR: glif, v0.9.257'nin
                        emsali ("bir tık ötedeki eylem, bir kolon
                        harcamadan görünür olur"). */}
                    <Link to={logsHref({ window: range, service: c.service, env })}
                      aria-label={`${c.service} loglarını aç`}
                      title={`${c.service} loglarını bu pencerede aç.\n\nBUNLAR ÇAĞIRANIN LOGLARI, veritabanının DEĞİL: Coremetry motor logu ingest etmiyor, dolayısıyla bir veritabanının "kendi" logu yok. Bir DB yavaşladığında sorulan soru zaten bu — hangi istemci, ve o istemci bu pencerede ne yazdı.`}
                      style={{
                        marginLeft: 6, fontSize: 10, whiteSpace: 'nowrap',
                        color: 'var(--accent2)', fontWeight: 500,
                      }}>
                      ≡ logs
                    </Link>
                  </td>
                  <DataTableCell dt={dt} col="pod" row={c} value={c.pod} />
                  <DataTableCell dt={dt} col="calls" row={c} value={fmtNum(c.spanCount)} />
                  <DataTableCell dt={dt} col="errRate" row={c}>
                    <span className={`badge ${errCls}`} style={{ fontSize: 9 }}>
                      {percent(c.errorRate, lang, { from: 'pct' })}
                    </span>
                  </DataTableCell>
                  <DataTableCell dt={dt} col="p95" row={c}
                    value={c.p95DurationMs === undefined ? null : duration(c.p95DurationMs, lang)} />
                  <DataTableCell dt={dt} col="impact" row={c}
                    title={`Bu çağıranın duvar-saati payı (çağrı × ortalama).\n\nPAYDA YÜKLENMİŞ SATIRLAR: yüzdeler bu tablodaki çağıranların toplamına göre, veritabanının tüm trafiğine göre DEĞİL. Satır sayısı değişirse her yüzde değişir.`}
                    value={total > 0 ? percent(impact / total, lang, { from: 'ratio' }) : '—'} />
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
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
export function DatabaseStatementsSection({
  refObj, rows, pending, error, errorMessage, onRetry, hrefOf,
}: {
  refObj: DatabaseRef;
  rows: SlowQueryRow[] | undefined;
  pending: boolean;
  error: boolean;
  /**
   * `undefined` HATA YOKLUĞU DEĞİL: hata Error değilse (bir string
   * fırlatıldıysa) mesaj gerçekten yok ve `QueryError` kendi genel
   * metnini yazar. İki alanı tek bir `Error | null`a katlamak, o dalda
   * uydurma bir mesaj basmak olurdu — çıktı bugünküyle aynı kalmıyordu.
   */
  errorMessage?: string;
  onRetry: () => void;
  hrefOf: (r: SlowQueryRow) => string | null;
}) {
  const lang = useLang();
  const navigate = useNavigate();
  // v0.9.874 (tutarlılık denetimi BT18) — kardeşi CallersCard primitifteydi,
  // bu tablo elle <thead>'liydi. Genişlikler eski <th style={{width}}>
  // değerlerinden AYNEN alındı; Statement kolonu esner.
  const dt = useDataTable<SlowQueryRow>({
    storageKey: 'database-detail-statements', columns: DB_DETAIL_STMT_COLS,
    rows: rows ?? [], initialSort: { id: 'total', dir: 'desc' },
  });
  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur (eski üç kardeş dal, aynı öncelikle). Sunucu hata
  // metni satırda kalır; yeniden dene aynı onRetry. Satır VARKEN hata (eski
  // veriyle başarısız yenileme) eskisi gibi tablonun üstünde kutu — satırlar
  // kalır, hata gizlenmez.
  const hasRows = (rows ?? []).length > 0;
  const { search } = useLocation();
  const allStatementsHref = navHref(
    `/databases/slow-queries?dbsys=${encodeURIComponent(refObj.system)}${refObj.dbName ? `&dbname=${encodeURIComponent(refObj.dbName)}` : ''}`,
    search);
  const tableState: Omit<DataTableStateProps<SlowQueryRow>, 'dt'> =
    pending ? { kind: 'loading', skeletonRows: 5 }
    : error ? { kind: 'error', onRetry, message: errorMessage ? `İfade listesi okunamadı: ${errorMessage}` : undefined }
    : {
        kind: 'empty',
        message: `Bu pencerede ifade yok — seçili aralıkta ${refObj.system}${refObj.dbName ? ` / ${refObj.dbName}` : ''} ile eşleşen yok.`,
      };
  return (
    // v0.9.961 (UX denetimi G6/Ö11) — KAPSAM BEYANI. Bu panel instance'ı
    // HİÇ filtrelemiyor: sorgu yalnız (db_system, db_name) ile gidiyor ve
    // API imzasında instance yok. Sayfanın Scope satırı ise instance
    // vadediyor. Aynı motordan iki instance'lı bir kurulumda operatör DİĞER
    // makinenin ifadesini bu makineye atfediyordu. Tam düzeltme (uca
    // opsiyonel instance) OPERATÖR KARARIYLA kapsam dışı — G6, "bugünkü
    // kapsamla yaşa" (MV cerrahisi = 90g statement geçmişi feda). v0.9.821'in
    // aynı sayfadaki emsali gibi, kapsam ÖNCE söyleniyor.
    <Card header={
      <PanelTitle sub={tf('dbStmt.detailSub', lang, { db: refObj.dbName || tKey('dbStmt.everyDb', lang), sys: refObj.system })}>
        Top statements
      </PanelTitle>
    }>
      {/* v0.9.865 (tutarlılık denetimi MT1) — hata dalı HİÇ YOKTU:
          sorgu 500'lediğinde kart gövdesi bomboş kalıyordu (ne
          iskelet, ne mesaj), yani "bu pencerede pahalı ifade yok"
          diye okunuyordu. v0.10.954 — satır yokken hata tablonun
          içinde (tableState); bu kutu yalnız eski satırların üstünde. */}
      {error && hasRows && (
        <QueryError onRetry={onRetry} message={errorMessage}>
          Top statements could not be loaded — this is a failed read,
          not an idle database.
        </QueryError>
      )}
      {/* v0.10.1162 — bu liste ilk 10; tamamı (aranabilir, sayfalı, satır
          başına Traces bağlantılı) ifade sayfasında, aynı kapsamla. */}
      <div style={{ textAlign: 'right', fontSize: 12, marginBottom: 6 }}>
        <Link to={allStatementsHref}>Tüm sorgular →</Link>
      </div>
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
                  title={`${r.sampleStatement || r.statement}\n\ncalled by ${r.service}`}>
                  {href
                    ? <Link to={href} onClick={stopRowClick} className="cell-link cell-link--block">{r.statement}</Link>
                    : r.statement}
                </td>
                <DataTableCell dt={dt} col="calls" row={r} value={fmtNum(r.count)} />
                <DataTableCell dt={dt} col="p95" row={r} value={duration(r.p95Ms, lang)} />
                <DataTableCell dt={dt} col="total" row={r}><b>{duration(r.totalMs, lang)}</b></DataTableCell>
              </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </Card>
  );
}

// ── motor paneli ─────────────────────────────────────────────────────────

/**
 * DatabaseEnginePanels — receiver rows ONLY. A span-derived row has no
 * receiver behind it, and rendering the panel anyway would bleed another
 * instance's engine metrics into a row that never had any (the drawer's
 * `source` gate, kept).
 */
export function DatabaseEnginePanels({ refObj, range }: {
  refObj: DatabaseRef;
  range: TimeRange;
}) {
  if (refObj.source !== 'receiver') return null;
  const engine = refObj.system.toLowerCase();
  return (
    <>
      {engine === 'oracle' && <OraclePanel instance={refObj.instance} range={range} />}
      {(engine === 'postgresql' || engine === 'postgres') && (
        <PostgresPanel instance={refObj.instance} range={range} />
      )}
      {(engine === 'mysql' || engine === 'mariadb') && (
        <MySQLPanel instance={refObj.instance} range={range} />
      )}
      {engine === 'redis' && <RedisPanel instance={refObj.instance} range={range} />}
    </>
  );
}

// ── dosya-yerel atomlar ve sabitler ──────────────────────────────────────
//
// AYNEN taşındı. `Stat` bilinçli olarak yerel kalıyor: repo genelindeki
// sekiz nüsha bayt-bayt DEĞİL (`slowqueries/StmtDetailDrawer.tsx:169`de
// `minWidth: 0` ve `textTransform` yok), birleştirme görünür bir değişiklik
// + bir prop yüzeyi kararı (`value` mü `children` mi) ister. Mockup şartı.

const SERIES_TITLE = { calls: 'Calls / s', errors: 'Error %', p99: 'P99 latency' } as const;
const SERIES_UNIT = { calls: 'reqps', errors: 'percent', p99: 'ms' } as const;

// v0.9.874 (tutarlılık denetimi BT18). Genişlikler eski elle yazılmış
// <th style={{width}}> değerlerinden AYNEN alındı.
const DB_DETAIL_STMT_COLS: ColumnDef<SlowQueryRow>[] = [
  { id: 'statement', label: 'Statement', sortValue: r => r.statement, naturalDir: 'asc', flex: true },
  { id: 'calls',     label: 'Calls',     sortValue: r => r.count,     numeric: true, width: 80 },
  { id: 'p95',       label: 'P95',       sortValue: r => r.p95Ms,     numeric: true, width: 90 },
  { id: 'total',     label: 'Total',     sortValue: r => r.totalMs,   numeric: true, width: 90 },
];

// v0.10.943 (tablo standardı dilim 3) — hücre görünümü kolon bayraklarında;
// pod 11px yerine renkle ikincil (S3), sayılar arayüz fontunda (S2).
const CALLER_COLS: ColumnDef<DBCallerBreakdown>[] = [
  { id: 'service', label: 'Service',    sortValue: r => r.service,        naturalDir: 'asc', width: 190 },
  { id: 'pod',     label: 'Pod / host', sortValue: r => r.pod,            naturalDir: 'asc', width: 170, mono: true, tone: () => 'muted' },
  { id: 'calls',   label: 'Calls',      sortValue: r => r.spanCount,      numeric: true, width: 80 },
  { id: 'errRate', label: 'Err %',      sortValue: r => r.errorRate,      numeric: true, width: 76 },
  { id: 'p95',     label: 'P95',        sortValue: r => r.p95DurationMs ?? 0, numeric: true, width: 82 },
  // v0.9.1376 — 'Impact' → 'Time %'. Eski başlık hangi büyüklüğü
  // gösterdiğini SÖYLEMİYORDU ve aynı kelime endpoints'te BAŞKA bir
  // sayının üstünde duruyordu. Hücre zaten yüzde basıyor
  // (impact / total × 100); değer DEĞİŞMEDİ, yalnız adı doğru oldu.
  { id: 'impact',  label: 'Time %',     sortValue: r => r.spanCount * r.avgDurationMs, numeric: true, width: 80 },
];

/** trendSeries — one database's buckets into the three CorePanel series.
 *  DBTrendPoint.t is already unix NANOSECONDS (the SpanMetricSeries
 *  contract), so there is no unit conversion here to get wrong. rps is
 *  per-second over the bucket's OWN width (the server divides by
 *  bucketSec), so 1 dk and 5 dk series share one axis unit. */
function trendSeries(points: DBTrendPoint[] | undefined): {
  calls: SpanMetricSeries[]; errors: SpanMetricSeries[]; p99: SpanMetricSeries[];
} {
  const pts = points ?? [];
  if (pts.length === 0) return { calls: [], errors: [], p99: [] };
  const build = (pick: (p: typeof pts[number]) => number, label: string): SpanMetricSeries[] =>
    [{ groupKey: [label], points: pts.map(p => ({ time: p.t, value: pick(p) })) }];
  return {
    calls: build(p => p.rps, 'Calls / s'),
    errors: build(p => p.errorRate, 'Error %'),
    p99: build(p => p.p99Ms, 'P99 ms'),
  };
}
