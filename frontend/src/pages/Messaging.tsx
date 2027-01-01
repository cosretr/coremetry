import { useCallback, useEffect, useMemo, useState } from 'react';
import { useEscLayer } from '@/lib/escLayer';
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { Link, useSearchParams } from 'react-router';
import { useRememberList } from '@/lib/listReturn';
import { useQuery, keepPreviousData } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { Empty } from '@/components/Spinner';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { DependenciesTable, type DepRow } from '@/components/DependenciesTable';
import type { DataTableStateProps } from '@/components/ui/DataTable';
import { api } from '@/lib/api';
import { timeRangeToNs } from '@/lib/utils';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { encodeDestinationParam, decodeDestinationParam } from './messaging/destinationParam';
import { depRowKey } from '@/lib/depsTable';
import type { MessagingInstance, MessagingOverview } from '@/lib/types';
import { ListPage } from '@/components/coremetry/ListPage';
import { Button as ShButton } from '@/components/shadcn/button';
import { useHttpPromql } from '@/lib/queries/httpMetrics';
import { topicLagMap, sortByLag } from './messaging/topicLag'; // v0.10.1959
import { KAFKA_LIST_ITEMS, kafkaTopicStats, kafkaListSummary, kafkaSvcNameItems, kafkaSvcNames, kafkaTopicKey, sharedKafkaTopicKeys, type KafkaListSummary, type KafkaTopicStat } from './messaging/kafkaOverview'; // v0.10.1961
import { KafkaConsumersTable } from './messaging/KafkaConsumersTable';
import { Tabs, TabsList, TabsTrigger } from '@/components/shadcn/tabs';
import { fmtSmart } from '@/lib/chartFmt';
import { fmtNum } from '@/lib/utils';
import { t, tf, useLang, useT, type Lang, uiT } from '@/lib/i18n'; // v0.10.2306 — sayfa metinleri arayüz dilinde (TR aynı)
import { useUrlEnv } from '@/lib/useUrlEnv';
import { LIVE_META } from '@/lib/autoRefresh';
import { HttpEnvScopeBand, HttpStat } from '@/pages/service/httpMetricsViz';
import type { HttpEnvScopeView } from '@/lib/httpEnvScopeNote';
import { spanHorizonNotice } from '@/pages/databases/horizonNotice';
import { queueRowProblems } from './messaging/queueProblems';
import type { MsgProblemSummary } from '@/lib/types';

// /messaging — top-level queue / topic technologies overview.
// Kafka brokers, RabbitMQ vhosts, IBM MQ queues, NATS subjects,
// SQS / Kinesis streams — anything OTel's messaging.system
// semconv touches.
//
// useQuery + keepPreviousData: revisits land instantly, range
// changes paint the old data underneath while the new payload
// fetches. staleTime aligns with the backend's 30s cache TTL
// so most refetches hit the warm slot.
//
// v0.8.364 (Stage-2 M1):
//   • Produce/min + Consume/min + P50 columns (producer/consumer
//     split off messaging_caller_summary_5m; p50 off the existing
//     TDigest state).
//   • "Compare vs prior" toggle → TrendDelta badges (the endpoints
//     v0.5.404 pattern; opt-in, doubles the backend scan).
//   • ?destination= URL param drives the topic detail drawer
//     (URL-first house rule; replace:true, Esc/✕ clears).
type MsgView = 'topics' | 'consumers';

