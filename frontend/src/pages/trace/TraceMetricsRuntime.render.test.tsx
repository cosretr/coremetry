// @vitest-environment jsdom
//
// v0.10.2516 — Trace › Metrics "Runtime" görünümü (operatör 2026-11-30: JVM
// pod'larında heap, GC ve datasource havuzu CPU / bellekten önce). Kabuk +
// tablo jsdom'da; uçlar sahte. Çivilenen:
//   • varsayılan görünüm: sinyal çözülünce Runtime, hiçbiri çözülmezse Kaynak
//     ve denetim gizli; mset=res URL'den okunur, denetim URL'e yazar;
//   • aile seçimi servis / iş yükü başına ÇÖZÜLENE göre (ad YANILTICI: VM
//     profilli servisin adı "…-jboss", JMX'li servisin adı "…-bff");
//   • hücreler: değer, eksikte "—" (sıfır değil), .NET kendi karşılığı;
//   • DB kolonu hiçbir pod'da havuz çözülmezse yok;
//   • Remote Cluster'ı olmayan pod: JMX keşfi yok, hücre "—";
//   • belge gizliyken runtime isteği yok (sekme kapalıyken panel bağlı değil).
// Fikstür adları uydurmadır.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type {
  ClusterJMXMetricsResponse, ClusterJMXTrendResponse, EntityPathHint, EntityPathsResponse, RuntimeResolvedSignal, RuntimeSignalReport, SpanMetricSeries,
  SpanRow, TraceAnalysis, TracePodMetricsQuery, TracePodMetricsResponse,
} from '@/lib/types';
import type { MetricQueryParams } from '@/lib/api';
import { computeCriticalPath } from '@/lib/criticalPath';
import { __resetEscLayers } from '@/lib/escLayer';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener() {}, removeListener() {},
    addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
});

const m = vi.hoisted(() => ({
  profiles: {} as Record<string, RuntimeResolvedSignal[]>,
  jmx: {} as Record<string, string[]>,
  resolved: {} as Record<string, RuntimeResolvedSignal[]>,
  wl: {} as Record<string, string>,
  unmapped: new Set<string>(),
  /** v0.10.2529 — datasource başına (kullanımdaki, available); null = varsayılan iki havuz. */
  ds: null as null | { name: string; use: number; avail: number }[],
  calls: { prof: [] as string[], mq: [] as string[], jmxMetrics: [] as string[], jmxTrend: [] as string[], paths: [] as number[] },
}));
const stubs = vi.hoisted(() => ({ panel: null as null | Record<string, unknown> }));

const MS = 1e6;
const T0 = 1_700_000_000_000 * MS;
const START_SEC = Math.floor(T0 / 1e9 / 15) * 15 - 15 * 60;
const GiB = 1024 ** 3;
const MiB = 1024 ** 2;

/** Trace çevresinde 15 sn aralıklı sabit değerli noktalar (ns). */
const pts = (v: number) => Array.from({ length: 9 }, (_, i) => ({ time: T0 + (i - 4) * 15e9, value: v }));

vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      tracePodMetrics: (q: TracePodMetricsQuery): Promise<TracePodMetricsResponse> => {
        if (m.unmapped.has(q.clusterValue)) {
          return Promise.resolve({ thanos: true, clusterValue: q.clusterValue, mapped: false, unmappedReason: 'no_remote_cluster', pods: [] });
        }
        return Promise.resolve({
          thanos: true, clusterValue: q.clusterValue, mapped: true, cluster: { id: 'c-0001', name: q.clusterValue },
          start: START_SEC, step: 15, points: 121, instant: 'ok',
          pods: q.pods.map(p => ({
            ns: p.ns, pod: p.pod, state: 'ok' as const, inventory: 'present' as const,
            cpu: Array.from({ length: 121 }, () => 0.2), mem: Array.from({ length: 121 }, () => 512 * MiB),
            cpuLimit: 1, memLimit: 2 * GiB, phase: 'Running', restarts: 0,
          })),
        });
      },
      serviceRuntimeSignals: async (svc: string): Promise<RuntimeSignalReport> => {
        m.calls.prof.push(svc);
        const signals = m.profiles[svc] ?? [];
        return { service: svc, mode: 'shadow', pods: 1, atNs: 1, signals: [], profile: { runtime: signals.length ? 'jvm' : '', signals } };
      },
      metricQuery: async (q: MetricQueryParams): Promise<SpanMetricSeries[]> => {
        m.calls.mq.push(q.name);
        const pods = (JSON.parse(q.filters ?? '[]') as { k: string; v: string[] }[]).find(f => f.k === 'resource.host.name')?.v ?? [];
        const one = (v: number, gen?: string) => pods.map(p => ({ groupKey: gen ? [p, gen] : [p], points: pts(v) }));
        switch (q.name) {
          case 'jvm_memory_bytes_used': return [...one(100 * MiB, 'eden'), ...one(156 * MiB, 'old')];
          case 'jvm_memory_limit_bytes': return one(1 * GiB);
          case 'jvm_gc_pause_seconds_sum': return one(0.02);
          case 'hikaricp_connections_active': return one(4, 'primary');
          case 'hikaricp_connections_max': return one(10, 'primary');
          case 'hikaricp_connections_pending': return one(0, 'primary');
          case 'process_memory_usage_bytes': return one(300 * MiB);
          case 'dotnet_gc_pause_time_seconds_total': return one(0.004);
          default: return [];
        }
      },
      // `resolved` sunucuda runtimesig.ResolveJMX'ten gelir (Go testi: jmx_test.go);
      // burada o çıktının aynası fikstürde.
      clusterJmxMetrics: async (cluster: string, ns: string, deploy: string): Promise<ClusterJMXMetricsResponse> => {
        m.calls.jmxMetrics.push(`${cluster}/${ns}/${deploy}`);
        return { cluster, namespace: ns, deployment: deploy, metrics: m.jmx[deploy] ?? [], resolved: m.resolved[deploy] ?? [] };
      },
      clusterJmxTrend: async (cluster: string, ns: string, deploy: string, metric: string, _byPod: boolean, _f: number, _t: number, pod: string,
        filter?: { k: string; v: string }): Promise<ClusterJMXTrendResponse> => {
        m.calls.jmxTrend.push(`${metric}@${pod}${filter ? `{${filter.k}=${filter.v}}` : ''}`);
        const sec = (v: number) => pts(v).map(p => ({ bucket: p.time / 1e9, value: v }));
        const one = (v: number) => [{ name: '', points: sec(v) }];
        const series = metric === 'jvm_memory_bytes_used' ? one(256 * MiB)
          : metric === 'jvm_memory_limit_bytes' ? one(1 * GiB)
          : metric === 'jvm_gc_collection_seconds_sum' ? one(0.03)
          : m.ds ? m.ds.map(d => ({ name: d.name, points: sec(metric.includes('available') ? d.avail : d.use) }))
          : metric.includes('in_use')
            ? [{ name: 'OrdersDS', points: sec(7) }, { name: 'AuditDS', points: sec(2) }]
            : [{ name: 'OrdersDS', points: sec(3) }, { name: 'AuditDS', points: sec(8) }];
        return { cluster, namespace: ns, deployment: deploy, metric, byPod: false, series };
      },
      // Varlık katmanı: pod → iş yükü (`wl:` ebeveyni); fikstürde yalnız m.wl'dekiler.
      entityPaths: async (hints: EntityPathHint[]): Promise<EntityPathsResponse> => {
        m.calls.paths.push(hints.length);
        return { paths: hints.map(h => ({ reason: 'ok' as const, pod: h.pod, ...(m.wl[h.pod ?? ''] ? { workload: m.wl[h.pod ?? ''] } : {}) })) };
      },
    },
  };
});
vi.mock('./TracePodPanel', () => ({
  TracePodPanel: (p: Record<string, unknown> & { selected: { pod: string } }) => {
    stubs.panel = p;
    return <div data-testid="pod-panel">{p.selected.pod}</div>;
  },
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));

import { TraceMetricsPanel } from './TraceMetricsPanel';
import { spanDepthMap } from './traceMetrics';

const sig = (signal: string, metric: string, extra: Partial<RuntimeResolvedSignal> = {}): RuntimeResolvedSignal => ({
  signal, metric, kind: metric.endsWith('_sum') || metric.endsWith('_total') ? 'counter' : 'gauge',
  agg: metric.endsWith('_sum') || metric.endsWith('_total') ? 'rate' : 'avg', scale: 1, ...extra,
});
// VM Micrometer ailesi — ad bilerek yanıltıcı ("-jboss").
const VM_JVM = [
  sig('heap_used', 'jvm_memory_bytes_used', { filterKey: 'area', filterValue: 'heap', genLabel: 'id' }),
  sig('heap_limit', 'jvm_memory_limit_bytes'),
  sig('gc_time', 'jvm_gc_pause_seconds_sum'),
  sig('db_pool_active', 'hikaricp_connections_active', { genLabel: 'pool', podScoped: true }),
  sig('db_pool_max', 'hikaricp_connections_max', { genLabel: 'pool', podScoped: true }),
  sig('db_pool_pending', 'hikaricp_connections_pending', { genLabel: 'pool', podScoped: true }),
];
const DOTNET = [
  sig('working_set', 'process_memory_usage_bytes'),
  sig('gc_time', 'dotnet_gc_pause_time_seconds_total'),
];

const P_VM = 'ledger-jboss-6d5c7b9f8-ab1cd';   // VM profili
const P_JMX = 'orders-bff-7f8e9d6c5-xy2zw';    // JMX datasource
const P_NET = 'catalog-svc-5b4a3c2d1-qq9rr';   // .NET
const P_FAR = 'edge-proxy-8a7b6c5d4-zz8yy';    // Remote Cluster yok

function span(id: string, parent: string, svc: string, pod: string, cv = 'zone-a', start = 0, dur = 10): SpanRow {
  const s = T0 + start * MS;
  return {
    traceId: 'tr-rt', spanId: id, parentSpanId: parent, name: `op-${id}`, kind: 'SERVER', serviceName: svc,
    hostName: '', startTime: s, endTime: s + dur * MS, durationMs: dur, statusCode: 'ok', statusMessage: '',
    attributes: {}, events: null, scopeName: '',
    resourceAttributes: { 'k8s.pod.name': pod, 'k8s.namespace.name': 'shop', 'k8s.cluster.name': cv },
  };
}
const SPANS: SpanRow[] = [
  span('r', '', 'ledger-jboss', P_VM, 'zone-a', 0, 1000),
  span('a', 'r', 'orders-bff', P_JMX, 'zone-a', 100, 300),
  span('b', 'r', 'catalog-svc', P_NET, 'zone-a', 450, 30),
  span('c', 'r', 'edge-proxy', P_FAR, 'zone-x', 500, 30),
];
function analysisOf(spans: SpanRow[]): TraceAnalysis {
  const depth = spanDepthMap(spans);
  return {
    v: 1, criticalNs: 0, criticalIds: [], services: [], rootSpanId: spans[0].spanId, orphanCount: 0, truncated: false,
    nodes: spans.map((s, i) => ({
      spanId: s.spanId, parentSpanId: s.parentSpanId, depth: depth.get(s.spanId) ?? 0, order: i,
      childCount: 0, subtreeCount: 1, subtreeErrors: 0, subtreeNs: 0, selfNs: MS,
    })),
  };
}
const cpOf = (spans: SpanRow[]) => computeCriticalPath(spans.map(s => ({ spanId: s.spanId, parentId: s.parentSpanId, startTime: s.startTime, duration: s.endTime - s.startTime })));

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const flush = () => act(async () => { await new Promise(r => setTimeout(r, 20)); });
async function settle(n = 14) { for (let i = 0; i < n; i++) await flush(); }

async function mount(search: string, spans: SpanRow[] = SPANS): Promise<HTMLElement> {
  window.localStorage.setItem('cm.trace.metricsMode', 'table'); // bu dosya ayrıntılı tabloyu çivler
  window.history.replaceState({}, '', `/trace${search}`);
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter useTransitions={false}>
          <TraceMetricsPanel traceId="tr-rt" spans={spans} analysis={analysisOf(spans)} criticalPath={cpOf(spans)}
            spanCapped={false} onShowPodSpans={() => {}} onOpenSpan={() => {}} />
        </BrowserRouter>
      </QueryClientProvider>,
    );
  });
  await settle();
  return host!;
}

afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  m.profiles = {}; m.jmx = {}; m.resolved = {}; m.wl = {}; m.unmapped = new Set(); m.ds = null;
  for (const k of Object.keys(m.calls) as (keyof typeof m.calls)[]) m.calls[k].length = 0;
  stubs.panel = null;
  __resetEscLayers();
  window.history.replaceState({}, '', '/');
  Object.defineProperty(document, 'hidden', { value: false, configurable: true });
});

const heads = (el: HTMLElement) => [...el.querySelectorAll('thead th')].map(th => th.textContent?.trim() ?? '');
const cells = (el: HTMLElement, pod: string) =>
  [...el.querySelectorAll<HTMLElement>(`tbody tr[data-key="p:${pod}"] td.tpm-mtd`)].map(td => (td.querySelector('.tpm-mval') ?? td).textContent?.trim() ?? '');
const viewCtl = (el: HTMLElement) => el.querySelector('[aria-label="Tablo görünümü"]');
const params = () => new URLSearchParams(window.location.search);

function fullFixture() {
  m.profiles = { 'ledger-jboss': VM_JVM, 'catalog-svc': DOTNET };
  m.jmx = { 'orders-bff': ['jboss_datasources_pool_in_use_count', 'jboss_datasources_pool_available_count', 'jvm_threads_current'] };
  m.unmapped = new Set(['zone-x']);
}

