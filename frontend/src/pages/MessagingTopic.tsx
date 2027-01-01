// MessagingTopic.tsx — /messaging/topic, tek bir topic'in tam sayfa detayı
// (v0.10.575, operatör mockup onayı 2026-09-09).
//
// NEDEN SAYFA. /messaging satırının çekmecesi bugün BEŞ tabloyu ve iki grafiği
// tablonun altındaki 12px dolgulu tek bir hücrede taşıyor: yayıncılar,
// tüketiciler, diğer istemciler, operasyon kırılımı, Kafka istemci blokları ve
// span adları. Aynı geçişi /databases v0.9.840'ta, /endpoints bir sürüm
// öncesinde yaptı. FARK: burada ÇEKMECE KALIYOR (operatör kararı) — satır
// tıklaması bugünkü gibi çalışıyor, sayfa ikinci bir kapı. İkisi aynı anda
// açılabildiği için ortak gövde PAYLAŞILIYOR, kopyalanmıyor:
// `features/dependencies/CallerSection.tsx` v0.10.575'te tam bu yüzden dışarı
// çıkarıldı (pages/databases/detailSections.tsx başlığındaki "iki kabuk, tek
// bölüm" sözleşmesi).
//
// YENİ UÇ YOK. İki okuma da mevcut: /api/messaging/detail (skor şeridi, e2e,
// çağıranlar, operasyonlar, span adları — TEK çağrı) ve
// /api/messaging/clients (VM seam). MALİYET DİSİPLİNİ ikincisinde: açılışta
// yalnız `set=chart` (İKİ soru — gönderim ve tüketim hızı), `set=clients`
// (bağlantı/gecikme/rebalance) YALNIZ o sekme seçilince. 2026-12-19 (M3):
// detay yükü de artık açılışta DEĞİL, ilk span sekmesi (Consumers /
// Producers / Traces) açılınca bir kez; sonraki sekmeler aynı önbelleği okur.
//
// KİMLİK ÜÇLÜ ve URL'de AÇIK: `?system=&cluster=&destination=`. Cluster
// eksikse sayfa "linkte cluster yok" der — sessizce "(default)" VARSAYMAZ
// (v0.9.973: varsayılan cluster, çok-cluster kurulumda canlı bir topic için
// sıfırlanmış sayı üretiyordu ve sıfır "topic boşta" ile ayırt edilemiyordu).
import { ErrRate } from '@/components/coremetry/ErrRate';
import { lazy, Suspense, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { PageShell } from '@/components/coremetry/PageShell';
import { TabStrip } from '@/components/ui';
import { Spinner, Empty } from '@/components/Spinner';
import { LazyMount } from '@/components/LazyMount';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef } from '@/components/ui/DataTable';
import { CallerSection } from '@/features/dependencies/CallerSection';
import { KafkaTopicMetrics } from '@/features/dependencies/KafkaTopicMetrics'; // v0.10.1539
import { kindSeries } from '@/features/dependencies/msgSeries';
import { opLabelTR, isOpMissing, missingOpLast, msgOperationRows, opMissingTitle } from '@/features/dependencies/msgOperations';
import { useMessagingTopicDetail } from '@/lib/queries/messaging';
import { messagingTracesHref } from '@/lib/pivotHref';
import { traceHref } from '@/lib/traceHref';
import { useListBackHref } from '@/lib/listReturn';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { fmtNum, timeRangeToNs } from '@/lib/utils';
import { duration } from '@/lib/format/duration'; // 2026-12-18 (Messaging tur 1, M9) — liste ile aynı biçim
import { percent } from '@/lib/format/percent';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { heavyWindowWhileLive } from '@/lib/autoRefresh';
import { isClockRunning, useRefreshSettings } from '@/lib/useAutoRefresh';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { parseTopicRef, parseTopicTab, MSG_TOPIC_DEFAULT_TAB, type MsgTopicTab } from './messaging/topicHref';
import { CALLER_ROWS_CAP, servicePodCount } from './messaging/servicePodCount';
import { HelpTip } from '@/components/coremetry/HelpTip';
import type { DBCallerBreakdown, DBOpStat, MsgOperationStat, TimeRange } from '@/lib/types';
import { QueryErrorInline } from '@/components/QueryError';
import { failedParts } from '@/lib/unreadParts';
import { t, tf, useLang, useT } from '@/lib/i18n'; // v0.10.2306 — sayfa metinleri arayüz dilinde (TR aynı)

