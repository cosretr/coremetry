// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';

// 2026-12-31 (operatör: Services sayfası "Cannot read properties of null
// (reading 'length')") — uyan servis yokken sunucu names: null gönderiyordu.
const serviceNames = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({ api: { serviceNames } }));
import { ServicePicker } from './ServicePicker';

let root: Root, host: HTMLElement;
beforeEach(() => {
  vi.useFakeTimers();
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.body.appendChild(document.createElement('div'));
  root = createRoot(host);
});
afterEach(() => { act(() => root.unmount()); host.remove(); vi.useRealTimers(); });

it.each([undefined, ['orders-api']])('names: null gelince arama kutusu çizili kalır (öncelikli liste: %j)', async preferred => {
  serviceNames.mockResolvedValue({ names: null, total: 0, hasMore: false });
  await act(async () => { root.render(<ServicePicker value="no-such-service" onChange={() => {}} preferred={preferred} />); });
  await act(async () => { await vi.advanceTimersByTimeAsync(300); });
  expect(serviceNames).toHaveBeenCalledWith('no-such-service', 200);
  expect(host.querySelector('input')?.value).toBe('no-such-service');
});
