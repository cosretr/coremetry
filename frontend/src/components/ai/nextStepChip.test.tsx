// @vitest-environment jsdom
// nextStepChip.test.tsx — v0.10.2501: sonraki adım çipleri (tür `next_*`).
// Pinler: TR'de etiket ve soru sunucunun metniyle aynı; EN'de katalogdan
// çevrilir ve tık çevrilmiş soruyu gönderir; tanınmayan tür / eksik özne
// sunucunun metnine düşer; her kuralın iki dilde anahtarı vardır.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ChatFollowup } from '@/lib/types';

vi.mock('@/lib/api', () => ({ api: { aiSignal: vi.fn() } }));

import { setUserLang, t } from '@/lib/i18n';
import { FollowupChips } from './FollowupChips';
import { NEXT_STEP_KINDS, nextStepText } from './nextStepChip';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null;
let root: Root | null = null;
// localStorage Node'da yok/boş olabilir: dil tercihi için bellek içi depo (MessageList.test emsali).
beforeEach(() => {
  const mem = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => { mem.set(k, String(v)); }, removeItem: (k: string) => { mem.delete(k); } });
});
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; setUserLang(null); vi.unstubAllGlobals(); });

// Sunucunun servis sağlığı cevabından sonra ürettiği üç çip (chat_next_steps.go).
const SERVER: ChatFollowup[] = [
  { kind: 'next_compare_yesterday', label: 'Dünle kıyasla', text: 'checkout bugün düne göre nasıl?', subject: 'checkout' },
  { kind: 'next_failing_traces', label: 'Hatalı trace\'leri göster', text: 'checkout hatalı trace\'lerini göster', subject: 'checkout' },
  { kind: 'next_dependencies', label: 'Bağımlılıklara bak', text: 'checkout bağımlılıklarına bak', subject: 'checkout' },
];

function render(onAsk: (text: string) => void, followups: ChatFollowup[]): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient();
  act(() => {
    root!.render(
      <QueryClientProvider client={qc}><MemoryRouter>
        <FollowupChips followups={followups} fallback={[]} onAsk={onAsk} />
      </MemoryRouter></QueryClientProvider>,
    );
  });
  return host;
}
const chips = (el: HTMLElement) => [...el.querySelectorAll<HTMLButtonElement>('button')];

describe('nextStepChip', () => {
  it('TR: etiket ve soru sunucunun metniyle aynı', () => {
    for (const f of SERVER) {
      expect(nextStepText(f, 'tr')).toEqual({ label: f.label, text: f.text });
    }
  });
  it('EN: katalogdan çevrilir, özne yerine konur', () => {
    expect(nextStepText(SERVER[0], 'en')).toEqual({ label: 'Compare with yesterday', text: 'How is checkout today compared with yesterday?' });
    expect(nextStepText(SERVER[2], 'en')).toEqual({ label: 'Look at dependencies', text: 'Look at the dependencies of checkout' });
  });
  it('tanınmayan tür ve eksik özne sunucunun metnine düşer', () => {
    expect(nextStepText({ kind: 'slow', text: 'checkout en yavaş trace\'ler?' }, 'en')).toBeNull();
    expect(nextStepText({ kind: 'next_dependencies', text: 'x' }, 'en')).toBeNull();
    expect(nextStepText({ kind: 'next_top_errors', text: 'x' }, 'en')?.text).toBe('Which services have the most errors?');
  });
  it('her kuralın iki dilde etiketi ve sorusu var', () => {
    for (const kind of NEXT_STEP_KINDS) {
      const key = `cosre.next.${kind.slice('next_'.length)}`;
      for (const lang of ['tr', 'en'] as const) {
        expect(t(key, lang)).not.toBe(key);
        expect(t(`${key}.ask`, lang)).not.toBe(`${key}.ask`);
      }
    }
  });
  // v0.10.2548 — çipler sohbetin sabit dilinde (Türkçe): arayüz dili EN olsa da etiket ve gönderilen
  // soru Türkçedir (operatör 2026-12-04: "CoSRE Türkçe sorsun"; v0.10.2501'in arayüz dili seçimi geri alındı).
  it('çip tıklanınca soru bir sonraki tur olarak gider (sohbetin dilinde, arayüz dili EN olsa da)', () => {
    const asked: string[] = [];
    setUserLang('tr');
    let el = render(q => asked.push(q), SERVER);
    expect(chips(el).map(b => b.textContent?.replace(/^↳\s*/, ''))).toEqual(SERVER.map(f => f.label));
    act(() => { chips(el)[0].click(); });
    expect(asked).toEqual(['checkout bugün düne göre nasıl?']);
    act(() => root?.unmount()); host?.remove();
    setUserLang('en');
    el = render(q => asked.push(q), SERVER);
    expect(chips(el).map(b => b.textContent?.replace(/^↳\s*/, ''))).toEqual(SERVER.map(f => f.label));
    expect(chips(el)[1].textContent).not.toContain('Show failing traces');
    act(() => { chips(el)[1].click(); });
    expect(asked[1]).not.toMatch(/^Show /);
    expect(asked[1]).toContain('checkout');
  });
});
