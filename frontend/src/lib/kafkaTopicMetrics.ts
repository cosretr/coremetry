// kafkaTopicMetrics — v0.10.1539 (operatör: "Kafka istemcileri yazan tabdaki
// metrikler hatalı, topicle ilgisi olmayan metrikler geliyor. Messaging
// sayfasında bir topic'e girildiğinde deneyim değişmeli").
//
// Kök neden: topic sayfasının "Kafka istemcileri" sekmesi set=clients ile
// topic'e dokunan servislerin İSTEMCİ düzeyi sağlığını (bağlantı, broker
// gecikmesi, rebalance…) çiziyordu — bu metrikler topic etiketi TAŞIMAZ, yani
// o servisin bütün topic'lerinin toplamıdır. Topic sayfası artık YALNIZ topic
// etiketli metrikleri, `topic="<ad>"` süzgeciyle gösterir; istemci sağlığı için
// her satır Service → Messaging sekmesine bağlanır.
//
// Adlar VM'deki gerçek adlar (Grafana panosu ile aynı yazım: kafka_producer_*,
// kafka_consumer_*, service_name, client_id, host_name). Kafka bu metrikleri hem
// istemci düzeyinde (topic'siz) hem topic düzeyinde yayınlar; topic süzgeci
// istemci düzeyini zaten dışarıda bırakır, çift sayım olmaz.
//
// SAF: sorgu kurucu + eşik tonları + istemci satırları; tablo testli.
import { promStr } from './httpMetrics';
import { t, type Lang, uiT } from './i18n'; // v0.10.2306 — panel metinleri isteğe bağlı lang (varsayılan 'tr')

export type KafkaTopicTone = 'err' | 'warn' | undefined;
export interface KafkaTopicQuery { expr: string; legend: string }
export interface KafkaTopicPanel {
  id: string;
  kind: 'stat' | 'chart';
  side: 'producer' | 'consumer';
  title: string;
  hint: string;
  unit: string;
  queries: KafkaTopicQuery[];
  tone?: (v: number | null) => KafkaTopicTone;
}

/** Seçici: topic kesin, servis yalnız seçiliyse. */
export function kafkaTopicSel(topic: string, service?: string): string {
  // v0.10.1974 — Kafka Java istemcisi consumer topic metriklerinde "." yerine "_" yazar; noktalı
  // topic iki yazımla seçilir (producer: "a.b", consumer: "a_b").
  const u = topic.replace(/\./g, '_');
  const esc = (v: string) => v.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const parts = [u === topic ? `topic=${promStr(topic)}` : `topic=~${promStr(`${esc(topic)}|${esc(u)}`)}`];
  if (service) parts.push(`service_name=${promStr(service)}`);
  return `{${parts.join(', ')}}`;
}

const SC = '{{service_name}} / {{client_id}}';
const ge = (warn: number, err: number) => (v: number | null): KafkaTopicTone =>
  v == null ? undefined : v >= err ? 'err' : v >= warn ? 'warn' : undefined;
const anyIsBad = (v: number | null): KafkaTopicTone => (v != null && v > 0 ? 'err' : undefined);
// Lead sıfıra yaklaşınca kayıt retention dışına düşmek üzere (veri kaybı riski).
const lowIsBad = (warn: number, err: number) => (v: number | null): KafkaTopicTone =>
  v == null ? undefined : v <= err ? 'err' : v <= warn ? 'warn' : undefined;

/** Lag ve lead sınırları; karo rengi ve Lag başlığındaki rozet aynı yerden okur. */
const LIMITS = { max_lag: { warn: 1000, err: 10_000 }, min_lead: { warn: 1000, err: 100 } } as const;
export type KafkaLagMeasure = keyof typeof LIMITS;
/** Aşılan sınır: rozet hangi sayının hangi sınırı geçtiğini yazar. */
export const kafkaTopicLimit = (id: KafkaLagMeasure, tone: 'err' | 'warn'): number => LIMITS[id][tone];

/** lang ≠ 'tr' iken başlık / ipucu / "hata" lejantı katalogdan (ktopic.p.<id>); sorgu / id aynı. */
export function kafkaTopicPanels(topic: string, service?: string, lang: Lang = 'tr'): KafkaTopicPanel[] {
  // Başlık zaten "/sn" der: karoda birim yok, grafikte kayıt/sn ("count:" = reqps ile aynı ölçek, kendi adıyla).
  const ps = kafkaTopicPanelsTR(topic, service, `count:${t('ui.g.recordsS', lang)}`);
  if (lang === 'tr') return ps;
  const lg = (l: string) => (l === 'hata' ? t('ktopic.lg.err', lang) : l.startsWith('hata - ') ? t('ktopic.lg.err', lang) + l.slice(4) : l);
  return ps.map(p => ({
    ...p, title: t(`ktopic.p.${p.id}`, lang), hint: t(`ktopic.p.${p.id}.hint`, lang),
    queries: p.queries.map(q => ({ ...q, legend: lg(q.legend) })),
  }));
}

