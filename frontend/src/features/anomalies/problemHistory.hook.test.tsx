// @vitest-environment jsdom
// useProblemHistory — sunucu deploy listesini arka planda okurken kutu önce 2 sn
// sonra, giderek seyrek yeniden sorar, gelince durur; gelmezse sınırda "okunamadı" der.
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const annotations = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({ api: { annotations } }));

import { PENDING_MAX, PENDING_WAITS_MS, useProblemHistory } from './problemHistory';

const [FIRST] = PENDING_WAITS_MS;
const ALL = PENDING_WAITS_MS.reduce((a, b) => a + b, 0) + 60_000;
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const P = { service: 'checkout', startedAt: 1_700_000_000e9, resolvedAt: 1_700_000_600e9 };
const pending = { items: [], truncated: false, changesPending: true };
const done = { items: [{ ts: P.startedAt, kind: 'deploy', title: 'deploy v9', version: 'v9' }], truncated: false };

let h: ReturnType<typeof useProblemHistory>;
let root: Root;
function Probe() { h = useProblemHistory(P, true); return null; }
const tick = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });

beforeEach(async () => {
  vi.useFakeTimers();
  annotations.mockReset().mockResolvedValue(pending);
  root = createRoot(document.createElement('div'));
  await act(async () => { root.render(<QueryClientProvider client={new QueryClient()}><Probe /></QueryClientProvider>); });
  await tick(100);
});
afterEach(() => { act(() => root.unmount()); vi.useRealTimers(); });

it('ilk yanıt son sayılmaz; deploy gelince yoklama durur', async () => {
  expect([h.loading, h.failed, annotations.mock.calls.length]).toEqual([true, false, 1]);
  expect(annotations.mock.calls[0][4]).toBe(true);
  annotations.mockResolvedValue(done);
  await tick(FIRST);
  expect([h.loading, h.failed, h.items?.[0].version]).toEqual([false, false, 'v9']);
  await tick(ALL);
  expect(annotations).toHaveBeenCalledTimes(2);
});

it('hiç gelmezse sınırda durur ve okunamadı der; yeniden dene baştan başlar', async () => {
  await tick(ALL);
  expect(annotations).toHaveBeenCalledTimes(PENDING_MAX);
  expect([h.loading, h.failed]).toEqual([false, true]);
  act(() => h.retry());
  await tick(100);
  expect([h.loading, h.failed]).toEqual([true, false]);
});

it('yoklama sırasında istek düşerse durur ve okunamadı der', async () => {
  annotations.mockRejectedValue(new Error('x'));
  await tick(FIRST + 5_000);
  expect([h.loading, h.failed]).toEqual([false, true]);
  const n = annotations.mock.calls.length;
  await tick(ALL);
  expect(annotations).toHaveBeenCalledTimes(n);
});
