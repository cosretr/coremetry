// KafkaTopicClients — v0.10.1962 (Kafka UI düzeni, mockup onayı 2026-11-08). Topic sayfasının Consumers ve
// Producers sekmelerindeki VM tabloları: (servis, client_id) başına lag / lead / Consume/s / son poll ve
// Produce/s / Send errors/s / Retry/s, yalnız `topic="<ad>"` etiketli istemci metrikleri. Sorgular sekme
// açılınca (mount) koşar; kurucular pages/messaging/kafkaOverview'da testli.
import { useMemo } from 'react';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { useHttpPromql } from '@/lib/queries/httpMetrics';
import { kafkaTopicSel } from '@/lib/kafkaTopicMetrics';
import { fmtSmart } from '@/lib/chartFmt';
import { fmtNum } from '@/lib/utils';
import {
  kafkaConsumerItems, kafkaConsumerRows, kafkaProducerItems, kafkaProducerRows, LAGGED_MIN,
  type KafkaConsumerRow, type KafkaProducerRow,
} from '@/pages/messaging/kafkaOverview';
import type { TimeRange } from '@/lib/types';
import { t, tf, useLang, type Lang, uiT } from '@/lib/i18n'; // v0.10.2306 — tablo metinleri arayüz dilinde (TR aynı)
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

type Win = { from: number; to: number };
/** v0.10.1963 — `${servis}|${client_id}` → pod sayısı (host_name), KafkaTopicMetrics'in istemci okumasından. */
export type PodCounts = ReadonlyMap<string, number>;
const podKey = (service: string, clientId: string) => `${service}|${clientId}`;
const podsCol = <T extends { service: string; clientId: string }>(pods: PodCounts): ColumnDef<T> =>
  ({ id: 'pods', label: 'Pod', sortValue: r => pods.get(podKey(r.service, r.clientId)) ?? -1, numeric: true, naturalDir: 'desc', width: 70 });
const podsText = (pods: PodCounts, service: string, clientId: string) => {
  const n = pods.get(podKey(service, clientId));
  return n == null ? '—' : fmtNum(n);
};
const none = (v: number | null, f: (v: number) => string) => (v == null ? '—' : f(v));
const rate = (v: number) => fmtSmart(v);

const svcLink = (service: string, clientId: string, side: 'kcons' | 'kprod', range: TimeRange, lang: Lang = 'tr') => (service
  ? <EntityLink to={{ kind: 'service', name: service, opts: { tab: 'messaging', range, params: { [side]: clientId } } }}
      title={t('kmsg.clientHealth', lang)}>{service}</EntityLink>
  : '—');

const vmState = <T,>(pending: boolean, err: Error | null, empty: string, lang: Lang = 'tr'): DataTableStateInput<T> =>
  pending ? { kind: 'loading' }
  : err ? { kind: 'error', message: tf('kmsg.vmErr', lang, { e: err.message }) }
  : { kind: 'empty', message: empty };

const consCols = (pods: PodCounts, lang: Lang = 'tr'): ColumnDef<KafkaConsumerRow>[] => [
  { id: 'service', label: t('search.facet.service', lang), sortValue: r => r.service, naturalDir: 'asc', flex: true, minWidth: 160, mono: true },
  { id: 'client', label: 'client_id', sortValue: r => r.clientId, naturalDir: 'asc', width: 220, minWidth: 130, mono: true },
  podsCol<KafkaConsumerRow>(pods),
  { id: 'lag', label: 'Lag', sortValue: r => r.lag ?? -1, numeric: true, naturalDir: 'desc', width: 100,
    tone: r => (r.lag == null ? undefined : r.lag >= 10_000 ? 'err' : r.lag >= LAGGED_MIN ? 'warn' : undefined) },
  { id: 'lead', label: 'Lead (min)', sortValue: r => r.lead ?? Number.MAX_SAFE_INTEGER, numeric: true, naturalDir: 'asc', width: 104,
    tone: r => (r.lead == null ? undefined : r.lead <= 100 ? 'err' : r.lead <= 1000 ? 'warn' : undefined) },
  { id: 'rate', label: 'Consume/s', sortValue: r => r.rate ?? -1, numeric: true, naturalDir: 'desc', width: 110 },
  { id: 'poll', label: t('kmsg.lastPoll', lang), sortValue: r => r.pollSec ?? -1, numeric: true, naturalDir: 'desc', width: 96 },
];

