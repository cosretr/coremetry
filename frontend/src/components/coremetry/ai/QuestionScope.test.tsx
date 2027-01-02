// @vitest-environment jsdom
//
// QuestionScope: yazma kutusundaki "Soru kapsamı" düğmesi ve listesi (operatör onayı 2027-01-02).
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type { ContextBarItem } from '@/components/ai/chatContextScope';
import { scopeSummary } from '@/components/ai/chatContextScope';
import { topEscLayer } from '@/lib/escLayer';
import { QuestionScope, type QuestionScopeProps } from './QuestionScope';

const ITEMS: ContextBarItem[] = [
  { key: 'explain', label: '✨ trace 0af76519…', title: 'Takip soruları bu açıklamaya bağlanır' },
  { key: 'env', label: 'Env: int', title: 'Ortam argümanı' },
  { key: 'range', label: 'Ekran: Son 3 saat', title: 'Aralık' },
  { key: 'trace', label: 'Trace: 0af76519…', title: 'Seçili trace 0af76519ff' },
];

let host: HTMLDivElement;
let root: Root;
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
});
afterEach(async () => { await act(async () => root.unmount()); host.remove(); vi.unstubAllGlobals(); });

const picker = () => ({ current: { rangeS: 10800, env: 'int' }, envOptions: ['int', 'prod'], onPickRange: vi.fn(), onPickEnv: vi.fn() });
const draw = async (p: Partial<QuestionScopeProps> = {}) => {
  const props: QuestionScopeProps = { items: ITEMS, onRemove: vi.fn(), picker: picker(), ...p };
  await act(async () => root.render(<QuestionScope {...props} />));
  return props;
};
const trigger = () => host.querySelector<HTMLButtonElement>('[data-question-scope]')!;
const pop = () => document.querySelector<HTMLElement>('[data-question-scope-list]');
const open = async () => { await act(async () => { trigger().click(); }); await act(async () => { await new Promise(r => setTimeout(r, 5)); }); };

describe('scopeSummary', () => {
  it('seçili içeriği yazar; açıklanan trace ile seçili trace aynıysa tek parça', () => {
    expect(scopeSummary(ITEMS)).toBe('bu trace · son 3 saat · int');
  });
  it('farklı trace ikisini de yazar; konuşma penceresi varken ekran aralığı adıyla', () => {
    expect(scopeSummary([ITEMS[0], { ...ITEMS[3], label: 'Trace: bbbb0000…' }])).toBe('açıklama: trace 0af76519… · trace bbbb0000…');
    expect(scopeSummary([{ key: 'conv', label: 'Konuşma: son 1 saat', title: '' }, ITEMS[2]])).toBe('konuşma: son 1 saat · ekran: son 3 saat');
  });
  it('açıklama yazılırken de "bu trace": yazı akış sırasında değişmez', () => {
    const before = ITEMS.slice(1);
    expect(scopeSummary(before, '✨ trace 0af76519…')).toBe(scopeSummary(ITEMS));
    expect(scopeSummary(before)).toBe('trace 0af76519… · son 3 saat · int');
    expect(scopeSummary(before, '✨ trace bbbb0000…')).toBe('trace 0af76519… · son 3 saat · int');
  });
  it('servis adı ve ortam önekleri düşer', () => {
    expect(scopeSummary([{ key: 'service', label: 'Servis: api · GET /x', title: '' }, ITEMS[1]])).toBe('api · GET /x · int');
  });
});

describe('QuestionScope', () => {
  it('düğme kapsamı yazar; açılınca odak listeye girer, Escape kapatır ve odak düğmeye döner', async () => {
    await draw();
    expect(trigger().textContent).toBe('Soru kapsamıbu trace · son 3 saat · int');
    trigger().focus();
    await open();
    expect(pop()).not.toBeNull();
    expect(pop()!.contains(document.activeElement)).toBe(true);
    // Uygulamada Escape'i kabuğun tek dinleyicisi (keyboard.ts) en üst katmana verir; burada o çağrı yapılır.
    await act(async () => { topEscLayer()!(); });
    expect(pop()).toBeNull();
    await act(async () => { await new Promise(r => setTimeout(r, 5)); });
    expect(document.activeElement).toBe(trigger());
  });

  it('iki trace satırının farkı yazılı; çıkarma düğmesi adıyla çağırır', async () => {
    const p = await draw();
    await open();
    expect(pop()!.textContent).toContain('Bu açıklama');
    expect(pop()!.textContent).toContain('Takip soruları aynı kanıta bağlanır');
    expect(pop()!.textContent).toContain('"Bu trace" diye sorulan kayıt');
    await act(async () => { pop()!.querySelector<HTMLButtonElement>('button[aria-label="Trace: 0af76519… bağlamını bu konuşmadan çıkar"]')!.click(); });
    expect(p.onRemove).toHaveBeenCalledWith('trace');
    expect(pop()).not.toBeNull();
  });

  it('aralık ve ortam listeden seçilir', async () => {
    const pk = picker();
    await draw({ picker: pk });
    await open();
    await act(async () => { pop()!.querySelector<HTMLButtonElement>('[data-ctx-pick="range"]')!.click(); });
    expect(pop()!.querySelector('[data-range="3h"]')!.getAttribute('aria-checked')).toBe('true');
    await act(async () => { pop()!.querySelector<HTMLButtonElement>('[data-range="1h"]')!.click(); });
    expect(pk.onPickRange).toHaveBeenCalledWith('1h');
    await act(async () => { pop()!.querySelector<HTMLButtonElement>('[data-ctx-pick="env"]')!.click(); });
    await act(async () => { pop()!.querySelector<HTMLButtonElement>('[data-env="prod"]')!.click(); });
    expect(pk.onPickEnv).toHaveBeenCalledWith('prod');
  });

  it('olmayan aralık ve ortam eklenir; sayfa sabitlenir, sabit bağlam düğmede yazar', async () => {
    const pin = { pinned: null, page: { page: 'service', path: '/service', service: 'api' }, setPinned: vi.fn() } as unknown as NonNullable<QuestionScopeProps['pin']>;
    await draw({ items: [], pin });
    await open();
    expect([...pop()!.querySelectorAll('[data-ctx-add]')].map(b => b.getAttribute('data-ctx-pick'))).toEqual(['range', 'env']);
    await act(async () => { pop()!.querySelector<HTMLButtonElement>('[data-ctx-pin]')!.click(); });
    expect(pin.setPinned).toHaveBeenCalledWith(pin.page);
    await draw({ items: [], pin: { ...pin, pinned: pin.page } });
    expect(trigger().textContent).toContain('sabit: service · api');
    await act(async () => { pop()!.querySelector<HTMLButtonElement>('button[aria-label="Sabitlemeyi kaldır"]')!.click(); });
    expect(pin.setPinned).toHaveBeenLastCalledWith(null);
  });
});