function kafkaTopicPanelsTR(topic: string, service: string | undefined, rateUnit: string): KafkaTopicPanel[] {
  const s = kafkaTopicSel(topic, service);
  const by = (agg: string, m: string, legend: string): KafkaTopicQuery =>
    ({ expr: `${agg} by (service_name, client_id) (${m}${s})`, legend });
  return [
    // ── Özet (stat) ──
    { id: 'send_rate', kind: 'stat', side: 'producer', title: uiT('ui.m.produceS'), unit: '',
      hint: 'Bu topic\'e saniyede gönderilen kayıt (kafka_producer_record_send_rate, tüm üreticiler).',
      queries: [{ expr: `sum(kafka_producer_record_send_rate${s})`, legend: uiT('ui.m.produce') }] },
    { id: 'send_errors', kind: 'stat', side: 'producer', title: uiT('ui.m.sendErrorsS'), unit: '',
      hint: 'Bu topic için saniyede başarısız gönderim (kafka_producer_record_error_rate). 0 dışı her değer hata.',
      queries: [{ expr: `sum(kafka_producer_record_error_rate${s})`, legend: 'hata' }], tone: anyIsBad },
    { id: 'consume_rate', kind: 'stat', side: 'consumer', title: uiT('ui.m.consumeS'), unit: '',
      hint: 'Bu topic\'ten saniyede tüketilen kayıt (kafka_consumer_records_consumed_rate, tüm tüketiciler).',
      queries: [{ expr: `sum(kafka_consumer_records_consumed_rate${s})`, legend: uiT('ui.m.consume') }] },
    { id: 'max_lag', kind: 'stat', side: 'consumer', title: uiT('ui.m.maxLag2'), unit: '',
      hint: 'Bu topic\'in partition\'larında tüketicilerin gördüğü en yüksek lag (kafka_consumer_records_lag_max, kayıt).',
      queries: [{ expr: `max(kafka_consumer_records_lag_max${s})`, legend: 'lag' }], tone: ge(LIMITS.max_lag.warn, LIMITS.max_lag.err) },
    { id: 'min_lead', kind: 'stat', side: 'consumer', title: uiT('ui.m.minLead'), unit: '',
      hint: 'Retention sınırına uzaklık (kafka_consumer_records_lead_min, kayıt). Sıfıra yaklaşırsa okunmamış kayıt silinmek üzere.',
      queries: [{ expr: `min(kafka_consumer_records_lead_min${s})`, legend: 'lead' }], tone: lowIsBad(LIMITS.min_lead.warn, LIMITS.min_lead.err) },
    // ── Grafikler — v0.10.1539 operatör: "panoyu baz al, sade ve anlamlı;
    // sayı aynı olmak zorunda değil". Üç soru: akış dengede mi, kim geride,
    // gönderim bozuk mu. Bayt/istemci sayısı grafiği yok (istemci tablosu ve
    // kartlar taşıyor).
    { id: 'flow', kind: 'chart', side: 'producer', title: uiT('ui.m.produceConsume'), unit: rateUnit,
      hint: 'Topic toplamı: produce ve consume kayıt/sn. Consume sürekli produce altındaysa lag büyür.',
      queries: [
        { expr: `sum(kafka_producer_record_send_rate${s})`, legend: uiT('ui.m.produce') },
        { expr: `sum(kafka_consumer_records_consumed_rate${s})`, legend: uiT('ui.m.consume') },
      ] },
    { id: 'lag_by_client', kind: 'chart', side: 'consumer', title: 'Lag — servis / client', unit: '',
      hint: 'kafka_consumer_records_lag_max: her tüketici istemcinin bu topic\'te gördüğü en kötü partition lag\'i (kayıt). Partition ayrıntısı altta.',
      queries: [by('max', 'kafka_consumer_records_lag_max', SC)] },
    { id: 'errors_by_client', kind: 'chart', side: 'producer', title: 'Gönderim hatası ve yeniden deneme', unit: rateUnit,
      hint: 'kafka_producer_record_error_rate / record_retry_rate, bu topic. Retry artıp hata sıfırsa broker yavaş; hata varsa kayıt kayboluyor.',
      queries: [by('sum', 'kafka_producer_record_error_rate', `hata - ${SC}`), by('sum', 'kafka_producer_record_retry_rate', `retry - ${SC}`)] },
  ];
}

/** v0.10.1962 — topic'in partition sayısı: tüketici partition lag serisinin partition etiketi (yalnız tüketilenler). */
export function kafkaTopicPartitionsExpr(topic: string): string {
  return `count(max by (partition) (kafka_consumer_records_lag${kafkaTopicSel(topic)}))`;
}

/** "Bu topic'e kim dokunuyor" — anlık, (servis, client_id) başına pod sayısı + hız. */
export function kafkaTopicClientQueries(topic: string): { producers: string; consumers: string } {
  const s = kafkaTopicSel(topic);
  return {
    producers: `sum by (service_name, client_id, host_name) (kafka_producer_record_send_rate${s})`,
    consumers: `sum by (service_name, client_id, host_name) (kafka_consumer_records_consumed_rate${s})`,
  };
}

export interface KafkaTopicClientRow {
  key: string;
  side: 'producer' | 'consumer';
  service: string;
  clientId: string;
  pods: number;
  rate: number | null;
}

/** SAF: pod düzeyi seriler → (taraf, servis, client_id) satırları; hız toplanır. */
export function kafkaTopicClientRows(
  side: 'producer' | 'consumer',
  rows: { labels: Record<string, string>; value: number | null }[],
): KafkaTopicClientRow[] {
  const m = new Map<string, KafkaTopicClientRow & { hosts: Set<string> }>();
  for (const r of rows) {
    const service = r.labels.service_name ?? '';
    const clientId = r.labels.client_id ?? '';
    const key = `${side}|${service}|${clientId}`;
    let e = m.get(key);
    if (!e) { e = { key, side, service, clientId, pods: 0, rate: null, hosts: new Set() }; m.set(key, e); }
    if (r.labels.host_name) e.hosts.add(r.labels.host_name);
    if (r.value != null && Number.isFinite(r.value)) e.rate = (e.rate ?? 0) + r.value;
  }
  return [...m.values()]
    .map(({ hosts, ...e }) => ({ ...e, pods: hosts.size }))
    .sort((a, b) => (b.rate ?? -1) - (a.rate ?? -1) || a.service.localeCompare(b.service));
}
