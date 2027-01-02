// kafkaMetrics — v0.10.1536 (operatör: "Service sayfasında Messaging diye bir
// tab olsun, bu dashboardtaki gibi metrikleri o servis için VictoriaMetrics'ten
// çeksin"). Kaynak: operatörün Grafana panosu "OTel Java - Kafka Client
// Metrics" — sorgular panodakiyle BİREBİR (metrik adları, toplama, lejant
// şablonu), yalnız değişkenler Coremetry'den gelir:
//
//   $service_name        → servis sayfasının servisi (kesin eşleşme)
//   $host_name           → ?khost (boş = hepsi; panonun "All" = .* karşılığı)
//   $consumer_client_id  → ?kcons
//   $producer_client_id  → ?kprod
//
// Neden mevcut istemci paneli (vmetrics.KafkaServiceQuestions) değil: o panel
// metrikleri OTel nokta adlarıyla (kafka.producer.record_send_rate) ve çeviri
// katmanıyla soruyor; operatör "metrikler gözükmüyor ya da hatalı" diyor.
// Pano VM'deki GERÇEK adlarla (kafka_producer_record_send_rate, service_name,
// host_name, client_id) çalışıyor — aynı sorgular aynı sonucu verir.
//
// SAF: sorgu kurucu + lejant + eşik tonları; tablo testli. Sorgular VM'e
// /api/metrics/promql üzerinden gider (useHttpPromql, 30 sn sunucu önbelleği).
import { queryErrorMessage } from '@/lib/readError';
import { promStr } from './httpMetrics';
import type { MxFilter } from './metricsExplorer/model';
import type { MetricsLinkQuery, MetricsLinkSpec } from './metricsLink';
import { t, type Lang, uiT } from './i18n'; // v0.10.2306 — panel metinleri isteğe bağlı lang (varsayılan 'tr')
import { httpEnvScopeView, type HttpEnvScopeView } from './httpEnvScopeNote';
import type { KafkaFamilyResolution } from './kafkaTopics';

export interface KafkaScope {
  service: string;
  host?: string;
  consumer?: string;
  producer?: string;
  /** v0.10.2467 — ?ktopic (boş = hepsi). */
  topic?: string;
  /** 2026-12-19 (Messaging tur 3, M6) — sunucunun çözdüğü ortam eşleyicisi (HttpEnvScopeView.envSel,
   *  yalnız applied); service_name'in hemen ardına girer. Yoksa seçiciler bayt bayt eski. */
  envSel?: string;
}

// v0.10.1540 — operatör: "panoyu baz alarak daha anlamlı, sade grafikler;
// sayı aynı olmak zorunda değil, bazıları çok detay". 30 grafik → 9: açık
// "Sağlık" (akış, lag, gecikme, hata sinyalleri) + kapalı "Ayrıntı".
// v0.10.1545 — + 'more': panonun geri kalan panelleri (operatör: "diğer
// paneller de olsun ama kapalı gelsin"), kapalı + aç-üzerine-getir.
export type KafkaSection = 'overview' | 'health' | 'detail' | 'more';
export type KafkaTone = 'err' | 'warn' | undefined;
type KafkaAgg = 'sum' | 'max' | 'avg';

/**
 * v0.10.2346 — `open`: ifadenin Metrics builder karşılığı (aynı ad, toplama,
 * kırılım, süzgeç). Yalnız birebir ifade edilebilen sorguda; `or` yedekli
 * istemci düzeyi (topic=""/node_id="" yoksa tümü) builder'da yok → open yok.
 */
export interface KafkaQuery { expr: string; legend: string; open?: MetricsLinkQuery }

export interface KafkaPanel {
  id: string;
  section: KafkaSection;
  kind: 'stat' | 'chart';
  title: string;
  /** Panonun açıklaması (Türkçe; kartın title'ı). */
  hint: string;
  /** Grafik birimi (lib/chartFmt fmtSmart): '', 'ms', 's', 'bytes', 'reqps'… */
  unit: string;
  queries: KafkaQuery[];
  /** Yalnız stat: panonun eşik basamakları. */
  tone?: (v: number | null) => KafkaTone;
  /** v0.10.2346 — sorguların `open`'ından türemeyen açılış (formül / birebir PromQL). */
  link?: MetricsLinkSpec;
}