export function TopicConsumersTable({ topic, range, win, pods }: { topic: string; range: TimeRange; win: Win; pods: PodCounts }) {
  const lang = useLang();
  const cols = useMemo(() => consCols(pods, lang), [pods, lang]);
  const items = useMemo(() => kafkaConsumerItems(kafkaTopicSel(topic)), [topic]);
  const q = useHttpPromql(items, win);
  const { rows } = useMemo(() => kafkaConsumerRows(q.data),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- veri kimliği sorgu sonuçları
    [q.data.lag, q.data.lead, q.data.rate, q.data.poll]);
  const err = q.error('lag') && q.error('rate') ? q.error('lag') : null;
  // v0.10.2611 — operatör 2026-12-07 (Topic › Producers 'neden gri'): tablo sayfa
  // grisi üstünde çıplak kalmasın; beyaz yüzey (table-wrap).
  return (
    <div className="table-wrap">
    <DataTable<KafkaConsumerRow> storageKey="msg-topic-kafka-consumers" columns={cols} rows={rows} ariaLabel={uiT('ui.m.consumers')}
      getRowKey={r => r.key} sort={{ initial: { id: 'lag', dir: 'desc' } }}
      state={vmState(q.pending('lag') || q.pending('rate'), err, t('kmsg.noConsMetric', lang), lang)}
      renderCell={(r, c) => {
        switch (c.id) {
          case 'service': return svcLink(r.service, r.clientId, 'kcons', range, lang);
          case 'client': return r.clientId ? <span title={r.clientId}>{r.clientId}</span> : '—';
          case 'pods': return podsText(pods, r.service, r.clientId);
          case 'lag': return none(r.lag, fmtNum);
          case 'lead': return none(r.lead, fmtNum);
          case 'rate': return none(r.rate, rate);
          case 'poll': return none(r.pollSec, v => fmtSmart(v, 's'));
        }
        return null;
      }} />
    </div>
  );
}

const prodCols = (pods: PodCounts, lang: Lang = 'tr'): ColumnDef<KafkaProducerRow>[] => [
  { id: 'service', label: t('search.facet.service', lang), sortValue: r => r.service, naturalDir: 'asc', flex: true, minWidth: 160, mono: true },
  { id: 'client', label: 'client_id', sortValue: r => r.clientId, naturalDir: 'asc', width: 220, minWidth: 130, mono: true },
  podsCol<KafkaProducerRow>(pods),
  { id: 'send', label: 'Produce/s', sortValue: r => r.send ?? -1, numeric: true, naturalDir: 'desc', width: 110 },
  { id: 'err', label: 'Send errors/s', sortValue: r => r.err ?? -1, numeric: true, naturalDir: 'desc', width: 120,
    tone: r => (r.err != null && r.err > 0 ? 'err' : undefined) },
  { id: 'retry', label: 'Retry/s', sortValue: r => r.retry ?? -1, numeric: true, naturalDir: 'desc', width: 100,
    tone: r => (r.retry != null && r.retry > 0 ? 'warn' : undefined) },
];

export function TopicProducersTable({ topic, range, win, pods }: { topic: string; range: TimeRange; win: Win; pods: PodCounts }) {
  const lang = useLang();
  const cols = useMemo(() => prodCols(pods, lang), [pods, lang]);
  const items = useMemo(() => kafkaProducerItems(kafkaTopicSel(topic)), [topic]);
  const q = useHttpPromql(items, win);
  const rows = useMemo(() => kafkaProducerRows(q.data),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- veri kimliği sorgu sonuçları
    [q.data.send, q.data.err, q.data.retry]);
  // v0.10.2611 — operatör 2026-12-07 (Topic › Producers 'neden gri'): tablo sayfa
  // grisi üstünde çıplak kalmasın; beyaz yüzey (table-wrap).
  return (
    <div className="table-wrap">
    <DataTable<KafkaProducerRow> storageKey="msg-topic-kafka-producers" columns={cols} rows={rows} ariaLabel={uiT('ui.m.producers')}
      getRowKey={r => r.key} sort={{ initial: { id: 'send', dir: 'desc' } }}
      state={vmState(q.pending('send'), q.error('send'), t('kmsg.noProdMetric', lang), lang)}
      renderCell={(r, c) => {
        switch (c.id) {
          case 'service': return svcLink(r.service, r.clientId, 'kprod', range, lang);
          case 'client': return r.clientId ? <span title={r.clientId}>{r.clientId}</span> : '—';
          case 'pods': return podsText(pods, r.service, r.clientId);
          case 'send': return none(r.send, rate);
          case 'err': return none(r.err, rate);
          case 'retry': return none(r.retry, rate);
        }
        return null;
      }} />
    </div>
  );
}
