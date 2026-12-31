// @vitest-environment jsdom
// RuntimeCharts.heapView — v0.10.2148 (S9) → v0.10.2436 (Service › Metrics,
// operatör onayı 2026-11-21).
//
// NE ÇİVİLİYOR: JVM heap kartı heap sınırının yüzdesi (pod başına, kendi
// sınırına), sınır %100'de kesik; varsayılan pod görünümü medyan + en kötü +
// eşik üstü (≤5) pod; `?rtview=lines` (varsayılan, "Tüm pod'lar") her pod'u çizer (tavan
// yok); geçiş bağlantısı URL'yi yazar ve yabancı parametreleri korur; çizim
// CorePanelMulti ile (Metrics panelleriyle aynı motor); pod etiketi olmayan (test dili EN)
// seri tek çizgi + "pod etiketi yok".
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ pods: 4, limit: true, anonGc: false, panels: [] as Record<string, unknown>[], queries: [] as string[], nonheap: 'flat' as 'flat' | 'moving', nonheapLimit: false }));
const MB = 1024 * 1024;
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      serviceRuntime: async () => ({ language: 'java' }),
      metricQuery: async (q: { name: string; groupBy?: string; filters?: string; agg?: string }) => {
        m.queries.push(`${q.name}|${q.agg}|${q.groupBy ? 'pod' : 'all'}`);
        const heap = (q.filters ?? '').includes('"heap"');
        const two = (v: number) => [{ time: 1e9, value: v }, { time: 2e9, value: v }];
        if (q.name === 'jvm.memory.limit') {
          if (!heap && m.nonheapLimit) return [{ groupKey: [], points: two(507 * MB) }];
          if (!heap || !m.limit) return [];
          // Toplam okumada kova başına 3 export × sınır bildiren 1 havuz.
          return q.groupBy
            ? Array.from({ length: m.pods }, (_, i) => ({ groupKey: [`pod-${i + 1}`, '', '', ''], points: two(3 * 200 * MB) }))
            : [{ groupKey: [], points: two(200 * MB) }];
        }
        if (q.name === 'jvm.memory.used' && heap) {
          // Toplam okuma: 3 export × havuzların toplamı = 3 × (i+1) × 10 MB → %5·(i+1).
          // Son pod 190 MB (%95): eşik (%92) üstü.
          const k = q.agg === 'sum' ? 3 : 1;
          return Array.from({ length: m.pods }, (_, i) => ({
            groupKey: [`pod-${i + 1}`, '', '', ''],
            points: two(k * (i === m.pods - 1 ? 190 : (i + 1) * 10) * MB),
          }));
        }
        if (q.name === 'jvm.memory.used') {
          return [
            { groupKey: ['pod-1', '', '', ''], points: two(100 * MB) },
            { groupKey: ['pod-2', '', '', ''], points: m.nonheap === 'flat' ? two(120 * MB) : [{ time: 1e9, value: 100 * MB }, { time: 2e9, value: 180 * MB }] },
          ];
        }
        if (q.name === 'jvm.gc.duration' && m.anonGc) return [{ groupKey: ['', '', '', ''], points: two(0.005) }];
        return [{ groupKey: ['pod-1', '', '', ''], points: two(5) }];
      },
    },
  };
});
vi.mock('@/lib/queries', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, useServiceDeploys: () => ({ data: [] }) };
});
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: Record<string, unknown>) => {
    m.panels.push(p);
    return <div data-testid="cpm">{p.headValue as ReactNode}{p.subline as ReactNode}{p.footer as ReactNode}</div>;
  },
}));

import { RuntimeCharts } from './RuntimeCharts';
import type { RuntimeAlertConfig } from '@/lib/types';
import { REST_COLOR } from './podLines';

type Item = { name: string; color?: string; dashed?: boolean; series: { points: { value: number | null }[] }[] };
type Panel = { title: string; items: Item[]; viz: string; plain?: boolean; thresholds?: { value: number }[] };
let host: HTMLDivElement | null = null;
let root: Root | null = null;
let qc: QueryClient;
function Loc() { return <output data-testid="loc">{useLocation().search}</output>; }
async function mount(url: string, alerts?: RuntimeAlertConfig): Promise<HTMLElement> {
  m.panels.length = 0; m.queries.length = 0;
  host = document.createElement('div');
  document.body.appendChild(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[url]}>
          <RuntimeCharts service="orders" from={1} to={2} hideHeader alerts={alerts} />
          <Loc />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  for (let i = 0; i < 40 && host.querySelectorAll('[data-testid="cpm"]').length < 2; i++) {
    await act(async () => { await new Promise(r => setTimeout(r, 10)); });
  }
  await act(async () => { await new Promise(r => setTimeout(r, 10)); });
  return host;
}
/** Başlığa göre son çizim. */
const panel = (title: string) => [...m.panels].reverse().find(p => String(p.title).startsWith(title)) as unknown as Panel;
const heapPanel = () => panel('JVM heap');
const menuOf = (p: Panel) => (p as unknown as { menuExtra?: { key: string; label: string; onClick: () => void }[] }).menuExtra?.filter(a => a.key.startsWith('pods-'));
const names = (p: Panel) => p.items.map(i => i.name);

