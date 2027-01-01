// @vitest-environment jsdom
// Lag başlığındaki rozet, sınırı geçen ölçüyü ve sınırı yazar (eskiden yalnız
// lead aşınca da "eşik aşıldı" deyip lag'i suçluyordu). Karo "/sn" başlığının
// yanına ham birim kodu basmaz.
import '@/test/pageJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';

const m = vi.hoisted(() => ({ lang: 'tr' as 'tr' | 'en', lag: 48.8, lead: 21.6 }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));
vi.mock('@/lib/queries/httpMetrics', () => ({
  useHttpPromql: (items: { id: string }[]) => ({
    data: Object.fromEntries(items.map(i => [i.id, [{
      groupKey: ['service_name="svc-a"', 'client_id="c1"'],
      points: [{ time: 60e9, value: i.id.startsWith('max_lag') ? m.lag : i.id.startsWith('min_lead') ? m.lead : 61.2 }],
    }]])),
    pending: () => false, error: () => undefined,
  }),
}));
vi.mock('@/pages/service/httpMetricsViz', async (orig) => ({
  ...(await orig<typeof import('@/pages/service/httpMetricsViz')>()), HttpChartPanel: () => null,
}));
vi.mock('./PartitionLagTable', () => ({ PartitionLagTable: () => null }));
import { KafkaTopicMetrics } from './KafkaTopicMetrics';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement; let root: Root;
function mount(compact = false) {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root.render(
    <MemoryRouter><KafkaTopicMetrics system="kafka" cluster="c" topic="orders" range={{ preset: '1h' }} win={{ from: 0, to: 3600e9 }} compact={compact} /></MemoryRouter>); });
}
const badges = () => Array.from(host.querySelectorAll('h3 .badge')).map(b => `${b.textContent} ${b.className}`);
afterEach(() => { act(() => root.unmount()); host.remove(); m.lang = 'tr'; m.lag = 48.8; m.lead = 21.6; });

describe('Lag rozeti', () => {
  it.each([false, true])('yalnız lead aştı (çekmece: %s): rozet lead der', compact => {
    mount(compact);
    expect(badges()).toEqual([expect.stringMatching(/^Lead 21[.,]6, sınır 100 badge b-err$/)]);
  });
  it('ikisi de aştı: iki rozet, rengi ve sınırı kendi kademesinden', () => {
    m.lag = 2000; m.lead = 500; m.lang = 'en';
    mount();
    expect(badges()).toEqual([expect.stringMatching(/^Lag .*, limit 1,000 badge b-warn$/), 'Lead 500, limit 1,000 badge b-warn']);
  });
  it('aşım yoksa rozet yok', () => {
    m.lead = 5000;
    mount();
    expect(badges()).toEqual([]);
  });
  it('karolarda ham birim kodu yok', () => {
    mount();
    expect(host.textContent).toMatch(/61[.,]2/);
    expect(host.textContent).not.toContain('reqps');
  });
});
