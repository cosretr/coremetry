import { ErrRate } from '@/components/coremetry/ErrRate';
import { lazy, Suspense, useMemo } from 'react';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { messagingTracesHref, statementTracesHref } from '@/lib/pivotHref';
import { Link } from 'react-router';
import { Spinner } from '@/components/Spinner';
import { LazyMount } from '@/components/LazyMount';
import { useDepDetail } from '@/lib/queries/dependencies';
import { fmtNum, fmtNs, timeRangeToNs } from '@/lib/utils';
import { heavyWindowWhileLive } from '@/lib/autoRefresh';
import { isClockRunning, useRefreshSettings } from '@/lib/useAutoRefresh';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef } from '@/components/ui/DataTable';
import type { TimeRange, DBDetail, MessagingDetail, DBOpStat, MsgOperationStat } from '@/lib/types';
import { Stat } from './panels/shared';
import { traceHref } from '@/lib/traceHref';
import { OraclePanel } from './panels/OraclePanel';
import { PostgresPanel } from './panels/PostgresPanel';
import { MySQLPanel } from './panels/MySQLPanel';
import { RedisPanel } from './panels/RedisPanel';
import { KafkaTopicMetrics } from './KafkaTopicMetrics'; // v0.10.1557 (v0.10.551 KafkaClientsSection yerine)
// v0.10.575 — CallerSection ARTIK PAYLAŞILIYOR: aynı (servis, pod) kırılımını
// /messaging/topic sayfası da çiziyor. Bileşen buradan çıkarıldı, davranış
// bayt-bayt aynı (yeni propların ikisi de opsiyonel ve çekmece geçmiyor).
import { CallerSection } from './CallerSection';
import { kindSeries } from './msgSeries'; // v0.10.575 — saniye→ns tek yerde
import { HelpTip } from '@/components/coremetry/HelpTip';
import { opLabelTR, isOpMissing, missingOpLast, msgOperationRows, opMissingTitle } from './msgOperations'; // v0.10.563
import { t, tf, useLang, uiT } from '@/lib/i18n'; // v0.10.2311 — çekmece metinleri arayüz dilinde (TR aynı)
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { QueryErrorInline } from '@/components/QueryError';
import { failedParts } from '@/lib/unreadParts';

