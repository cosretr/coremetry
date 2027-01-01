// @vitest-environment jsdom
// Saklama sekmesi: sunucu logları satırı kayıtlı değeri okur ve gönderir;
// boş alan boş gider (sunucu "değiştirme" sayar).
import { it, expect, vi } from 'vitest';
import { act } from 'react';
import { createRoot } from 'react-dom/client';

const api = vi.hoisted(() => ({
  getRetention: vi.fn(async () => ({ spans: '30d', serverLogs: '14d', k8sEvents: '21d' })),
  putRetention: vi.fn(async (sp: unknown) => sp),
}));
vi.mock('@/lib/api', () => ({ api }));

import { RetentionTab } from './RetentionTab';

it('server logs row is read and saved with the other signals', async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const host = document.createElement('div'); document.body.appendChild(host);
  const root = createRoot(host);
  await act(async () => { root.render(<RetentionTab />); });
  const label = [...host.querySelectorAll('label')].find(l => l.textContent === 'Server logs')!;
  expect((document.getElementById(label.htmlFor) as HTMLInputElement).value).toBe('14');
  await act(async () => { host.querySelector('form')!.requestSubmit(); });
  expect(api.putRetention).toHaveBeenCalledWith({ spans: '30d', logs: '', metrics: '', profiles: '', serverLogs: '14d', k8sEvents: '21d' });
  act(() => root.unmount()); host.remove();
});