beforeEach(() => { m.pods = 4; m.limit = true; m.nonheap = 'flat'; m.nonheapLimit = false; m.anonGc = false; });
afterEach(() => {
  act(() => { root?.unmount(); });
  qc?.clear();
  host?.remove();
  host = null; root = null;
});

describe('RuntimeCharts JVM heap (sınırın yüzdesi + pod görünümü)', () => {
  it('varsayılan: medyan + en kötü + eşik üstü, % sınır, sınır %100 kesik, eşik çizgisi', async () => {
    m.pods = 8;
    const el = await mount('/service?name=orders&tab=details&rtview=summary');
    const p = heapPanel();
    expect(p.title).toBe('JVM heap, percent of the limit');
    expect(p.viz).toBe('line');
    // pod-8 %95 (en kötü); diğerleri %5..%35 → eşik (%92) üstü başka pod yok.
    expect(names(p)).toEqual(['Median', 'pod-8', 'limit']);
    expect(p.items[0].color).toBe('var(--text)');
    expect(p.items[2]).toMatchObject({ dashed: true, color: 'var(--err)' });
    expect(p.items[2].series[0].points.every(pt => pt.value === 100)).toBe(true);
    expect(p.thresholds?.[0].value).toBe(92);
    expect(m.queries).toContain('jvm.memory.used|sum|pod');
    expect(m.queries).toContain('jvm.memory.limit|sum|pod');
    expect(el.querySelector('[data-testid="rt-card-heap"]')?.textContent).toContain('List 8 pods');
    expect(menuOf(p)?.map(a => a.label)).toEqual(['Back to the simple view', 'Draw all pods']);
  });

  it('v0.10.2443 — eşikler operatörün runtime_alerts ayarından (heap %, GC pause ms)', async () => {
    m.pods = 8;
    await mount('/service?name=orders&tab=details&rtview=summary', {
      gcPauseWarnMs: 1500, gcPauseCritMs: 3000, gcShareWarnPct: 10, gcShareCritPct: 25,
      heapPostGCWarnPct: 85, heapPostGCCritPct: 90, heapRawWarnPct: 30, heapRawCritPct: 97,
    });
    const p = heapPanel();
    expect(p.thresholds?.[0].value).toBe(30);
    // pod-7 %35 artık eşik üstü (varsayılan %92'de değildi).
    expect(names(p)).toEqual(['Median', 'pod-8', 'pod-7', 'limit']);
    expect(panel('GC pause, average').thresholds?.[0].value).toBe(1500);
  });

  it('v0.10.2464 — tüm JVM kartları düz çizgi: viz=line + plain, tek dolgu pod\'ların çoğu bandı, pod çizgisi kesiksiz', async () => {
    m.pods = 12;
    await mount('/service?name=orders&tab=details');
    const cards = m.panels as unknown as Panel[];
    expect(cards.length).toBeGreaterThan(0);
    for (const p of cards) {
      expect(p.viz).toBe('line');
      expect(p.plain).toBe(true);
      const band = p.items.filter(i => (i as { band?: string }).band).map(i => i.name);
      expect(band.every(n => n.startsWith('Most pods'))).toBe(true);
    }
    // Kesikli yalnız sınır çizgisi; 12 pod çizgisinin hiçbiri değil.
    expect(heapPanel().items.filter(i => i.dashed).map(i => i.name)).toEqual(['limit']);
  });

  it('ayar yokken GC pause eşiği varsayılan 2000 ms (veri 5 sn: çizilir)', async () => {
    await mount('/service?name=orders&tab=details');
    expect(panel('GC pause, average').thresholds?.[0].value).toBe(2000);
  });

  it('?rtview=lines "Tüm pod\'lar": 45 pod\'un hepsi çizilir (tavan yok), çizgi modu', async () => {
    m.pods = 45;
    const el = await mount('/service?name=orders&tab=details&rtview=lines');
    const p = heapPanel();
    expect(p.items.length).toBe(45 + 2); // ortanca + sınır
    // Ortanca, en yüksek üç pod, sınır, sonra soluk pod'lar (ince, tek renk).
    expect(names(p).slice(0, 5)).toEqual(['Median', 'pod-44', 'pod-43', 'pod-42', 'limit']);
    expect(new Set(p.items.slice(1, 4).map(i => i.color)).size).toBe(3);
    expect(new Set(p.items.slice(5).map(i => i.color))).toEqual(new Set([REST_COLOR]));
    expect(el.textContent).toContain('42 other pods');
    expect(menuOf(p)?.map(a => a.label)).toEqual(['Back to the simple view', 'Show summary only']);
    expect(el.querySelector('[data-testid="rtp-value"]')?.className).toContain('cell-err'); // %220, eşik üstü
  });

  it('sınır serisi yok: mutlak MB, yüzde denmez, sınır çizgisi yok', async () => {
    m.limit = false;
    const el = await mount('/service?name=orders&tab=details');
    const p = heapPanel();
    expect(p.title).toBe('JVM heap');
    expect(names(p).includes('limit')).toBe(false);
    expect(el.textContent).toContain('190 MiB');
  });

  it('geçiş bağlantısı URL\'yi yazar, yabancı parametreleri korur', async () => {
    const el = await mount('/service?name=orders&tab=details&rtview=summary');
    await act(async () => { menuOf(heapPanel())![0].onClick(); });
    await act(async () => { await new Promise(r => setTimeout(r, 10)); });
    expect(el.querySelector('[data-testid="loc"]')?.textContent).toBe('?name=orders&tab=details');
  });

  it('lejanttan sabitlenen pod URL\'ye yazılır; ikinci tık bırakır', async () => {
    const el = await mount('/service?name=orders&tab=details');
    const key = () => el.querySelector<HTMLElement>('[data-testid="rt-card-heap"] .rtp-legend button')!;
    await act(async () => { key().click(); });
    expect(el.querySelector('[data-testid="loc"]')?.textContent).toContain('rtpod=pod-4');
    expect(key().getAttribute('aria-pressed')).toBe('true');
    expect(el.querySelector('[data-testid="rtp-sub"]')?.textContent).toContain('pod-4');
    await act(async () => { key().click(); });
    expect(el.querySelector('[data-testid="loc"]')?.textContent).not.toContain('rtpod');
  });

  it('pod etiketi olmayan seri: tek çizgi + "pod etiketi yok"', async () => {
    m.anonGc = true;
    const el = await mount('/service?name=orders&tab=details');
    const gc = panel('GC pause, average');
    expect(names(gc)).toEqual(['gc']);
    const card = el.querySelector('[data-testid="rt-card-gc"]')!;
    expect(card.textContent).toContain('no pod label');
    expect(card.querySelector('[data-testid="rt-pod-toggle"]')).toBeNull();
  });
});

