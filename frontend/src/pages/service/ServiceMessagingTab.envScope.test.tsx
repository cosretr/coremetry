// @vitest-environment jsdom
//
// 2026-12-19 (Messaging tur 3, M6) — Service → Messaging sekmesi env / cluster kapsamı (HTTP sekmesiyle aynı).
//   · kapsam yok → seçiciler bayt bayt eski (pin), aile isteği env/cluster taşımaz;
//   · kapsam çözüldü (applied) → eşleyici sekmenin HER Kafka sorgusunda + aile sorgu anahtarında;
//   · çözülemedi (unresolved / span yedeği / error) → HTTP'deki bant; sorgular süzgeçsiz.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { kafkaSel, kafkaPanels, kafkaOptionQueries, kafkaTopicMatch, kafkaEnvScopeView } from '@/lib/kafkaMetrics';
import { kafkaTopicCharts, type KafkaFamily } from '@/lib/kafkaTopics';

const m = vi.hoisted(() => ({
  exprs: [] as string[], famCalls: [] as unknown[][], matches: [] as string[], fam: null as unknown,
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: () => <div /> }));
vi.mock('@/lib/api', () => ({
  api: {
    httpMetricsPromql: async (p: { query: string }) => {
      m.exprs.push(p.query);
      return [{ groupKey: ['client_id="c1"', 'host_name="pod-1"'], points: [{ time: 1_760_000_000e9, value: 1 }] }];
    },
    serviceKafkaFamily: async (...a: unknown[]) => { m.famCalls.push(a); return m.fam; },
    serviceMessagingSpans: async () => ({ source: 'messaging_caller_summary_1m', bucketSec: 60, topics: [], series: [] }),
    metricsDiscoverLabelValues: async (p: { match: string }) => { m.matches.push(p.match); return { supported: true, values: [], hasMore: false, windowSec: 3600 }; },
  },
}));

import { ServiceMessagingTab } from './ServiceMessagingTab';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopRO { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopRO;

const OTEL: KafkaFamily = {
  id: 'otel_java', label: 'OTel Java', counter: false,
  produce: 'kafka_producer_record_send_rate', consume: 'kafka_consumer_records_consumed_rate',
  errors: 'kafka_producer_record_error_rate', prodLatency: 'kafka_producer_request_latency_avg',
  consLatency: 'kafka_consumer_fetch_latency_avg', lag: 'kafka_consumer_records_lag_max',
};
const SEL = 'deployment_environment_name="prod-east-1"';
const applied = { label: 'deployment_environment_name', source: 'default', terms: [{ role: 'env', want: 'prod', values: ['prod-east-1'], tier: 'prefix' }], matcher: SEL, applied: true };
const unresolved = { label: 'deployment_environment_name', source: 'default', terms: [{ role: 'env', want: 'qa', tier: 'none' }], applied: false };

let root: Root | null = null;
let host: HTMLElement | null = null;
let qc: QueryClient | null = null;
afterEach(() => {
  act(() => root?.unmount()); host?.remove(); root = null; host = null;
  m.exprs = []; m.famCalls = []; m.matches = []; m.fam = null;
});
async function mount(env = '', cluster = '') {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc!}><MemoryRouter initialEntries={['/services/orders-api?tab=messaging']}>
      <ServiceMessagingTab service="orders-api" range={{ preset: '1h' }} env={env} cluster={cluster} />
    </MemoryRouter></QueryClientProvider>);
  });
  for (let i = 0; i < 6; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  return host;
}
const band = () => document.querySelector('[data-testid="http-env-scope-band"]');
const famKeys = () => qc!.getQueryCache().findAll({ queryKey: ['service', 'kafka-family'] }).map(q => q.queryKey);

