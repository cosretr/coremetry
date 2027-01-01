// KafkaTopicMetrics — v0.10.1539 (operatör: "topic'e girildiğinde deneyim
// değişmeli; ClickHouse metriklerini kullanmasına gerek yok, doğrudan VM
// metriklerinden; kullanıcı önce metrikleri görsün — lag varsa onu da").
//
// Topic sayfasının ÜST bölümü: yalnız topic etiketli Kafka istemci metrikleri,
// `topic="<ad>"` süzgeciyle, doğrudan VictoriaMetrics'ten (/api/metrics/promql,
// 30 sn sunucu önbelleği — Service → Messaging sekmesiyle aynı yol). Sorgular
// lib/kafkaTopicMetrics.ts'te (tablo testli). Sıra: özet kartları (lag dahil),
// üretim↔tüketim + hata grafiği, lag (grafik + partition tablosu; lag/lead
// eşiği aşıldıysa vurgulu), "kim yazıyor / kim okuyor" tablosu.
import { Link } from 'react-router';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { useAuthRole } from '@/components/AuthProvider';
import { readErrorMessage, readErrorRaw } from '@/lib/readError';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Button } from '@/components/ui/Button';
import { KafkaAlertModal } from '@/pages/alerts/KafkaAlertModal';
import { Spinner } from '@/components/Spinner';
import { HttpStat, HttpChartPanel } from '@/pages/service/httpMetricsViz';
import { useHttpPromql, type HttpPromqlItem } from '@/lib/queries/httpMetrics';
import { relabel, scalarOf, sparkValues, seriesLabels, lastValue, stepSeconds } from '@/lib/httpMetrics';
import { kafkaTopicPanels, kafkaTopicClientQueries, kafkaTopicClientRows, kafkaTopicPartitionsExpr, kafkaTopicLimit, type KafkaLagMeasure, type KafkaTopicPanel } from '@/lib/kafkaTopicMetrics';
import { fmtSmart } from '@/lib/chartFmt';
import { fmtNum } from '@/lib/utils';
import { TopicConsumersTable, TopicProducersTable } from './KafkaTopicClients';
import type { MsgTopicTab } from '@/pages/messaging/topicHref';
import { useThemeTick } from '@/lib/useThemeTick';
import { PartitionLagTable } from './PartitionLagTable';
import type { TimeRange } from '@/lib/types';
import { count } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n'; // v0.10.2306 — metrik bölümü arayüz dilinde (TR aynı)
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { useMetricsExpand } from '@/components/chart/useMetricsExpand'; // v0.10.2489 — grafiğe tık → Metrics
import { kafkaCodeOf } from '@/lib/kafkaMetrics';

const itemsOf = (ps: KafkaTopicPanel[]): HttpPromqlItem[] =>
  ps.flatMap(p => p.queries.map((q, i) => ({ id: `${p.id}#${i}`, expr: q.expr, instant: false })));

