// Operatör (2027-01-01): "ilgili problem üzerinden tüm traceleri görebilsin
// traces sayfasında". Her Problem türü → doğru süzgeçli /traces ya da bağlantı yok.
import { describe, expect, it } from 'vitest';
import type { Problem, ProblemStandard, PromotedSourceEvent } from '@/lib/types';
import { decodeFilters, decodeRange } from '@/lib/urlState';
import { resolveEnv } from '@/lib/useUrlEnv';
import { problemTraces, problemTracesScope, problemTracesWindow } from './problemTraces';

const MIN = 60e9;
const START = 1_800_000_000_000 * 1e6;
const win = { fromNs: START - 60 * MIN, toNs: START + 30 * MIN };
const P = (o: Partial<Problem>) => ({ ruleId: 'r1', service: 'checkout', metric: '', value: 1, threshold: 0, ...o }) as Problem;
const op = (k: string, name: string) => ({ headlineMsg: { k, a: { svc: 'checkout', op: name } } }) as unknown as ProblemStandard;
const src = (kind: string, pattern: string) => ({ kind, pattern, service: 'checkout' }) as PromotedSourceEvent;

// beklenen: tür + /traces'in okuduğu parametreler (range / env / rootOnly / view ayrıca).
type Want = { kind: string; service?: string; hasError?: string; minMs?: string; sort?: string; filters?: Array<[string, string]>; group?: string[] } | null;
const cases: Array<[string, Problem, Parameters<typeof problemTraces>[2], Want]> = [
  ['kural: hata oranı', P({ ruleId: 'builtin-crit-error-rate', metric: 'error_rate', threshold: 5 }), {}, { kind: 'errors', service: 'checkout', hasError: 'true' }],
  ['kural: HTTP p99', P({ ruleId: 'builtin-warn-http-p99-3s', metric: 'http_p99_ms', threshold: 3000 }), {}, { kind: 'slow', service: 'checkout', minMs: '3000' }],
  ['kural: istek hızı', P({ metric: 'request_rate', threshold: 10 }), {}, { kind: 'window', service: 'checkout' }],
  ['kural: HTTP rotası', P({ metric: 'http_route_p99_ms', threshold: 250.4, description: 'x — checkout /pay: route p99 · /endpoint?service=checkout&path=/pay' }), {},
    { kind: 'slow', service: 'checkout', minMs: '250', filters: [['http.route', '/pay']] }],
  ['kural: VictoriaMetrics metriği (ad sinyal değildir)', P({ metric: 'vm:app_errors_total', threshold: 5 }), {}, { kind: 'window', service: 'checkout' }],
  ['kural: DB ifadesi', P({ kind: 'db', service: 'db:oracle@orders', metric: 'db_stmt_p95_ms', threshold: 800 }), {}, { kind: 'slow', minMs: '800', filters: [['db.system', 'oracle'], ['db.name', 'orders']] }],
  ['kural: log sorgusu (özne yok)', P({ service: '', metric: 'log_count', threshold: 5 }), {}, null],
  ['dedektör: hata oranı', P({ ruleId: 'anomaly:checkout:error_rate', metric: 'error_rate', threshold: 1 }), {}, { kind: 'errors', service: 'checkout', hasError: 'true' }],
  ['dedektör: p99', P({ ruleId: 'anomaly:checkout:p99_ms', metric: 'p99_ms', threshold: 400 }), {}, { kind: 'slow', service: 'checkout', sort: 'duration' }],
  ['yeni motor: p90', P({ ruleId: 'pm:1', metric: 'p90_ms', threshold: 300 }), {}, { kind: 'slow', service: 'checkout', sort: 'duration' }],
  ['dedektör: trafik', P({ ruleId: 'anomaly:checkout:request_rate', metric: 'request_rate', threshold: 4 }), {}, { kind: 'window', service: 'checkout' }],
  ['ML: uç nokta hatası', P({ ruleId: 'anomaly-auto:svc:x', metric: 'ml_group_signals' }), { std: op('h.mlEpErr', 'POST /pay'), plain: { signal: 'errors' } },
    { kind: 'errors', service: 'checkout', hasError: 'true', filters: [['http.route', '/pay'], ['http.method', 'POST']] }],
  ['ML: RPC etiketi span adı değil, süzülmez', P({ ruleId: 'anomaly-auto:svc:x', metric: 'p50_ms', threshold: 90 }), { std: op('h.mlEpRtMed', 'callBagService'), plain: { signal: 'latency' } }, { kind: 'slow', service: 'checkout', sort: 'duration' }],
  ['ML: gecikme, eşik yok → en yavaş önce', P({ ruleId: 'anomaly-auto:group:x', metric: 'ml_group_signals' }), { plain: { signal: 'latency' } }, { kind: 'slow', service: 'checkout', sort: 'duration' }],
  ['ML: consumer lag', P({ ruleId: 'anomaly-auto:group:x', metric: 'ml_group_lag' }), { std: { lag: { topic: 't', observed: 9, baseline: 1 } } as unknown as ProblemStandard, plain: { signal: 'lag' } }, { kind: 'window', service: 'checkout' }],
  ['terfi: operasyon hatası', P({ ruleId: 'anomaly-auto:e1', metric: 'anomaly_ratio' }), { source: src('trace_op', 'Cart.Add') }, { kind: 'errors', service: 'checkout', hasError: 'true', filters: [['name', 'Cart.Add']] }],
  ['terfi: operasyon gecikmesi', P({ ruleId: 'anomaly-auto:e1', metric: 'anomaly_ratio' }), { source: src('trace_op_latency', 'Cart.Add') }, { kind: 'slow', service: 'checkout', filters: [['name', 'Cart.Add']] }],
  ['terfi: log deseni', P({ ruleId: 'anomaly-auto:e1', metric: 'anomaly_ratio' }), { source: src('log_pattern', 'timeout') }, { kind: 'window', service: 'checkout' }],
  ['yeni motor: hata', P({ ruleId: 'pm:error' }), { std: { family: 'error' } as ProblemStandard }, { kind: 'errors', service: 'checkout', hasError: 'true' }],
  ['yaygın yavaşlama', P({ ruleId: 'svc-slowdown:checkout', metric: 'p99_ms', threshold: 120 }), { slowMinMs: 5000 }, { kind: 'slow', service: 'checkout', minMs: '5000' }],
  ['yaygın yavaşlama: trafik çöküşü', P({ ruleId: 'svc-slowdown:checkout', ruleName: 'Yaygın yavaşlama · trafik çöküşü', metric: 'p99_ms', threshold: 120 }), {}, { kind: 'window', service: 'checkout' }],
  ['SLO', P({ ruleId: 'slo:s1:critical', metric: 'burn_rate_60m', threshold: 14 }), {}, { kind: 'window', service: 'checkout' }],
  ['runtime: GC', P({ ruleId: 'runtime:jvm-gc', metric: 'runtime.jvm_gc', threshold: 10 }), {}, { kind: 'window', service: 'checkout' }],
  ['exception: ölümcül altyapı', P({ ruleId: 'exception:fatal-infrastructure', metric: 'exception.fatal_infrastructure', threshold: 1 }), {}, { kind: 'errors', service: 'checkout', hasError: 'true' }],
  ['exception fırtınası (filo)', P({ ruleId: 'exception-storm', service: '', metric: 'exception_storm', threshold: 3 }), {}, { kind: 'errors', hasError: 'true' }],
  ['DB sağlığı', P({ ruleId: 'db-health:oracle@db-host-01/orders', kind: 'db', service: 'db:oracle@db-host-01', metric: 'db_p99_ms', threshold: 5 }), {}, { kind: 'db', group: ['db.system', 'db-host-01', 'orders'] }],
  ['DB yavaş ifade', P({ ruleId: 'db-slow-stmt', kind: 'db', service: 'db:oracle@orders', metric: 'db.statement_p95_ms', threshold: 1000 }), {}, { kind: 'slow', minMs: '1000', filters: [['db.system', 'oracle'], ['db.name', 'orders']] }],
  ['DB kapasitesi', P({ ruleId: 'db-capacity:oracle-sessions', kind: 'db', service: 'db:oracle@scan-01', metric: 'db.capacity' }), {}, null],
  ['dış kaynak', P({ ruleId: 'anomaly:ext:src:m', kind: 'external', service: 'ext:src/a', metric: 'ext.m' }), {}, null],
  ['sunucu diski', P({ ruleId: 'host-disk', metric: 'runtime.host_disk' }), {}, null],
  ['Windows servisi', P({ ruleId: 'host-service', metric: 'host.service' }), {}, null],
  ['IIS havuzu', P({ ruleId: 'iis-pool', metric: 'iis.pool' }), {}, null],
  ['izleyici', P({ ruleId: 'monitor:m1', service: 'Ana sayfa', metric: 'uptime', threshold: 1 }), {}, null],
  ['Coremetry sağlığı', P({ ruleId: 'self-spool-depth', service: '', metric: 'self.spool' }), {}, null],
];

