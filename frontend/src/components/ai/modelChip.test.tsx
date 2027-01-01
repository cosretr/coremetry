// @vitest-environment jsdom
//
// v0.9.1037 — AI çekmecesinin model çipi.
//
// Neden gerçek mount: üç iddianın hiçbiri kaynak taramasıyla ölçülemez.
//
//   (1) Çip YALNIZ model doluyken çizilir. Kapalı/modelsiz kurulumda boş
//       bir rozet "bilmiyorum"un gürültülü hâli olurdu.
//   (2) Çip TIKLANAMAZ olmalı — `<button>` DEĞİL. ui/Chip atomu
//       `onRemove`suz hâlde her zaman bir <button> basıyor; oraya
//       düşersek hover'da arka planı değişen ama hiçbir şey yapmayan
//       sahte bir affordance doğar.
//   (3) Metin YALNIZ model adı. "yerel" / "local" gibi bir KONUM iddiası
//       prod'da YANLIŞ olur (LLM uzak uçta) — ve yanlış bir iddiayı
//       ekrana basmak, hiç basmamaktan kötüdür.
//
// Dördüncü iddia mount'suz: /api/copilot/config'e İKİNCİ bir istek
// eklenmedi — çip mevcut modül cache'inden besleniyor.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { MemoryRouter } from 'react-router';

// jsdom'da window.matchMedia YOK ve uPlot onu MODÜL YÜKLENİRKEN çağırıyor
// (setPxRatio, uPlot.cjs.js:80). CopilotChat'in import zinciri chart gövdesine
// uzandığı için stub IMPORTLARDAN ÖNCE durmalı — `vi.hoisted` dosyanın
// tepesine kaldırılır, normal bir beforeAll çok geç olurdu. Emsal:
// components/chart/CorePanel.smoke.test.tsx.
vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener() {}, removeListener() {},
    addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
});

import { CopilotChat } from '@/components/CopilotChat';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AuthProvider } from '@/components/AuthProvider';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { __resetCopilotEnabledCache } from './useCopilotEnabled';
import { api } from '@/lib/api';

let host: HTMLDivElement;
let root: Root;

// ?ai=<kind>:<id> — çekmeceyi açan tek şey adres.
const OPEN = '/service?service=payment&ai=service-health%3Apayment%3A1000%3A2000';

async function mountDrawer() {
  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={[OPEN]}>
        {/* v0.10.1407 — AIDrawer sarmalayıcısı silindi: ?ai= niyetini CopilotChat tüketir (sohbet turu) */}
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
          <AuthProvider><ConfirmProvider><CopilotChat /></ConfirmProvider></AuthProvider>
        </QueryClientProvider>
      </MemoryRouter>,
    );
  });
  // config → açıklama → sohbet bölümü: birkaç mikro görev
  for (let i = 0; i < 4; i++) await act(async () => { await Promise.resolve(); });
}

// v0.10.1141 — çip artık başlıkta değil, çekmece sohbetinin COMPOSER'ında
// (Gönder'in solunda, `.cm-model-label`); composer açıklama gelince çizilir.
function chip(): HTMLElement | null {
  return document.querySelector('form .cm-model-label');
}

beforeEach(() => {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  __resetCopilotEnabledCache();
  // v0.10.1407 — ?ai= niyeti çekmeceyi açar ve açıklamayı sohbet turu olarak gönderir.
  vi.spyOn(api, 'copilotChat').mockImplementation(async (_m, onEvent) => {
    onEvent({ kind: 'answer', text: 'payment sağlıklı.', exchangeId: 'e1' });
    onEvent({ kind: 'done', ok: true });
  });
  (Element.prototype as unknown as { scrollTo: () => void }).scrollTo = () => {};
  // v0.10.483 — kabuk artık CopilotChat: AuthProvider `me` reddedince /login'e
  // yönlenir ve ?ai= silinirdi; sohbet kabuğunun diğer okumaları da mock.
  vi.spyOn(api, 'me').mockResolvedValue({ id: 'u1', email: 'op@x.io', role: 'admin', firstName: 'Cenk' } as never);
  vi.spyOn(api, 'inboxCount').mockResolvedValue({ count: 0, exceptions: 0, httpErrors: 0 });
  vi.spyOn(api, 'aiConversations').mockResolvedValue([] as never);
});

afterEach(() => {
  act(() => root.unmount());
  host.remove();
  vi.restoreAllMocks();
});

describe('AI çekmecesi — model çipi', () => {
  it('model doluyken çizilir ve YALNIZ model adını taşır', async () => {
    vi.spyOn(api, 'copilotConfig').mockResolvedValue({
      enabled: true, model: 'gemma4-26b-a4b-it',
    });
    await mountDrawer();
    const c = chip();
    expect(c).not.toBeNull();
    // 2026-10-10 — kompakt: görünen kısa ad, tam kimlik tooltip + aria-label'da.
    expect(c?.textContent).toContain('gemma4 26b');
    expect(c?.getAttribute('title')).toBe('Model: gemma4-26b-a4b-it');
    expect(c?.getAttribute('aria-label')).toBe('Model: gemma4-26b-a4b-it');
    // Konum iddiası YOK — prod'da LLM uzak uçta.
    expect(c?.textContent?.toLowerCase()).not.toMatch(/yerel|local|on-?prem/);
  });

  it('model YOKKEN çip hiç çizilmez (copilot açık olsa bile)', async () => {
    vi.spyOn(api, 'copilotConfig').mockResolvedValue({ enabled: true });
    await mountDrawer();
    expect(chip()).toBeNull();
  });

  it('model boş STRING de çip doğurmaz', async () => {
    vi.spyOn(api, 'copilotConfig').mockResolvedValue({ enabled: true, model: '' });
    await mountDrawer();
    expect(chip()).toBeNull();
  });

  it('çip tıklanabilir bir öğe DEĞİL (sahte affordance yok)', async () => {
    vi.spyOn(api, 'copilotConfig').mockResolvedValue({
      enabled: true, model: 'gemma4-26b-a4b-it',
    });
    await mountDrawer();
    const c = chip();
    expect(c?.tagName).toBe('SPAN');
    expect(c?.querySelector('button')).toBeNull();
  });

  it('copilot KAPALIYKEN çekmece hiç açılmaz — çip de yok', async () => {
    vi.spyOn(api, 'copilotConfig').mockResolvedValue({
      // Kapalı kurulumda backend model'i zaten omit eder; istemci yine de
      // "enabled" bayrağına bakmalı — model dolu diye çekmece açılmaz.
      enabled: false, model: 'gemma4-26b-a4b-it',
    });
    await mountDrawer();
    expect(chip()).toBeNull();
  });

  it('config ucuna çekmece başına TEK istek gider', async () => {
    const spy = vi.spyOn(api, 'copilotConfig').mockResolvedValue({
      enabled: true, model: 'gemma4-26b-a4b-it',
    });
    await mountDrawer();
    expect(chip()).not.toBeNull();
    // Modül cache'i: çip için ikinci bir fetch EKLENMEDİ.
    expect(spy.mock.calls.length).toBe(1);
  });
});