describe('seçiciler (saf)', () => {
  const s = { service: 'orders-api', host: 'pod-1', consumer: 'c1' };
  it('kapsam yok → bayt bayt eski (pin)', () => {
    expect(kafkaSel(s, 'consumer')).toBe('{service_name="orders-api", host_name="pod-1", client_id="c1"}');
    expect(kafkaSel({ service: 'orders-api' }, 'producer')).toBe('{service_name="orders-api"}');
    expect(kafkaOptionQueries('orders-api').producers).toBe('count by (host_name, client_id) (kafka_producer_connection_count{service_name="orders-api"})');
    expect(kafkaTopicMatch('orders-api')).toBe('{__name__=~"kafka_(consumer|producer)_.+", service_name="orders-api", topic!=""}');
  });
  it('kapsam uygulandı → eşleyici service_name\'in ardında, her panel + topic sorgusunda; builder linki yok (kod kipi)', () => {
    const sc = { ...s, envSel: SEL };
    expect(kafkaSel(sc, 'consumer')).toBe(`{service_name="orders-api", ${SEL}, host_name="pod-1", client_id="c1"}`);
    for (const topic of ['', 'orders.created']) {
      const ps = kafkaPanels({ ...sc, topic });
      for (const p of ps) {
        for (const q of p.queries) {
          expect(q.expr, p.id).toContain(SEL);
          expect(q.open, p.id).toBeUndefined();
        }
        expect(p.link && 'queries' in p.link, p.id).toBeFalsy();
      }
      for (const c of kafkaTopicCharts(OTEL, { ...sc, topic }, '5m')) for (const q of c.queries) expect(q.expr, c.id).toContain(SEL);
    }
    expect(kafkaOptionQueries('orders-api', SEL).consumers).toContain(`{service_name="orders-api", ${SEL}}`);
    expect(kafkaTopicMatch('orders-api', SEL)).toContain(`service_name="orders-api", ${SEL}, topic!=""`);
  });
  it('kafkaEnvScopeView durumları', () => {
    const fam = (d: unknown, pending = false, error: Error | null = null) => ({ data: d as never, pending, error });
    expect(kafkaEnvScopeView('', '', fam(undefined, true)).state).toBe('off');
    expect(kafkaEnvScopeView('prod', '', fam(undefined, true)).state).toBe('pending');
    expect(kafkaEnvScopeView('prod', '', fam(undefined, false, new Error('x'))).state).toBe('error');
    expect(kafkaEnvScopeView('prod', '', fam({ state: 'unknown', tried: [], produce: false, consume: false })).state).toBe('error');
    expect(kafkaEnvScopeView('prod', '', fam({ state: 'spans', tried: [], produce: false, consume: false })).state).toBe('unresolved');
    expect(kafkaEnvScopeView('prod', '', fam({ state: 'metric', family: OTEL, tried: [], produce: true, consume: true, envScope: unresolved })).state).toBe('unresolved');
    const v = kafkaEnvScopeView('', 'east-1', fam({ state: 'metric', family: OTEL, tried: [], produce: true, consume: true, envScope: applied }));
    expect(v.state).toBe('applied');
    expect(v.envSel).toBe(SEL);
  });
});

describe('ServiceMessagingTab', () => {
  it('kapsam yok: aile isteği ve anahtarı eskisi gibi; hiçbir sorguda eşleyici yok; bant yok', async () => {
    m.fam = { state: 'metric', family: OTEL, tried: [], produce: true, consume: true };
    await mount();
    expect(m.famCalls[0]).toHaveLength(3); // (svc, to, signal) — kapsam argümanı yok
    expect(famKeys()[0]).toHaveLength(4);
    expect(m.exprs.length).toBeGreaterThan(5);
    expect(m.exprs.every(e => !e.includes('deployment_environment_name'))).toBe(true);
    expect(band()).toBeNull();
  });
  it('kapsam çözüldü: eşleyici HER Kafka sorgusunda ve sorgu anahtarlarında; bant yok (applied çizilmez)', async () => {
    m.fam = { state: 'metric', family: OTEL, tried: [], produce: true, consume: true, envScope: applied };
    await mount('prod', 'east-1');
    expect(m.famCalls[0][3]).toEqual({ env: 'prod', cluster: 'east-1' });
    expect(famKeys()[0]).toEqual(expect.arrayContaining(['prod', 'east-1']));
    expect(m.exprs.length).toBeGreaterThan(5);
    for (const e of m.exprs) expect(e).toContain(SEL);
    // Bekleme sırasında kurulan (hiç istek atmamış, devre dışı) girdiler hariç: istek atan her anahtar kapsamlı.
    const keys = qc!.getQueryCache().findAll({ queryKey: ['http-metrics'] }).filter(q => q.state.dataUpdateCount > 0).map(q => String(q.queryKey[1]));
    expect(keys.length).toBeGreaterThan(5);
    for (const k of keys) expect(k).toContain(SEL);
    expect(band()).toBeNull();
  });
  it('ortam metrikte yok: bant (unresolved), sorgular süzgeçsiz', async () => {
    m.fam = { state: 'metric', family: OTEL, tried: [], produce: true, consume: true, envScope: unresolved };
    await mount('qa');
    expect(band()?.getAttribute('data-state')).toBe('unresolved');
    expect(m.exprs.every(e => !e.includes('deployment_environment_name'))).toBe(true);
  });
  it('span yedeği (Kafka metriği yok): bant söyler', async () => {
    m.fam = { state: 'spans', tried: [], produce: false, consume: false };
    await mount('prod');
    expect(band()?.getAttribute('data-state')).toBe('unresolved');
  });
});
