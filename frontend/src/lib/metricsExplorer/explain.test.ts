import { beforeAll, describe, expect, it } from 'vitest';
import { loadCatalog } from '@/lib/i18n';
import { explainQuery } from './explain';
import { blankMxQuery, MX_AGGS, MX_FNS, type MxQuery } from './model';
import { parseBuilderForm } from './parse';

beforeAll(() => loadCatalog('tr'));
const q = (p: Partial<MxQuery>): MxQuery => ({ ...blankMxQuery('A'), metric: 'http_requests_total', ...p });

describe('explainQuery', () => {
  it('sayaç hızı: seçim, hız, birleştirme', () => {
    expect(explainQuery(q({ fn: 'rate', agg: 'sum', by: ['http_route'], filters: [{ k: 'service_name', op: '=', v: 'orders-api' }] }), 60, 'tr')).toEqual([
      'http_requests_total içinden service_name="orders-api" olan serileri alır.',
      'Her noktada son 5 dk içindeki saniyelik ortalama artışı hesaplar.',
      'http_route değeri aynı olan serilerin toplamını alır: her değer ayrı çizgi.',
    ]);
  });
  it('MetricsQL metninden yüzdelik; kova son eki ve le yazılmaz', () => {
    const r = parseBuilderForm('histogram_quantile(0.95, sum by (le, zone) (rate(latency_seconds_bucket[5m])))');
    expect(r.ok && explainQuery(r.query, 600, 'tr')).toEqual([
      'latency_seconds içindeki bütün serileri alır.',
      'Son 10 dk içindeki ölçümleri süre kovalarında sayar.',
      'Her zone için ölçümlerin %95 kadarının altında kaldığı değeri hesaplar.',
    ]);
  });
  it('her fonksiyon ve toplama iki dilde anlatılır; boş satır anlatılmaz', () => {
    for (const lang of ['tr', 'en'] as const) for (const fn of MX_FNS) for (const agg of MX_AGGS) {
      const s = explainQuery(q({ fn, agg, by: ['zone'] }), 60, lang);
      expect(s.length).toBeGreaterThan(1);
      expect(s.join(' ')).not.toMatch(/mxExplain|\{\w+\}|undefined/);
    }
    expect(explainQuery(blankMxQuery('A'), 60, 'tr')).toEqual([]);
  });
});