describe('problemTraces', () => {
  it.each(cases)('%s', (_n, p, ctx, want) => {
    const got = problemTraces(p, win, ctx);
    if (!want) { expect(got).toBeNull(); return; }
    expect(got!.kind).toBe(want.kind);
    const u = new URL(got!.href, 'http://x');
    const q = u.searchParams;
    expect(u.pathname).toBe('/traces');
    for (const k of ['service', 'hasError', 'minMs', 'sort'] as const) expect(q.get(k), k).toBe(want[k] ?? null);
    expect(decodeFilters(q.get('filters')).map(f => [f.k, f.v[0]])).toEqual(want.filters ?? []);
    if (want.group) for (const g of want.group) expect(q.get('filterGroup')).toContain(g);
    else expect(q.get('filterGroup')).toBeNull();
    // Her bağlantıda: kök olmayan span'ler dahil, Problem penceresi, bütün ortamlar.
    expect(q.get('rootOnly')).toBe('false');
    expect(decodeRange(q.get('range'), { preset: '30m' })).toEqual({ preset: 'custom', fromMs: win.fromNs / 1e6, toMs: win.toNs / 1e6 });
    expect(resolveEnv(q.get('env'), 'uat')).toBe('');
  });

  it('pencere: açıkta şu ana kadar; bitmişte kapanış + pay, geleceğe taşmaz', () => {
    const now = START + 500 * MIN;
    expect(problemTracesWindow({ status: 'open' }, win, now).toNs).toBe(now);
    expect(problemTracesWindow({ status: 'resolved', resolvedAt: START + 20 * MIN }, win, now)).toEqual(win);
    expect(problemTracesWindow({ status: 'resolved', resolvedAt: START + 20 * MIN }, win, START + 22 * MIN).toNs).toBe(START + 22 * MIN);
  });

  it('kapsam metni: operasyon ve alt sınır', () => {
    expect(problemTracesScope({ op: 'POST /pay', minMs: 3000 }, 'tr')).toMatch(/^POST \/pay · ≥ 3/);
    expect(problemTracesScope({}, 'tr')).toBe('');
  });
});