export const KAFKA_SECTIONS: { id: KafkaSection; title: string }[] = [
  { id: 'overview', title: 'Genel bakış' },
  { id: 'health', title: 'Sağlık' },
  { id: 'detail', title: 'Ayrıntı' },
  { id: 'more', title: 'Diğer pano panelleri' },
];

/** Seçici: service_name kesin; host/client yalnız seçiliyse (panonun "All"u). */
export function kafkaSel(s: KafkaScope, side: 'consumer' | 'producer'): string {
  const parts = [`service_name=${promStr(s.service)}`];
  if (s.envSel) parts.push(s.envSel);
  if (s.host) parts.push(`host_name=${promStr(s.host)}`);
  const client = side === 'consumer' ? s.consumer : s.producer;
  if (client) parts.push(`client_id=${promStr(client)}`);
  return `{${parts.join(', ')}}`;
}

/**
 * 2026-12-19 (Messaging tur 3, M6) — Service → Messaging sekmesinin ortam kapsamı (HTTP sekmesiyle aynı
 * durumlar ve bant, lib/httpEnvScopeNote). Eşleyici sunucuda ailenin Kafka metriğine karşı çözülür
 * (GET …/kafka-family?env=&cluster= → envScope); etiket tahmin edilmez.
 *   off        — env/cluster yok: sorgular bayt bayt eski, bant yok;
 *   pending    — aile + kapsam bekleniyor: Kafka sorguları BEKLER;
 *   applied    — envSel her Kafka seçicisine girer;
 *   unresolved — aile yok (span yedeği) ya da metrikte bu ortam yok: süzgeçsiz, bant söyler;
 *   error      — aile / etiket okuması başarısız: süzgeçsiz, bant söyler.
 */
export function kafkaEnvScopeView(
  env: string, cluster: string,
  fam: { data?: KafkaFamilyResolution | null; error?: Error | null; pending: boolean },
  lang: Lang = 'tr',
): HttpEnvScopeView {
  if (!(env.trim() || cluster.trim())) return { state: 'off' };
  if (fam.error) return { state: 'error', reason: queryErrorMessage(fam.error, lang) };
  if (fam.pending) return { state: 'pending' };
  const d = fam.data;
  if (!d || d.state === 'unknown') return { state: 'error', reason: d?.reason ?? t('hm.env.unknownErr', lang) };
  if (d.state !== 'metric' || !d.envScope) {
    return { state: 'unresolved', scope: { label: '', source: '', terms: null, applied: false, reason: t('kmsg.env.noFamily', lang) } };
  }
  return httpEnvScopeView(env, cluster, { data: d.envScope, error: null });
}

/** v0.10.2346 — kafkaSel'in service_name SONRASI eşleyicileri (Metrics açılışı). */
export function kafkaFilters(s: KafkaScope, side: 'consumer' | 'producer'): MxFilter[] {
  const out: MxFilter[] = [];
  if (s.host) out.push({ k: 'host_name', op: '=', v: s.host });
  const client = side === 'consumer' ? s.consumer : s.producer;
  if (client) out.push({ k: 'client_id', op: '=', v: client });
  return out;
}

/**
 * v0.10.2467 — topic süzgecinin seçicisi: servisin bu yöndeki, topic etiketli
 * HER Kafka istemci serisi (OTel Java rate/total ve Micrometer adları
 * `kafka_<yön>_` ile başlar). Pod / client süzgeçleri de içinde.
 */
export function kafkaTopicSeriesSel(s: KafkaScope, side: 'consumer' | 'producer'): string {
  const inner = kafkaSel(s, side).slice(1, -1);
  return `{__name__=~"kafka_${side}_.+", ${inner}, topic=${promStr(s.topic ?? '')}}`;
}

/**
 * v0.10.2467 — topic seçiliyken topic etiketi OLMAYAN (istemci / node düzeyi)
 * seri, o topic'e yazan/okuyan istemcilerle sınırlanır: `and on (host_name,
 * client_id)`. Bağlantı, gecikme, rebalance gibi kartlar da seçili topic'i
 * izler. Topic yoksa ifade aynen döner.
 */
