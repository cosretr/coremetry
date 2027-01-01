// @vitest-environment jsdom
//
// Okunamayan veri "sorun yok" gibi görünmez; gerçekten boş olan da "okunamadı"
// demez. Her yüzey sınıfından bir örnek iki hâlde de çizilir: şerit, çekmece,
// bölüm, özet cümle, tablo.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ mode: 'empty' as 'empty' | 'fail' }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/lib/api', async (orig) => {
  const EMPTY = { items: [], rollouts: [], services: [] };
  return {
    ...(await orig<typeof import('@/lib/api')>()),
    api: new Proxy({}, {
      get: (_t, name) => () => (m.mode === 'fail' ? Promise.reject(new Error('HTTP 503: down'))
        : Promise.resolve(name === 'savedViews' ? [] : EMPTY)),
    }),
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useIncidentsEnabled: () => false, useAuth: () => ({ user: null }), useAuthRole: () => 'viewer',
}));

import { ServiceAttentionStrip } from '@/components/ServiceAttentionStrip';
import { ServiceMapNodeDrawer } from '@/components/ServiceMapNodeDrawer';
import { ProblemEventTimeline } from '@/features/anomalies/ProblemEventTimeline';
import { DetailsDeploysSummary } from '@/pages/service/DetailsDeploysSummary';
import { ChangesTab } from '@/features/entityTrio/tabs';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement;
let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); root = null; host.remove(); document.body.innerHTML = ''; });

async function text(mode: typeof m.mode, node: ReactNode): Promise<string> {
  m.mode = mode;
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  // Sorguların kendi `retry: 1`i vardır: yeniden deneme beklenmez.
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 1 } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><MemoryRouter>{node}</MemoryRouter></QueryClientProvider>); });
  await act(async () => { await new Promise(r => setTimeout(r, 40)); });
  return document.body.textContent ?? '';
}

const NS = 1_759_399_980e9;
const SURFACES: [name: string, node: () => ReactNode][] = [
  ['servis: açık konular şeridi', () => <ServiceAttentionStrip service="svc-a" fallbackProblems={[]} />],
  ['topoloji: düğüm çekmecesi', () => <ServiceMapNodeDrawer service="svc-a" range={{ preset: '1h' }} fromNs={NS} toNs={NS + 3600e9} onClose={() => {}} />],
  ['problem: birleşen olaylar', () => <ProblemEventTimeline problemId="p1" />],
  ['servis: sürüm özeti', () => <DetailsDeploysSummary service="svc-a" />],
  ['değişiklik tablosu', () => <ChangesTab items={[]} pending={false} error={m.mode === 'fail'} />],
];
const UNREAD = /okunamadı|ulaşılamadı/i;

describe('okunamadı ile boş ayrı', () => {
  for (const [name, node] of SURFACES) {
    it(`${name}: okuma düşünce okunamadı`, async () => {
      m.mode = 'fail';
      expect(await text('fail', node())).toMatch(UNREAD);
    });
    it(`${name}: gerçekten boşken okunamadı demez`, async () => {
      m.mode = 'empty';
      expect(await text('empty', node())).not.toMatch(UNREAD);
    });
  }
});