export default function MessagingPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  useRememberList('/messaging');
  const [params, setParams] = useSearchParams();
  // Prior-window comparison — off by default (second CH scan);
  // session-local like the endpoints toggle.
  // v0.9.399 (desen paritesi) — compare oturum state'inden URL'e
  // (?compare=prior, Endpoints deseniyle birebir): copy-link ve saved
  // view artık compare durumunu da taşıyor.
  // v0.10.574 — TEK useSearchParams örneği. İkinci bir örnek (mparams)
  // aynı URL durumunu ayrı bir isimle okuyordu: hata değildi (iki yazıcı da
  // fonksiyonel biçimi kullanıyor, yani birbirini ezmiyor) ama okuyan
  // "iki ayrı durum mu" diye duraklıyordu ve fonksiyonel biçimden sapan
  // ileride bir düzenleme sessizce ezme üretirdi.
  const compare = params.get('compare') === 'prior';
  const setCompare = (v: boolean) => setParams(prev => {
    const next = new URLSearchParams(prev);
    if (v) next.set('compare', 'prior'); else next.delete('compare');
    return next;
  }, { replace: true });
  // Memoize on range identity — without this, a relative range
  // resolved fresh every render reshuffles the useQuery key
  // and the table refetches on every paint.
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  // 2026-12-19 (Messaging tur 4, M12) — global Topbar ortam süzgeci. Seçiliyken liste ham spans'ten okunur
  // (sunucu zarfı source:'raw' der, şerit söyler); seçili değilken istek ve anahtar değeri bugünküyle aynı.
  // Kafka şeridi / Kafka kolonları (VM, topic adına göre) ortama göre DARALMAZ: bant söyler.
  const [env] = useUrlEnv();
  const q = useQuery({
    queryKey: ['messaging', from, to, compare, env],
    queryFn: () => api.messaging(from, to, compare ? 'prior' : undefined, env || undefined).then(r => r ?? []),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
  });
  // 2026-12-19 (Messaging tur 4, M5) — satır başına AÇIK problem (kuyruk öznesi). Databases emsali: statik
  // anahtar (açık problem "şimdi", özne ortamsız), saatin tikinde tazelenir (LIVE_META; gizli sekmede tik yok).
  // Yükleniyor / hata hâlinde hücre sessiz "—"; ilk okuma düşerse tablonun üstünde tek nötr satır.
  const problemsQ = useQuery({
    queryKey: ['messaging-problems'],
    queryFn: ({ signal }) => api.messagingProblems(signal),
    staleTime: 15_000,
    meta: LIVE_META,
  });
  const problemSubjects = problemsQ.data?.subjects;
  const problemsLoadFailed = problemsQ.isError && !problemsQ.data;

  // v0.8.364 — URL-first topic detail drawer. ?destination=
  // encodes the row's full identity (system|cluster|destination,
  // each field URI-encoded — see destinationParam.ts); a copied
  // link reopens the same drawer. replace:true so drawer churn
  // doesn't pile history entries.
  const destRef = useMemo(
    () => decodeDestinationParam(params.get('destination')),
    [params],
  );
  const setOpenRow = useCallback((row: DepRow | null) => {
    setParams(prev => {
      const next = new URLSearchParams(prev);
      if (row) {
        next.set('destination', encodeDestinationParam({
          system: row.system,
          cluster: row.cluster ?? '(default)',
          destination: row.destination ?? '',
        }));
      } else {
        next.delete('destination');
      }
      return next;
    }, { replace: true });
  }, [setParams]);
  // v0.9.821 — anahtar TEK NÜSHADAN (depRowKey). Elle yazılmış kopya
  // DependenciesTable'ın ürettiği anahtarla ayrışabilirdi ve ayrışsa
  // drawer HİÇ AÇILMAZDI: sessiz, tip hatası vermeyen bir kırılma.
  // (Anahtar db.name alanı kazandı; messaging satırları onu taşımadığı
  // için burada boş kalıyor ve şekil eskisiyle uyumlu.)
  const openRowKey = destRef
    ? depRowKey({
        system: destRef.system,
        cluster: destRef.cluster,
        destination: destRef.destination,
      })
    : null;

  // Esc clears the drawer param (✕ inside the drawer does the same
  // through onOpenRowChange(null)).
  // v0.9.950 (E2/Ö28) — KATMAN. Çekmecenin İÇİNDE bir popover açıkken
  // ilk Esc ona ait; çekmece ancak en üstteyken kapanır.
  useEscLayer(!!destRef, () => setOpenRow(null));

  // The backend ships raw window counts (window-independent,
  // compare-safe); the page owns the window so it derives the
  // /min rates here. Prior windows are equal-length by
  // construction, so the same divisor applies.
  const windowMins = Math.max((to - from) / 60e9, 1 / 60);
  // v0.10.1959 — Kafka lag VM'den (servis Messaging sekmesiyle aynı metrik); anlık, 30 sn önbellek.
  // v0.10.1961 (Kafka UI düzeni) — aynı anlık okumaya Partitions / Producers / Consumers / Produce/s /
  // Consume/s / gönderim hatası eklendi (topic etiketli seriler; sorgular kafkaOverview'da testli).
  const win = useMemo(() => ({ from, to }), [from, to]);
  const lang = useLang();
  const kq = useHttpPromql(KAFKA_LIST_ITEMS, win);
  const lagMap = useMemo(() => topicLagMap(kq.data.lag), [kq.data.lag]);
  const kStats = useMemo(() => kafkaTopicStats(kq.data),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- veri kimliği sorgu sonuçları
    [kq.data.produce, kq.data.consume, kq.data.sendErr, kq.data.parts, kq.data.prodCnt, kq.data.consCnt]);
  const consTotal = kq.data.consTotal?.[0]?.points?.at(-1)?.value ?? 0;
  const kSummary = useMemo(() => kafkaListSummary(kStats, lagMap, Math.round(consTotal)), [kStats, lagMap, consTotal]);
  // v0.10.1974 — servis ADLARI yalnız görünen sayfanın Kafka topic'leri için (seri tavanı aşılmasın).
  const [pageTopics, setPageTopics] = useState<string[]>([]);
  const onPageRows = useCallback((rs: DepRow[]) => {
    setPageTopics(rs.filter(r => r.system === 'kafka' && r.destination).map(r => r.destination!));
  }, []);
  const nameItems = useMemo(() => kafkaSvcNameItems(pageTopics), [pageTopics]);
  const nq = useHttpPromql(nameItems, win, nameItems.length > 0);
  const svcNames = useMemo(() => kafkaSvcNames(nq.data.prodSvc, nq.data.consSvc), [nq.data.prodSvc, nq.data.consSvc]);
  const view: MsgView = kSummary && params.get('view') === 'consumers' ? 'consumers' : 'topics';
  const setView = (v: MsgView) => setParams(prev => {
    const next = new URLSearchParams(prev);
    if (v === 'consumers') next.set('view', 'consumers'); else next.delete('view');
    return next;
  }, { replace: true });
  // v0.9.813 — zarf. `?? []` HER İKİ eksikliği karşılar: yanıt yok ve
  // rows yok. Tavan bilgisi ayrı okunur — şerit tabloyu değil listeyi
  // niteliyor, bu yüzden filtrelenmiş satır sayısına DEĞİL sunucunun
  // döndürdüğü ham sayıya bakar.
  const ov = q.data as MessagingOverview | undefined;
  const list = useMemo(() => ov?.rows ?? [], [ov]);
  const rowsCapped = ov?.rowsCapped === true;
  const windowSec = useMemo(() => (to - from) / 1e9, [from, to]);
  const spanNotice = useMemo(
    () => (ov?.source === 'raw' ? spanHorizonNotice(windowSec, ov?.spanHorizonDays, lang) : null),
    [windowSec, ov?.source, ov?.spanHorizonDays, lang],
  );
  const rowLimit = ov?.rowLimit ?? 0;
  // 2026-12-19 (Messaging tur 3, M2) — Kafka okumaları yalnız topic adına göre: aynı ad birden çok satırda
  // geçiyorsa o satırların Kafka hücreleri ortak değeri gösterir ve işaretlenir. Sayfanın TÜM satırları.
  const sharedTopics = useMemo(() => sharedKafkaTopicKeys(list), [list]);
  const rows = useMemo<DepRow[]>(() => {
    const mapped = list.map((d: MessagingInstance): DepRow => {
      const hasPrior = d.priorSpanCount !== undefined;
      return {
        system: d.system,
        cluster: d.cluster,
        destination: d.destination,
        spanCount: d.spanCount,
        errorCount: d.errorCount,
        errorRate: d.errorRate,
        avgDurationMs: d.avgDurationMs,
        p99DurationMs: d.p99DurationMs,
        p50DurationMs: d.p50DurationMs,
        p95DurationMs: d.p95DurationMs,
        producePerMin: (d.produceCount ?? 0) / windowMins,
        consumePerMin: (d.consumeCount ?? 0) / windowMins,
        produceCount: d.produceCount,
        consumeCount: d.consumeCount,
        produceErrors: d.produceErrors,
        consumeErrors: d.consumeErrors,
        // v0.9.816 — gecikme ayrışması (publish vs process p95).
        produceP95Ms: d.produceP95Ms,
        consumeP95Ms: d.consumeP95Ms,
        // Prior fields only when the row had a prior twin —
        // otherwise the delta badges must stay hidden (a zeroed
        // prior would render a bogus NEW badge). omitempty on the
        // backend guarantees priorSpanCount is present iff matched.
        priorSpanCount: d.priorSpanCount,
        priorErrorCount: hasPrior ? (d.priorErrorCount ?? 0) : undefined,
        priorProducePerMin: hasPrior ? (d.priorProduceCount ?? 0) / windowMins : undefined,
        priorConsumePerMin: hasPrior ? (d.priorConsumeCount ?? 0) / windowMins : undefined,
        priorAvgMs: d.priorAvgMs,
        priorP50Ms: d.priorP50Ms,
        priorP99Ms: d.priorP99Ms,
        callers: d.callers ?? [],
        // v0.10.1974 — eşleme anahtarı: consumer metriği topic adında "." yerine "_" yazar.
        lag: d.system === 'kafka' ? lagMap.get(kafkaTopicKey(d.destination)) : undefined,
        kafka: d.system === 'kafka' ? withNames(kStats.get(kafkaTopicKey(d.destination)), svcNames.get(kafkaTopicKey(d.destination))) : undefined,
        ...(d.system === 'kafka' && sharedTopics.has(kafkaTopicKey(d.destination)) ? { kafkaShared: true } : {}),
        ...problemFields(d, problemSubjects, lang),
      };
    });
    // v0.10.1959 — lag'i olan topic'ler üstte (azalan), gerisi çağrı hacmine göre.
    return sortByLag(mapped);
  }, [list, windowMins, lagMap, kStats, svcNames, sharedTopics, problemSubjects, lang]);
  // Consumers sekmesinde topic bağlantısı: span tarafında topic tek cluster'daysa o cluster.
  const clusterOf = useMemo(() => {
    const m = new Map<string, string | null>();
    for (const d of list) {
      if (d.system !== 'kafka') continue;
      const k = kafkaTopicKey(d.destination);
      const prev2 = m.get(k);
      m.set(k, prev2 === undefined || prev2 === d.cluster ? d.cluster : null);
    }
    return (topic: string) => m.get(kafkaTopicKey(topic)) ?? undefined;
  }, [list]);

  // v0.10.954 — tablo standardı T12 (P6): yükleniyor / hata / boş artık
  // DependenciesTable'ın İÇİNDE (başlık durur); tablo her durumda çizilir.
  // Sıra eskisiyle aynı. Eski hata metninin çaresi (ClickHouse bağlantısı,
  // aralık seçici yeniden çalıştırır) korunur; yeniden dene düğmesi yoktu,
  // yok. Satır VARKEN hata (eski veriyle başarısız yenileme) eskisi gibi
  // tablonun üstünde kutu — satırlar kalır, hata gizlenmez.
  const depState: Omit<DataTableStateProps<DepRow>, 'dt' | 'leading' | 'trailing'> =
    q.isPending ? { kind: 'loading', skeletonRows: 8 }
    : q.isError ? {
        kind: 'error',
        error: q.error,
        onRetry: () => void q.refetch(),
      }
    : {
        kind: 'empty',
        message: t('msg.empty', lang),
      };

  return (
    <>
      <Topbar title={tn('nav.messaging')} range={range} onRangeChange={setRange} envApplies />
      {/* Liste şablonu FAZ 4 (list-page-audit §5.1; Databases emsali, ikisi de DependenciesTable):
          açıklama paragrafı (K12) ve Kafka şeridi + Topics/Consumers sekmeleri (K7) şablonun üstünde,
          bugünkü sırada. Filtre satırında yalnız kayıtlı görünüm (sağ küme); arama yuvası boş, sayfa
          araması tablonun kendi şeridinde kalır (?q / ?msys, K6). Ana düğme yok (K2). Kıyas tablo
          üstü sağda görünüm seçeneği (K3), bugünkü gibi yalnız Topics görünümünde. */}
      <ListPage
        header={(
          <>
            {/* 2026-12-19 (Messaging tur 2, M8) — açıklama paragrafı HelpTip'e indi (ev kuralı:
                açıklama paragrafı yok); metin katalogda TR + EN. RPC bağlantısı görünür kalır,
                ne işe yaradığı kendi ipucunda (msg.consumersHint). v0.9.256 — satır DRAWER
                açar, trace'e gitmez: ipucu bunu söyler (msg.clickHint). */}
            <div className="msg-help-row">
              <HelpTip text={`${t('msg.help', lang)} ${t('msg.clickHint', lang)}`} testId="msg-help" />
              <Link to="/endpoints?entry=rpc" title={t('msg.consumersHint', lang)}>{t('msg.rpcLink', lang)}</Link>
            </div>
            {/* M12 — Kafka okumaları ortamsız: ortam seçiliyken servis Messaging sekmesinin bandı (HttpEnvScopeBand). */}
            {kSummary && env && (
              <HttpEnvScopeBand view={kafkaEnvView(lang)} style={{ display: 'block', marginBottom: 8 }} />
            )}
            {kSummary && <KafkaStrip s={kSummary} />}
            {kSummary && (
              <Tabs value={view} onValueChange={v => setView(v as MsgView)} className="msg-kafka-tabs">
                <TabsList variant="line" aria-label={t('msg.tabs', lang)}>
                  <TabsTrigger value="topics">{t('msg.tab.topics', lang)}<span className="tab-count">{fmtNum(rows.length)}</span></TabsTrigger>
                  <TabsTrigger value="consumers">{t('tab.consumers', lang)}<span className="tab-count">{fmtNum(kSummary.consumerServices)}</span></TabsTrigger>
                </TabsList>
              </Tabs>
            )}
          </>
        )}
        search={null}
        // v0.9.405 — URL-state taşıyan sayfa görünüm kaydedebilmeli (saved_views, Endpoints emsali).
        saved={<SavedViewsBar page="messaging" variant="compact" />}
        // K3: kıyas görünüm seçeneği. v0.10.1025 (R1) — /databases ile aynı ipucu: süren pencerede
        // prior sayaçları (çağrı, hata, üretim/tüketim) dolu kısma oranlı.
        viewOptions={view === 'topics' && (
          <ShButton variant="secondary" size="xs" aria-pressed={compare}
            title={t('msg.compareTitle', lang)}
            onClick={() => setCompare(!compare)}>
            {t('dbList.compare', lang)}
          </ShButton>
        )}>
        {/* v0.9.834 — v0.9.814'ün KPI şeridi + üç grafiği KALDIRILDI
            (operatör: bu metrikler gereksiz). Sayfa tabloya döndü;
            /api/messaging/series ve okuyucusu da silindi — tüketicisi
            kalmayan bir uç, ödenen ama okunmayan bir CH taramasıdır. */}
        {/* M12 — dürüstlük şeritleri (Databases emsali): kaynak ham span'ler / süre sınırı / ufuk. */}
        {ov?.source === 'raw' && !ov.timedOut && (
          <div className="dep-strip dep-strip--info" data-testid="msg-raw-strip">
            <span>{tf('msg.raw', lang, { env })}</span>
            <HelpTip text={t('msg.rawHelp', lang)} />
          </div>
        )}
        {ov?.timedOut && (
          <div className="dep-strip" data-testid="msg-raw-timeout">
            <span>{tf('msg.rawTimedOut', lang, { env })}</span>
          </div>
        )}
        {spanNotice && <div className="dep-strip"><span>{spanNotice.text}</span></div>}
        {problemsQ.data?.truncated && <div className="dep-strip"><span>{t('msg.probTruncated', lang)}</span></div>}
        {problemsQ.data?.failed?.includes('lag') && <div className="dep-prob-note">{tf('readErr.short', lang, { name: t('unread.lag', lang) })}</div>}
        {compare && ov?.priorFailed && <div className="dep-prob-note">{tf('readErr.short', lang, { name: t('unread.prior', lang) })}</div>}
        {problemsLoadFailed && <div className="dep-prob-note">{t('msg.probFailed', lang)}</div>}
        {q.isError && list.length > 0 && (
          <Empty icon="⚠" title={t('msg.errTitle', lang)}>
            {t('msg.errBody', lang)}
          </Empty>
        )}
        {/* v0.9.813 — TAVAN ŞERİDİ. Sunucu LIMIT'e dayandığında liste
            EKSİK ve bunu söylemeyen bir tablo "estate'in tamamı bu"
            diye okunur. Şerit yalnız kesme GERÇEKTEN olduğunda çıkar. */}
        {rowsCapped && (
          <div className="badge b-warn" style={{
            display: 'block', marginBottom: 10, padding: '7px 11px',
            fontSize: 11.5, lineHeight: 1.45, textTransform: 'none', letterSpacing: 0,
          }}>
            {tf('msg.capped', lang, { n: rowLimit })}
          </div>
        )}
        {view === 'consumers' && <KafkaConsumersTable range={range} win={win} clusterOf={clusterOf} />}
        {view === 'topics' && <DependenciesTable
          rows={rows}
          pageSize={50} onPageRows={onPageRows} /* v0.10.1974 — sayfalı (tavan 200 yerine 2000 satır) */
          kind="queue"
          range={range}
          busy={q.isPlaceholderData}
          compare={compare}
          openRowKey={openRowKey}
          onOpenRowChange={setOpenRow}
          state={depState} />}
      </ListPage>
    </>
  );
}

