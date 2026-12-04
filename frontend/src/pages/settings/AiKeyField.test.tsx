// @vitest-environment jsdom
// AiKeyField.test.tsx — v0.10.2496: kayıtlı CoSRE API anahtarını göster / gizle / kopyala.
// Ölçülen sözleşme: düğmeler yalnız admin + kayıtlı anahtar; göster tıklanınca getirir, alan
// salt okunur metne döner, ikinci tık ve 30 sn gizler; kopyala ekranda GÖSTERMEDEN panoya yazar,
// pano reddederse anahtar alanda seçilir; formun taslağı hiç değişmez; sökülünce iz kalmaz.
// Anahtar uydurma.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { settleUntil } from '@/test/actWait';
import type { AIKeyRevealTarget } from '@/lib/types';

const FAKE = 'ZQ7x-FAKE-not-a-real-key';
const m = vi.hoisted(() => ({
  role: 'admin' as string | undefined,
  revealAIKey: vi.fn(async (_t: unknown) => ({ apiKey: 'ZQ7x-FAKE-not-a-real-key' })),
}));
vi.mock('@/lib/api', () => ({ api: { revealAIKey: m.revealAIKey } }));
vi.mock('@/components/AuthProvider', () => ({ useAuthRole: () => m.role }));

import { AiKeyField, KEY_AUTO_HIDE_MS } from './AiKeyField';

const TARGET: AIKeyRevealTarget = { scope: 'profile', profile: 'side' };
let host: HTMLDivElement | null = null; let root: Root | null = null;
let changes: string[] = [];
const writeText = vi.fn(async (_s: string) => {});

function Harness({ stored, initial }: { stored: boolean; initial: string }) {
  const [v, setV] = useState(initial);
  return <AiKeyField label="API anahtarı" hint="Boş = mevcut anahtar korunur" target={TARGET} stored={stored}
    value={v} onChange={e => { changes.push(e.target.value); setV(e.target.value); }} />;
}
function render(stored = true, initial = ''): HTMLElement {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root!.render(<Harness stored={stored} initial={initial} />); });
  return host;
}
const unmount = () => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; };
beforeEach(() => {
  m.role = 'admin'; changes = [];
  m.revealAIKey.mockReset(); m.revealAIKey.mockImplementation(async () => ({ apiKey: FAKE }));
  writeText.mockReset(); writeText.mockImplementation(async () => {});
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
});
afterEach(() => { vi.useRealTimers(); unmount(); document.body.innerHTML = ''; });

const input = () => host!.querySelector<HTMLInputElement>('input')!;
const btn = (label: string) => host!.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
const SHOW = 'Kayıtlı anahtarı göster', HIDE = 'Anahtarı gizle', COPY = 'Kayıtlı anahtarı kopyala';
const click = (b: HTMLButtonElement | null) => { act(() => { b!.click(); }); };
// Sahte saat altında: tıklama + bekleyen söz zinciri (getir → göster) tek act içinde.
const clickFlush = async (b: HTMLButtonElement | null) => {
  await act(async () => { b!.click(); for (let i = 0; i < 12; i++) await Promise.resolve(); });
};

