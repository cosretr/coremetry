// ServiceMessagingTab — v0.10.1536 (operatör: "Service sayfasında Messaging
// diye bir tab olsun ve bu dashboardtaki gibi metrikleri o servis için
// VictoriaMetrics'ten çeksin"). Pano "OTel Java - Kafka Client Metrics" →
// Coremetry: stat → HttpStat (eşik tonu panonunki), zaman serisi →
// HttpChartPanel (uPlot). Sorgular lib/kafkaMetrics.ts'te (pano ile birebir,
// tablo testli); yürütme /api/metrics/promql (?metricsrc=vm, 30 sn sunucu
// önbelleği) — HTTP Metrics sekmesiyle aynı yol (useHttpPromql).
//
// Bölümler (v0.10.1548) açık gelir; operatör kapattığı bölüm sorgu atmaz.
// v0.10.1540 — 30 grafik → 9 (operatör: "sade, anlamlı"). Süzgeçler (pod / consumer / producer client) URL'de (?khost,
// ?kcons, ?kprod); seçenekler süzgeçsiz anlık bağlantı serilerinden.
// Servis VM'de hiç Kafka istemci metriği yazmıyorsa sekme bunu söyler
// (boş grafik ızgarası yerine).
//
// v0.10.2450 (operatör 2026-11-22) — METRİK ÖNCE, span SONRA (RED'in
// red_family.go ilkesi): Genel bakış'ın altına "Topic'ler" bölümü — aile
// (OTel Java / Micrometer) sunucuda çözülür, topic tablosu + grafikler VM'den;
// servis hiç Kafka istemci metriği yaymıyorsa aynı bölüm span yedeğinden
// (messaging_caller_summary_{1m,5m}) ve rozet "örneklenmiş" der. Mevcut
// bölümler ve düzen DEĞİŞMEDİ.
//
// v0.10.2467 (operatör 2026-11-22, prod ekranı) — (1) topic TABLOSU kaldırıldı;
// süzgeç satırına Topic seçicisi (?ktopic, sunucu araması, varsayılan Hepsi):
// tüm kartlar ve grafikler seçili topic'i izler (topic etiketli metrik o
// topic'i okur, etiketsizler o topic'in istemcileriyle sınırlanır —
// kafkaTopicScoped), pod / client süzgeçleri de geçerli. Kaynak rozeti
// süzgeçlerin yanında. (2) Grafik → Metrics açılışı: builder'ın ifade
// edemediği paneller (`or` yedekli istemci düzeyi, çok ifadeli) link
// almıyordu ve topic grafiklerinde tık hiç bağlı değildi; artık her metrik
// paneli açılır (builder ya da birebir PromQL kod kipi), span yedeği
// panellerinde aksiyon yok.
import { useCallback, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router';
import { DisclosureButton, SelectField } from '@/components/ui';
import { Empty, Spinner } from '@/components/Spinner';
import { HttpStat, HttpChartPanel, HttpEnvScopeBand } from './httpMetricsViz';
import { useHttpPromql, type HttpPromqlItem } from '@/lib/queries/httpMetrics';
import { relabel, scalarOf, sparkValues, seriesLabels, stepSeconds } from '@/lib/httpMetrics';
import { kafkaEnvScopeView, kafkaPanelLink, kafkaPanels, kafkaOptionQueries, kafkaOptionValues, kafkaSectionTitle, KAFKA_SECTIONS, type KafkaPanel, type KafkaSection } from '@/lib/kafkaMetrics';
import { t, tf, useLang } from '@/lib/i18n'; // v0.10.2306 — sekme metinleri arayüz dilinde (TR aynı)
import { fmtSmart } from '@/lib/chartFmt';
import { useMetricsExpand } from '@/components/chart/useMetricsExpand'; // v0.10.2489 — tek açılış deseni
import { timeRangeToNs } from '@/lib/utils';
import { useUrlParams } from '@/lib/urlSchema';
import { KAFKA_FILTER_SPEC } from '@/lib/kafkaFilterSpec';
import { api } from '@/lib/api';
import { useThemeTick } from '@/lib/useThemeTick';
import type { TimeRange } from '@/lib/types';
import { httpEnvScopeReady } from '@/lib/httpEnvScopeNote';
import { useServiceKafkaFamily, useServiceMessagingSpans } from '@/lib/queries/messaging'; // v0.10.2450 — metrik önce, span sonra
import { kafkaTopicMatch } from '@/lib/kafkaMetrics';
import { kafkaSpanTopics } from '@/lib/kafkaTopics';
import { ServiceKafkaTopics } from './ServiceKafkaTopics';
import { KafkaTopicPicker } from './KafkaTopicPicker';
import { QueryErrorInline, QueryError } from '@/components/QueryError';
import { isUnread, unreadParts } from '@/lib/unreadParts';

const TOPIC_PICK_LIMIT = 50;
// v0.10.1548 (operatör: "paneller açık olsun ama series kısmı kapalı") — tüm
// bölümler açık; seri lejantları kapalı (v0.10.1547), panel boyu kısa kalır.
const OPEN_BY_DEFAULT: KafkaSection[] = ['overview', 'health', 'detail', 'more'];

/** Karo sırası: önce bozulanı söyleyen ölçüler. */
const OVERVIEW_ORDER = ['max_lag', 'producer_errors', 'producer_latency', 'consumer_conns', 'producer_conns', 'active_pods'];

function itemsOf(panels: KafkaPanel[]): HttpPromqlItem[] {
  return panels.flatMap(p => p.queries.map((q, i) => ({ id: `${p.id}#${i}`, expr: q.expr, instant: false })));
}

// 2026-12-19 (Messaging tur 3, M6) — env / cluster (HTTP sekmesiyle aynı kaynak): eşleyici sunucuda ailenin
// Kafka metriğine karşı çözülür (kafkaEnvScopeView); uygulanınca her Kafka seçicisine girer (sorgu anahtarı
// ifadenin kendisi), uygulanamazsa HTTP'deki bant "tüm ortamlar" der. İkisi de boşken sorgular ve görünüm aynı.
export function ServiceMessagingTab({ service, range, env = '', cluster = '', onZoom, onZoomReset }: { service: string; range: TimeRange; env?: string; cluster?: string; onZoom?: (fromUnixSec: number, toUnixSec: number) => void; onZoomReset?: () => void }) {
  useThemeTick();
  const win = useMemo(() => timeRangeToNs(range), [range]);
  const windowSec = Math.max(60, Math.round((win.to - win.from) / 1e9));
  const step = stepSeconds(windowSec);
  const xRange = useMemo(() => ({ from: win.from / 1e9, to: win.to / 1e9 }), [win]);
  const lang = useLang();
  const [f, setF] = useUrlParams(KAFKA_FILTER_SPEC);
  const [open, setOpen] = useState<Set<KafkaSection>>(new Set(OPEN_BY_DEFAULT));
  // v0.10.2346 — grafiğe tık: Metrics'te tam grafik (Overview gibi; lib/metricsLink).
  const [searchParams] = useSearchParams();
  const rangeParam = searchParams.get('range');

  const famQ = useServiceKafkaFamily(service, win.to, env, cluster);
  const fam = famQ.data;
  const envView = kafkaEnvScopeView(env, cluster, { data: fam, error: (famQ.error as Error | null) ?? null, pending: famQ.isPending }, lang);
  const envSel = envView.envSel;
  const envReady = httpEnvScopeReady(envView);
  // Süzgeç seçenekleri (anlık, pod / client süzgeçsiz; ortam kapsamı uygulanmışsa o ortamın).
  const optQ = useMemo(() => kafkaOptionQueries(service, envSel), [service, envSel]);
  const opts = useHttpPromql([
    { id: 'cons', expr: optQ.consumers, instant: true },
    { id: 'prod', expr: optQ.producers, instant: true },
  ], win, envReady);
  const consRows = (opts.data.cons ?? []).map(seriesLabels);
  const prodRows = (opts.data.prod ?? []).map(seriesLabels);
  const hosts = kafkaOptionValues([...consRows, ...prodRows], 'host_name');
  const consumers = kafkaOptionValues(consRows, 'client_id');
  const producers = kafkaOptionValues(prodRows, 'client_id');
  const optsErr = opts.error('cons') ?? opts.error('prod');
  const noKafka = !optsErr && !opts.pending('cons') && !opts.pending('prod') && consRows.length === 0 && prodRows.length === 0;
  const spansMode = fam?.state === 'spans';
  // v0.10.2467 — span yedeği sekmede okunur: grafikler, rozet ve Topic listesi aynı veri.
  const sq = useServiceMessagingSpans({ service, fromNs: win.from, toNs: win.to, enabled: spansMode });

  const scope = useMemo(() => ({ service, host: f.khost, consumer: f.kcons, producer: f.kprod, topic: f.ktopic, ...(envSel ? { envSel } : {}) }),
    [service, f.khost, f.kcons, f.kprod, f.ktopic, envSel]);
  const panels = useMemo(() => kafkaPanels(scope, lang), [scope, lang]);
  const linkCtx = useMemo(() => ({ service, rangeParam, range, src: 'vm' as const }), [service, rangeParam, range]);
  const expand = useMetricsExpand(linkCtx);
  const unread = unreadParts([[t('ktop.title', lang), sq]], lang);
  const spanTopics = useMemo(() => kafkaSpanTopics(sq.data), [sq.data]);
  // Topic seçicisi: metrik → VM label-values (sunucuda alt-dizge, ≤ 50);
  // span yedeği → sekmenin zaten okuduğu özetin topic'leri.
  const searchTopics = useCallback((q: string): Promise<{ items: string[]; total: number }> => {
    const needle = q.trim();
    if (spansMode) {
      const hits = spanTopics.filter(x => x.toLowerCase().includes(needle.toLowerCase()));
      return Promise.resolve({ items: hits.slice(0, TOPIC_PICK_LIMIT), total: hits.length });
    }
    return api.metricsDiscoverLabelValues({ label: 'topic', match: kafkaTopicMatch(service, envSel), q: needle || undefined, limit: TOPIC_PICK_LIMIT, src: 'vm' })
      .then(d => {
        if (!d.supported) throw new Error(d.reason);
        return { items: d.values, total: d.values.length + (d.hasMore ? 1 : 0) };
      });
  }, [spansMode, spanTopics, service, envSel]);
  const bySection = (s: KafkaSection) => panels.filter(p => p.section === s);
  // Bölüm başına ayrı kanca: kapalı bölüm sorgu atmaz (enabled=false).
  const ov = useHttpPromql(itemsOf(bySection('overview')), win, envReady && !noKafka);
  const he = useHttpPromql(itemsOf(bySection('health')), win, envReady && !noKafka && open.has('health'));
  const de = useHttpPromql(itemsOf(bySection('detail')), win, envReady && !noKafka && open.has('detail'));
  const mo = useHttpPromql(itemsOf(bySection('more')), win, envReady && !noKafka && open.has('more')); // v0.10.1545
  const res: Record<KafkaSection, typeof ov> = { overview: ov, health: he, detail: de, more: mo };

  if (opts.pending('cons') && opts.pending('prod')) return <Spinner />;
  // Biri düştü, öteki boş: "Kafka metriği yok" denemez (yalnız tüketen serviste düşen okuma tüketicininki olabilir).
  if (optsErr && consRows.length === 0 && prodRows.length === 0) {
    return <QueryError title={t('kmsg.vmErrTitle', lang)} error={optsErr} data />;
  }
  // v0.10.2450 — bağlantı metriği yok ama aile çözüldüyse (Micrometer / span
  // yedeği) topic bölümü yine çizilir; okunamadı (unknown) → bugünkü boş durum.
  const badge = fam?.state === 'metric' && fam.family
    ? <span className="badge b-gray" title={t('ktop.src.metricHint', lang)}>{tf('ktop.src.metric', lang, { fam: fam.family.label })}</span>
    : spansMode
      ? <span className="badge b-warn" title={t('ktop.src.spansHint', lang)}>{tf('ktop.src.spans', lang, { min: Math.round((sq.data?.bucketSec ?? 300) / 60) })}</span>
      : null;
  const allLabel = t('anomalies.signal.all', lang);
  const topicField = (
    <KafkaTopicPicker key={`${f.ktopic}:${spansMode ? 's' : 'm'}`} value={f.ktopic} onCommit={v => setF({ ktopic: v })}
      scope={`${service}:${spansMode ? 'spans' : 'vm'}:${spanTopics.length}`} search={searchTopics} allLabel={allLabel} />
  );
  const badgeCell = badge && <div style={{ alignSelf: 'end', paddingBottom: 6 }}>{badge}</div>;
  const topics = fam && (
    unread && isUnread(sq) ? <QueryErrorInline {...unread} /> : <ServiceKafkaTopics scope={scope} win={win} step={step} fam={fam} spans={sq.data} spansPending={sq.isPending} linkCtx={linkCtx} onZoom={onZoom} onZoomReset={onZoomReset} />
  );

  // 2026-12-19 (M6) — HTTP sekmesinin bandı: yalnız kapsam uygulanamadı / çözülemedi hâlinde çizilir.
  const envBand = <HttpEnvScopeBand view={envView} style={{ display: 'block', marginBottom: 8 }} />;
  if (noKafka && fam && fam.state !== 'unknown') {
    return (
      <div>
        {envBand}
        {fam.state === 'spans' && <div className="field-hint" style={{ marginBottom: 8 }}>{t('ktop.noMetric', lang)}</div>}
        <div className="svc-kafka-filters">{topicField}{badgeCell}</div>
        {topics}
      </div>
    );
  }
  if (noKafka && famQ.isPending) return <Spinner />;
  if (noKafka) {
    return (
      <>
      {envBand}
      <Empty icon="∅" title={t('kmsg.noSvcMetric', lang)}>
        {t('kmsg.noTopic.a', lang)}<span className="mono">service_name=&quot;{service}&quot;</span>{t('kmsg.noSvc.b', lang)}
        {' '}<span className="mono">kafka_consumer_*</span> / <span className="mono">kafka_producer_*</span>{t('kmsg.noSvc.c', lang)}
      </Empty>
      </>
    );
  }

  const toggle = (s: KafkaSection) => setOpen(prev => {
    const next = new Set(prev);
    if (next.has(s)) next.delete(s); else next.add(s);
    return next;
  });

  const renderChart = (p: KafkaPanel, r: typeof ov) => {
    const series = p.queries.flatMap((q, i) => relabel(r.data[`${p.id}#${i}`], q.legend));
    const pending = p.queries.some((_, i) => r.pending(`${p.id}#${i}`));
    return (
      <div key={p.id} title={p.hint}>
        <HttpChartPanel title={p.title} series={series} unit={p.unit} stepSec={step} loading={pending} failed={p.queries.some((_, i) => r.error(`${p.id}#${i}`))}
          syncKey="svc-kafka" xRange={xRange} onZoom={onZoom} onZoomReset={onZoomReset} legendKey={`svc-kafka:${p.id}`} legendOpen={false}
          onExpandClick={expand(kafkaPanelLink(p))} />
      </div>
    );
  };
  const renderStat = (p: KafkaPanel, r: typeof ov) => {
    const data = r.data[`${p.id}#0`];
    const v = scalarOf(data);
    const tone = p.tone?.(v);
    return (
      <HttpStat key={p.id} label={p.title} title={p.hint}
        value={r.pending(`${p.id}#0`) ? '…' : v == null ? '—' : fmtSmart(v, p.unit)}
        tone={tone ?? (v == null ? undefined : 'ok')} spark={sparkValues(data)} />
    );
  };
  const grid = (min: string) => ({ display: 'grid', gap: 12, gridTemplateColumns: `repeat(auto-fit, minmax(${min}, 1fr))`, marginBottom: 14 });

  return (
    <div>
      {envBand}
      <div className="svc-kafka-filters">
        <SelectField label="Pod (host_name)" value={f.khost} onChange={e => setF({ khost: e.target.value })}>
          <option value="">{t('anomalies.signal.all', lang)}</option>
          {hosts.map(h => <option key={h} value={h}>{h}</option>)}
        </SelectField>
        <SelectField label="Consumer client_id" value={f.kcons} onChange={e => setF({ kcons: e.target.value })}>
          <option value="">{t('anomalies.signal.all', lang)}</option>
          {consumers.map(c => <option key={c} value={c}>{c}</option>)}
        </SelectField>
        <SelectField label="Producer client_id" value={f.kprod} onChange={e => setF({ kprod: e.target.value })}>
          <option value="">{t('anomalies.signal.all', lang)}</option>
          {producers.map(c => <option key={c} value={c}>{c}</option>)}
        </SelectField>
        {topicField}
        {badgeCell}
      </div>
      {KAFKA_SECTIONS.map(s0 => {
        const sec = { ...s0, title: kafkaSectionTitle(s0.id, lang) };
        const ps = bySection(sec.id);
        const isOpen = sec.id === 'overview' || open.has(sec.id);
        return (
          <section key={sec.id} aria-label={sec.title} style={{ marginBottom: 12 }}>
            {sec.id === 'overview'
              ? <h3 className="svc-kafka-h">{sec.title}</h3>
              : <DisclosureButton anatomy="section" expanded={isOpen} onClick={() => toggle(sec.id)}>{sec.title}</DisclosureButton>}
            {isOpen && (sec.id === 'overview'
              ? <div style={grid('150px')}>{[...ps].sort((a, b) => OVERVIEW_ORDER.indexOf(a.id) - OVERVIEW_ORDER.indexOf(b.id)).map(p => renderStat(p, res.overview))}</div>
              : <div style={grid(sec.id === 'health' ? 'min(100%, max(420px, 34%))' : 'min(100%, max(340px, 30%))')}>{ps.map(p => renderChart(p, res[sec.id]))}</div>)}
            {sec.id === 'overview' && topics}
          </section>
        );
      })}
      <div className="field-hint">
        {tf('kmsg.svcFoot', lang, { s: service })}
      </div>
    </div>
  );
}