// v0.10.1961 — Kafka UI'deki özet şeridi: yalnız topic etiketli Kafka metriği varsa, anlık (pencere sonu).
// Karo topic sayfasının karosuyla aynı (HttpStat, .mtp-kafka-stats ızgarası).
function KafkaStrip({ s }: { s: KafkaListSummary }) {
  const lang = useLang();
  const hint = t('msg.k.hint', lang);
  return (
    <div className="mtp-kafka-stats msg-kafka-strip">
      {/* 2026-12-18 (Messaging tur 1, M10) — sekmedeki "Topics" sayısı span satırı
          (pencere), bu karo metrik etiketi (tüm cluster'lar, anlık): ad kaynağı söyler. */}
      <HttpStat label={t('msg.k.topicsLabel', lang)} title={`${hint}${t('msg.k.topicsTitle', lang)}`} value={fmtNum(s.topics)} />
      <HttpStat label={t('msg.k.lagLabel', lang)} title={`${hint}${t('msg.k.lagTitle', lang)}`} value={fmtNum(s.lagged)} tone={s.lagged > 0 ? 'warn' : undefined} />
      <HttpStat label={uiT('ui.m.produceS')} title={`${hint}. kafka_producer_record_send_rate`} value={fmtSmart(s.produce)} />
      <HttpStat label={uiT('ui.m.consumeS')} title={`${hint}. kafka_consumer_records_consumed_rate`} value={fmtSmart(s.consume)} />
      <HttpStat label={uiT('ui.m.sendErrorsS')} title={`${hint}. kafka_producer_record_error_rate`} value={fmtSmart(s.sendErr)} tone={s.sendErr > 0 ? 'err' : undefined} />
      <HttpStat label={t('kmsg.stat.consumers', lang)} title={`${hint}${t('msg.k.consTitle', lang)}`} value={fmtNum(s.consumerServices)} />
    </div>
  );
}

