// kafkaPanelState — Mesajlaşma görünümünün bölüm başlığı özeti ("5 grafik · eşiği aşan yok") ve
// "Bu aralıkta hep 0" satırı. Yeni alarm eşiği YOK: lag sınırı üstteki karonunki (1.000 / 10.000),
// hata sinyalleri ve fetch kısıtı ipucunun zaten yazdığı "0 olmalı". SAF; testli.
import type { SpanMetricSeries } from './types';
import type { KafkaPanel } from './kafkaMetrics';

type Limit = { warn: number; err?: number };
/** Değer `warn`a ulaşınca (0 ise üstüne çıkınca) grafik eşiği aşmış sayılır. */
const LIMITS: Record<string, Limit | undefined> = {
  lag: { warn: 1000, err: 10_000 },
  partition_lag: { warn: 1000, err: 10_000 },
  errors: { warn: 0 },
  fetch_throttle: { warn: 0 },
};
/** 0'ın "olay yok" demek olduğu paneller; ötekilerde 0 sorun olabilir (ör. açık bağlantı) ve grafik yerinde kalır. */
const ZERO_IS_QUIET: ReadonlySet<string> = new Set(['consumer_churn', 'producer_churn', 'fetch_throttle']);

export interface KafkaPanelState {
  read: 'pending' | 'unread' | 'ok';
  /** Aralıktaki en yüksek değer; nokta yoksa null. */
  max: number | null;
  /** Her sorgu okundu, nokta var ve hepsi 0. */
  zero: boolean;
  tone?: 'warn' | 'err';
}

export interface KafkaPanelRead {
  data: Record<string, SpanMetricSeries[] | null | undefined>;
  pending: (id: string) => boolean;
  error: (id: string) => unknown;
}

export function kafkaPanelState(p: Pick<KafkaPanel, 'id' | 'queries'>, r: KafkaPanelRead): KafkaPanelState {
  const ids = p.queries.map((_, i) => `${p.id}#${i}`);
  let max: number | null = null, min: number | null = null;
  for (const id of ids) for (const s of r.data[id] ?? []) for (const { value } of s.points ?? []) {
    if (!Number.isFinite(value)) continue;
    if (max === null || value > max) max = value;
    if (min === null || value < min) min = value;
  }
  const read = ids.some(id => r.error(id)) ? 'unread' : ids.some(id => r.pending(id)) ? 'pending' : 'ok';
  const lim = LIMITS[p.id];
  const over = lim && max !== null && (lim.warn > 0 ? max >= lim.warn : max > 0);
  return {
    read, max, zero: read === 'ok' && max === 0 && min === 0,
    tone: over ? (lim.err !== undefined && max! >= lim.err ? 'err' : 'warn') : undefined,
  };
}

/** Bölümden çıkıp "hep 0" satırına inecek panel mi (yalnız tam okunmuş ve baştan sona 0). */
export const isQuietZero = (p: Pick<KafkaPanel, 'id'>, s: KafkaPanelState): boolean => ZERO_IS_QUIET.has(p.id) && s.zero;

export interface KafkaSectionSummary {
  count: number;
  over: { title: string; tone: 'warn' | 'err' }[];
  unread: number;
  pending: boolean;
  /** Bölümde sınırı olan panel var mı; yoksa "aşan yok" denmez. */
  hasLimit: boolean;
  /** Sınırı olan bir panelden en az bir nokta geldi; veri yokken "aşan yok" denmez. */
  limitRead: boolean;
}

export function kafkaSectionSummary(rows: readonly { panel: Pick<KafkaPanel, 'id' | 'title'>; state: KafkaPanelState }[]): KafkaSectionSummary {
  return {
    count: rows.length,
    over: rows.flatMap(({ panel, state }) => (state.tone ? [{ title: panel.title, tone: state.tone }] : [])),
    unread: rows.filter(r => r.state.read === 'unread').length,
    pending: rows.some(r => r.state.read === 'pending'),
    hasLimit: rows.some(r => LIMITS[r.panel.id] !== undefined),
    limitRead: rows.some(r => LIMITS[r.panel.id] !== undefined && r.state.max !== null),
  };
}
