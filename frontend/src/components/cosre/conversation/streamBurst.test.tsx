// @vitest-environment jsdom
//
// streamBurst.test — operatör bildirimi (v1.0.68): hızlı gelen cevap yarıda kalıyor, "CoSRE bu cevabı
// tamamlayamadı" çıkıyordu (ayrıntı: React #185). Kaydırma effect'i her parçada aynı değeri yeniden yazıyor,
// 50'den çok parça bir arada gelince React akışı hatayla kesiyordu. act() YOK: sınır yalnız gerçek zamanlamada dolar.
import { it, expect, vi, beforeEach, afterEach } from 'vitest';
import { useRef, useSyncExternalStore } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { setUserLang } from '@/lib/i18n';
import { AuthProvider } from '@/components/AuthProvider';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { useStickToBottomState } from '@/components/ai/stickToBottom';
import { sseFetch } from '@/test/cosreSse';
import '@/test/radixJsdom';
import { CosreChatV2 } from './CosreChatV2';

const N = 300;
const env = globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean };
const sleep = (ms: number) => new Promise(r => setTimeout(r, ms));
let root: Root | null = null;
let host: HTMLDivElement;
let actEnv: boolean | undefined;

beforeEach(() => {
  actEnv = env.IS_REACT_ACT_ENVIRONMENT;
  env.IS_REACT_ACT_ENVIRONMENT = false;
  const mem = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => { mem.set(k, v); }, removeItem: (k: string) => { mem.delete(k); } });
  setUserLang('tr');
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
});
afterEach(async () => {
  root?.unmount();
  root = null;
  await sleep(0);
  host.remove();
  setUserLang(null);
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  env.IS_REACT_ACT_ENVIRONMENT = actEnv;
});

it('kaydırma kancası: art arda yüzlerce parça React sınırına takılmaz', async () => {
  let n = 0;
  const subs = new Set<() => void>();
  function Thread() {
    const ref = useRef<HTMLDivElement | null>(null);
    const v = useSyncExternalStore(f => { subs.add(f); return () => { subs.delete(f); }; }, () => n);
    useStickToBottomState(ref, [v]);
    return <div ref={ref} style={{ overflowY: 'auto' }}>{v}</div>;
  }
  root!.render(<Thread />);
  await vi.waitFor(() => expect(subs.size).toBe(1));
  for (let i = 0; i < N; i++) { // parçalar arasında yalnız mikro görev: tarayıcıya sıra gelmez
    n++;
    subs.forEach(f => f());
    for (let k = 0; k < 5; k++) await Promise.resolve();
  }
  await vi.waitFor(() => expect(host.textContent).toBe(String(N)));
});

it('sohbet: tek pakette gelen uzun cevap sonuna kadar yazılır', async () => {
  (Element.prototype as unknown as { scrollTo: () => void }).scrollTo = () => {};
  const real = window.getComputedStyle.bind(window);
  vi.spyOn(window, 'getComputedStyle').mockImplementation((e, pseudo) => {
    const css = real(e, pseudo);
    if (e.classList.contains('cm-thread')) css.overflowY = 'auto'; // jsdom stil dosyasını okumaz
    return css;
  });
  const f = (o: object) => `data: ${JSON.stringify(o)}\n\n`;
  const body = f({ type: 'start', messageId: 'm1' }) + f({ type: 'start-step' }) + f({ type: 'text-start', id: 't1' })
    + Array.from({ length: N }, (_, i) => f({ type: 'text-delta', id: 't1', delta: `söz${i} ` })).join('')
    + f({ type: 'text-end', id: 't1' }) + f({ type: 'finish-step' }) + f({ type: 'finish' }) + 'data: [DONE]\n\n';
  vi.stubGlobal('fetch', vi.fn(async (u: RequestInfo | URL, init?: RequestInit) => {
    if (String(u).endsWith('/api/cosre/v2/chat')) return sseFetch(body).fetch(u, init);
    throw new Error('offline');
  }));
  vi.spyOn(api, 'me').mockResolvedValue({ id: 'u1', email: 'op@example.test', role: 'viewer', firstName: 'Ada' } as never);
  vi.spyOn(api, 'copilotConfig').mockResolvedValue({ enabled: true, model: 'm', cosreV2: true } as never);
  vi.spyOn(api, 'aiConversations').mockResolvedValue([] as never);
  vi.spyOn(api, 'copilotStarters').mockResolvedValue({ groups: [] } as never);
  root!.render(
    <MemoryRouter><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AuthProvider><ConfirmProvider><CosreChatV2 defaultOpen /></ConfirmProvider></AuthProvider>
    </QueryClientProvider></MemoryRouter>);
  await vi.waitFor(() => expect(document.querySelector('.cm-thread')).toBeTruthy(), { timeout: 5000 });
  await sleep(50);
  window.dispatchEvent(new CustomEvent('coremetry:ai-ask', { detail: { question: 'merhaba' } }));
  await vi.waitFor(() => expect(document.querySelector('[data-cosre-failure]') ?? document.body.textContent?.includes(`söz${N - 1}`)).toBeTruthy(), { timeout: 8000 });
  expect(document.querySelector('[data-cosre-failure]')).toBeNull();
  expect(document.body.textContent).toContain(`söz${N - 1}`);
});