/** v0.10.1974 — sayfa adları (varsa) sayılarla birleşir; adı olmayan topic'te kolon sayıyı gösterir. */
function withNames(st: KafkaTopicStat | undefined, names: { producers: string[]; consumers: string[] } | undefined): KafkaTopicStat | undefined {
  if (!st && !names) return undefined;
  const base = st ?? { producers: [], consumers: [] };
  return names ? { ...base, producers: names.producers, consumers: names.consumers } : base;
}

/** M12 — Kafka okumalarının ortam görünümü: her zaman "uygulanamadı" (sorgular topic adına göre, VM). */
function kafkaEnvView(lang: Lang): HttpEnvScopeView {
  return { state: 'unresolved', scope: { label: '', source: '', terms: null, applied: false, reason: t('msg.envKafka', lang) } };
}

/** M5 — satırın Problem alanları (kuyruk öznesi; cluster'sız kimlik, ipucu söyler). Problem yoksa boş. */
function problemFields(
  d: MessagingInstance, subjects: Record<string, MsgProblemSummary> | undefined, lang: Lang,
): Pick<DepRow, 'openProblems' | 'topSeverity' | 'problemHref' | 'problemTip'> {
  const p = queueRowProblems(d, subjects);
  if (!p) return {};
  const click = p.topOnly ? 'msg.prob.clickTop' : p.open === 1 ? 'msg.prob.clickOne' : 'msg.prob.clickList';
  return { openProblems: p.open, topSeverity: p.topSeverity, problemHref: p.href, problemTip: t('msg.prob.cluster', lang) + t(click, lang) };
}