export function KafkaTopicMetrics({ system, cluster, topic, range, win, compact = false, tab = 'overview', tabs, onNoMetric, onZoom, onZoomReset }: {
  /** Topic'in metriği hiç yoksa ya da VM hata verdiyse true: sayfa o zaman trace tarafını açılışta gösterir. */
  onNoMetric?: (none: boolean) => void;
  system: string; cluster: string; topic: string; range: TimeRange; win: { from: number; to: number };
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  /**
   * v0.10.1962 (Kafka UI düzeni) — topic sayfası: şerit → `tabs` (sayfanın sekme şeridi) → seçili sekmenin
   * VM gövdesi (overview: akış + lag + partition; consumers / producers: istemci tabloları; traces: yok,
   * span tarafı sayfada). Çekmece (compact) bunları kullanmaz.
   */
  tab?: MsgTopicTab;
  tabs?: ReactNode;
  /**
   * v0.10.1557 (operatör: Messaging çekmecesi topic sayfasıyla aynı görünüm) —
   * çekmece kipi: kartlar + üç grafik; partition / istemci tabloları yalnız topic
   * sayfasında (bağlantı), "Lag alarmı" eylemi burada.
   */
  compact?: boolean;
}) {
  useThemeTick();
  const lang = useLang();
  const role = useAuthRole();
  // Başka bir kuyruk sisteminin Kafka metriği olmaz: sorulmaz, uyarı da yazılmaz. Sistemi bilinmeyende sorulur.
  const kafka = !system || /kafka|unknown/i.test(system);
  const [alertOpen, setAlertOpen] = useState(false);
  const step = stepSeconds(Math.max(60, Math.round((win.to - win.from) / 1e9)));
  // v0.10.2489 — panelin birebir PromQL'i kod kipinde (Service → Messaging topic grafikleriyle aynı tanım).
  const expand = useMetricsExpand({ service: '', range, src: 'vm' });
  const panels = useMemo(() => kafkaTopicPanels(topic, undefined, lang), [topic, lang]);
  const stats = panels.filter(p => p.kind === 'stat');
  const charts = panels.filter(p => p.kind === 'chart');
  const cq = useMemo(() => kafkaTopicClientQueries(topic), [topic]);

  const clientsQ = useHttpPromql([
    { id: 'prod', expr: cq.producers, instant: true },
    { id: 'cons', expr: cq.consumers, instant: true },
    ...(compact ? [] : [{ id: 'parts', expr: kafkaTopicPartitionsExpr(topic), instant: true }]),
  ], win, kafka);
  const prodRows = (clientsQ.data.prod ?? []).map(s => ({ labels: seriesLabels(s), value: lastValue(s) }));
  const consRows = (clientsQ.data.cons ?? []).map(s => ({ labels: seriesLabels(s), value: lastValue(s) }));
  const clients = useMemo(
    () => [...kafkaTopicClientRows('producer', prodRows), ...kafkaTopicClientRows('consumer', consRows)],
    // eslint-disable-next-line react-hooks/exhaustive-deps -- veri kimliği sorgu sonucu
    [clientsQ.data.prod, clientsQ.data.cons]);
  // v0.10.1963 — pod sayısı Consumers / Producers sekme tablolarına (1962'de kalkan istemci tablosundaki kolon).
  const pods = useMemo(() => {
    const m = { producer: new Map<string, number>(), consumer: new Map<string, number>() };
    for (const c of clients) m[c.side].set(`${c.service}|${c.clientId}`, c.pods);
    return m;
  }, [clients]);
  const pending = clientsQ.pending('prod') || clientsQ.pending('cons');
  // Biri düştü, öteki boş: "metrik yok" denemez; okunamadı.
  const readErr = clientsQ.error('prod') ?? clientsQ.error('cons');
  const unreadAll = !pending && !!readErr && clients.length === 0;
  const none = !pending && !readErr && clients.length === 0;

  // Ayarlı metrik kaynağı yok: okuma hatası değil, eksik ayar (sunucu 400 ile söyler, metricsource.go).
  const noSource = unreadAll && /^HTTP 400[\s\S]*metricsrc=vm/.test(readErr?.message ?? '');

  const noMetric = !kafka || none || unreadAll;
  useEffect(() => { onNoMetric?.(noMetric); }, [noMetric, onNoMetric]);

  const st = useHttpPromql(itemsOf(stats), win, !noMetric);
  const ch = useHttpPromql(itemsOf(charts), win, !noMetric);

  if (!kafka) return <>{!compact && tabs}</>;
  // v0.10.1962 — sekmeler yüklenirken / VM hatasında da durur: span sekmelerine erişim VM'e bağlı değil.
  if (pending) return <>{!compact && tabs}<Spinner label={t('kmsg.topicLoading', lang)} /></>;
  const metrics = 'kafka_producer_record_send_rate / kafka_consumer_records_consumed_rate';
  const noMetricHelp = `${t('kmsg.noTopic.a', lang)}topic="${topic}"${t('kmsg.noTopic.b', lang)} ${metrics}${t('kmsg.noTopic.c', lang)}${t(compact ? 'kmsg.noTopic.spanAbove' : 'kmsg.noTopic.spanTabs', lang)}`;
  if (noMetric) {
    // Tek satır: sayfanın asıl içeriği (trace tablosu) hemen altında. Üç durum ayrı yazılır.
    return (
      <>
        {!compact && tabs}
        {noSource && (
          <div className="kc-line">
            {t('kmsg.noSource', lang)}
            {role === 'admin' && <Link to="/settings/metrics-backend">{t('kmsg.noSource.open', lang)}</Link>}
          </div>
        )}
        {unreadAll && !noSource && (
          <div className="kc-line">
            <span title={readErrorRaw(readErr)}>{t('kmsg.unread', lang)}. {readErrorMessage(readErr, lang, false, true)}</span>
            <Button variant="ghost" size="sm" onClick={clientsQ.retry}>{t('ui.m.retry', lang)}</Button>
          </div>
        )}
        {!unreadAll && (
          <div className="kc-line">
            {t('kmsg.noTopicMetric', lang)}
            <HelpTip text={noMetricHelp} />
          </div>
        )}
      </>
    );
  }

  const statOf = (p: KafkaTopicPanel) => {
    const data = st.data[`${p.id}#0`];
    const v = scalarOf(data);
    return { v, tone: p.tone?.(v) };
  };
  const lag = statOf(stats.find(p => p.id === 'max_lag')!);
  const lead = statOf(stats.find(p => p.id === 'min_lead')!);
  const lagAlarm = lag.tone != null || lead.tone != null;
  // Rozet aşan ölçüyü, değerini ve geçtiği sınırı yazar; ikisi de aştıysa iki rozet.
  const overBadge = (id: KafkaLagMeasure, { v, tone }: ReturnType<typeof statOf>) => v != null && tone && (
    <span className={`badge ${tone === 'err' ? 'b-err' : 'b-warn'}`} style={{ marginLeft: 8 }}>
      {tf(`kmsg.over.${id}`, lang, { v: fmtSmart(v, ''), l: count(kafkaTopicLimit(id, tone), lang) })}
    </span>
  );
  const overBadges = <>{overBadge('max_lag', lag)}{overBadge('min_lead', lead)}</>;

  const chart = (p: KafkaTopicPanel) => (
    <div key={p.id} title={p.hint}>
      <HttpChartPanel title={p.title} series={p.queries.flatMap((q, i) => relabel(ch.data[`${p.id}#${i}`], q.legend))}
        unit={p.unit} stepSec={step} loading={p.queries.some((_, i) => ch.pending(`${p.id}#${i}`))} failed={p.queries.some((_, i) => ch.error(`${p.id}#${i}`))}
        syncKey={`mtp-kafka:${topic}`} onZoom={onZoom} onZoomReset={onZoomReset} legendKey={`mtp-kafka:${p.id}`} legendOpen={false}
        onExpandClick={expand(p.queries.length ? { code: kafkaCodeOf(p.queries) } : null)} />
    </div>
  );
  const byId = (id: string) => charts.find(p => p.id === id)!;
  const consumerServices = [...new Set(clients.filter(c => c.side === 'consumer' && c.service).map(c => c.service))].sort();
  const producerServices = new Set(clients.filter(c => c.side === 'producer' && c.service).map(c => c.service));
  const parts = scalarOf(clientsQ.data.parts);
  const statRow = (
    <div className="mtp-kafka-stats">
      {/* v0.10.1962 (Kafka UI düzeni) — kimlik karoları: partition / producer / consumer sayısı. */}
      {!compact && (
        <>
          <HttpStat label={t('kmsg.stat.parts', lang)} value={parts == null ? '—' : fmtNum(parts)}
            title={t('kmsg.partsTitle', lang)} />
          <HttpStat label={t('kmsg.stat.producers', lang)} value={clientsQ.error('prod') && !clientsQ.data.prod ? '—' : fmtNum(producerServices.size)} title={t('kmsg.prodTitle', lang)} />
          <HttpStat label={t('kmsg.stat.consumers', lang)} value={clientsQ.error('cons') && !clientsQ.data.cons ? '—' : fmtNum(consumerServices.length)} title={t('kmsg.consTitle', lang)} />
        </>
      )}
      {stats.map(p => {
        const { v, tone } = statOf(p);
        return (
          <HttpStat key={p.id} label={p.title} title={p.hint}
            value={st.pending(`${p.id}#0`) ? '…' : v == null ? '—' : fmtSmart(v, p.unit)}
            tone={tone} spark={sparkValues(st.data[`${p.id}#0`])} />
        );
      })}
    </div>
  );

  if (compact) {
    return (
      <section className="mtp-kafka mtp-kafka--compact" aria-label={t('kmsg.sectionAria', lang)}>
        <div className="mtp-kafka-compact-head">
          <h3 className="mtp-kafka-h">
            Kafka · VictoriaMetrics
            {overBadges}
          </h3>
          {consumerServices.length > 0 && (
            <Button variant="secondary" size="sm" onClick={() => setAlertOpen(true)}
              title={t('kmsg.lagAlarmTitle', lang)}>
              {t('kmsg.lagAlarm', lang)}
            </Button>
          )}
        </div>
        {alertOpen && (
          <KafkaAlertModal open onClose={() => setAlertOpen(false)} services={consumerServices}
            target={{ topic }} defaultMetric="kafka_lag_max" />
        )}
        {statRow}
        <div className="mtp-kafka-grid">{chart(byId('flow'))}{chart(byId('errors_by_client'))}{chart(byId('lag_by_client'))}</div>
        <div className="field-hint">
          {t('kmsg.compactFoot', lang)}{' '}
          <EntityLink to={{ kind: 'queue', ref: { system, cluster, destination: topic, range } }}>{t('kmsg.compactLink', lang)}</EntityLink>
        </div>
      </section>
    );
  }

  // v0.10.1959 (operatör: "detay sayfasında da [lag] anlaşılsın") — lag eşiği aşıldıysa Lag bölümü
  // özet kartlarının hemen altına, akış grafiklerinin ÜSTÜNE gelir; aşılmadıysa sıra eskisi gibi.
  const lagSection = (
    <section aria-label={t('kmsg.lagHead', lang)} data-testid="mtp-kafka-lag" className={lagAlarm ? 'mtp-kafka-lag mtp-kafka-lag--alarm' : 'mtp-kafka-lag'}>
      <h3 className="mtp-kafka-h">
        {t('kmsg.lagHead', lang)}{overBadges}
      </h3>
      <div className="mtp-kafka-grid">{chart(byId('lag_by_client'))}</div>
      <PartitionLagTable system={system} cluster={cluster} destination={topic} range={range} />
    </section>
  );
  const flowGrid = <div className="mtp-kafka-grid">{chart(byId('flow'))}{chart(byId('errors_by_client'))}</div>;
  return (
    <div className="mtp-kafka">
      {statRow}
      {tabs}
      {tab === 'overview' && (lagAlarm ? <>{lagSection}{flowGrid}</> : <>{flowGrid}{lagSection}</>)}
      {tab === 'consumers' && <TopicConsumersTable topic={topic} range={range} win={win} pods={pods.consumer} />}
      {tab === 'producers' && <TopicProducersTable topic={topic} range={range} win={win} pods={pods.producer} />}
      {tab !== 'traces' && (
        <div className="field-hint">
          {t('kmsg.foot.a', lang)}<span className="mono">topic=&quot;{topic}&quot;</span>{t('kmsg.foot.b', lang)}
          {' '}{t('kmsg.foot.c', lang)}
        </div>
      )}
    </div>
  );
}