// Çekmecedeki gerekçenin aynısı (v0.9.814): @grafana paketleri statik bağlanırsa bu
// rotanın chunk'ı ~1 MB büyür ve grafik GÖRÜNMESE de ödenir.
const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export default function MessagingTopicPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const lang = useLang();
  const [params, setParams] = useSearchParams();
  const { range, setRange, handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  // 2026-12-19 (Messaging tur 4, M12) — liste ortama daralabilir, bu sayfa DARALMAZ (ortamlı detay okuması
  // onaylanmadı; Databases D2 emsali): ortam seçiliyken kimlik satırında rozet söyler.
  const [env] = useUrlEnv();
  // `search` bir STRING: memo kimliği ancak URL gerçekten değişince değişir
  // (useSearchParams her render'da yeni bir nesne verir).
  const search = params.toString();
  const ref = useMemo(() => parseTopicRef(search), [search]);
  const tab = parseTopicTab(params.get('tab'));
  const listHref = useListBackHref('/messaging', 'system,cluster,destination');

  // URL = tek doğruluk kaynağı. Yazım `prev`den TÜRETİLİYOR (yabancı param —
  // env, gelecekteki filtreler — korunur) ve `replace: true` (sekme gezinmesi
  // geçmişe yığılmaz; geri tuşu ÖNCEKİ SAYFAYA döner). Varsayılan sekme
  // param'ı SİLER: "tab yok" ile "tab=overview" tek adres olur.
  const setTab = (next: MsgTopicTab) => setParams(prev => {
    const p = new URLSearchParams(prev);
    if (next === MSG_TOPIC_DEFAULT_TAB) p.delete('tab'); else p.set('tab', next);
    return p;
  }, { replace: true });

  // timeRangeToNs YALNIZ memo içinde — çıplak JSX'te sonsuz refetch (v0.5.184).
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const xRange = useMemo(() => ({ from: from / 1e9, to: to / 1e9 }), [from, to]);
  const win = useMemo(() => ({ from, to }), [from, to]);
  const system = ref?.system ?? '';
  const cluster = ref?.cluster ?? '';
  const destination = ref?.destination ?? '';
  // Sync grubu topic BAŞINA + '-ms' motor ad alanı (v0.9.789): iki farklı
  // topic'in panelleri aynı gruba düşerse imleç komşunun grafiğinde gezer.
  const syncKey = msSyncKey(ref ? `msg-topic:${system}|${cluster}|${destination}` : '');

  // 2026-12-19 (Messaging tur 2, M3) — span detayı (/api/messaging/detail:
  // ham spans üstünde TopOps taraması + span_links × spans e2e birleşimi)
  // YALNIZ onu gösteren sekmede istenir. Overview yalnız VM metrik
  // panellerini çiziyor ve detay yükünden hiçbir alan okumuyor; sayfa her
  // açılışta bu iki taramayı ödüyordu. Sorgu anahtarı sekmeyi taşımaz:
  // sekmeler arası geçiş aynı önbelleği okur, istek bir kez gider.
  // 2026-12-19 (Messaging tur 4, M4) — sayfa oto-yenilemede: ham-spans detay okuması her tikte değil, pencere
  // rung'unda (≥ 1 sa → 5 dk, kısa → 1 dk) yeniden anahtarlanır (snapHeavyWindow; EndpointPage emsali).
  // Saat kapalıyken tam pencere: ↻ ağır okumayı da yeniler (inceleme bulgusu, 2026-12-19).
  const clockRunning = isClockRunning(useRefreshSettings());
  const heavy = useMemo(() => heavyWindowWhileLive(range, { from, to }, clockRunning), [range, from, to, clockRunning]);
  // 2026-12-28 — Kafka metriği olmayan topic boş açılıyordu; trace tarafı varken yan sekmede kalıyordu.
  // O durumda Genel bakış da İzler gövdesini çizer (ağır okuma yine yalnız gösterilecekse istenir).
  const [noMetric, setNoMetric] = useState(false);
  const showTraces = tab === 'traces' || (tab === MSG_TOPIC_DEFAULT_TAB && noMetric);
  const detailQ = useMessagingTopicDetail({
    system, cluster, destination, fromNs: heavy.from, toNs: heavy.to,
    enabled: !!ref && (tab !== MSG_TOPIC_DEFAULT_TAB || noMetric),
  });
  if (!ref) {
    return (
      <>
        <Topbar title={tn('page.topic')} range={range} onRangeChange={setRange} />
        <PageShell>
          <Empty icon="⚠" title={t('mt.noRef', lang)}>
            {/* i18n-exempt: URL parametre adları (system / cluster / destination), çevrilmez */}
            {t('mt.noRef.a', lang)}<code>system</code>, <code>cluster</code>{t('mt.noRef.or', lang)}<code>destination</code>{t('mt.noRef.b', lang)}
            {' '}<Link to={listHref}>{t('mt.backToList', lang)}</Link>
          </Empty>
        </PageShell>
      </>
    );
  }

  const d = detailQ.isPending ? undefined : detailQ.isError ? null : (detailQ.data ?? null);
  const callers = d?.callers ?? [];
  const producers = callers.filter(c => c.role === 'producer');
  const consumers = callers.filter(c => c.role === 'consumer');
  const others = callers.filter(c => c.role && c.role !== 'producer' && c.role !== 'consumer');
  const who = (rows: DBCallerBreakdown[]) => servicePodCount(rows, lang, callers.length >= CALLER_ROWS_CAP);
  const msgOps = msgOperationRows(d?.operations);
  const topOps = d?.topOps ?? [];
  const e2e = d?.e2e;
  const lost = (k: string) => !!d?.failed?.includes(k);
  const unread = failedParts(d?.failed, {
    callers: t('unread.callers', lang), e2e: t('unread.e2e', lang), operations: t('unread.msgOps', lang), topOps: t('unread.spanNames', lang),
  }, detailQ.refetch, lang);
  const callersLost = lost('callers') ? { kind: 'error', onRetry: () => { void detailQ.refetch(); } } as const : undefined;

  return (
    <>
      {/* Env "uygulanıyor" bayrağı BİLEREK verilmiyor: messaging okumaları
          `?env=` uygulamıyor ve uygulanmayan bir kapsamı aktif göstermek,
          operatöre olmayan bir daraltma vaat eder (§4.3(b) dürüstlük
          sözleşmesi; kapısı lib/ altındaki env bayrağı testi). Bayrağın ADI hiç
          geçmiyor: o kapı kaynağı YORUMLARIYLA tarıyor, yani bir açıklama
          cümlesi bile iddia sayılır ("gate kendi metnini ısırır"). */}
      <Topbar title={tn('page.topic')} range={range} onRangeChange={setRange} />
      <PageShell>
        <div className="mtp-crumb">
          {/* Geri linki PENCEREYİ ve listenin aramasını TAŞIR (listReturn): bağlam değiştiren bir geri
              linki, geri linki olmaktan çıkar (Pod.tsx:206-209, v0.9.965). */}
          <Link to={listHref}>{t('nav.messaging', lang)}</Link>{t('mt.crumb', lang)}
        </div>

        {/* KİMLİK: sistem ve cluster soluk, destination vurgulu — operatörün
            aradığı sözcük, adresin taşıdığı üç alandan biri. */}
        <div className="mtp-id">
          {/* i18n-exempt: öznitelik adı (messaging.system), çevrilmez */}
          <span className="mtp-id-dim mono" title="messaging.system">{system}</span>
          <span aria-hidden className="mtp-id-sep">›</span>
          {/* 2026-12-19 (M7) — cluster tek öznitelikten değil, rollup'un zincirinden gelir; ipucu zinciri yazar. */}
          <span className="mtp-id-dim mono" title={t('mt.clusterChain', lang)}>{cluster}</span>
          <span aria-hidden className="mtp-id-sep">›</span>
          <span className="mtp-id-name mono">{destination}</span>
          <Link className="ud-pill mtp-id-act"
            to={messagingTracesHref({ window: range, system, cluster, destination })}
            title={t('mt.tracesTitle', lang)}>
            {t('mt.tracesLink', lang)}
          </Link>
          {env && (
            <span className="badge b-gray" style={{ fontSize: 10, alignSelf: 'center' }}
              data-testid="mtp-env" title={tf('dbDetail.envTip', lang, { env })}>
              {tf('dbDetail.envBadge', lang, { env })}
            </span>
          )}
        </div>

        {/* v0.10.1539 — ÖNCE METRİK (operatör: "topic'e girince kullanıcı önce
            metrikleri görsün; ClickHouse'a gerek yok, doğrudan VM"): topic
            etiketli Kafka istemci metrikleri, span detayından BAĞIMSIZ.
            v0.10.1962 (Kafka UI düzeni, mockup onayı 2026-11-08) — şerit → sekmeler
            (Overview · Consumers · Producers · Traces); span tarafı ilgili sekmenin altında. */}
        <KafkaTopicMetrics system={system} cluster={cluster} topic={destination} range={range} win={win}
          tab={tab} tabs={
            <TabStrip ariaLabel={t('mt.tabs', lang)} value={tab} onChange={setTab} tabs={[
              { key: 'overview', label: t('tab.overview', lang) },
              { key: 'consumers', label: t('tab.consumers', lang) },
              { key: 'producers', label: t('tab.producers', lang) },
              { key: 'traces', label: t('tab.traces', lang) },
            ]} />
          } onNoMetric={setNoMetric} onZoom={handleZoom} onZoomReset={handleZoomReset} />

        {(tab !== 'overview' || noMetric) && (
          <>
            <h3 className="mtp-kafka-h mtp-span-h">{t('mt.spanSide', lang)}</h3>
            {detailQ.isPending && <Spinner label={t('mt.spanLoading', lang)} />}
            {d === null && (
              <Empty icon="⚠" title={t('mt.spanErr', lang)}>
                {t('mt.spanErr.body', lang)}
              </Empty>
            )}
          </>
        )}

        {d && tab === 'consumers' && (
          <CallerSection
            title={tf('mt.callers', lang, { r: t('tab.consumers', lang), n: who(consumers) })}
            rows={consumers}
            emptyMessage={t('mt.noConsumers', lang)} state={callersLost}
            tone="consumer" range={range}
            storageKey="msg-topic-consumers" />
        )}
        {d && tab === 'producers' && (
          <CallerSection
            title={tf('mt.callers', lang, { r: t('tab.producers', lang), n: who(producers) })}
            rows={producers}
            emptyMessage={t('mt.noProducers', lang)} state={callersLost}
            tone="producer" range={range}
            storageKey="msg-topic-producers" />
        )}
        {d && showTraces && (
          <>
            {unread && <QueryErrorInline {...unread} />}
            <div className="mtp-cap">
              {t('mt.cap.producers', lang)}<b>{lost('callers') ? '—' : who(producers)}</b>
              {t('mt.cap.consumers', lang)}<b>{lost('callers') ? '—' : who(consumers)}</b>
              {others.length > 0 && <>{t('mt.cap.others', lang)}<b>{who(others)}</b></>}
              {tf('mt.cap.tail', lang, { n: fmtNum(d.spanCount), r: percent(d.errorRate, lang, { from: 'pct' }) })}
            </div>
            {!lost('e2e') && <div className="mtp-card">
              <E2EPanel e2e={e2e} range={range} xRange={xRange} syncKey={syncKey} onZoom={handleZoom} onZoomReset={handleZoomReset} />
            </div>}
            {/* Göndermeyi ve almayı ayıran tablo önde: operasyon adı gelmeyen SDK'da öteki ikisini tek satırda toplar. */}
            {!lost('topOps') && <SpanNamesTable rows={topOps} range={range} system={system} cluster={cluster} destination={destination} />}
            {!lost('operations') && <OperationsTable rows={msgOps} />}
          </>
        )}
      </PageShell>
    </>
  );
}