export function kafkaTopicScoped(expr: string, s: KafkaScope, side: 'consumer' | 'producer'): string {
  if (!s.topic) return expr;
  return `(${expr} and on (host_name, client_id) group by (host_name, client_id) (${kafkaTopicSeriesSel(s, side)}))`;
}

/** v0.10.2467 — Topic seçicisinin sunucu araması için `match` (label-values, topic). */
export function kafkaTopicMatch(service: string, envSel?: string): string {
  return `{__name__=~"kafka_(consumer|producer)_.+", service_name=${promStr(service)}${envSel ? `, ${envSel}` : ''}, topic!=""}`;
}

/**
 * v0.10.2467 — builder'ın ifade edemediği panelin birebir PromQL'i (Metrics
 * kod kipi). Tek ifade aynen; çok ifadede her biri `label_replace` ile
 * `series` etiketi alır (lejant öneki) ve `or` ile birleşir — aynı client_id
 * iki ifadede de olsa seri ezilmez.
 */
export function kafkaCodeOf(queries: readonly { expr: string; legend: string }[]): string {
  if (queries.length === 1) return queries[0].expr;
  return queries.map((q, i) => {
    const name = q.legend.replace(/\{\{[^}]*\}\}/g, '').replace(/[\s\-–·]+$/, '').trim() || String.fromCharCode(65 + i);
    return `label_replace((${q.expr}), "series", ${promStr(name)}, "", "")`;
  }).join(' or ');
}

/**
 * v0.10.2346 — grafik panelinin Metrics açılışı: `link` ya da HER sorgunun
 * `open`'ı (builder). v0.10.2467 (operatör: "bazı grafikler Metrics'te
 * açılmıyor") — builder'ın ifade edemediği panel (`or` yedekli istemci
 * düzeyi, çok-ifadeli hata paneli, topic kapsamı) artık link'siz KALMAZ:
 * birebir PromQL ile kod kipinde açılır. Boş panel → null.
 */
export function kafkaPanelLink(p: KafkaPanel): MetricsLinkSpec | null {
  if (p.link) return p.link;
  const qs = p.queries.map(q => q.open);
  if (qs.length === 0) return null;
  return qs.every((q): q is MetricsLinkQuery => !!q) ? { queries: qs } : { code: kafkaCodeOf(p.queries) };
}

const CL = '{{client_id}}';

/**
 * v0.10.2467 — topic düzeyinde de yayınlanan metrikler (Kafka Java istemcisi
 * producer-topic / consumer fetch-manager-topic / partition lag). Topic
 * seçiliyken `topic="<seçili>"` serisi okunur; geri kalanlar istemci kapsamı.
 */
const TOPIC_METRICS = new Set([
  'kafka_producer_record_send_rate', 'kafka_producer_record_error_rate',
  'kafka_consumer_records_consumed_rate', 'kafka_consumer_fetch_size_avg',
  'kafka_consumer_records_lag_max', 'kafka_consumer_records_lag',
]);

/** Panonun eşik basamakları (Grafana thresholds). */
const ge = (warn: number, err: number) => (v: number | null): KafkaTone =>
  v == null ? undefined : v >= err ? 'err' : v >= warn ? 'warn' : undefined;
const zeroIsBad = (v: number | null): KafkaTone => (v != null && v < 1 ? 'err' : undefined);

/** v0.10.2306 — bölüm başlığı arayüz dilinde (TR: KAFKA_SECTIONS aynen). */
export function kafkaSectionTitle(id: KafkaSection, lang: Lang = 'tr'): string {
  return lang === 'tr' ? (KAFKA_SECTIONS.find(x => x.id === id)?.title ?? id) : t(`kafka.sec.${id}`, lang);
}

