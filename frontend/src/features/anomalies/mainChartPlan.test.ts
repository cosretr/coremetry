// Problem detayının tek ana grafiği: hangi ölçü, seriden hangi gerçekler.
import { describe, expect, it } from 'vitest';
import { APP_OOM_RULE, chartFacts, deployRegion, mainChartPlans, memoryByPlace, okFailed, pctAt, trafficJump, withDeploy } from './mainChartPlan';
import type { RedScope } from './problemRedScope';
import type { PlainFamily } from '@/lib/problemPlain';

const MIN = 60e9, T0 = 1_700_000_000e9;
const red: RedScope = { service: 'payment-api', ep: null, main: null };
const p = (ruleId: string, service: string, metric = 'error_rate', id = `${ruleId}:x`) => ({ id, ruleId, service, metric, threshold: 5, kind: undefined });
const line = (vals: number[], from = T0) => [{ groupKey: [], points: vals.map((value, i) => ({ time: from + i * MIN, value })) }];

describe('mainChartPlans', () => {
  const cases: [string, ReturnType<typeof p>, PlainFamily, RedScope | null, string[]][] = [
    ['motor, servis hatası', p('pm:service', 'payment-api'), 'errors', red, ['red:errors']],
    ['motor, yavaşlama', p('pm:service', 'payment-api', 'p90_ms'), 'slow', red, ['red:latency']],
    ['motor, kuyruk', p('pm:queue', 'billing-consumer', 'pm.kafka_lag'), 'lag', red, ['kafka']],
    ['kullanıcı kuralı, hata oranı: istekler önce, kuralın serisi yedek', p('rule-1', 'payment-api'), 'errors', red, ['red:errors', 'rule']],
    ['kullanıcı kuralı, p99', p('rule-1', 'payment-api', 'p99_ms'), 'slow', red, ['rule', 'red:latency']],
    ['ML hata oranı', p('anomaly-auto:svc:payment-api', 'payment-api'), 'errors', red, ['red:errors', 'ml']],
    ['ML kuyruk', p('anomaly-auto:svc:billing-consumer', 'billing-consumer', 'ml_group_lag'), 'lag', red, ['ml', 'kafka']],
    ['kafka kuralı, gönderim hatası', p('rule-2', 'orders-api', 'kafka_producer_error_rate'), 'errors', red, ['kafka']],
    ['veritabanı sağlığı', p('db-health:oracle@db-1/orders', 'db:oracle@orders'), 'errors', null, ['db']],
    ['sunucu diski', p('host-disk', 'win-01', 'host_disk_used_pct', 'host-disk:win-01:C:'), 'disk', red, ['disk']],
    ['dış servis', p('pm:ext', 'ext:api.partner.example'), 'errors', null, ['extHost']],
    ['dış metrik serisi', p('anomaly:ext:grafana:q1', 'ext:grafana/node-1', 'ext'), 'other', null, ['extSeries']],
    ['dış kaynak erişilemiyor: ölçü yok', p('anomaly:ext-down:grafana', 'ext:grafana', 'ext'), 'other', null, []],
    ['serbest VM metriği: tahmin yok', p('rule-3', 'orders-api', 'vm:jvm_heap'), 'other', red, []],
    ['olmayan tablo: istekler ve hatalar', p('exception:db-object-missing', 'orders-api', 'exception.db_object_missing'), 'exception', red, ['red:errors']],
    ['izleyici', p('monitor:42', 'Login akışı', ''), 'other', null, []],
  ];
  it.each(cases)('%s', (_n, prob, family, scope, want) => {
    expect(mainChartPlans(prob, { family }, scope).map(x => (x.kind === 'red' ? `red:${x.signal}` : x.kind))).toEqual(want);
  });
  it('disk sürücüsü iki noktayla tam gelir', () => {
    expect(mainChartPlans(p('host-disk', 'win-01', '', 'host-disk:win-01:C:'), { family: 'disk' }, null)).toEqual([{ kind: 'disk', host: 'win-01', drive: 'C:' }]);
  });
});

