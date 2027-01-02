// @vitest-environment jsdom
// Problem detayındaki "Monitörü aç" → /monitors?monitor=<id>: o monitörün geçmişi açık gelir.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { expect, it, vi } from 'vitest';

const asked = vi.hoisted(() => [] as string[]);
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: 'viewer' } }) }));
vi.mock('@/lib/queries', async orig => {
  const ok = (data: unknown) => ({ data, isLoading: false, isPending: false, isError: false, refetch: vi.fn() });
  const mon = (id: string) => ({ id, name: id, type: 'tcp', target: `${id}:1`, intervalSec: 60, enabled: true });
  return {
    ...await orig<typeof import('@/lib/queries')>(),
    useMonitors: () => ok([mon('m-1'), mon('m-2')]),
    useMonitorTimeline: (id: string) => { asked.push(id); return ok([{ time: 1e18, status: 'down' }]); },
    useCreateMonitor: () => ({}), useUpdateMonitor: () => ({}), useDeleteMonitor: () => ({}),
  };
});
import { ConfirmProvider } from '@/components/ui';
import MonitorsPage from './Monitors';

it('bağlantı geçmişi açar; düğme kapatınca adres temizlenir', () => {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const scrolled: string[] = [];
  Element.prototype.scrollIntoView = function (this: Element) { scrolled.push(this.textContent ?? ''); };
  window.history.replaceState(null, '', '/monitors?monitor=m-2');
  const host = document.createElement('div'); document.body.appendChild(host);
  const root = createRoot(host);
  act(() => root.render(<BrowserRouter useTransitions={false}><ConfirmProvider><MonitorsPage /></ConfirmProvider></BrowserRouter>));
  expect(new Set(asked)).toEqual(new Set(['m-2']));
  expect(scrolled).toHaveLength(1);
  expect(scrolled[0]).toContain('m-2');
  act(() => { [...host.querySelectorAll('button')].find(b => b.textContent === '▲')!.click(); });
  expect(window.location.search).toBe('');
  expect([...host.querySelectorAll('button')].some(b => b.textContent === '▲')).toBe(false);
  act(() => root.unmount()); host.remove();
});
