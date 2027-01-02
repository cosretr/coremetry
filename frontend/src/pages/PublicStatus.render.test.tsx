// @vitest-environment jsdom
// Herkese açık durum sayfası: durum sözleri ve açıklamalar sayfanın dilinde;
// sunucudan gelen metin olduğu gibi basılmaz.
import { it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { settleUntil } from '@/test/actWait';
import { setUserLang } from '@/lib/i18n';
import PublicStatus from './PublicStatus';

let root: Root | null = null;
let host: HTMLElement | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); vi.unstubAllGlobals(); setUserLang(null); });

const COMPONENTS = [
  { id: 'a', name: 'A', status: 'degraded', reason: 'errors', message: 'GIZLI' },
  { id: 'b', name: 'B', status: 'outage', reason: 'down' },
  { id: 'c', name: 'C', status: 'operational' },
  { id: 'd', name: 'D', status: 'unknown', reason: 'noData' },
  { id: 'e', name: 'E', status: 'degraded', reason: 'yeni-kod' },
];

it.each([
  ['tr', ['Sorunlu', 'Kesinti', 'Çalışıyor', 'Veri yok', 'Bazı istekler hata alıyor', 'Yanıt vermiyor', 'Henüz ölçüm yok', 'Bu bileşende sorun var'], ['Operational', 'Degraded', 'Outage', 'No data', 'GIZLI']],
  ['en', ['Degraded', 'Outage', 'Operational', 'No data', 'Some requests are failing', 'Not responding', 'No measurements yet', 'This component has a problem'], ['Sorunlu', 'GIZLI']],
] as const)('%s', async (lang, want, never) => {
  setUserLang(lang);
  vi.stubGlobal('fetch', async () => new Response(JSON.stringify({ title: 'X', status: 'outage', checkedAt: new Date().toISOString(), components: COMPONENTS, incidents: [] })));
  host = document.createElement('div');
  document.body.appendChild(host);
  act(() => {
    root = createRoot(host!);
    root.render(<QueryClientProvider client={new QueryClient()}><PublicStatus /></QueryClientProvider>);
  });
  await settleUntil(() => !!host?.textContent?.includes(want[0]), 'durum sayfası');
  for (const w of want) expect(host.textContent).toContain(w);
  for (const w of never) expect(host.textContent).not.toContain(w);
  const word = [...host.querySelectorAll('div')].find(d => d.children.length === 0 && d.textContent === want[2])!;
  expect(word.style.textTransform).toBe('');
});