describe('AiKeyField — kayıtlı anahtar göster / kopyala', () => {
  it('admin değilse ya da kayıtlı anahtar yoksa düğme yok; alan bugünkü password alanı', () => {
    for (const role of ['editor', 'viewer', undefined]) {
      m.role = role;
      render(true);
      expect(btn(SHOW)).toBeNull();
      expect(btn(COPY)).toBeNull();
      expect(input().type).toBe('password');
      expect(input().value).toBe('');
      unmount();
    }
    m.role = 'admin';
    render(false);
    expect(btn(SHOW)).toBeNull();
    expect(btn(COPY)).toBeNull();
    expect(m.revealAIKey).not.toHaveBeenCalled();
  });

  it('göster: tıklanınca getirir, alanda gösterir; ikinci tık gizler; taslak değişmez', async () => {
    render(true, 'typed-draft');
    expect(m.revealAIKey).not.toHaveBeenCalled(); // tıklamadan önce istek yok
    click(btn(SHOW));
    await settleUntil(() => input().type === 'text', 'anahtar gösterildi');
    expect(m.revealAIKey).toHaveBeenCalledTimes(1);
    expect(m.revealAIKey).toHaveBeenCalledWith(TARGET);
    expect(input().value).toBe(FAKE);
    expect(input().readOnly).toBe(true);
    expect(btn(HIDE)!.getAttribute('aria-pressed')).toBe('true');

    click(btn(HIDE));
    expect(input().type).toBe('password');
    expect(input().readOnly).toBe(false);
    expect(input().value).toBe('typed-draft');
    expect(document.body.innerHTML).not.toContain(FAKE);
    expect(changes).toEqual([]); // gösterim formun taslağına yazmaz
    expect(m.revealAIKey).toHaveBeenCalledTimes(1);
  });

  it('30 sn sonra kendiliğinden gizlenir', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    render(true);
    await clickFlush(btn(SHOW));
    expect(input().value).toBe(FAKE);
    act(() => { vi.advanceTimersByTime(KEY_AUTO_HIDE_MS - 1); });
    expect(input().value).toBe(FAKE);
    act(() => { vi.advanceTimersByTime(1); });
    expect(KEY_AUTO_HIDE_MS).toBe(30_000);
    expect(input().type).toBe('password');
    expect(input().value).toBe('');
    expect(document.body.innerHTML).not.toContain(FAKE);
  });

  it('kopyala: ekranda göstermeden getirir ve panoya yazar', async () => {
    render(true);
    click(btn(COPY));
    await settleUntil(() => !!btn('Kopyalandı'), 'kopyalandı işareti');
    expect(m.revealAIKey).toHaveBeenCalledWith(TARGET);
    expect(writeText).toHaveBeenCalledWith(FAKE);
    expect(input().type).toBe('password');
    expect(input().value).toBe('');
    expect(document.body.innerHTML).not.toContain(FAKE);
  });

  it('pano reddederse anahtar alanda gösterilir ve seçilir', async () => {
    writeText.mockImplementation(async () => { throw new Error('NotAllowedError'); });
    render(true);
    click(btn(COPY));
    await settleUntil(() => input().type === 'text', 'yedek: anahtar gösterildi');
    expect(input().value).toBe(FAKE);
    expect(document.activeElement).toBe(input());
    expect(input().selectionStart).toBe(0);
    expect(input().selectionEnd).toBe(FAKE.length);
    expect(host!.textContent).toContain('Panoya yazılamadı');
    expect(btn('Kopyalandı')).toBeNull();
  });

  it('sunucu reddederse hata görünür, hiçbir şey gösterilmez', async () => {
    m.revealAIKey.mockImplementation(async () => { throw new Error('HTTP 404: {"error":"kayıtlı anahtar yok"}'); });
    render(true);
    click(btn(SHOW));
    await settleUntil(() => (host!.textContent ?? '').includes('kayıtlı anahtar yok'), 'hata metni');
    expect(input().type).toBe('password');
    expect(input().value).toBe('');
    click(btn(COPY));
    await settleUntil(() => m.revealAIKey.mock.calls.length === 2, 'ikinci istek');
    expect(writeText).not.toHaveBeenCalled();
  });

  it('sökülünce anahtar kalmaz; yeniden bağlanınca gizli başlar', async () => {
    render(true);
    click(btn(SHOW));
    await settleUntil(() => input().type === 'text', 'anahtar gösterildi');
    unmount();
    expect(document.body.innerHTML).not.toContain(FAKE);
    render(true);
    expect(input().type).toBe('password');
    expect(input().value).toBe('');
    expect(m.revealAIKey).toHaveBeenCalledTimes(1);
  });
  // v0.10.2539 — aynı alan başka bir kayıtlı sır için (DevOps PAT'i): fetcher + labels.
  it('fetcher verilirse değeri ondan getirir, düğmeler verilen adları taşır; revealAIKey çağrılmaz', async () => {
    const fetcher = vi.fn(async () => 'Vq3z-FAKE-not-a-real-pat');
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
    act(() => {
      root!.render(<AiKeyField label="PAT" stored value="" onChange={() => {}} fetcher={fetcher}
        labels={{ show: 'Kayıtlı PAT’i göster', hide: 'PAT’i gizle', copy: 'Kayıtlı PAT’i kopyala' }} />);
    });
    expect(btn(SHOW)).toBeNull();
    expect(fetcher).not.toHaveBeenCalled();
    click(btn('Kayıtlı PAT’i göster'));
    await settleUntil(() => input().type === 'text', 'PAT gösterildi');
    expect(input().value).toBe('Vq3z-FAKE-not-a-real-pat');
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(m.revealAIKey).not.toHaveBeenCalled();
    click(btn('PAT’i gizle'));
    expect(input().type).toBe('password');
    expect(document.body.innerHTML).not.toContain('Vq3z-FAKE');
    expect(btn('Kayıtlı PAT’i kopyala')).not.toBeNull();
  });
});