describe('Trace › Metrics — Runtime görünümü (v0.10.2516)', () => {
  it('çözülen sinyal varsa varsayılan Runtime: Heap · GC · DB kolonları, CPU / Bellek yok', async () => {
    fullFixture();
    const el = await mount('?id=tr-rt&tab=metrics&mpod=-');
    expect(viewCtl(el)).not.toBeNull();
    const h = heads(el);
    expect(h.some(x => x.startsWith('Heap'))).toBe(true);
    expect(h.some(x => x.startsWith('GC'))).toBe(true);
    expect(h.some(x => x.startsWith('DB havuzu'))).toBe(true);
    expect(h.some(x => x.startsWith('CPU'))).toBe(false);
    expect(params().has('mset')).toBe(false);
  });

  it('aile çözülene göre (ad yanıltıcı): VM pod profil, JMX pod Thanos datasource', async () => {
    fullFixture();
    const el = await mount('?id=tr-rt&tab=metrics&mpod=-');
    // VM (Micrometer): heap 256 MiB / 1 GiB = %25, GC %2, Hikari 4/10.
    expect(cells(el, P_VM)).toEqual(['%25', '%2', '4/10']);
    // JMX: heap / GC adları çözücüde yok → "—"; en çok kullanılan datasource 7 / (7+3).
    expect(cells(el, P_JMX)).toEqual(['—', '—', '7/10']);
    // JMX keşfi yalnız profil havuz çözmeyen servislerin iş yüklerinde, bir kez.
    expect(m.calls.jmxMetrics).toEqual(['zone-a/shop/orders-bff', 'zone-a/shop/catalog-svc']);
    expect(m.calls.jmxTrend.every(c => c.endsWith(`@${P_JMX}`))).toBe(true);
    // profil okuması servis başına bir.
    expect([...m.calls.prof].sort()).toEqual(['catalog-svc', 'edge-proxy', 'ledger-jboss', 'orders-bff']);
  });

  it('.NET kendi karşılığı (working set, GC pause payı); karşılığı yoksa "—"; Remote Cluster yoksa "—" ve keşif yok', async () => {
    fullFixture();
    const el = await mount('?id=tr-rt&tab=metrics&mpod=-');
    expect(cells(el, P_NET)).toEqual(['300 MiB', '<%1', '—']);
    expect(cells(el, P_FAR)).toEqual(['—', '—', '—']);
    expect(m.calls.jmxMetrics.some(c => c.includes('edge-proxy'))).toBe(false);
    expect(cells(el, P_FAR).includes('0')).toBe(false);
  });

  it('seçili pod paneli: VM pod Micrometer kaynağı, JMX pod Thanos JMX (en çok 5 datasource çizgisi)', async () => {
    fullFixture();
    await mount(`?id=tr-rt&tab=metrics&mpod=${P_JMX}`);
    const rt = stubs.panel?.runtime as { charts: { id: string; cell: { source?: string }; lines: unknown[] }[]; heapGcResolved: boolean };
    expect(rt.charts.map(c => c.id)).toEqual(['db']);
    expect(rt.charts[0].cell.source).toBe('jmx');
    expect(rt.charts[0].lines.length).toBe(2);
    expect(rt.heapGcResolved).toBe(false);
    act(() => { root?.unmount(); }); host?.remove(); root = null;
    await mount(`?id=tr-rt&tab=metrics&mpod=${P_VM}`);
    const rt2 = stubs.panel?.runtime as typeof rt;
    expect(rt2.charts.map(c => c.id)).toEqual(['heap', 'gc', 'db']);
    expect(rt2.charts.map(c => c.cell.source)).toEqual(['micrometer', 'micrometer', 'micrometer']);
    expect(rt2.heapGcResolved).toBe(true);
  });

  it('denetim URL\'e yazar: Kaynak → mset=res, tablo bugünkü CPU / Bellek kolonları', async () => {
    fullFixture();
    const el = await mount('?id=tr-rt&tab=metrics&mpod=-');
    const btn = [...viewCtl(el)!.querySelectorAll('button')].find(b => b.textContent === 'Kaynak')!;
    act(() => { btn.click(); });
    await settle(3);
    expect(params().get('mset')).toBe('res');
    expect(params().get('tab')).toBe('metrics');
    const h = heads(el);
    expect(h.some(x => x.startsWith('CPU'))).toBe(true);
    expect(h.some(x => x.startsWith('Heap'))).toBe(false);
  });

  it('mset=res URL\'den okunur', async () => {
    fullFixture();
    const el = await mount('?id=tr-rt&tab=metrics&mpod=-&mset=res');
    expect(viewCtl(el)).not.toBeNull();
    expect(heads(el).some(x => x.startsWith('CPU'))).toBe(true);
  });

  it('hiçbir sinyal çözülmezse Kaynak ve denetim gizli', async () => {
    const el = await mount('?id=tr-rt&tab=metrics&mpod=-');
    expect(viewCtl(el)).toBeNull();
    expect(heads(el).some(x => x.startsWith('CPU'))).toBe(true);
    expect(m.calls.mq).toEqual([]);
  });

  it('hiçbir pod\'da havuz çözülmezse DB kolonu yok', async () => {
    m.profiles = { 'ledger-jboss': VM_JVM.filter(s => !s.signal.startsWith('db_')) };
    const el = await mount('?id=tr-rt&tab=metrics&mpod=-');
    const h = heads(el);
    expect(h.some(x => x.startsWith('Heap'))).toBe(true);
    expect(h.some(x => x.startsWith('DB havuzu'))).toBe(false);
    expect(cells(el, P_VM)).toEqual(['%25', '%2']);
  });

  it('belge gizliyken runtime isteği açılmaz', async () => {
    fullFixture();
    Object.defineProperty(document, 'hidden', { value: true, configurable: true });
    await mount('?id=tr-rt&tab=metrics&mpod=-');
    expect(m.calls.prof).toEqual([]);
    expect(m.calls.mq).toEqual([]);
    expect(m.calls.jmxMetrics).toEqual([]);
  });
});

