// @vitest-environment jsdom
// DependenciesTable.sharedTopic — 2026-12-19 (Messaging tur 3, M2). Kafka okumaları yalnız topic adına göre:
// aynı ad birden çok satırda geçiyorsa o satırların Kafka hücreleri (Partitions, Producers, Consumers,
// Produce/s, Consume/s, Lag) sessiz bir "Σ" işareti + "bu satırın değil, ortak değer" ipucu alır. Tekil ad
// bugünkü gibi. Ek kolon yok. Metin EN ve TR katalogda.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { TimeRange } from '@/lib/types';
import { t, type Lang } from '@/lib/i18n';
import { DependenciesTable, sharedTip, type DepRow } from './DependenciesTable';
import { sharedKafkaTopicKeys } from '@/pages/messaging/kafkaOverview';

const lang = vi.hoisted(() => ({ v: 'en' as 'en' | 'tr' }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => lang.v }));
vi.mock('@/lib/queries/dependencies', () => ({
  useDepTrends: () => ({ isPending: false, data: { list: [], capped: false } }),
  useDepDetail: () => ({ isPending: false, data: null }),
}));
vi.mock('@/features/dependencies/DetailDrawer', () => ({ DetailDrawer: () => null }));
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const RANGE: TimeRange = { preset: '1h' };
const K = { partitions: 12, producers: ['orders-api'], consumers: ['content-api'], produce: 412, consume: 388 };
const row = (cluster: string, destination: string, shared?: boolean): DepRow => ({
  system: 'kafka', cluster, destination, spanCount: 100, errorCount: 0, errorRate: 0, avgDurationMs: 5, p99DurationMs: 20,
  callers: [], lag: 2400, kafka: K, ...(shared ? { kafkaShared: true } : {}),
});
const KAFKA_COLS = ['Partitions', 'Producers', 'Consumers', 'Produce/s', 'Consume/s', 'Lag'];

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function mount(rows: DepRow[]): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><DependenciesTable rows={rows} kind="queue" range={RANGE} /></MemoryRouter>); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null;
  try { localStorage.clear(); } catch { /* jsdom */ }
});
// Başlık sırasıyla gövde hücresi. P95 gizli hücresi Kafka kolonlarından sonra (indeks kaydırmaz); 2026-12-19
// (tur 4, M5) gizli Problems hücresi ad kolonundan hemen sonra, Kafka kolonlarından ÖNCE → +1.
function cellsOf(el: HTMLElement, tr: Element): Record<string, HTMLElement> {
  const hs = [...el.querySelectorAll('thead th')].map(th => (th.textContent ?? '').replace(/[↕▼▲⋯]/g, ''));
  const tds = [...tr.querySelectorAll('td')] as HTMLElement[];
  const out: Record<string, HTMLElement> = {};
  for (const c of KAFKA_COLS) out[c] = tds[hs.indexOf(c) + 1];
  return out;
}

describe('sharedKafkaTopicKeys (tüm satırlar)', () => {
  it('tekil adlar boş; aynı ad iki cluster\'da → anahtar; nokta / alt çizgi yazımı aynı anahtar; Kafka dışı sayılmaz', () => {
    expect(sharedKafkaTopicKeys([row('east-1', 'orders.created'), row('east-1', 'content.updated')]).size).toBe(0);
    expect([...sharedKafkaTopicKeys([row('east-1', 'orders.created'), row('west-1', 'orders.created')])]).toEqual(['orders_created']);
    expect([...sharedKafkaTopicKeys([row('east-1', 'orders.created'), row('east-1', 'orders_created')])]).toEqual(['orders_created']);
    expect(sharedKafkaTopicKeys([row('east-1', 'orders.created'), { ...row('east-1', 'orders.created'), system: 'rabbitmq' }]).size).toBe(0);
  });
});

describe.each<Lang>(['en', 'tr'])('Kafka hücreleri — %s', (l) => {
  it('tekil topic adı: işaret yok, ipucu bugünkü', () => {
    lang.v = l;
    const el = mount([row('east-1', 'orders.created'), row('east-1', 'content.updated')]);
    expect(el.querySelector('[data-testid="dep-shared-mark"]')).toBeNull();
    const c = cellsOf(el, el.querySelector('tbody tr')!);
    expect(c['Produce/s'].title).toBe(t('deps.kproduceTip', l));
    expect(c['Lag'].title).toBe(t('deps.lagTip', l));
  });
  it('aynı ad iki satırda: her iki satırın Kafka hücrelerinde işaret + ipucu', () => {
    lang.v = l;
    const el = mount([row('east-1', 'orders.created', true), row('west-1', 'orders.created', true)]);
    const trs = [...el.querySelectorAll('tbody tr.cv-row')];
    expect(trs).toHaveLength(2);
    for (const tr of trs) {
      const c = cellsOf(el, tr);
      for (const col of KAFKA_COLS) {
        expect(c[col].querySelector('[data-testid="dep-shared-mark"]'), col).not.toBeNull();
        expect(c[col].title.startsWith(t(col === 'Lag' ? 'deps.sharedMax' : 'deps.sharedTotal', l)), col).toBe(true);
      }
      // Kafka dışı hücre işaretsiz; tek işaret / hücre.
      expect(tr.querySelectorAll('[data-testid="dep-shared-mark"]')).toHaveLength(KAFKA_COLS.length);
    }
  });
});

describe('sharedTip', () => {
  it('ortak değilse taban aynen; EN ve TR metinleri katalogda ve farklı', () => {
    expect(sharedTip('x', false, 'total', 'en')).toBe('x');
    for (const k of ['deps.sharedTotal', 'deps.sharedMax']) {
      expect(t(k, 'en')).not.toBe(k);
      expect(t(k, 'tr')).not.toBe(k);
      expect(t(k, 'en')).not.toBe(t(k, 'tr'));
    }
  });
});
