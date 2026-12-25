// @vitest-environment jsdom
// /hosts (operatör 2026-12-25): her satır ne olduğunu söyler, pod'ların
// koştuğu node'lar CPU / bellekle listelenir; düşen kaynak listeyi bozmaz.
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const row = (host: string, p: object = {}) => ({ host, services: ['svc'], cpuPct: 5, hasCpu: true, memBytes: 1024, memPct: 10, up: true, lastSeen: 1, ...p });
const m = vi.hoisted(() => ({ kindsFail: false, sourcesFail: false, hostsFail: false, nodeCalls: [] as string[], allNodes: false, nodeActive: 0, nodePeak: 0 }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    hosts: async () => { if (m.hostsFail) throw new Error('502'); return { hosts: [row('web-x'), row('db-0'), row('vm-01'), row('iis-01')], total: 4, truncated: false }; },
    hostProblems: async () => ({ items: [], truncated: false }),
    hostAttention: async () => [{ host: 'iis-01', kind: 'iis', items: [] }],
    hostKinds: async () => {
      if (m.kindsFail) throw new Error('down');
      return { hosts: [
        { host: 'web-x', podMatches: 1, middleware: ['jboss'], pod: { clusterId: 'c-1', cluster: 'cluster-a', namespace: 'shop', name: 'web-x', node: 'worker-1' } },
        { host: 'db-0', podMatches: 2 },
        { host: 'vm-01', osType: 'linux', osText: 'Red Hat Enterprise Linux 8.9 (Ootpa)', middleware: ['jboss'] },
      ], missing: [{ source: 'pods', cluster: 'cluster-b', reason: 'timeout' }] };
    },
    clusterSources: async () => {
      if (m.sourcesFail) throw new Error('down');
      return { clusters: ['cluster-a', 'cluster-b', 'cluster-c'], entries: [{ id: 'c-1', name: 'cluster-a' }, { id: 'c-2', name: 'cluster-b' }, { id: 'c-3', name: 'cluster-c' }] };
    },
    // cluster-b hiç cevap vermez, cluster-c hata verir.
    clusterNodes: (name: string) => {
      m.nodeCalls.push(name);
      if (m.allNodes) {
        m.nodePeak = Math.max(m.nodePeak, ++m.nodeActive);
        return new Promise(res => setTimeout(() => {
          m.nodeActive--;
          res({ cluster: name, count: 1, nodes: name === 'cluster-c'
            ? [{ cluster: name, node: '10.0.0.1:9100', cpuCores: 1, memBytes: 1 }]
            : name === 'cluster-a' ? [{ cluster: name, node: 'vm-01', cpuCores: 2, cpuPct: 91, memBytes: 8e9, ready: 'false' }] : [] });
        }, 5));
      }
      if (name === 'cluster-b') return new Promise(() => {});
      if (name === 'cluster-c') return Promise.reject(new Error('timeout'));
      return Promise.resolve({ cluster: name, count: 1, nodes: [{ cluster: name, node: 'worker-1', cpuCores: 2, cpuPct: 41, memBytes: 8 * 1024 ** 3, memPct: 50, memCapacityBytes: 16 * 1024 ** 3, ready: 'false', osImage: 'Red Hat Enterprise Linux CoreOS 415.92' }] });
    } } };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));

import HostsPage from './Hosts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let el: HTMLDivElement | null = null;
let root: Root | null = null;
beforeEach(() => { m.kindsFail = m.sourcesFail = m.hostsFail = m.allNodes = false; m.nodeCalls = []; m.nodeActive = m.nodePeak = 0; localStorage.clear(); });
afterEach(() => { act(() => root?.unmount()); el?.remove(); });

async function mount(url = '/hosts?range=1h') {
  el = document.createElement('div');
  document.body.appendChild(el);
  root = createRoot(el);
  await act(async () => {
    root!.render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter initialEntries={[url]}><HostsPage /></MemoryRouter></QueryClientProvider>);
  });
  for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}
const tr = (h: string) => [...el!.querySelectorAll('tbody tr')].find(x => x.querySelector('td')?.textContent === h);
const cells = (h: string) => [...tr(h)!.querySelectorAll('td')];
const gap = (col: string) => el!.querySelector(`[data-testid="hosts-gap-${col}"]`)?.getAttribute('aria-label') ?? '';
const hosts = () => [...el!.querySelectorAll('tbody tr')].map(x => x.querySelector('td')?.textContent).sort();

