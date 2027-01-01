// @vitest-environment jsdom
// Okunamayan ayar (operatör 2027-01-01): kayıtlı ayar okunamayınca form boş
// değerlerle AÇILMAZ, Kaydet basılamaz; okunamadığı ve "Tekrar dene" görünür.
// Ayar okunup gerçekten boş olunca form normal açılır.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act, type ReactElement } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';

const h = vi.hoisted(() => ({ fail: true, empty: {} as Record<string, unknown>, calls: [] as string[] }));
vi.mock('@/lib/api', () => ({
  api: new Proxy({}, {
    get: (_t, name: string) => (..._a: unknown[]) => {
      h.calls.push(name);
      if (h.fail) return Promise.reject(new Error('HTTP 503: {"error":"stored setting could not be read"}'));
      return Promise.resolve(h.empty[name]);
    },
  }),
}));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: "admin" } }), useIncidentsEnabled: () => false }));

import { AiBudgetPanel } from './AiBudgetPanel';
import { AiChatRetentionPanel } from './AiChatRetentionPanel';
import { AiTurnLimitsPanel } from './AiTurnLimitsPanel';
import { SamplingWeightPanel } from './SamplingWeightPanel';
import { RetentionTab } from './RetentionTab';
import { SMTPTab } from './SmtpTab';
import { TeamRoutingTab } from './TeamRoutingTab';
import { ExternalLinksTab } from './ExternalLinksTab';
import { PrecisionOnConfirmBody } from './MLPrecisionShadowSettings';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
globalThis.ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} } as unknown as typeof ResizeObserver;
let root: Root | null = null;
let host: HTMLDivElement | null = null;
async function mount(node: ReactElement): Promise<HTMLDivElement> {
  host = document.createElement('div'); document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<MemoryRouter><QueryClientProvider client={qc}>{node}</QueryClientProvider></MemoryRouter>);
  });
  for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  return host;
}
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; h.calls = []; h.fail = true; h.empty = {}; });

const submit = (el: HTMLElement) => el.querySelector<HTMLButtonElement>('button[type="submit"]');

describe('okuma düştü: form yok, sebep ve yeniden deneme var', () => {
  const forms: [string, ReactElement][] = [
    ['AI bütçe', <AiBudgetPanel key="a" />], ['AI sohbet saklama', <AiChatRetentionPanel key="b" />],
    ['AI tur sınırları', <AiTurnLimitsPanel key="c" />], ['örnekleme ağırlığı', <SamplingWeightPanel key="d" />],
    ['veri saklama', <RetentionTab key="e" />], ['SMTP', <SMTPTab key="f" />], ['ekip yönlendirme', <TeamRoutingTab key="g" />],
  ];
  it.each(forms)('%s', async (_name, node) => {
    const el = await mount(node);
    expect(submit(el), 'okunamayan ayar kaydedilebilir').toBeNull();
    expect(el.textContent).toContain('stored setting could not be read');
    const before = h.calls.length;
    const retry = [...el.querySelectorAll('button')].find(b => /retry|try again|dene/i.test(b.textContent ?? ''));
    expect(retry, 'yeniden deneme yok').toBeTruthy();
    await act(async () => { retry!.click(); await new Promise(r => setTimeout(r, 0)); });
    expect(h.calls.length).toBeGreaterThan(before);
  });
});

it('ayar okundu ve boş: saklama formu açılır, Kaydet basılabilir', async () => {
  h.fail = false; h.empty = { getRetention: {} };
  const el = await mount(<RetentionTab />);
  expect(submit(el)?.disabled).toBe(false);
});

// PUT listenin tamamını yazar: okunamayan listeye ekleme kayıtlı linkleri silerdi.
it.each([[true], [false]])('dış link ekleme, okuma düştü=%s', async fail => {
  h.fail = fail; h.empty = { getExternalLinks: { links: [] } };
  const el = await mount(<ExternalLinksTab />);
  const set = (i: HTMLInputElement, v: string) => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(i, v);
    i.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const inputs = [...el.querySelectorAll<HTMLInputElement>('input:not([type="checkbox"])')];
  await act(async () => { inputs.forEach(i => set(i, 'https://example.com/{traceId}')); });
  const add = [...el.querySelectorAll('button')].find(b => /ekle|add/i.test(b.textContent ?? ''))!;
  expect(add.disabled).toBe(fail);
});

it('ML kuralı onayı: okunamayan ölçüm "0 kesilir" demez', async () => {
  const unread = await mount(<PrecisionOnConfirmBody view={undefined} labelOf={d => d} />);
  expect(unread.textContent).not.toMatch(/: 0|listesi boş/);
  act(() => root!.unmount()); host!.remove();
  const read = await mount(<PrecisionOnConfirmBody view={{ wouldDemote: [] } as never} labelOf={d => d} />);
  expect(read.textContent).toContain(': 0');
});