// v0.9.814 — drawer'ın mini panelleri de CorePanel. LAZY: @grafana/*
// statik import edilseydi /messaging + /databases vendor chunk'ı ~1 MB
// büyürdü ve drawer AÇILMADAN da ödenirdi (Overview.tsx:26-29 ölçümü).
const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export function DetailDrawer({ system, cluster, name, instance, dbName, kind, source, range }: {
  system: string;
  // Cluster identifier — only meaningful for queue/messaging
  // rows. DB callers pass "(default)" and the backend ignores
  // it (DB queries don't have a cluster dimension).
  cluster: string;
  /** GÖRÜNEN etiket. DB tarafında SORGU KİMLİĞİ DEĞİL (aşağıya bak). */
  name: string;
  /**
   * v0.9.821 — DB satırının GERÇEK instance'ı. `name` bunun yerine
   * kullanılamaz: DependenciesTable'ın nameOf'u instance 'unknown'
   * olduğunda ETİKET olarak db.name'i basıyor, yani çekmece
   * instance=<db.name> soruyor ve MV'de instance='unknown' olduğu için
   * HİÇBİR ŞEY eşleşmiyordu — sessizce boş bir çekmece.
   */
  instance?: string;
  /**
   * v0.9.821 — satır kimliğinin ÜÇÜNCÜ alanı. Olmadan bir host'ta N
   * veritabanı olan kurulumlarda her satır AYNI çekmeceyi açıyor ve
   * host'un TOPLAMINI gösteriyordu.
   */
  dbName?: string;
  kind: 'db' | 'queue';
  // 'spans' = row came from app-emitted traces; 'receiver' = row
  // came from an OTel DB receiver. We only render the receiver-
  // specific metric panel (oracle / postgres / mysql / redis)
  // for receiver rows so the upper "Called from services" panel
  // doesn't bleed receiver-side metrics into a span-derived row.
  source: 'spans' | 'receiver';
  range: TimeRange;
}) {
  type D = DBDetail | MessagingDetail;
  const lang = useLang();
  // 2026-12-19 (Messaging tur 4, M12) — liste ortama daralabilir, çekmece DARALMAZ (ortamlı detay okuması
  // onaylanmadı; Databases D2 emsali): ortam seçiliyken rozet bunu söyler.
  const [env] = useUrlEnv();
  // v0.10.576 — React Query. Eskisi çıplak useEffect + then/catch idi ve
  // iptal YOKTU: operatör çekmeceyi kapatınca ya da başka satıra geçince
  // sunucudaki okuma sonuna kadar koşuyordu. Artık signal iletiliyor.
  //
  // ÜÇ DURUM aynen korunuyor: undefined = yükleniyor, null = boş/başarısız,
  // veri = yük. Çekmece yalnız AÇIKKEN mount ediliyor, o yüzden ayrı bir
  // `enabled` kapısına gerek yok — fetch-on-open zaten sağlanmış durumda.
  // timeRangeToNs MEMO içinde: çıplak JSX'te sonsuz refetch (v0.5.184).
  // 2026-12-19 (Messaging tur 4, M4) — /messaging oto-yenilemede: ham-spans detay okuması rung'lu
  // (snapHeavyWindow) — her tikte değil, pencerenin 1 / 5 dk basamağında yeniden anahtarlanır.
  // YALNIZ kuyruk çekmecesi ve YALNIZ saat koşarken: /databases çekmecesi bugünkü gibi tam pencere,
  // saat kapalıyken kuyruk çekmecesi de tam pencere (liste satırıyla aynı aralık, ↻ yeniden okur).
  const clockRunning = isClockRunning(useRefreshSettings());
  const snapDetail = kind === 'queue' && clockRunning;
  const detailWindow = useMemo(
    () => heavyWindowWhileLive(range, timeRangeToNs(range), snapDetail), [range, snapDetail]);
  // v0.9.821 — kimlik ÜÇLÜ ve GÖRÜNEN ETİKETTEN bağımsız: (system, instance,
  // dbName). instance verilmemişse (messaging tarafı, eski çağıranlar)
  // etikete düşülür; bu dallanma artık hook'un içinde, tek yerde.
  const detailQ = useDepDetail({
    kind, system, cluster, name, instance, dbName,
    fromNs: detailWindow.from, toNs: detailWindow.to,
  });
  const data: D | null | undefined = detailQ.isPending ? undefined : (detailQ.data ?? null);

  // v0.9.814 — mini panellerin x ekseni sorgu penceresine sabitlenir
  // (v0.9.83 kuralı): veri seyrekse eksen kendi kendine daralıp iki
  // paneli farklı zaman aralığına yayardı ve imleç senkronu yalan olurdu.
  // timeRangeToNs MEMO içinde — çıplak JSX'te sonsuz refetch (v0.5.184).
  // ERKEN DÖNÜŞLERDEN ÖNCE: hook sırası sabit kalmalı.
  const drawerXRange = useMemo(() => {
    const { from, to } = timeRangeToNs(range);
    return { from: from / 1e9, to: to / 1e9 };
  }, [range]);
  // Sync grubu destination BAŞINA: iki farklı satırın panelleri aynı
  // gruba düşerse imleç komşu destination'ın grafiğinde gezinir.
  // '-ms' soneki motor ad alanı (v0.9.789).
  const drawerSync = msSyncKey(`msg-drawer:${system}|${cluster}|${name}`); // v0.10.289

  // ERKEN DÖNÜŞLERDEN ÖNCE (rules-of-hooks): topOps türetmesi ve iki
  // hook, v0.9.873'ten beri erken dönüşlerin ARKASINDAydı — data
  // yüklenirken render hook'ları atlıyor, sıra kayıyordu. `data`
  // burada undefined/null olabilir, o yüzden `?.` + `?? []`.
  const allTopOps = data?.topOps ?? [];
  // v0.9.873 (tutarlılık denetimi BT8). Kolon ETİKETİ `kind`e bağlı, bu
  // yüzden storageKey de türetiliyor (R2 / `deps-callers-${tone}` emsali):
  // aynı anahtar altında iki farklı kolon kümesi saklanırsa kaydedilen
  // genişlikler diğer kipe taşar.
  // v0.10.943 (tablo standardı dilim 3) — hücre görünümü kolon bayraklarında
  // (numeric / mono / tone); 11px hücreler tablo boyunda, ikincil olan renkle (S3).
  const topOpsCols = useMemo<ColumnDef<DBOpStat>[]>(() => [
    { id: 'statement', label: t(kind === 'db' ? 'ui.m.statement' : 'ui.m.operation', lang),
      sortValue: o => o.statement, naturalDir: 'asc', flex: true },
    // v0.10.553 — messaging: operasyon türü (messaging.operation.type → .name
    // → .operation, okuma-anında coalesce). DB kipinde kolon yok.
    ...(kind === 'queue'
      ? [{ id: 'op', label: 'Type', sortValue: (o: DBOpStat) => o.operation ?? '', naturalDir: 'asc', width: 96, mono: true, tone: () => 'muted' } as ColumnDef<DBOpStat>]
      : []),
    { id: 'count', label: 'Count', sortValue: o => o.count,          numeric: true, width: 110 },
    { id: 'avg',   label: 'Avg',   sortValue: o => o.avgDurationMs,  numeric: true, width: 110 },
  ], [kind, lang]);
  const topOpsDt = useDataTable<DBOpStat>({
    storageKey: `deps-topops-${kind}`, columns: topOpsCols, rows: allTopOps,
    initialSort: { id: 'count', dir: 'desc' },
  });

  // v0.10.563 (Faz 4b) — messaging_summary_5m'in OPERATION kırılımı.
  // ERKEN DÖNÜŞLERDEN ÖNCE (rules-of-hooks): `data` burada undefined
  // (yükleniyor) ya da null (sorgu düştü) olabilir; o hâlde rows [] —
  // hook sırası sabit kalır. Bu dosya v0.9.873'te tam bu tuzağa düşmüştü.
  const msgOps = useMemo<MsgOperationStat[]>(
    () => msgOperationRows(kind === 'queue' && data && 'operations' in data
      ? (data as MessagingDetail).operations
      : undefined),
    [kind, data]);
  // Kolonlar SABİT (kind'e bağlı değil): tablo yalnız queue dalında
  // render ediliyor, o yüzden storageKey'i türetmeye gerek yok — tek
  // kolon kümesi, tek anahtar.
  const msgOpsCols = useMemo<ColumnDef<MsgOperationStat>[]>(() => [
    { id: 'operation', label: t('mt.col.op', lang), sortValue: o => o.operation, naturalDir: 'asc', flex: true, minWidth: 140,
      mono: true, tone: o => (isOpMissing(o.operation) ? 'faint' : 'muted') },
    { id: 'count',   label: 'Calls', sortValue: o => o.spanCount,      numeric: true, naturalDir: 'desc', width: 90 },
    { id: 'errRate', label: 'Err %', sortValue: o => o.errorRate,      numeric: true, naturalDir: 'desc', width: 90 },
    { id: 'avg',     label: 'Avg',   sortValue: o => o.avgDurationMs,  numeric: true, naturalDir: 'desc', width: 84 },
    { id: 'p50',     label: 'P50',   sortValue: o => o.p50DurationMs,  numeric: true, naturalDir: 'desc', width: 84 },
    { id: 'p95',     label: 'P95',   sortValue: o => o.p95DurationMs,  numeric: true, naturalDir: 'desc', width: 84 },
    { id: 'p99',     label: 'P99',   sortValue: o => o.p99DurationMs,  numeric: true, naturalDir: 'desc', width: 84 },
  ], [lang]);
  const msgOpsDt = useDataTable<MsgOperationStat>({
    storageKey: 'deps-msg-ops', columns: msgOpsCols, rows: msgOps,
    initialSort: { id: 'count', dir: 'desc' },
  });

  if (data === undefined) return <Spinner />;
  if (data === null) return (
    <div style={{ fontSize: 12, color: 'var(--err)' }}>
      {t('dd.failed', lang)}
    </div>
  );

  // Defensive null-coalesce — pre-v0.4.87 the backend returned
  // null for empty slices (Go nil → JSON null), which crashed
  // [...data.callers]. The store now emits [] but we keep the
  // guard in case the cache returns a stale payload across an
  // upgrade.
  const allCallers = data.callers ?? [];

  // Worst-impact callers first — operator's first triage
  // question is "which client is hitting this DB hardest?".
  // We sort by spanCount × avgMs (impact, Elastic-APM style)
  // since a 200ms call made 10k times beats a 5s call made
  // twice for cumulative load on the backend.
  const callers = [...allCallers].sort((a, b) =>
    (b.spanCount * b.avgDurationMs) - (a.spanCount * a.avgDurationMs));

  // For messaging detail we split Producers / Consumers visually
  // — the SRE's "who's publishing" and "who's consuming"
  // questions are different (publisher is usually the load
  // generator, consumer is where back-pressure shows up).
  const producers = kind === 'queue'
    ? callers.filter(c => c.role === 'producer')
    : [];
  const consumers = kind === 'queue'
    ? callers.filter(c => c.role === 'consumer')
    : [];
  const otherClients = kind === 'queue'
    ? callers.filter(c => c.role && c.role !== 'producer' && c.role !== 'consumer')
    : callers;

  // v0.10.101 — "Üretim vs Tüketim" grafiği KALDIRILDI (operatör:
  // "yazmasına gerek yok"). Payload'daki series alanı telde duruyor
  // (aynı MV okumasının yan ürünü, ayrı sorgu değil); yalnız görsel
  // tüketicisi kalktı. Geri getirme = bu bloğun git geçmişi.

  // v0.8.372 (Stage-2 M2) — span_links-correlated end-to-end
  // produce→consume latency. Tri-state: undefined = backend read
  // failed or stale pre-M2 cache (section simply absent, drawer
  // never blocks on it); linkless = zero pairs correlated (honest
  // hint instead of a fake 0ms); else chips + sparkline + the
  // slowest-pair trace pivot.
  const e2e = kind === 'queue' && 'e2e' in data
    ? (data as MessagingDetail).e2e
    : undefined;
  const e2eSeries = e2e?.series ?? [];
  // Alanı taşımayan eski önbellek yanıtında e2e yokluğu da okunamadı demektir.
  const unread = failedParts([...(data.failed ?? []), ...(kind === 'queue' && !e2e ? ['e2e'] : [])], {
    prior: t('unread.prior', lang),
    e2e: t('unread.e2e', lang), operations: t('unread.msgOps', lang), topOps: t('unread.spanNames', lang),
  }, undefined, lang);
  const callersLost = data.failed?.includes('callers') ? { kind: 'error' } as const : undefined;
  const e2eLagSeries = kindSeries(e2eSeries, p => p.avgMs, 'E2E lag');

  // v0.9.973 — sunucu cluster'ı VARSAYDI (istek cluster taşımıyordu).
  // Cluster yüklemi TAM EŞİTLİK, yani çok-cluster kurulumda aşağıdaki
  // her sayı canlı bir topic için sıfır olabilir; sıfırlanmış çekmece
  // "bu topic boşta" ile ayırt edilemez. Bunu söylemek, sessizce sıfır
  // göstermekten iyidir.
  const assumedCluster = kind === 'queue' && 'assumedCluster' in data
    ? (data as MessagingDetail).assumedCluster === true
    : false;

  return (
    <div>
      {assumedCluster && (
        <div style={{
          marginBottom: 12, padding: '6px 10px', fontSize: 11,
          color: 'var(--text2)', background: 'var(--bg2)',
          border: '1px solid var(--border)', borderRadius: 4,
        }}>
          {t('dd.cluster.a', lang)}<span className="mono">{uiT('ui.m.default')}</span>{t('dd.cluster.b', lang)}
        </div>
      )}
      {/* v0.9.257 (operator-reported, second round: "messaging
          sayfasından tracelere ulaşamıyorum bulamıyorum") — v0.9.256
          repaired the link but left it UNFINDABLE. A row click opens
          THIS drawer, and the drawer had no trace affordance at all:
          the only pivots were the destination label in the row (whose
          tooltip still advertised Explore) and two links buried below
          the fold. So the operator landed here and had nowhere to go.
          A dead link and an invisible link fail identically from the
          operator's chair. The action sits ABOVE the stat strip because
          the drawer is the landing surface, not a leaf. */}
      {kind === 'queue' && (
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 12 }}>
          {/* v0.10.575 — ÇEKMECEDEN SAYFAYA. Çekmece KALIYOR (satır tıklaması
              bugünkü gibi); bu link yalnız ikinci bir kapı açıyor: 12px'lik
              bir hücrede yaşayan beş tablo + iki grafik, tam sayfada sekmelere
              yayılıyor. /databases'in v0.9.840'ta yaptığı geçişin aynısı, ama
              çekmeceyi EMEKLİ ETMEDEN — operatör kararı. */}
          <EntityLink className="ud-pill"
                to={{ kind: 'queue', ref: { system, cluster, destination: name, range } }}
                title={t('dd.detailPageTip', lang)}>
            {t('dd.detailPage', lang)}
          </EntityLink>
          {env && (
            <span className="badge b-gray" style={{ fontSize: 10, alignSelf: 'center' }}
              data-testid="msg-drawer-env" title={tf('dbDetail.envTip', lang, { env })}>
              {tf('dbDetail.envBadge', lang, { env })}
            </span>
          )}
          <Link className="ud-pill"
                to={messagingTracesHref({ window: range, system, cluster, destination: name })}
                title={t('dd.viewTracesTip', lang)}>
            {t('dd.viewTraces', lang)}
          </Link>
          {data.errorCount > 0 && (
            <Link className="ud-pill"
                  style={{ color: 'var(--err)' }}
                  to={messagingTracesHref({
                    window: range, system, cluster, destination: name, hasError: true,
                  })}
                  title={t('dd.failedTracesTip', lang)}>
              {tf('dd.failedTraces', lang, { n: fmtNum(data.errorCount) })}
            </Link>
          )}
        </div>
      )}

      {/* v0.9.821 — KAPSAM SATIRI. Çekmecenin hangi kimliği anlattığı
          artık YAZILI. Eskiden çekmece (system, instance) soruyordu ama
          satır (system, instance, db_name) idi: bir host'ta N
          veritabanı olan kurulumlarda hangi satıra tıklanırsa tıklansın
          aynı toplam açılıyordu ve hiçbir şey bunu söylemiyordu. Boş
          dbName hâlâ mümkün (eski derin linkler) ve o zaman da AÇIKÇA
          "tüm veritabanları" deniyor — sessiz bir kapsam bir daha
          olmasın. */}
      {kind === 'db' && (
        <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 8 }}>
          {t('dd.scope', lang)}{' '}
          <span className="mono" style={{ color: 'var(--text2)' }}>
            {system} / {instance ?? name}
          </span>
          {dbName
            ? <>{t('dd.scope.db', lang)}<span className="mono" style={{ color: 'var(--text2)' }}>{dbName}</span></>
            : <> · <b>{t('dd.scope.all', lang)}</b>{t('dd.scope.allNote', lang)}</>}
        </div>
      )}

      {/* Aggregate strip on top — same numbers as the row but
          repeated here so the drawer reads on its own when
          screenshotted into a postmortem. */}
      <div style={{
        display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(120px, 1fr))',
        gap: 10, marginBottom: 14,
      }}>
        <Stat label={t('deps.col.calls', lang)} value={fmtNum(data.spanCount)} />
        <Stat label={t('dd.stat.errors', lang)} value={fmtNum(data.errorCount)} />
        <Stat label={t('dd.stat.errRate', lang)} value={percent(data.errorRate, lang, { from: 'pct' })}
              tone={data.errorRate > 5 ? 'err' : data.errorRate > 0 ? 'warn' : 'ok'} />
        <Stat label={t('deps.col.avg', lang)} value={duration(data.avgDurationMs, lang)} />
        {/* v0.9.263 — P50 / P95 come off the SAME db_caller_summary_5m /
            messaging_caller_summary_5m TDigest merge that already produced
            P99 (indices 1 and 2 of the 3-wide state), so the drawer answers
            "typical vs tail" without a second query. '—' rather than 0.0 ms
            when a warm cached payload predates the fields. */}
        {/* i18n-exempt: yüzdelik gösterimi (P50 / P95 / P99), iki dilde aynı */}
        <Stat label="P50"       value={duration(data.p50DurationMs, lang)} />
        {/* i18n-exempt: yüzdelik gösterimi */}
        <Stat label="P95"       value={duration(data.p95DurationMs, lang)} />
        {/* i18n-exempt: yüzdelik gösterimi */}
        <Stat label="P99"       value={duration(data.p99DurationMs, lang)} />
      </div>

      {/* v0.8.364 — produce vs consume rate over the window (5-min
          buckets, rendered per-minute). Splits the aggregate call
          rate by span kind so a producer surge with a stalled
          consumer reads instantly. Colours mirror the RoleBadge
          tones below (producer = accent, consumer = ok).
          v0.8.372 — the third (pre-seated) slot carries the e2e
          lag sparkline: avg produce→consume latency per bucket. */}
      {/* v0.9.814 — üç sparkline CorePanel mini paneline döndü. Eski
          <Sparkline> 26px'lik, eksensiz, tooltip'siz bir şeritti: eğrinin
          ŞEKLİ görünüyor ama "ne zaman" ve "ne kadar" görünmüyordu, yani
          drawer'ı açan operatör olayın saatini yine tablodan tahmin
          etmek zorundaydı. Üçü AYNI sync grubunda (destination başına
          ayrı grup) — imleç birlikte gezer, yani üretim düşüşü ile
          gecikme sıçraması aynı x'te okunur. */}
      {e2eSeries.length > 1 && (
        <div className="ov-mb">
          {(
            <LazyMount minHeight={170}>
              <Suspense fallback={<div style={{ height: 170, display: 'grid', placeItems: 'center' }}><Spinner /></div>}>
                <CorePanelMultiLazy
                  // Bu panel UÇTAN UCA gecikme (produce→consume, span_links
                  // korelasyonu) — sayfa üstündeki "span gecikmesi"
                  // panelinden FARKLI bir büyüklük. Başlık ikisini
                  // karıştırmasın diye kaynağını söylüyor.
                  title={t('dd.e2eTitle', lang)}
                  storageKey="msg-drawer-e2e"
                  height={150} unit="ms" xRange={drawerXRange} syncKey={drawerSync}
                  note={t('dd.e2eNote', lang)}
                  items={[
                    { name: 'E2E lag', role: 'data', series: e2eLagSeries },
                  ]} />
              </Suspense>
            </LazyMount>
          )}
        </div>
      )}

      {/* v0.8.372 (Stage-2 M2) — end-to-end produce→consume latency
          off span_links (consumer spans link back to the producer
          span of the message they processed). The slowest correlated
          pair doubles as the exemplar pivot into the consumer's
          trace. Linkless renders the honest "SDKs aren't emitting
          links" hint instead of a meaningless 0ms. */}
      {/* Sunucu uçtan uca okuması düşerse alanı göndermez. */}
      {unread && <QueryErrorInline {...unread} />}
      {e2e && (
        <div style={{ marginBottom: 14 }}>
          <div style={{ fontSize: 10, fontWeight: 700, color: 'var(--text3)',
                        textTransform: 'uppercase', letterSpacing: '.5px', marginBottom: 4 }}>
            {t('dd.e2eHead', lang)}
          </div>
          {e2e.linkless ? (
            <div style={{ fontSize: 12, color: 'var(--text3)' }}>
              {t('dd.e2eLinkless', lang)}
            </div>
          ) : (
            <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
              <span className="badge b-gray" style={{ fontFamily: 'var(--font-mono)' }}>
                p50 {fmtNs(e2e.p50Ms * 1e6)}
              </span>
              <span className="badge b-gray" style={{ fontFamily: 'var(--font-mono)' }}>
                p95 {fmtNs(e2e.p95Ms * 1e6)}
              </span>
              <span className="badge b-gray" style={{ fontFamily: 'var(--font-mono)' }}>
                p99 {fmtNs(e2e.p99Ms * 1e6)}
              </span>
              <span style={{ fontSize: 11, color: 'var(--text3)' }}>
                {tf('dd.e2ePairs', lang, { n: fmtNum(e2e.count) })}
              </span>
              {e2e.slowestConsumerTraceId && (
                <Link
                  to={traceHref(e2e.slowestConsumerTraceId, { pageRange: range })}
                  title={e2e.slowestProducerTraceId
                    ? tf('dd.e2eSlowTipP', lang, { id: e2e.slowestProducerTraceId })
                    : t('dd.e2eSlowTip', lang)}
                  style={{ fontSize: 11, color: 'var(--accent2)', fontWeight: 500,
                           whiteSpace: 'nowrap' }}>
                  {tf('dd.e2eSlowLink', lang, { d: fmtNs((e2e.slowestLagMs ?? 0) * 1e6) })}
                </Link>
              )}
            </div>
          )}
        </div>
      )}

      {/* Oracle-specific drill-down — only renders when the system
          is oracle. Reads the oracledb-receiver-flavoured metrics
          panel (sessions / processes / counters / tablespaces).
          The backend serves synthetic numbers with synthetic=true
          when no receiver data exists in the window so the panel
          still renders during integration setup. */}
      {/* Receiver-specific panels gated on source — app-derived
          rows (the "Called from services" panel) intentionally
          hide these so receiver-side metrics don't bleed in. */}
      {source === 'receiver' && kind === 'db' && system.toLowerCase() === 'oracle' && (
        <OraclePanel instance={name} range={range} />
      )}
      {source === 'receiver' && kind === 'db' && (system.toLowerCase() === 'postgresql' || system.toLowerCase() === 'postgres') && (
        <PostgresPanel instance={name} range={range} />
      )}
      {source === 'receiver' && kind === 'db' && (system.toLowerCase() === 'mysql' || system.toLowerCase() === 'mariadb') && (
        <MySQLPanel instance={name} system={system.toLowerCase()} range={range} />
      )}
      {source === 'receiver' && kind === 'db' && system.toLowerCase() === 'redis' && (
        <RedisPanel instance={name} range={range} />
      )}

      {/* Per-(service, pod) breakdown — the SRE's "which client
          is shouting at this DB / queue" answer. Sorted by impact
          (spanCount × avgMs) so the heaviest cumulative consumer
          surfaces first. For messaging we split Producers /
          Consumers since they answer different questions. */}
      {kind === 'queue' ? (
        <>
          <CallerSection
            title={tf('dd.publishers', lang, { n: producers.length })}
            rows={producers}
            emptyMessage={t('dd.noProducers', lang)} state={callersLost}
            tone="producer" range={range} />
          <CallerSection
            title={tf('dd.consumers', lang, { n: consumers.length })}
            rows={consumers}
            emptyMessage={t('dd.noConsumers', lang)} state={callersLost}
            tone="consumer" range={range} />
          {otherClients.length > 0 && (
            <CallerSection
              title={tf('dd.otherClients', lang, { n: otherClients.length })}
              rows={otherClients}
              emptyMessage=""
              tone="other" range={range} />
          )}
          {/* v0.10.563 (Faz 4b) — OPERASYON kırılımı, messaging_summary_5m'in
              kendi operation boyutundan. Yukarıdaki Publishers/Consumers
              tabloları messaging_caller_summary_5m'den geliyor (çağıran
              boyutu); bu tablo AYNI pencereyi BAŞKA bir eksende kesiyor, o
              yüzden toplamlar birebir tutmayabilir ve bu bir hata DEĞİL.

              TRACE PİVOTU YOK — bilerek. messagingTracesHref'in `operation`
              parametresi span ADINA (`name` = …) çeviriyor; buradaki değer
              ise operasyon TÜRÜ (messaging.operation.type coalesce'u).
              İkisini eşitleyen bir link, var olamayacak satırlara işaret
              eden ölü bir link olurdu — v0.9.256'nın tam olarak kapattığı
              sınıf. Tür bazlı bir pivot ancak /traces o niteliği indeksli
              anahtar olarak kabul edince gelir. */}
          <div style={{ marginBottom: 14 }}>
            <div style={{
              display: 'flex', alignItems: 'center', gap: 8,
              fontSize: 12, fontWeight: 700, marginBottom: 6, color: 'var(--text2)',
            }}>
              <span aria-hidden style={{
                width: 8, height: 8, borderRadius: 2, background: 'var(--purple)',
              }} />
              {tf('dd.opsHead', lang, { n: msgOps.length })}
            </div>
            {/* Bölüm GİZLENMİYOR: yokluğu söylemek, bakılmamış gibi
                görünmekten iyidir (boş küme kaybolur, sıfır olmaz).
                v0.10.954 — tablo standardı T12: soluk satır tablonun
                İÇİNDE, sütun başlıkları durur. */}
            <div className="table-wrap">
              <table {...msgOpsDt.tableProps}>
                <DataTableColgroup dt={msgOpsDt} />
                <DataTableHead dt={msgOpsDt} />
                <tbody>
                  {msgOpsDt.sortedRows.length === 0 ? (
                    <DataTableState dt={msgOpsDt} kind="empty" message={t('dd.opsEmpty', lang)} />
                  ) : missingOpLast(msgOpsDt.sortedRows).map((o, i) => {
                    const missing = isOpMissing(o.operation);
                    return (
                      <tr key={`${o.operation}|${i}`}>
                        <DataTableCell dt={msgOpsDt} col="operation" row={o}
                          title={missing ? opMissingTitle(lang) : o.operation}>
                          {opLabelTR(o.operation, lang)}{missing && <HelpTip text={opMissingTitle(lang)} />}
                        </DataTableCell>
                        <DataTableCell dt={msgOpsDt} col="count" row={o} value={fmtNum(o.spanCount)} />
                        <DataTableCell dt={msgOpsDt} col="errRate" row={o}>
                          <ErrRate pct={o.errorRate}
                                title={tf('dd.errSpans', lang, { n: fmtNum(o.errorCount) })}>
                            {percent(o.errorRate, lang, { from: 'pct' })}
                          </ErrRate>
                        </DataTableCell>
                        <DataTableCell dt={msgOpsDt} col="avg" row={o} value={duration(o.avgDurationMs, lang)} />
                        <DataTableCell dt={msgOpsDt} col="p50" row={o} value={duration(o.p50DurationMs, lang)} />
                        <DataTableCell dt={msgOpsDt} col="p95" row={o} value={duration(o.p95DurationMs, lang)} />
                        <DataTableCell dt={msgOpsDt} col="p99" row={o} value={duration(o.p99DurationMs, lang)} />
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </div>
          {/* v0.10.551 — Kafka istemci metrikleri: span tarafından SONRA, Top
              operations'tan ÖNCE (operatör mockup onayı). v0.10.1557 — topic
              sayfasıyla aynı görünüm (KafkaTopicMetrics kompakt kipi, doğrudan VM). */}
          <KafkaTopicMetrics system={system} cluster={cluster} topic={name} range={range} win={detailWindow} compact />
        </>
      ) : (
        <CallerSection
          title={uiT('ui.m.byClientServicePod', { a: callers.length, b: callers.length === 1 ? 'row' : 'rows' })}
          rows={callers}
          emptyMessage={t('dd.noCallers', lang)} state={callersLost}
          tone="db" range={range} />
      )}

      {/* Top operations — for DBs the first 80 chars of
          db_statement (collapses unparameterised SQL); for
          messaging the span name (publish / consume / process). */}
      {/* v0.10.967 — dtNoState: durum satırı yok — bölüm yalnız operasyon varken
          çizilir (kendini gizleme, tarif §2); yükleniyor / hata çekmecenin tek
          okumasına ait (erken dönüşler, yukarıda). */}
      {allTopOps.length > 0 && (
        <div>
          <div style={{ fontSize: 12, fontWeight: 700, marginBottom: 6,
                         color: 'var(--text2)' }}>
            {kind === 'db'
              ? uiT('ui.m.topStatementsFirst80Chars', { a: allTopOps.length })
              : tf('dd.topOps', lang, { n: allTopOps.length })}
          </div>
          {/* v0.9.821 — KİMLİK FARKI TEK SATIRDA. Bu tablo ham
              db_statement'ın İLK 80 KARAKTERİNE göre grupluyor; sayfadaki
              "En pahalı ifadeler" tablosu ve /databases/slow-queries ise
              NORMALİZE edilmiş ifadenin hash'ine (stmt_hash) göre. İki
              gruplama aynı SQL'i farklı sayıda satıra bölebilir —
              parametreleri satır içinde taşıyan iki sorgu ilk 80 karakterde
              aynıysa burada TEK satır, hash'te İKİ satır olur (ya da tam
              tersi: 80. karakterden sonra ayrışan iki sorgu burada iki
              satır, normalizasyondan sonra tek). Sayılar bu yüzden birebir
              tutmayabilir ve bu bir hata DEĞİL. */}
          {kind === 'db' && (
            <div style={{ fontSize: 10.5, color: 'var(--text3)', marginBottom: 6, lineHeight: 1.45 }}>
              {t('dd.group.a', lang)}<b>{t('dd.group.b', lang)}</b>{t('dd.group.c', lang)}<b>{t('dd.group.d', lang)}</b>{t('dd.group.e', lang)}
            </div>
          )}
          {/* v0.9.873 (tutarlılık denetimi BT8) — yapışkanlık `is-scroll`
              sınıfına devredildi. Satır içi `<thead style={{position:
              'sticky'}}>` primitife geçişte KAYBOLURDU (DataTableHead
              v0.9.697'den beri position'ı satır içi yazmıyor) — bu dosyanın
              kendi MT5 itirafının tekrarı olurdu. `is-fit` DEĞİL: kaydırma
              bu kabın İÇİNDE, referans sayfa barı değil. */}
          <div className="table-wrap is-scroll" style={{ maxHeight: 240 }}>
            <table {...topOpsDt.tableProps}>
              <DataTableColgroup dt={topOpsDt} />
              <DataTableHead dt={topOpsDt} />
              <tbody>
                {topOpsDt.sortedRows.map((o, i) => (
                  <tr key={i}>
                    {/* v0.10.943 — kimlik hücresi: 11px düştü, renk EKLENMEDİ (ifade
                        ikincil değil). maxWidth sabit düzende etkisizdi (genişlik
                        colgroup'ta), wordBreak da nowrap altında ölüydü. */}
                    <td className="mono">
                      {o.statement
                        ? (
                          <>
                            {o.statement}
                            {/* Trace exemplars — DB rows only. No
                                per-statement service in this drawer
                                (it's the DB-side aggregate), so we
                                scope on db.statement LIKE + rootOnly=
                                false and leave service unset. */}
                            {/* v0.9.256 — bu bağlantı `kind === 'db'` ile
                                kapalıydı, yani mesajlaşmadaki EN doğal pivot
                                (bu operasyonun trace'leri) tek satır kod
                                yüzünden yoktu. DB tarafı statement'a göre
                                LIKE-öneki ile; kuyruk tarafı destination +
                                operasyon adına göre tam eşleşme — ikisi farklı
                                sorgu, o yüzden ayrı helper'lar. */}
                            <Link to={kind === 'db'
                              ? statementTracesHref({ window: range, statement: o.statement })
                              : messagingTracesHref({
                                window: range, system, cluster, destination: name,
                                operation: o.statement,
                              })}
                              title={kind === 'db'
                                ? uiT('ui.m.findTracesRunningThisStatementLike')
                                : t('dd.opTraces', lang)}
                              style={{
                                marginLeft: 8, fontSize: 10, whiteSpace: 'nowrap',
                                color: 'var(--accent2)', fontWeight: 500,
                              }}>
                              {t('dd.toTraces', lang)}
                            </Link>
                          </>
                        )
                        : <span style={{ color: 'var(--text3)' }}>{t('hm.empty', lang)}</span>}
                    </td>
                    {kind === 'queue' && (
                      <DataTableCell dt={topOpsDt} col="op" row={o} value={o.operation} />
                    )}
                    <DataTableCell dt={topOpsDt} col="count" row={o} value={fmtNum(o.count)} />
                    <DataTableCell dt={topOpsDt} col="avg" row={o} value={duration(o.avgDurationMs, lang)} />
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
