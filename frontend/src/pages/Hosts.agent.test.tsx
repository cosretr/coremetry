// @vitest-environment jsdom
// /hosts "Ajan sürümü" sütunu (operatör 2026-12-30): yalnız ajanı olan sunucu
// varken, en sonda; öteki sütunların yeri değişmez.
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { HostKind } from '@/lib/types';

const m = vi.hoisted(() => ({ kinds: [] as unknown[] }));
const row = (host: string) => ({ host, services: [], cpuPct: 5, hasCpu: true, memBytes: 1024, memPct: 0, up: true, lastSeen: Date.now() * 1e6 });
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    hosts: async () => ({ hosts: [row('win-01'), row('win-02'), row('vm-01')], total: 3, truncated: false }),
    hostAttention: async () => [],
    hostKinds: async () => ({ hosts: m.kinds, missing: [] }),
    hostProblems: async () => ({ items: [], truncated: false }),
    clusterSources: async () => ({ clusters: [], entries: [] }) } };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));

import HostsPage from './Hosts';
import { AGENT_COL, hostCols, hostColumnModel, versionSort } from './host/hostColumns';
import { buildTypedFitInputs, columnLayoutSig, fitTypedColumnWidths } from '@/lib/dataTable';
import { FALLBACK_METRICS } from '@/lib/columnType';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let el: HTMLDivElement | null = null;
let root: Root | null = null;
beforeEach(() => { localStorage.clear(); });
afterEach(() => { act(() => root?.unmount()); el?.remove(); });

async function mount(kinds: HostKind[], url = '/hosts?range=1h') {
  m.kinds = kinds;
  window.history.replaceState(null, '', url);
  el = document.body.appendChild(document.createElement('div'));
  root = createRoot(el);
  await act(async () => { root!.render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><BrowserRouter><HostsPage /></BrowserRouter></QueryClientProvider>); });
  for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}
// Menüde gizli sütunların hücresi de çizilir, CSS gizler.
const CELLS = 13;
const heads = () => [...el!.querySelectorAll('thead th')].map(x => x.textContent ?? '');
const rows = () => [...el!.querySelectorAll('tbody tr')].map(x => [...x.querySelectorAll('td')].map(c => c.textContent));

describe('/hosts ajan sürümü', () => {
  it('ajanı olan sunucu yoksa sütun yok', async () => {
    await mount([{ host: 'vm-01', osType: 'linux' }]);
    expect(heads().some(h => h.includes('Agent version'))).toBe(false);
    expect(rows()[0]).toHaveLength(CELLS);
  });

  it('sürüm en son sütunda; kaydı olmayan sunucuda "—"; 1.0.9, 1.0.26 öncesinde sıralanır', async () => {
    await mount([{ host: 'win-01', osType: 'windows', agentVersion: '1.0.26' }, { host: 'win-02', osType: 'windows', agentVersion: '1.0.9' }],
      `/hosts?range=1h&s_hosts=${AGENT_COL}.asc`);
    expect(heads().at(-1)).toContain('Agent version');
    expect(rows().map(r => [r[0], r.at(-1)])).toEqual([['win-02', '1.0.9'], ['win-01', '1.0.26'], ['vm-01', '—']]);
    expect(rows()[0]).toHaveLength(CELLS + 1);
  });

  it('dar ekranda ilk gizlenen: en düşük öncelik ve en sağda; sütunun belirmesi genişlik imzasını değiştirmez', () => {
    const cols = hostCols('en', new Map());
    const drawn = cols.filter(c => !c.headerHidden);
    expect(drawn.at(-1)?.id).toBe(AGENT_COL);
    expect(drawn.at(-1)?.priority).toBe(Math.max(...drawn.map(c => c.priority ?? 2)));
    expect(columnLayoutSig(cols)).toBe(columnLayoutSig(hostCols('tr', new Map())));
    expect(hostColumnModel(false).hidden).toEqual([AGENT_COL]);
    expect(hostColumnModel(true).hidden).toEqual([]);
    expect(versionSort('')).toBeNull();
  });

  for (const lang of ['tr', 'en'] as const) it(`${lang}: ajan sütunu hiçbir genişlikte başka sütunu düşürmez`, () => {
    const hiddenAt = (px: number, agent: boolean) => {
      const cols = hostCols(lang, new Map()).filter(c => !c.headerHidden && !c.defaultHidden && (agent || c.id !== AGENT_COL));
      return fitTypedColumnWidths(buildTypedFitInputs(cols, {}, new Set(), FALLBACK_METRICS, 120), 0, px, 76)!.hidden.filter(id => id !== AGENT_COL);
    };
    for (let px = 700; px <= 1500; px++) expect([px, hiddenAt(px, true)]).toEqual([px, hiddenAt(px, false)]);
    expect(hiddenAt(1086, true)).toEqual([]); // 1366 px ekran, açık kenar menüsü
  });

  it('dar kapta düğme "+1" yazar, adı tam okunur; "Servisler" başlıkta kalır', async () => {
    const w = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1086);
    try {
      await mount([{ host: 'win-01', osType: 'windows', agentVersion: '1.0.26' }]);
      const btn = el!.querySelector('th.dt-menu-host--short .dt-hidden-cols');
      expect(btn?.textContent).toBe('+1');
      expect(btn?.getAttribute('aria-label')).toMatch(/1/);
      expect(heads().some(h => h.includes('Services'))).toBe(true);
      expect(heads().some(h => h.includes('Agent version'))).toBe(false);
    } finally { w.mockRestore(); }
  });
});