// ── uçtan uca gecikme (SPAN, span_links korelasyonu) ────────────────────────

function E2EPanel({ e2e, range, xRange, syncKey, onZoom, onZoomReset }: {
  e2e: import('@/lib/types').MsgE2E | undefined;
  range: TimeRange;
  xRange: { from: number; to: number };
  syncKey?: string;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  const series = e2e?.series ?? [];
  // linkless = HİÇ çift korele olmadı. Bu 0 ms DEĞİL: SDK'lar messaging span
  // link'i yaymıyor demek, ve ikisini aynı ekrana yazmak yanlış teşhis üretir.
  // Sunucu e2e okuması düşerse alanı hiç göndermez; `linkless` ayrı bir olgu.
  if (!e2e) return <QueryErrorInline text={tf('readErr.parts', lang, { list: t('unread.e2e', lang) })} />;
  if (e2e.linkless) {
    return (
      <div className="kc-line">
        {t('mt.e2e.linkless', lang)}
      </div>
    );
  }
  return (
    <>
      {series.length > 1 ? (
        <LazyMount minHeight={190}>
          <Suspense fallback={<div className="kc-fallback"><Spinner /></div>}>
            <CorePanelMultiLazy
              title={t('mt.e2e.title', lang)}
              storageKey="msg-topic-e2e"
              height={170} unit="ms" xRange={xRange} syncKey={syncKey}
              onZoom={onZoom} onZoomReset={onZoomReset}
              note={t('mt.e2e.note', lang)}
              items={[{ name: 'E2E lag', role: 'data', series: kindSeries(series, p => p.avgMs, 'E2E lag') }]} />
          </Suspense>
        </LazyMount>
      ) : (
        <div className="kc-line">{t('mt.e2e.single', lang)}</div>
      )}
      <div className="mtp-e2e">
        <span className="badge b-gray mono">p50 {duration(e2e.p50Ms, lang)}</span>
        <span className="badge b-gray mono">p95 {duration(e2e.p95Ms, lang)}</span>
        <span className="badge b-gray mono">p99 {duration(e2e.p99Ms, lang)}</span>
        <span className="mtp-e2e-count">{tf('mt.e2e.count', lang, { n: fmtNum(e2e.count) })}</span>
        {e2e.slowestConsumerTraceId && (
          <Link to={traceHref(e2e.slowestConsumerTraceId, { pageRange: range })}
            title={e2e.slowestProducerTraceId
              ? tf('mt.e2e.slowestP', lang, { id: e2e.slowestProducerTraceId })
              : t('mt.e2e.slowest', lang)}
            className="mtp-e2e-link">
            {tf('mt.e2e.slowLink', lang, { d: duration(e2e.slowestLagMs ?? 0, lang) })}
          </Link>
        )}
      </div>
    </>
  );
}

// ── Operasyonlar (messaging_summary_5m'in operation boyutu) ─────────────────

function OperationsTable({ rows }: { rows: MsgOperationStat[] }) {
  // v0.10.943 — tablo standardı dilim 3: kimlik kolonu `mono` bayrağında;
  // sayılar arayüz fontunda (S2), >100 satır `cv-row`.
  const lang = useLang();
  const cols = useMemo<ColumnDef<MsgOperationStat>[]>(() => [
    { id: 'operation', label: t('mt.col.op', lang), sortValue: o => o.operation, naturalDir: 'asc', flex: true, minWidth: 140, mono: true },
    { id: 'count',   label: 'Calls', sortValue: o => o.spanCount,     numeric: true, naturalDir: 'desc', width: 90 },
    { id: 'errRate', label: 'Err %', sortValue: o => o.errorRate,     numeric: true, naturalDir: 'desc', width: 90 },
    { id: 'avg',     label: 'Avg',   sortValue: o => o.avgDurationMs, numeric: true, naturalDir: 'desc', width: 84 },
    { id: 'p50',     label: 'P50',   sortValue: o => o.p50DurationMs, numeric: true, naturalDir: 'desc', width: 84 },
    { id: 'p95',     label: 'P95',   sortValue: o => o.p95DurationMs, numeric: true, naturalDir: 'desc', width: 84 },
    { id: 'p99',     label: 'P99',   sortValue: o => o.p99DurationMs, numeric: true, naturalDir: 'desc', width: 84 },
  ], [lang]);
  const dt = useDataTable<MsgOperationStat>({
    storageKey: 'msg-topic-ops', columns: cols, rows,
    initialSort: { id: 'count', dir: 'desc' },
  });
  return (
    <div className="mtp-sec">
      <div className="mtp-sec-head">
        <span aria-hidden className="mtp-dot mtp-dot--op" />
        {tf('mt.ops.head', lang, { n: rows.length })}
      </div>
      {/* TRACE PİVOTU YOK — bilerek (çekmecedeki gerekçenin aynısı):
          messagingTracesHref'in `operation` parametresi span ADINA çevriliyor,
          buradaki değer ise operasyon TÜRÜ (messaging.operation.type coalesce).
          İkisini eşitleyen link, var olamayacak satırlara giden ölü bir link
          olurdu — v0.9.256'nın kapattığı sınıf. */}
      {/* Bölüm GİZLENMİYOR: yokluğu söylemek, bakılmamış gibi görünmekten iyi.
          v0.10.954 — tablo standardı T12: soluk satır tablonun İÇİNDE, başlık durur. */}
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? (
              <DataTableState dt={dt} kind="empty" message={t('mt.ops.empty', lang)} />
            ) : missingOpLast(dt.sortedRows).map((o, i) => {
              const missing = isOpMissing(o.operation);
              return (
                <tr key={`${o.operation}|${i}`} className="cv-row">
                  <DataTableCell dt={dt} col="operation" row={o}
                      className={missing ? 'mtp-op-missing' : 'mtp-op'}
                      title={missing ? opMissingTitle(lang) : o.operation}>
                    {opLabelTR(o.operation, lang)}{missing && <HelpTip text={opMissingTitle(lang)} />}
                  </DataTableCell>
                  <DataTableCell dt={dt} col="count" row={o} value={fmtNum(o.spanCount)} />
                  <DataTableCell dt={dt} col="errRate" row={o}>
                    <ErrRate pct={o.errorRate}
                          title={tf('mt.errSpans', lang, { n: fmtNum(o.errorCount) })}>
                      {percent(o.errorRate, lang, { from: 'pct' })}
                    </ErrRate>
                  </DataTableCell>
                  <DataTableCell dt={dt} col="avg" row={o} value={duration(o.avgDurationMs, lang)} />
                  <DataTableCell dt={dt} col="p50" row={o} value={duration(o.p50DurationMs, lang)} />
                  <DataTableCell dt={dt} col="p95" row={o} value={duration(o.p95DurationMs, lang)} />
                  <DataTableCell dt={dt} col="p99" row={o} value={duration(o.p99DurationMs, lang)} />
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// ── Span adları (topOps) ───────────────────────────────────────────────────
//
// Çekmecedeki "Top operations" tablosunun İKİZİ DEĞİL, kardeşi: oradaki tablo
// İKİ KİPLİ (db → statement + LIKE-önekli pivot / queue → span adı) ve kendi
// iç kaydırma kabında yaşıyor. Burada kip TEK ve tablo sayfa boyunda; ortak
// bir gövdeye indirmek, `kind` propuyla iki kabuğu tek bileşende birleştirmek
// olurdu — pages/databases/detailSections.tsx başlığının DÖRT ısırıkla
// reddettiği şey.

function SpanNamesTable({ rows, range, system, cluster, destination }: {
  rows: DBOpStat[]; range: TimeRange; system: string; cluster: string; destination: string;
}) {
  const lang = useLang();
  const cols = useMemo<ColumnDef<DBOpStat>[]>(() => [
    { id: 'statement', label: t('mt.col.spanName', lang), sortValue: o => o.statement, naturalDir: 'asc', flex: true, minWidth: 200, mono: true },
    { id: 'op', label: 'Type', sortValue: o => o.operation ?? '', naturalDir: 'asc', width: 96, mono: true },
    { id: 'count', label: 'Count', sortValue: o => o.count, numeric: true, naturalDir: 'desc', width: 110 },
    { id: 'avg', label: 'Avg', sortValue: o => o.avgDurationMs, numeric: true, naturalDir: 'desc', width: 110 },
  ], [lang]);
  const dt = useDataTable<DBOpStat>({
    storageKey: 'msg-topic-spannames', columns: cols, rows,
    initialSort: { id: 'count', dir: 'desc' },
  });
  return (
    <div className="mtp-sec">
      <div className="mtp-sec-head">
        <span aria-hidden className="mtp-dot mtp-dot--span" />
        {tf('mt.names.head', lang, { n: rows.length })}
      </div>
      {/* v0.10.954 — tablo standardı T12: boş durum tablonun İÇİNDE, başlık durur. */}
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? (
              <DataTableState dt={dt} kind="empty" message={t('mt.names.empty', lang)} />
            ) : dt.sortedRows.map((o, i) => (
              <tr key={`${o.statement}|${i}`} className="cv-row">
                <DataTableCell dt={dt} col="statement" row={o} className="mtp-span-name">
                  {o.statement
                    ? (
                      <>
                        {o.statement}
                        {/* Span ADINA göre pivot — destination + name TAM
                            EŞLEŞME (v0.9.256'nın onardığı link). */}
                        <Link to={messagingTracesHref({
                          window: range, system, cluster, destination, operation: o.statement,
                        })}
                          title={t('mt.names.link', lang)}
                          className="mtp-row-link">
                          {t('dd.toTraces', lang)}
                        </Link>
                      </>
                    )
                    : <span className="mtp-op-missing">{t('hm.empty', lang)}</span>}
                </DataTableCell>
                <DataTableCell dt={dt} col="op" row={o} className="mtp-op">{o.operation ?? '—'}</DataTableCell>
                <DataTableCell dt={dt} col="count" row={o} value={fmtNum(o.count)} />
                <DataTableCell dt={dt} col="avg" row={o} value={duration(o.avgDurationMs, lang)} />
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