describe('okFailed', () => {
  it('istek hızı × hata yüzdesi; oranı ölçülmemiş dilim çizilmez', () => {
    const r = okFailed(line([100, 100, 100]), [{ groupKey: [], points: [{ time: T0, value: 1 }, { time: T0 + MIN, value: 25 }] }])!;
    expect(r.ok[0].points.map(x => x.value)).toEqual([99, 75]);
    expect(r.failed[0].points.map(x => x.value)).toEqual([1, 25]);
  });
  it('isteksiz dilim sıfır çizilir, oranı yazılmaz', () => {
    const r = okFailed(line([100, 0]), line([2]))!;
    expect(r.ok[0].points.map(x => x.value)).toEqual([98, 0]);
    expect(r.pct).toHaveLength(1);
  });
  it('kaynak ayrımı vermiyorsa null (uydurma yok)', () => {
    expect(okFailed(line([100]), [])).toBeNull();
    expect(okFailed([], line([1]))).toBeNull();
  });
});

describe('chartFacts ve trafficJump', () => {
  const start = T0 + 40 * MIN, end = T0 + 60 * MIN;
  const rps = [...Array(40).fill(100), ...Array(21).fill(400)], err = [...Array(40).fill(0.3), 15.4, ...Array(20).fill(5)];
  it('doruk, öncesi, hatalı istek ve trafik sıçraması', () => {
    const f = chartFacts(okFailed(line(rps), line(err))!, start, end);
    expect(f.peakPct).toBe(15.4);
    expect(f.beforePct).toBe(0.3);
    expect(f.failedPerSec).toBeCloseTo(61.6);
    expect(f.jump).toBe(4);
  });
  it.each([
    ['iki kattan az', [...Array(40).fill(100), ...Array(21).fill(180)], undefined],
    ['tek dilimlik sıçrama üçlü ortalamada söner', [...Array(45).fill(100), 350, ...Array(15).fill(100)], undefined],
    ['öncesi 10 dilimden az', [...Array(8).fill(NaN), ...Array(53).fill(1)], undefined],
  ])('sıçrama yok: %s', (_n, vals, want) => {
    expect(trafficJump(line(vals as number[])[0].points, _n.startsWith('öncesi') ? T0 + 15 * MIN : start, end)).toBe(want);
  });
});

it('pctAt: en yakın dilim; bir dilimden uzaksa yok', () => {
  const pct = line([1, 2, 3])[0].points;
  expect(pctAt(pct, (T0 + MIN) / 1e9 + 5)).toBe(2);
  expect(pctAt(pct, (T0 + 10 * MIN) / 1e9)).toBeUndefined();
});

it('kurulum: iki saatten yeniyse aralığa girer, çizgisi aralık içinde', () => {
  const win = { fromNs: T0 - 30 * MIN, toNs: T0 + 30 * MIN };
  expect(withDeploy(win, T0 - 60 * MIN, T0).fromNs).toBe(T0 - 65 * MIN);
  expect(withDeploy(win, T0 - 600 * MIN, T0)).toBe(win);
  expect(withDeploy(win, T0 + MIN, T0)).toBe(win);
  expect(deployRegion({ version: '4.19.0', timeUnixNs: T0 }, win, '4.19.0')).toMatchObject({ fromSec: T0 / 1e9, label: '4.19.0' });
  expect(deployRegion({ timeUnixNs: T0 - 60 * MIN }, win, 'x')).toBeNull();
});

describe('uygulamanın bellek hatası', () => {
  const prob = p(APP_OOM_RULE, 'orders', 'exception.out_of_memory');
  const std = (names?: string) => ({ headlineMsg: { k: 'h.appOomPods', a: names ? { names } : {} } }) as never;
  it('grafik hatanın görüldüğü pod\'ların belleği; yer bilinmiyorsa grafik yok', () => {
    expect(mainChartPlans(prob, { family: 'exception' }, red, std('p1, p2, p3 +4'))).toEqual([{ kind: 'memory', service: 'orders', places: ['p1', 'p2', 'p3'] }]);
    expect(mainChartPlans(prob, { family: 'exception' }, red, std())).toEqual([]);
  });
  it('nesil parçaları pod başına toplanır, pod\'lar karışmaz', () => {
    const s = (pod: string, gen: string, value: number) => ({ groupKey: [pod, gen], points: [{ time: T0, value }] });
    expect(memoryByPlace([s('p1', 'eden', 1), s('p1', 'old', 2), s('p2', 'old', 5)] as never, 10)).toEqual([
      { groupKey: ['p1'], points: [{ time: T0, value: 30 }] }, { groupKey: ['p2'], points: [{ time: T0, value: 50 }] }]);
  });
});