// v0.10.2517 — JBoss pod'ları: heap ve GC de Thanos JMX'ten (keşfedilen adlar
// sunucuda runtimesig'in bilinen RuntimeJVM kaynaklarıyla eşlenir), wildfly_
// datasource yazımı, StatefulSet pod'u iş yükünü varlık katmanından alır.
const P_CORE = 'ledger-core-6d5c7b9f8-cc3dd';  // client_java adları + bilinen limit adı
const P_STS = 'billing-core-0';                 // StatefulSet, bilinmeyen jvm_* adları, wildfly_ havuz
const SPANS2: SpanRow[] = [
  span('r', '', 'ledger-core', P_CORE, 'zone-a', 0, 1000),
  span('a', 'r', 'billing-core', P_STS, 'zone-a', 100, 300),
];
function jbossFixture() {
  m.jmx = {
    'ledger-core': ['jboss_datasources_pool_in_use_count', 'jboss_datasources_pool_available_count',
      'jvm_memory_bytes_used', 'jvm_memory_bytes_max', 'jvm_memory_limit_bytes', 'jvm_gc_collection_seconds_sum', 'jvm_threads_current'],
    'billing-core': ['wildfly_datasources_pool_in_use_count', 'wildfly_datasources_pool_available_count',
      'jvm_heap_custom_used', 'jvm_gc_custom_time_total'],
  };
  m.resolved = {
    'ledger-core': [
      sig('heap_used', 'jvm_memory_bytes_used', { filterKey: 'area', filterValue: 'heap', genLabel: 'id' }),
      sig('heap_limit', 'jvm_memory_limit_bytes', { filterKey: 'jvm.memory.type', filterValue: 'heap', genLabel: 'jvm.memory.pool.name' }),
      sig('gc_time', 'jvm_gc_collection_seconds_sum'),
    ],
    'billing-core': [],
  };
  m.wl = { [P_STS]: 'wl:c-0001/shop/StatefulSet/billing-core' };
}