// v0.10.2306 — Türkçe lejant önekleri → katalog (EN). Sorgu / id / birim aynı.
const LEGEND_KEYS: [string, string][] = [
  ['gönderim hatası - ', 'kafka.lg.sendErr'], ['başarısız rebalance - ', 'kafka.lg.failedRebalance'],
  ['auth hatası (consumer) - ', 'kafka.lg.authCons'], ['auth hatası (producer) - ', 'kafka.lg.authProd'],
  ['gelen - ', 'kafka.lg.in'], ['giden - ', 'kafka.lg.out'], ['açılan - ', 'kafka.lg.opened'], ['kapanan - ', 'kafka.lg.closed'],
];
function legendIn(legend: string, lang: Lang): string {
  const hit = LEGEND_KEYS.find(([pre]) => legend.startsWith(pre));
  return hit ? t(hit[1], lang) + legend.slice(hit[0].length) : legend;
}

/** Kafka mesaj hızı birimi ("count:" = sayı ölçeği, kendi adıyla): "80 mesaj/sn" / "80 msg/s". */
export const kafkaMsgUnit = (lang: Lang = 'tr'): string => `count:${t('ui.g.msgsS', lang)}`;

/** Panolar; lang ≠ 'tr' iken başlık / ipucu / Türkçe lejant öneki katalogdan (kafka.p.<id>). */
export function kafkaPanels(s: KafkaScope, lang: Lang = 'tr'): KafkaPanel[] {
  const ps = kafkaPanelsTR(s);
  if (lang === 'tr') return ps;
  return ps.map(p => ({
    ...p, title: t(`kafka.p.${p.id}`, lang), hint: t(`kafka.p.${p.id}.hint`, lang),
    ...(p.id === 'flow' ? { unit: kafkaMsgUnit(lang) } : {}),
    queries: p.queries.map(q => ({ ...q, legend: legendIn(q.legend, lang) })),
  }));
}