// v0.10.2149 (servis sekmeleri S10) — JVM non-heap kartı düzse grafik yerine cümle.
describe('RuntimeCharts JVM non-heap düz → cümle (S10)', () => {
  const flatCard = (el: HTMLElement) => el.querySelector('[data-testid="rt-flat-card"]');

  it('düz: grafik yerine tek cümle (pod sayısı + aralık) ve "Grafiği göster"', async () => {
    const el = await mount('/service?name=orders&tab=details&rtview=summary');
    const card = flatCard(el)!;
    expect(card.querySelector('h3')?.textContent).toBe('Non-heap memory');
    expect(card.querySelector('[data-testid="cpm"]')).toBeNull();
    expect(card.textContent).toContain('Flat: 2 pods, in the range 100 MiB–120 MiB');
    const a = [...card.querySelectorAll('a')].find(x => x.textContent === 'Show chart')!;
    expect(a.getAttribute('href')).toBe('/service?name=orders&tab=details&rtview=summary%2Cnonheap');
    expect(el.querySelectorAll('[data-testid="cpm"]').length).toBe(2); // heap + GC; thread de düz
    expect(card.textContent).toContain('Thread count');
  });

  it('tek pod bile oynuyorsa grafik çizilir, cümle yok (sızıntı gizlenmez)', async () => {
    m.nonheap = 'moving';
    const el = await mount('/service?name=orders&tab=details');
    expect(flatCard(el)?.textContent).not.toContain('Non-heap');
    expect(el.querySelectorAll('[data-testid="cpm"]').length).toBe(3);
  });

  it('sınır okunuyorsa düz olsa da katlanmaz: havuz ortalaması dolmuş Metaspace\'i göstermez', async () => {
    m.nonheapLimit = true; // 250/256 MB Metaspace, ortalamada 120/507 MB
    const el = await mount('/service?name=orders&tab=details');
    expect(flatCard(el)?.textContent).not.toContain('Non-heap');
    // 2 pod'lu kart düz görünümde: 120 / 507 MB uzak → çizilmez, yazılır.
    expect(names(panel('Non-heap memory'))).not.toContain('limit');
    expect(el.querySelector('[data-testid="rt-card-nonheap"] [data-testid="rt-far"]')?.textContent).toBe('Limit 507 MiB, far off');
    expect(flatCard(el)?.textContent).toContain('Thread count'); // sınırsız düz metrik yine cümle
  });

  it('?rtview=summary,nonheap: düz olsa da grafik + "Grafiği gizle"', async () => {
    const el = await mount('/service?name=orders&tab=details&rtview=summary,nonheap');
    expect(flatCard(el)?.textContent).not.toContain('Non-heap');
    expect(el.querySelectorAll('[data-testid="cpm"]').length).toBe(3);
    const hide = [...el.querySelectorAll('a')].find(x => x.textContent === 'Hide chart')!;
    expect(hide.getAttribute('href')).toBe('/service?name=orders&tab=details&rtview=summary');
  });
});