describe('Trace › Metrics — JBoss / JMX ailesi (v0.10.2517)', () => {
  it('client_java adları: Heap limite oranla, GC payı, DB havuzu — hepsi Thanos JMX', async () => {
    jbossFixture();
    const el = await mount(`?id=tr-rt&tab=metrics&mpod=${P_CORE}`, SPANS2);
    expect(cells(el, P_CORE)).toEqual(['%25', '%3', '7/10']);
    // Etiket süzgeci bilinen kaynağın tanımından.
    expect(m.calls.jmxTrend).toContain(`jvm_memory_bytes_used@${P_CORE}{area=heap}`);
    expect(m.calls.jmxTrend).toContain(`jvm_memory_limit_bytes@${P_CORE}{jvm.memory.type=heap}`);
    expect(m.calls.jmxTrend).toContain(`jvm_gc_collection_seconds_sum@${P_CORE}`);
    const rt = stubs.panel?.runtime as { charts: { id: string; cell: { source?: string } }[]; heapGcResolved: boolean };
    expect(rt.charts.map(c => `${c.id}:${c.cell.source}`)).toEqual(['heap:jmx', 'gc:jmx', 'db:jmx']);
    expect(rt.heapGcResolved).toBe(true);
    expect(m.calls.mq).toEqual([]);
  });

  it('bilinmeyen jvm_* adları "—"; wildfly_ havuzu DB havuzunda; StatefulSet iş yükü varlık katmanından', async () => {
    jbossFixture();
    const el = await mount(`?id=tr-rt&tab=metrics&mpod=${P_STS}`, SPANS2);
    expect(cells(el, P_STS)).toEqual(['—', '—', '7/10']);
    expect(m.calls.jmxMetrics).toContain('zone-a/shop/billing-core');
    expect(m.calls.jmxTrend.some(c => c.startsWith('wildfly_datasources_pool_in_use_count@'))).toBe(true);
    expect(m.calls.jmxTrend.some(c => c.startsWith('jvm_heap_custom'))).toBe(false);
    expect(m.calls.paths).toEqual([2]); // varlık yolu TEK istek (iki JMX adayı)
    const rt = stubs.panel?.runtime as { charts: { id: string }[]; heapGcResolved: boolean };
    expect(rt.charts.map(c => c.id)).toEqual(['db']);
    expect(rt.heapGcResolved).toBe(false);
  });

  it('varlık iş yükü yoksa StatefulSet pod\'unda JMX keşfi yapılmaz (ad eşleme yok)', async () => {
    jbossFixture();
    m.wl = {};
    const el = await mount('?id=tr-rt&tab=metrics&mpod=-', SPANS2);
    expect(m.calls.jmxMetrics).toEqual(['zone-a/shop/ledger-core']);
    expect(cells(el, P_STS)).toEqual(['—', '—', '—']);
  });
});

