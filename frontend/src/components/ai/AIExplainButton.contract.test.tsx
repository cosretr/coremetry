// @vitest-environment jsdom
//
// v0.9.1033 — AIExplainButton × `?ai=` URL sözleşmesi (ServiceCharts AI
// çekmecesi, giriş noktaları Ⓐ toolbar / Ⓑ kart başlığı).
//
// Neden gerçek mount: üç davranışın hiçbiri kaynak taramasıyla
// ölçülemez, hepsi çalışma zamanı dalı —
//   (1) copilot KAPALIYKEN düğme HİÇ render edilmez (mockup'ın
//       "Copilot kapalıysa düğmeler hiç render edilmez" maddesi;
//       kapalı bir kurulumda ölü affordance göstermek, tıklayınca
//       503 alan bir düğme demektir),
//   (2) tık ADRESE yazar (çekmece içeriğini adres belirler) ve
//       YABANCI paramları korur — ?tab=details&op=… kaybolursa
//       çekmeceyi açmak sayfanın kapsamını sıfırlardı,
//   (3) kapsam URL'e girer, yani Ⓐ ve Ⓑ FARKLI adres üretir; aksi
//       halde kart-kapsamlı ✨ ile toolbar düğmesi aynı cevabı açardı.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { MemoryRouter, useLocation } from 'react-router';
import { AIExplainButton } from './AIExplainButton';
import { AskCosreButton } from './AskCosreButton';
import { __resetCopilotEnabledCache } from './useCopilotEnabled';
import { api } from '@/lib/api';

let host: HTMLDivElement;
let root: Root;
let lastSearch = '';

function Probe() {
  lastSearch = useLocation().search;
  return null;
}

async function mount(initial: string, node: React.ReactNode) {
  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={[initial]}>
        <Probe />
        {node}
      </MemoryRouter>,
    );
  });
}

function button(): HTMLButtonElement | null {
  return host.querySelector('button');
}

beforeEach(() => {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  lastSearch = '';
  __resetCopilotEnabledCache();
});

afterEach(() => {
  act(() => root.unmount());
  host.remove();
  vi.restoreAllMocks();
});

// 2026-12-19 (S15) — charts özne türü kalktı; pencereli emsal service-health.
const CHARTS_SUBJECT = {
  kind: 'service-health' as const, id: 'payment-service',
  fromNs: 1000, toNs: 2000,
};

describe('AIExplainButton — copilot kapalıyken', () => {
  it('hiç render edilmez', async () => {
    vi.spyOn(api, 'copilotConfig').mockResolvedValue({ enabled: false });
    await mount('/service/x?tab=details', <AIExplainButton subject={CHARTS_SUBJECT} />);
    expect(button()).toBeNull();
  });

  it('config isteği patlarsa da render edilmez (fail-closed)', async () => {
    // Kapalı bir kurulumda ölü düğme göstermektense hiç göstermemek
    // doğru davranış: tık 503 döndürürdü.
    vi.spyOn(api, 'copilotConfig').mockRejectedValue(new Error('boom'));
    await mount('/service/x', <AIExplainButton subject={CHARTS_SUBJECT} />);
    expect(button()).toBeNull();
  });
});

describe('AIExplainButton — `?ai=` gidiş-dönüşü', () => {
  beforeEach(() => {
    vi.spyOn(api, 'copilotConfig').mockResolvedValue({ enabled: true });
  });

  it('copilot açıkken render edilir', async () => {
    await mount('/service/x', <AIExplainButton subject={CHARTS_SUBJECT} />);
    expect(button()).not.toBeNull();
  });

  it('tık ?ai= yazar ve YABANCI paramları korur', async () => {
    await mount('/service/x?tab=details&op=POST+%2Fpay', <AIExplainButton subject={CHARTS_SUBJECT} />);
    await act(async () => { button()!.click(); });

    const p = new URLSearchParams(lastSearch);
    expect(p.get('ai')).toBe('service-health:payment-service:1000:2000');
    // Sayfanın kendi kapsamı çekmece açılınca KAYBOLMAMALI.
    expect(p.get('tab')).toBe('details');
    expect(p.get('op')).toBe('POST /pay');
  });

  // v0.10.1405 (Tek CoSRE adım 2; operatör: "Trace ve exception üzerinden
  // çalışan Ask CoSRE açıklamaları güzel ama sanki ayrı drawer hissi, CoSRE
  // bütünselliğine uymuyor.") — aç/kapa geçişi kalktı: tık HER ZAMAN özneyi
  // yazar (sohbet türleri ?ai='yi tüketip yeni tur gönderir; charts çekmecesi
  // kendi ✕'iyle kapanır). aria-expanded da yok — düğme bir çekmece açmıyor.
  it('aynı özneye ikinci tık özneyi KORUR (aç/kapa yok), aria-expanded yok', async () => {
    await mount('/service/x?tab=details', <AIExplainButton subject={CHARTS_SUBJECT} />);
    await act(async () => { button()!.click(); });
    expect(new URLSearchParams(lastSearch).get('ai')).toBe('service-health:payment-service:1000:2000');

    await act(async () => { button()!.click(); });
    const p = new URLSearchParams(lastSearch);
    expect(p.get('ai')).toBe('service-health:payment-service:1000:2000');
    expect(p.get('tab')).toBe('details');
    expect(button()!.hasAttribute('aria-expanded')).toBe(false);
  });

  // Operatör, 2027-01-01: her sayfada veritabanı detayındaki düğme (dolu hap, 31 px);
  // trace'te kare köşeli ve daha kısaydı. Tablo satırında küçük ve nötr kalır.
  it.each([
    [undefined, 'default', 'sm'], ['strong', 'default', 'sm'], ['row', 'secondary', 'xs'],
  ] as const)('emphasis=%s → %s + %s', async (emphasis, variant, size) => {
    await mount('/trace/abc', <AIExplainButton subject={CHARTS_SUBJECT} emphasis={emphasis} />);
    expect(button()!.dataset.variant).toBe(variant);
    expect(button()!.dataset.size).toBe(size);
  });

  it('mavi hale ilk kullanıma kadar; kullanınca her düğmeden kalkar ve geri gelmez', async () => {
    localStorage.clear();
    const two = <><AIExplainButton subject={CHARTS_SUBJECT} /><AskCosreButton /></>;
    await mount('/service/x', two);
    const halos = () => host.querySelectorAll('.ai-attn').length;
    expect(halos()).toBe(2);
    await act(async () => { button()!.click(); });
    expect(halos()).toBe(0);
    expect(localStorage.getItem('cm.ai.cosre.used')).toBe('1');
    await act(async () => { root.render(null); });
    await mount('/trace/abc', two);
    expect(halos()).toBe(0);
  });
});
