// @vitest-environment jsdom
// Pod olayları: kapalıyken istek atılmaz; "kurulu değil", "şu an okunamıyor",
// "öncesi eksik olabilir" ve "olay yok" birbirine karışmaz.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider, keepPreviousData } from '@tanstack/react-query';
import type { PodEventsResponse } from '@/lib/types';

const podEvents = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({ api: { podEvents } }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
import { PodEventsSection, PodEventsTable } from './PodEventsSection';

let host: HTMLDivElement | null = null; let root: Root | null = null;
const FROM = 1.7e18, TO = FROM + 3600e9;
async function render(reply: PodEventsResponse | Error, entityId = 'pod:c1/shop/checkout-1') {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  podEvents.mockImplementation(() => (reply instanceof Error ? Promise.reject(reply) : Promise.resolve(reply)));
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><QueryClientProvider client={new QueryClient()}><PodEventsSection entityId={entityId} from={FROM} to={TO} /></QueryClientProvider></MemoryRouter>); });
  expect(podEvents).not.toHaveBeenCalled();
  await act(async () => { host!.querySelector<HTMLButtonElement>('#pod-events button')!.click(); });
  await act(async () => { await new Promise(r => setTimeout(r, 30)); });
  return host.textContent ?? '';
}
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; podEvents.mockReset(); });

const ev = { last: FROM + 60e9, first: FROM, type: 'Warning', reason: 'BackOff', message: 'Back-off pulling image', count: 1200, component: 'kubelet' };

describe('PodEventsSection', () => {
  it('satır: tür, neden, açıklama ve tekrar sayısı', async () => {
    const txt = await render({ state: 'ok', events: [ev], from: FROM });
    for (const s of ['Uyarı', 'BackOff', 'Back-off pulling image', '1.200']) expect(txt).toContain(s);
    expect(podEvents).toHaveBeenCalledTimes(1);
    expect(txt).not.toContain('öncesi eksik');
  });
  it.each([
    [{ state: 'not_configured', events: [] }, 'olay okuma kurulu değil'],
    [{ state: 'unavailable', reason: 'no_permission', events: [] }, 'yetkisi yok'],
    [{ state: 'unavailable', reason: 'unreachable', events: [] }, 'yanıt alınamıyor'],
    [{ state: 'unavailable', reason: 'tls', events: [] }, 'güvenli bağlantı (TLS) kurulamadı'],
    [{ state: 'unavailable', reason: 'off', events: [] }, 'kapatılmış'],
    [{ state: 'unavailable', reason: 'table', events: [] }, 'tablosu hazır değil'],
    [{ state: 'unavailable', reason: 'stale', events: [] }, 'durum bildirmiyor'],
    [{ state: 'unavailable', events: [] }, 'bilinmiyor'],
    [{ state: 'ok', events: [], since: FROM - 1e12 }, 'Bu pod için bu aralıkta olay yok'],
    [{ state: 'ok', events: [], since: FROM + 600e9 }, 'öncesi eksik olabilir'],
    [{ state: 'unavailable', reason: 'store', events: [] }, 'ClickHouse cevap vermiyor'],
    [{ state: 'unavailable', reason: 'api_error', events: [] }, 'hata döndürdü'],
    [{ state: 'not_configured', reason: 'disabled', events: [] }, 'kaydı kapalı'],
    [{ state: 'unavailable', reason: 'disabled', events: [] }, 'kaydı kapalı'],
    [{ state: 'unavailable', reason: 'yeni_kod' as never, events: [] }, 'bilinmiyor'],
    [new Error('no index matches'), 'no index matches'],
  ] as [PodEventsResponse | Error, string][])('durum %#', async (reply, want) => { expect(await render(reply)).toContain(want); });
  it('eski kayıt varken okuma durduysa satırlar kalır, neden altta yazar', async () => {
    const txt = await render({ state: 'unavailable', reason: 'unreachable', events: [ev], truncated: true, from: FROM + 600e9, retentionDays: 14 });
    for (const s of ['BackOff', 'yanıt alınamıyor', 'son 200', 'son 14 gün']) expect(txt).toContain(s);
  });
  it.each([
    [{ from: FROM + 600e9, retentionDays: 2 }, 'Yalnız son 2 gün saklanıyor'],
    [{ from: FROM + 600e9, retentionDays: 0.5 }, 'Yalnız son 12 saat saklanıyor'],
    [{ from: FROM + 600e9 }, 'eski kısmı saklanmıyor'],
    [{ from: FROM, dropped: true }, 'bazı olaylar kaydedilemedi'],
  ])('boş liste eksik olabilirken kesin "olay yok" denmez %#', async (over, want) => {
    const txt = await render({ state: 'ok', events: [], ...over });
    expect(txt).toContain('kayıtlı olay yok');
    expect(txt).toContain(want);
    expect(txt).not.toContain('Bu pod için bu aralıkta olay yok');
  });
  it('kimlik isteği düştüyse "kurulu değil" ya da "kayıt yok" denmez; yeniden denenir', async () => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    const retry = vi.fn();
    host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
    act(() => { root!.render(<MemoryRouter><QueryClientProvider client={new QueryClient()}><PodEventsTable entityId="" from={FROM} to={TO} lookupFailed onRetryLookup={retry} /></QueryClientProvider></MemoryRouter>); });
    expect(host.textContent).toContain('şu an bakılamadı');
    expect(host.textContent).not.toMatch(/kurulu değil|bulunamadı/);
    act(() => { [...host!.querySelectorAll('button')].find(b => /retry|yeniden|tekrar/i.test(b.textContent ?? ''))!.click(); });
    expect(retry).toHaveBeenCalledTimes(1);
    expect(podEvents).not.toHaveBeenCalled();
  });
  it('uygulamanın keepPreviousData varsayılanı önceki pod\'un olaylarını taşımaz', async () => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    podEvents.mockImplementation((id: string) => (id.endsWith('/a') ? Promise.resolve({ state: 'ok', events: [ev], from: FROM }) : new Promise(() => {})));
    const qc = new QueryClient({ defaultOptions: { queries: { placeholderData: keepPreviousData } } });
    host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
    const draw = async (id: string) => {
      act(() => { root!.render(<MemoryRouter><QueryClientProvider client={qc}><PodEventsTable entityId={id} from={FROM} to={TO} /></QueryClientProvider></MemoryRouter>); });
      await act(async () => { await new Promise(r => setTimeout(r, 30)); });
    };
    await draw('pod:c1/shop/a'); expect(host.textContent).toContain('BackOff');
    await draw('pod:c1/shop/b'); expect(host.textContent).not.toContain('BackOff');
  });
  it('pod kimliği yoksa istek atmaz', async () => {
    expect(await render({ state: 'ok', events: [] }, '')).toContain('kimliği çözülemedi');
    expect(podEvents).not.toHaveBeenCalled();
  });
});