// v0.10.2529 — operator-reported: JBoss pod'unda birden çok (regular + XA)
// datasource; başlık en meşgul havuzun kullanımı (in_use / (in_use +
// available), servis sağlık kontrolüyle aynı tanım), grafik datasource
// başına çizgi (en çok 5), havuzlar toplanmaz. Seri yoksa dürüst boş durum.
describe('Trace › Metrics — JBoss datasource havuzu (v0.10.2529)', () => {
  it('çok datasource: başlık en yüksek kullanım oranlı havuz, çizgiler oran sırasıyla en çok 5', async () => {
    jbossFixture();
    m.ds = [
      { name: 'BigPoolDS', use: 5, avail: 45 },     // %10 — adet en büyük
      { name: 'PaymentsXADS', use: 3, avail: 1 },   // %75 — en meşgul
      { name: 'AuditDS', use: 0, avail: 10 },
      { name: 'ReportsXADS', use: 1, avail: 3 },    // %25
      { name: 'CacheDS', use: 2, avail: 2 },        // %50
      { name: 'ArchiveXADS', use: 0, avail: 4 },
      { name: 'BatchDS', use: 1, avail: 9 },        // %10
    ];
    const el = await mount(`?id=tr-rt&tab=metrics&mpod=${P_CORE}`, SPANS2);
    expect(cells(el, P_CORE)[2]).toBe('3/4');
    const rt = stubs.panel?.runtime as { charts: { id: string; cell: { kind: string; label?: string }; lines: { label: string }[]; ref: number | null }[] };
    const db = rt.charts.find(c => c.id === 'db')!;
    expect(db.cell.label).toBe('PaymentsXADS');
    expect(db.lines.map(l => l.label)).toEqual(['PaymentsXADS', 'CacheDS', 'ReportsXADS', 'BigPoolDS', 'BatchDS']);
    expect(db.ref).toBeNull(); // çok çizgide tek "max" çizgisi yok
  });

  it('datasource serisi yoksa hücre "—", grafik çizgisiz (boş durum), sıfır uydurulmaz', async () => {
    jbossFixture();
    m.ds = [];
    const el = await mount(`?id=tr-rt&tab=metrics&mpod=${P_CORE}`, SPANS2);
    expect(cells(el, P_CORE)).toEqual(['%25', '%3', '—']);
    const rt = stubs.panel?.runtime as { charts: { id: string; cell: { kind: string }; lines: unknown[] }[] };
    const db = rt.charts.find(c => c.id === 'db')!;
    expect(db.cell.kind).toBe('nodata');
    expect(db.lines).toEqual([]);
  });
});