describe('/hosts türler ve pod sunucuları', () => {
  it('her satır ne olduğunu yazar; ikisi birden olan ikisini de', async () => {
    await mount();
    expect(cells('web-x')[1].textContent).toBe('Pod · JBoss');
    expect(cells('vm-01')[1].textContent).toBe('RHEL · JBoss');
    expect(cells('vm-01')[1].title).toBe('Red Hat Enterprise Linux 8.9 (Ootpa)');
    expect(cells('iis-01')[1].textContent).toBe('Windows · IIS');
    expect(cells('worker-1')[1].textContent).toBe('Node · RHCOS');
  });

  it('node satırı CPU ve bellekle gelir, node sayfasını açar; pod koştuğu sunucuya bağlanır', async () => {
    await mount();
    const n = cells('worker-1');
    expect(n[0].querySelector('a')?.getAttribute('href')).toBe('/entity?id=node%3Ac-1%2Fworker-1&range=1h');
    expect(n[3].textContent).toBe('cluster-a');
    expect(n[5].textContent).toBe('41%');
    expect(n[6].textContent).toBe('50% / 16 GiB');
    expect(n[7].textContent).toBe('not ready');
    const p = cells('web-x');
    expect(p[3].textContent).toBe('worker-1 · cluster-a');
    // Uzun node adı cluster'ı kırpar: tam metin ipucunda.
    expect(p[3].title).toBe('worker-1 · cluster-a');
    expect(p[3].querySelector('a')?.getAttribute('href')).toBe('/entity?id=node%3Ac-1%2Fworker-1&range=1h');
    // Yeri kesin pod kendi sayfasını açar; yeri belirsiz pod ve sunucu host sayfasında kalır.
    const podUrl = new URL(p[0].querySelector('a')!.getAttribute('href')!, 'http://x');
    expect(podUrl.pathname).toBe('/pod');
    expect(Object.fromEntries(podUrl.searchParams)).toMatchObject({ cluster: 'cluster-a', namespace: 'shop', pod: 'web-x', service: 'svc', range: '1h' });
    expect(cells('db-0')[0].querySelector('a')?.getAttribute('href')).toBe('/entity?id=host%3Adb-0&range=1h');
    expect(cells('vm-01')[0].querySelector('a')?.getAttribute('href')).toBe('/entity?id=host%3Avm-01&range=1h');
    expect(cells('db-0')[1].textContent).toBe('Pod');
    expect(cells('db-0')[3].textContent).toBe('—');
    expect(cells('db-0')[3].title).toContain('2 pods');
  });

  it('8 kolon açık, 5 kolon "Kolonlar" menüsünde; bekleyen ve düşen cluster listeyi bekletmez, adı başlıkta', async () => {
    await mount();
    const heads = [...el!.querySelectorAll('thead th')];
    const shown = ['Host', 'Type', 'Attention', 'Where', 'Services', 'CPU', 'Memory', 'Status'];
    expect(heads.slice(0, 8).map((h, i) => (h.textContent?.includes(shown[i]) ? shown[i] : h.textContent))).toEqual(shown);
    for (const l of ['Namespace', 'Memory used', 'Zone', 'Network', 'Total memory']) {
      expect(heads.some(h => h.textContent?.includes(l)), l).toBe(false);
    }
    expect(hosts()).toEqual(['db-0', 'iis-01', 'vm-01', 'web-x', 'worker-1']);
    // Node okuması sayfada bir kez yeniden denenir (800 ms); sonra adı yazılır.
    await vi.waitFor(async () => {
      await act(async () => { await new Promise(r => setTimeout(r, 50)); });
      for (const col of ['server', 'kind']) {
        expect(gap(col)).toContain('cluster-c');
        expect(gap(col)).toContain('cluster-b');
      }
    }, { timeout: 4000 });
  });

  it('tür ve cluster uçları düşünce liste tam kalır', async () => {
    m.kindsFail = m.sourcesFail = true;
    await mount();
    expect(hosts()).toEqual(['db-0', 'iis-01', 'vm-01', 'web-x']);
    expect(cells('web-x')[1].textContent).toBe('—');
    expect(cells('iis-01')[1].textContent).toBe('Windows · IIS');
    expect(cells('web-x')[5].textContent).toBe('5% · from the app');
    // "—" ile "okunamadı" karışmasın: iki başlık da söyler.
    for (const col of ['server', 'kind']) {
      expect(gap(col)).toContain('types and pod servers');
      expect(gap(col)).toContain('cluster list');
    }
  });

  it('yalnız tür ucu düşünce de başlık söyler', async () => {
    m.kindsFail = m.allNodes = true;
    await mount();
    expect(gap('kind')).toContain('types and pod servers');
    expect(gap('server')).toContain('types and pod servers');
  });

  it('bütün cluster cevap verince host node ile birleşir ve NotReady görünür; en çok 2 okuma aynı anda', async () => {
    m.allNodes = true;
    await mount();
    await vi.waitFor(async () => {
      await act(async () => { await new Promise(r => setTimeout(r, 10)); });
      expect(tr('10.0.0.1:9100')).toBeDefined();
    });
    expect(m.nodeCalls.sort()).toEqual(['cluster-a', 'cluster-b', 'cluster-c']);
    expect(m.nodePeak).toBe(2);
    expect(hosts().filter(h => h === 'vm-01')).toHaveLength(1);
    expect(cells('vm-01')[1].textContent).toBe('Node · RHEL · JBoss');
    expect(cells('vm-01')[7].textContent).toBe('not ready');
    // Hedefi olmayan satır tıklanır görünmez; Ready serisi yoksa durum bilinmiyor.
    expect(tr('10.0.0.1:9100')!.hasAttribute('data-row-action')).toBe(false);
    expect(tr('vm-01')!.hasAttribute('data-row-action')).toBe(true);
    expect(cells('10.0.0.1:9100')[7].textContent).toBe('—');
  });

  it('liste okunamazsa node satırları hatayı örtmez', async () => {
    m.hostsFail = true;
    await mount();
    expect(tr('worker-1')).toBeUndefined();
    expect(m.nodeCalls).toEqual([]);
  });

  it('geçmiş aralıkta node okunmaz (değerler anlık)', async () => {
    const to = Date.now() - 86400_000;
    await mount(`/hosts?range=custom:${to - 3600_000}-${to}`);
    expect(m.nodeCalls).toEqual([]);
    expect(tr('worker-1')).toBeUndefined();
  });
});