function kafkaPanelsTR(s: KafkaScope): KafkaPanel[] {
  const c = kafkaSel(s, 'consumer');
  const p = kafkaSel(s, 'producer');
  // İstemci (client_id) kırılımı — pod'lar toplanır; pod için üstteki süzgeç.
  // `extra`: Kafka aynı metriği istemci düzeyinde VE topic/node düzeyinde
  // yayınlar; istemci düzeyi `topic=""` / `node_id=""` ile seçilir, yoksa
  // toplam iki kez sayılır (panodaki sum bunu yapıyordu).
  // v0.10.1544 (operatör ekranı: producer-1 seçiliyken hata/gecikme kartı
  // "—") — istemci düzeyi seri her kurulumda yok; varsa o, yoksa `or` ile
  // tüm seriler (o istemci için tek düzey vardır, çift sayım yine olmaz).
  const withM = (sel: string, extra?: string) => (extra ? sel.replace(/}$/, `, ${extra}}`) : sel);
  type Side = 'consumer' | 'producer';
  const selOf = (side: Side) => (side === 'consumer' ? c : p);
  // v0.10.2467 — topic süzgeci. Topic düzeyinde de yayınlanan metrik
  // (TOPIC_METRICS) seçili topic'in serisini okur (istemci düzeyi topic=""
  // yedeği yok — topic serisi yoksa boş, dürüst); topic etiketi olmayanlar
  // o topic'in istemcileriyle sınırlanır (kafkaTopicScoped).
  const topicSel = s.topic ? `topic=${promStr(s.topic)}` : '';
  const isTopic = (m: string) => !!s.topic && TOPIC_METRICS.has(m);
  const vec = (m: string, side: Side, extra?: string) =>
    (isTopic(m) ? `${m}${withM(selOf(side), topicSel)}` : kafkaTopicScoped(`${m}${withM(selOf(side), extra)}`, s, side));
  const pref = (aggBy: string, m: string, side: Side, extra?: string) =>
    (extra && !isTopic(m) ? `${aggBy} (${vec(m, side, extra)}) or ${aggBy} (${vec(m, side)})` : `${aggBy} (${vec(m, side)})`);
  // v0.10.2346 — `open` yalnız builder'ın birebir ifade ettiği sorguda: yedeksiz
  // (extra'sız) ve topic kapsamı `and on` gerektirmeyen; diğerleri kod kipi
  // (kafkaPanelLink → kafkaCodeOf).
  const topicF: MxFilter[] = s.topic ? [{ k: 'topic', op: '=', v: s.topic }] : [];
  const filtersOf = (m: string, side: Side) => [...kafkaFilters(s, side), ...(isTopic(m) ? topicF : [])];
  // 2026-12-19 (M6) — ortam eşleyicisi (çok değerli olabilir) builder süzgecine çevrilmez: kapsam uygulanmışken
  // her panel birebir PromQL ile (kod kipi) açılır, açılan grafik de kapsamlı kalır.
  const canOpen = (m: string, extra?: string) => !s.envSel && (s.topic ? isTopic(m) : !extra);
  const open = (agg: KafkaAgg, m: string, filters: MxFilter[], by: string[] = ['client_id']): MetricsLinkQuery =>
    ({ metric: m, agg, by, ...(filters.length ? { filters } : {}) });
  const by = (side: Side) => (agg: KafkaAgg, m: string, legend: string, extra?: string): KafkaQuery =>
    ({ expr: pref(`${agg} by (client_id)`, m, side, extra), legend, ...(canOpen(m, extra) ? { open: open(agg, m, filtersOf(m, side)) } : {}) });
  const byC = by('consumer');
  const byP = by('producer');
  const rate5 = (m: string, side: Side) => kafkaTopicScoped(`rate(${m}${selOf(side)}[5m])`, s, side);
  const pf = kafkaFilters(s, 'producer');
  const bufferAvail = `sum by (client_id) (${vec('kafka_producer_buffer_available_bytes', 'producer')})`;
  const bufferTotal = `sum by (client_id) (${vec('kafka_producer_buffer_total_bytes', 'producer')})`;
  const fetchSize = pref('avg by (client_id)', 'kafka_consumer_fetch_size_avg', 'consumer', 'topic=""');
  const batchSize = pref('avg by (client_id)', 'kafka_producer_batch_size_avg', 'producer', 'topic=""');
  return [
    // ── Genel bakış (stat) ──
    { id: 'consumer_conns', section: 'overview', kind: 'stat', title: 'Consumer bağlantıları', unit: '',
      hint: 'Seçili pod / consumer client’lardaki toplam consumer connection sayısı (0 = bağlı değil).',
      queries: [{ expr: `sum(${vec('kafka_consumer_connection_count', 'consumer')})`, legend: uiT('ui.m.consumerConns') }], tone: zeroIsBad },
    { id: 'producer_conns', section: 'overview', kind: 'stat', title: 'Producer bağlantıları', unit: '',
      hint: 'Seçili pod / producer client’lardaki toplam producer connection sayısı (0 = bağlı değil).',
      queries: [{ expr: `sum(${vec('kafka_producer_connection_count', 'producer')})`, legend: uiT('ui.m.producerConns') }], tone: zeroIsBad },
    { id: 'active_pods', section: 'overview', kind: 'stat', title: 'Aktif pod', unit: 'count',
      hint: 'Metrik gönderen (consumer ya da producer client’ı olan) pod sayısı.',
      queries: [{ expr: `count(count by (host_name) (${vec('kafka_consumer_connection_count', 'consumer')}) or count by (host_name) (${vec('kafka_producer_connection_count', 'producer')}))`, legend: 'pods' }] },
    { id: 'producer_errors', section: 'overview', kind: 'stat', title: 'Producer kayıt hatası/sn', unit: '',
      hint: 'Producer record error rate toplamı. > 0 ise mesaj kaybı riski var.',
      queries: [{ expr: pref('sum', 'kafka_producer_record_error_rate', 'producer', 'topic=""'), legend: uiT('ui.m.errorsS') }], tone: ge(0.001, 1) },
    { id: 'max_lag', section: 'overview', kind: 'stat', title: 'En yüksek consumer lag', unit: '',
      hint: 'kafka_consumer_records_lag_max — en yüksek partition lag değeri.',
      queries: [{ expr: `max(${vec('kafka_consumer_records_lag_max', 'consumer')})`, legend: uiT('ui.m.maxLag') }], tone: ge(1000, 10000) },
    { id: 'producer_latency', section: 'overview', kind: 'stat', title: 'Producer istek gecikmesi (ort.)', unit: 'ms',
      hint: 'Producer isteklerinin ortalama gecikmesi (ms).',
      queries: [{ expr: pref('avg', 'kafka_producer_request_latency_avg', 'producer', 'node_id=""'), legend: uiT('ui.m.avgLatency') }], tone: ge(100, 500) },

    // ── Sağlık (açık): dört soru — akıyor mu, geride mi, yavaş mı, hata var mı ──
    { id: 'flow', section: 'health', kind: 'chart', title: 'Produce / Consume — mesaj /sn', unit: kafkaMsgUnit(),
      hint: 'İstemci düzeyi kafka_producer_record_send_rate ve kafka_consumer_records_consumed_rate (topic toplamı; çift sayım yok).',
      queries: [byP('sum', 'kafka_producer_record_send_rate', `produce - ${CL}`, 'topic=""'),
        byC('sum', 'kafka_consumer_records_consumed_rate', `consume - ${CL}`, 'topic=""')] },
    { id: 'lag', section: 'health', kind: 'chart', title: 'Consumer lag (en kötü partition)', unit: '',
      hint: 'kafka_consumer_records_lag_max, istemci başına. 1.000 üstü sarı, 10.000 üstü kırmızı (Genel bakış eşiği).',
      queries: [byC('max', 'kafka_consumer_records_lag_max', CL)] },
    { id: 'latency', section: 'health', kind: 'chart', title: 'Gecikme — producer istek / consumer fetch (maks.)', unit: 'ms',
      hint: 'kafka_producer_request_latency_max ve kafka_consumer_fetch_latency_max (ms). Broker ya da ağ yavaşlığı burada görünür.',
      queries: [byP('max', 'kafka_producer_request_latency_max', `producer - ${CL}`, 'node_id=""'),
        byC('max', 'kafka_consumer_fetch_latency_max', `fetch - ${CL}`)] },
    { id: 'errors', section: 'health', kind: 'chart', title: 'Hata sinyalleri /sn', unit: '',
      hint: 'Gönderim hatası (record_error_rate), başarısız rebalance ve başarısız kimlik doğrulama (sayaçların 5 dk hızı). Hepsi 0 olmalı.',
      queries: [byP('sum', 'kafka_producer_record_error_rate', `gönderim hatası - ${CL}`, 'topic=""'),
        { expr: `sum by (client_id) (${rate5('kafka_consumer_failed_rebalance_total', 'consumer')})`, legend: `başarısız rebalance - ${CL}` },
        { expr: `sum by (client_id) (${rate5('kafka_consumer_failed_authentication_total', 'consumer')})`, legend: `auth hatası (consumer) - ${CL}` },
        { expr: `sum by (client_id) (${rate5('kafka_producer_failed_authentication_total', 'producer')})`, legend: `auth hatası (producer) - ${CL}` }] },

    // ── Ayrıntı (kapalı, açılınca sorgu) ──
    { id: 'connections', section: 'detail', kind: 'chart', title: 'Açık bağlantı', unit: '',
      hint: 'kafka_consumer_connection_count / kafka_producer_connection_count. Sıfıra düşüş = broker\'a bağlı değil.',
      queries: [byC('sum', 'kafka_consumer_connection_count', `consumer - ${CL}`), byP('sum', 'kafka_producer_connection_count', `producer - ${CL}`)] },
    { id: 'rebalance', section: 'detail', kind: 'chart', title: 'Rebalance /saat', unit: '',
      hint: 'kafka_consumer_rebalance_rate_per_hour. Sürekli rebalance = tüketici gruptan düşüp geri giriyor (poll aralığı, pod yeniden başlatma).',
      queries: [byC('max', 'kafka_consumer_rebalance_rate_per_hour', CL)] },
    { id: 'buffer', section: 'detail', kind: 'chart', title: 'Producer buffer doluluğu %', unit: '%',
      hint: '1 − buffer_available_bytes / buffer_total_bytes. %100\'e yaklaşınca send() bloklanır.',
      queries: [{ expr: `100 * (1 - ${bufferAvail} / ${bufferTotal})`, legend: CL }],
      ...(s.topic || s.envSel ? {} : { link: { queries: [{ ...open('sum', 'kafka_producer_buffer_available_bytes', pf), hidden: true }, { ...open('sum', 'kafka_producer_buffer_total_bytes', pf), hidden: true }],
        formula: { expr: '100 * (1 - A / B)', unit: '%' } } }) },
    { id: 'bytes', section: 'detail', kind: 'chart', title: 'Ağ trafiği (gelen / giden)', unit: 'bytes',
      hint: 'İstemci düzeyi kafka_consumer_incoming_byte_rate / kafka_producer_outgoing_byte_rate (bayt/sn; broker-node serileri hariç).',
      queries: [byC('sum', 'kafka_consumer_incoming_byte_rate', `gelen - ${CL}`, 'node_id=""'),
        byP('sum', 'kafka_producer_outgoing_byte_rate', `giden - ${CL}`, 'node_id=""')] },
    { id: 'partition_lag', section: 'detail', kind: 'chart', title: 'Partition başına lag (en yüksek 10)', unit: '',
      hint: 'kafka_consumer_records_lag, topic-partition başına (pod\'lar arasında maks.).',
      queries: [{ expr: `topk(10, max by (topic, partition) (${vec('kafka_consumer_records_lag', 'consumer')}))`, legend: '{{topic}}-{{partition}}',
        ...(s.envSel ? {} : { open: open('max', 'kafka_consumer_records_lag', filtersOf('kafka_consumer_records_lag', 'consumer'), ['topic', 'partition']) }) }] },

    // ── Diğer pano panelleri (kapalı) — "OTel Java - Kafka Client Metrics"in
    // Sağlık/Ayrıntı'da olmayan panelleri; client_id kırılımı, istemci + node
    // düzeyinde yayınlananlar `or` yedekli (çift sayım yok). ──
    { id: 'consumer_churn', section: 'more', kind: 'chart', title: 'Consumer bağlantı açma / kapama /sn', unit: '',
      hint: 'Yeni kurulan / kapanan bağlantı oranı. Yüksek değer connection churn (reconnect fırtınası) işaretidir.',
      queries: [byC('sum', 'kafka_consumer_connection_creation_rate', `açılan - ${CL}`, 'node_id=""'), byC('sum', 'kafka_consumer_connection_close_rate', `kapanan - ${CL}`, 'node_id=""')] },
    { id: 'producer_churn', section: 'more', kind: 'chart', title: 'Producer bağlantı açma / kapama /sn', unit: '',
      hint: 'Producer tarafında connection churn.',
      queries: [byP('sum', 'kafka_producer_connection_creation_rate', `açılan - ${CL}`, 'node_id=""'), byP('sum', 'kafka_producer_connection_close_rate', `kapanan - ${CL}`, 'node_id=""')] },
    { id: 'fetch_rate', section: 'more', kind: 'chart', title: 'Fetch /sn', unit: 'reqps',
      hint: 'kafka_consumer_fetch_rate: saniyedeki fetch request sayısı.',
      queries: [byC('sum', 'kafka_consumer_fetch_rate', CL)] },
    { id: 'fetch_size', section: 'more', kind: 'chart', title: 'Fetch başına ortalama boyut', unit: 'bytes',
      hint: 'kafka_consumer_fetch_size_avg — fetch başına ortalama byte.',
      queries: [{ expr: fetchSize, legend: CL }], link: { code: fetchSize } },
    { id: 'fetch_throttle', section: 'more', kind: 'chart', title: 'Fetch kota kısıtı (throttle)', unit: 'ms',
      hint: 'kafka_consumer_fetch_throttle_time_avg / _max. > 0 ise broker quota throttling uyguluyor.',
      queries: [byC('avg', 'kafka_consumer_fetch_throttle_time_avg', `avg - ${CL}`), byC('max', 'kafka_consumer_fetch_throttle_time_max', `max - ${CL}`)] },
    { id: 'rebalance_latency', section: 'more', kind: 'chart', title: 'Rebalance süresi (ort.)', unit: 'ms',
      hint: 'kafka_consumer_rebalance_latency_avg (ms).',
      queries: [byC('avg', 'kafka_consumer_rebalance_latency_avg', CL)] },
    { id: 'assigned_partitions', section: 'more', kind: 'chart', title: 'Atanmış partition', unit: '',
      hint: 'kafka_consumer_assigned_partitions.',
      queries: [byC('sum', 'kafka_consumer_assigned_partitions', CL)] },
    { id: 'last_rebalance', section: 'more', kind: 'chart', title: 'Son rebalance’tan beri', unit: 's',
      hint: 'kafka_consumer_last_rebalance_seconds_ago.',
      queries: [byC('max', 'kafka_consumer_last_rebalance_seconds_ago', CL)] },
    { id: 'partition_assigned_latency', section: 'more', kind: 'chart', title: 'Partition atama süresi', unit: 'ms',
      hint: 'kafka_consumer_partition_assigned_latency_avg / _max. Rebalance sonrası partition atama süresi.',
      queries: [byC('avg', 'kafka_consumer_partition_assigned_latency_avg', `avg - ${CL}`), byC('max', 'kafka_consumer_partition_assigned_latency_max', `max - ${CL}`)] },
    { id: 'queue_time', section: 'more', kind: 'chart', title: 'Producer kayıt kuyruk süresi', unit: 'ms',
      hint: 'kafka_producer_record_queue_time_avg / _max (ms) — gönderilmeden önce buffer’da bekleme.',
      queries: [byP('avg', 'kafka_producer_record_queue_time_avg', `avg - ${CL}`), byP('max', 'kafka_producer_record_queue_time_max', `max - ${CL}`)] },
    { id: 'bufferpool_wait', section: 'more', kind: 'chart', title: 'Producer buffer pool bekleme süresi (toplam)', unit: '',
      hint: 'kafka_producer_bufferpool_wait_time_total — buffer boşalmasını bekleyen toplam süre (artıyorsa gönderim bekliyor).',
      queries: [byP('sum', 'kafka_producer_bufferpool_wait_time_total', CL)] },
    { id: 'batch_size', section: 'more', kind: 'chart', title: 'Producer ortalama batch boyutu', unit: 'bytes',
      hint: 'kafka_producer_batch_size_avg.',
      queries: [{ expr: batchSize, legend: CL }], link: { code: batchSize } },
    { id: 'records_per_request', section: 'more', kind: 'chart', title: 'Producer istek başına kayıt (ort.)', unit: '',
      hint: 'kafka_producer_records_per_request_avg.',
      queries: [byP('avg', 'kafka_producer_records_per_request_avg', CL)] },
    { id: 'io_ratio', section: 'more', kind: 'chart', title: 'İstemci I/O oranı', unit: '',
      hint: 'kafka_*_io_ratio — I/O thread’inin I/O’da geçirdiği zaman oranı (0–1).',
      queries: [byC('avg', 'kafka_consumer_io_ratio', `consumer - ${CL}`), byP('avg', 'kafka_producer_io_ratio', `producer - ${CL}`)] },
    { id: 'request_rate', section: 'more', kind: 'chart', title: 'Broker istek /sn', unit: 'reqps',
      hint: 'kafka_*_request_rate — broker’a giden istek oranı.',
      queries: [byC('sum', 'kafka_consumer_request_rate', `consumer - ${CL}`, 'node_id=""'), byP('sum', 'kafka_producer_request_rate', `producer - ${CL}`, 'node_id=""')] },
  ];
}

/** Süzgeç seçenekleri: host + consumer/producer client_id (anlık, süzgeçsiz). */
export function kafkaOptionQueries(service: string, envSel?: string): { consumers: string; producers: string } {
  const sel = `{service_name=${promStr(service)}${envSel ? `, ${envSel}` : ''}}`;
  return {
    consumers: `count by (host_name, client_id) (kafka_consumer_connection_count${sel})`,
    producers: `count by (host_name, client_id) (kafka_producer_connection_count${sel})`,
  };
}

/** Seçenek listeleri: seri etiketlerinden tekil + sıralı değerler. */
export function kafkaOptionValues(rows: Record<string, string>[], key: string): string[] {
  return [...new Set(rows.map(r => r[key]).filter((v): v is string => !!v))].sort();
}
