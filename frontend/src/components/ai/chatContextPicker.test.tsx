// @vitest-environment jsdom
//
// v0.10.2536 (chat audit §5) — bağlam şeridinde aralık / ortam seçicisi.
//   (1) saf: geçersiz kılma uygulaması (düz alan + sayfa ikizi, toMs temizlenir),
//       Problem penceresi kuralı, etiket, ekleme çipleri, seç / ✕ geçişleri,
//       sıfırlama (çıkarmalarla aynı yaşam döngüsü);
//   (2) öncelik: turun kendi penceresi (so.window) > seçici > ekran;
//   (3) bileşen: menü aç (fare + klavye), seç → isteğe giden bağlam; ✕ korunur;
//       ekleme çipi; tek ortamda menü yok.
// Adlar sentetik.
import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act, useState } from 'react';
import type { PageContext } from '@/lib/types';
import { cosreRequestContext } from '@/components/cosre/conversation/requestContext';
import { axeViolations } from '@/test/axe';
import { useShortcuts } from '@/lib/keyboard';
import { __resetEscLayers } from '@/lib/escLayer';
import { ChatContextBar } from './ChatContextBar';
import {
  CHAT_RANGE_PRESETS, applyContextExclusions, applyContextOverride, contextAddKeys, contextBarItems,
  pickContextEnv, pickContextRange, rangePresetChecked, rangePresetLabel, removeContextKey, shouldResetExclusions,
  type ChatContextOverride, type ChatRequestContext, type ContextEdit, type ContextKey,
} from './chatContextScope';

const page: PageContext = { page: 'service', path: '/service', service: 'svc-a', env: 'env-a', timeRange: { preset: '3h' } as PageContext['timeRange'] };
const screen: ChatRequestContext = { service: 'svc-a', env: 'env-a', rangeS: 10800, page, pinnedPage: { ...page } };
const none: ContextEdit = { excluded: new Set(), override: {} };
const sel = { profile: '', deep: false, code: false };

describe('applyContextOverride', () => {
  it('seçim yoksa aynı nesne', () => {
    expect(applyContextOverride(screen, {})).toBe(screen);
  });
  it('aralık: rangeS ayarlanır, toMs temizlenir, sayfa ve pin ikizi aynı önayar', () => {
    const c = applyContextOverride({ ...screen, toMs: 1_700_000_000_000 }, { range: '1h' });
    expect(c.rangeS).toBe(3600);
    expect(c.toMs).toBeUndefined();
    expect(c.page?.timeRange).toEqual({ preset: '1h' });
    expect(c.pinnedPage?.timeRange).toEqual({ preset: '1h' });
    expect(c.env).toBe('env-a');
  });
  it('ortam: düz alan + sayfa ikizi', () => {
    const c = applyContextOverride(screen, { env: 'env-b' });
    expect(c.env).toBe('env-b');
    expect(c.page?.env).toBe('env-b');
    expect(c.pinnedPage?.env).toBe('env-b');
    expect(c.rangeS).toBe(10800);
  });
  it('Problem penceresi açıkken aralık seçilirse Problem penceresi gitmez, seçilen aralık gider', () => {
    const prob: ChatRequestContext = { ...screen, problemWindow: true };
    expect(contextBarItems(prob).map(i => i.key)).toContain('problem');
    const c = applyContextOverride(prob, { range: '6h' });
    expect(c.problemWindow).toBe(false);
    expect(c.rangeS).toBe(21600);
    expect(contextBarItems(c).map(i => i.key)).toEqual(['service', 'env', 'range']);
    const body = cosreRequestContext(c, sel, 'neden?', undefined, false)!;
    expect(body.problemWindow).toBeUndefined();
    expect(body.rangeS).toBe(21600);
  });
  it('bilinmeyen önayar yok sayılır', () => {
    expect(applyContextOverride(screen, { range: 'x' }).rangeS).toBe(10800);
  });
});

describe('etiket ve menü', () => {
  it('önayarlar genel seçicinin alt kümesi, sırası ve etiketleri', () => {
    expect(CHAT_RANGE_PRESETS).toEqual(['15m', '1h', '3h', '6h', '24h', '7d']);
    expect(CHAT_RANGE_PRESETS.map(rangePresetLabel)).toEqual(['Son 15 dakika', 'Son 1 saat', 'Son 3 saat', 'Son 6 saat', 'Son 24 saat', 'Son 7 gün']);
  });
  it('işaretli satır: göreli + Problem kapalı + süre eşit', () => {
    expect(rangePresetChecked({ rangeS: 3600 }, '1h')).toBe(true);
    expect(rangePresetChecked({ rangeS: 3600, toMs: 1 }, '1h')).toBe(false);
    expect(rangePresetChecked({ rangeS: 3600, problemWindow: true }, '1h')).toBe(false);
  });
  it('ekleme çipleri: pencere / ortam yoksa; ortam için seçenek gerekir', () => {
    expect(contextAddKeys(contextBarItems(screen), 3)).toEqual([]);
    expect(contextAddKeys([], 3)).toEqual(['range', 'env']);
    expect(contextAddKeys([], 0)).toEqual(['range']);
    expect(contextAddKeys(contextBarItems({ problemWindow: true }), 0)).toEqual([]);
  });
});

describe('seç / ✕ / sıfırlama', () => {
  it('seçim çıkarılmış öğeyi geri getirir', () => {
    const ex = removeContextKey(none, 'range');
    expect(ex.excluded.has('range')).toBe(true);
    const p = pickContextRange(ex, '24h');
    expect(p.excluded.has('range')).toBe(false);
    expect(p.override).toEqual({ range: '24h' });
    const e = pickContextEnv(removeContextKey(p, 'env'), 'env-b');
    expect(e.excluded.has('env')).toBe(false);
    expect(e.override).toEqual({ range: '24h', env: 'env-b' });
  });
  it('✕ seçimi de düşürür; seçilmiş aralık ✕ → pencere tümüyle çıkar (Problem geri gelmez)', () => {
    const p = pickContextRange(none, '1h');
    const r = removeContextKey(p, 'range');
    expect(r.override).toEqual({});
    expect([...r.excluded].sort()).toEqual(['problem', 'range']);
    const c = applyContextExclusions(applyContextOverride({ ...screen, problemWindow: true }, r.override), r.excluded);
    expect(c.rangeS).toBeUndefined();
    expect(c.problemWindow).toBe(false);
    expect(contextAddKeys(contextBarItems(c), 1)).toEqual(['range']);
  });
  it('seçimsiz ✕ bugünkü gibi yalnız o öğeyi çıkarır', () => {
    expect([...removeContextKey(none, 'range').excluded]).toEqual(['range']);
    expect([...removeContextKey(none, 'service').excluded]).toEqual(['service']);
  });
  it('sıfırlama kuralı çıkarmalarla aynı (konuşma geçişi)', () => {
    expect(shouldResetExclusions('', 'c1')).toBe(false);
    expect(shouldResetExclusions('c1', 'c2')).toBe(true);
  });
});

describe('öncelik: so.window > seçici > ekran', () => {
  it('seçici ekranı ezer; turun penceresi seçiciyi ezer', () => {
    const picked = applyContextOverride(screen, { range: '15m' });
    expect(cosreRequestContext(screen, sel, 'q', undefined, false)!.rangeS).toBe(10800);
    expect(cosreRequestContext(picked, sel, 'q', undefined, false)!.rangeS).toBe(900);
    const turn = cosreRequestContext(picked, sel, 'q', { window: { rangeS: 7200, toMs: 1_700_000_000_000 } }, false)!;
    expect(turn.rangeS).toBe(7200);
    expect(turn.toMs).toBe(1_700_000_000_000);
  });
});

describe('ChatContextBar seçici', () => {
  let host: HTMLDivElement;
  let root: Root;
  beforeEach(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    __resetEscLayers();
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
  });
  afterEach(() => {
    act(() => root.unmount());
    host.remove();
    document.body.innerHTML = '';
  });

  let sent: ChatRequestContext | null = null;
  function Harness({ base, envs }: { base: ChatRequestContext; envs: string[] }) {
    useShortcuts([]); // keyboard.ts'in tek document dinleyicisi (Esc yığını)
    const [e, setE] = useState<ContextEdit>({ excluded: new Set<ContextKey>(), override: {} as ChatContextOverride });
    const req = applyContextExclusions(applyContextOverride(base, e.override), e.excluded);
    sent = req;
    return (
      <ChatContextBar items={contextBarItems(req)} onRemove={k => setE(p => removeContextKey(p, k))}
        picker={{ current: req, envOptions: envs, onPickRange: p => setE(x => pickContextRange(x, p)), onPickEnv: v => setE(x => pickContextEnv(x, v)) }} />
    );
  }
  const chip = (k: string) => host.querySelector<HTMLButtonElement>(`button[data-ctx-pick="${k}"]`);
  const menu = () => document.querySelector<HTMLElement>('[role="menu"]');

  it('aralık çipi menü açar, seçim isteğe gider; ✕ korunur ve ekleme çipi çıkar', async () => {
    act(() => root.render(<Harness base={screen} envs={['env-a', 'env-b']} />));
    expect(host.textContent).toContain('Son 3 saat');
    act(() => chip('range')!.click());
    expect(chip('range')!.getAttribute('aria-expanded')).toBe('true');
    expect([...menu()!.querySelectorAll('[role="menuitemradio"] .menuitem-label')].map(b => b.textContent)).toEqual(
      ['Son 15 dakika', 'Son 1 saat', 'Son 3 saat', 'Son 6 saat', 'Son 24 saat', 'Son 7 gün']);
    // Seçili satır ✓ ile işaretli (ekranın 3 saatlik penceresi artık listede).
    expect([...menu()!.querySelectorAll('[role="menuitemradio"][aria-checked="true"]')].map(b => b.textContent)).toEqual(['✓Son 3 saat']);
    expect(await axeViolations(document.body)).toEqual([]);
    act(() => menu()!.querySelector<HTMLButtonElement>('[data-range="1h"]')!.click());
    expect(menu()).toBeNull();
    expect(host.textContent).toContain('Son 1 saat');
    expect(sent!.rangeS).toBe(3600);
    expect(sent!.page?.timeRange).toEqual({ preset: '1h' });

    const x = host.querySelector<HTMLButtonElement>('button[aria-label="Son 1 saat bağlamını bu konuşmadan çıkar"]')!;
    act(() => x.click());
    expect(sent!.rangeS).toBeUndefined();
    const add = host.querySelector<HTMLButtonElement>('button[data-ctx-add][data-ctx-pick="range"]')!;
    expect(add.textContent).toContain('+ Zaman aralığı');
    act(() => add.click());
    act(() => menu()!.querySelector<HTMLButtonElement>('[data-range="7d"]')!.click());
    expect(sent!.rangeS).toBe(604800);
    expect(host.querySelector('[data-ctx-add]')).toBeNull();
  });

  it('klavye: ↓ açar, Esc kapatır ve odak çipe döner', () => {
    act(() => root.render(<Harness base={screen} envs={['env-a', 'env-b']} />));
    const c = chip('range')!;
    c.focus();
    act(() => { c.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true })); });
    expect(menu()).not.toBeNull();
    expect((document.activeElement as HTMLElement | null)?.getAttribute('role')).toBe('menuitemradio');
    act(() => { document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
    expect(menu()).toBeNull();
    expect(document.activeElement).toBe(c);
  });

  it('ortam menüsü: seçenekler, seçim düz alan + sayfa ikizi', () => {
    act(() => root.render(<Harness base={screen} envs={['env-a', 'env-b']} />));
    act(() => chip('env')!.click());
    expect(menu()!.querySelector('[data-env="env-a"]')!.getAttribute('aria-checked')).toBe('true');
    act(() => menu()!.querySelector<HTMLButtonElement>('[data-env="env-b"]')!.click());
    expect(host.textContent).toContain('Env: env-b');
    expect(sent!.env).toBe('env-b');
    expect(sent!.page?.env).toBe('env-b');
  });

  it('tek ortam: çip menüsüz (bugünkü gibi); çıkarılınca ekleme çipi doğrudan uygular', () => {
    act(() => root.render(<Harness base={screen} envs={['env-a']} />));
    expect(chip('env')).toBeNull();
    act(() => host.querySelector<HTMLButtonElement>('button[aria-label="Env: env-a bağlamını bu konuşmadan çıkar"]')!.click());
    const add = host.querySelector<HTMLButtonElement>('button[data-ctx-add][data-ctx-pick="env"]')!;
    expect(add.getAttribute('aria-haspopup')).toBeNull();
    act(() => add.click());
    expect(sent!.env).toBe('env-a');
  });

  it('Problem penceresi çipi aralık menüsü açar; seçim Problem penceresini bırakır', () => {
    act(() => root.render(<Harness base={{ ...screen, problemWindow: true }} envs={[]} />));
    expect(host.textContent).toContain('Problem penceresi');
    act(() => chip('range')!.click());
    act(() => menu()!.querySelector<HTMLButtonElement>('[data-range="24h"]')!.click());
    expect(host.textContent).not.toContain('Problem penceresi');
    expect(sent!.problemWindow).toBe(false);
    expect(sent!.rangeS).toBe(86400);
  });

  it('bağlam boşken (tam sayfa) şerit yalnız ekleme çipleriyle çizilir', () => {
    act(() => root.render(<Harness base={{ page: { page: 'cosre', path: '/cosre' } as PageContext }} envs={['env-a', 'env-b']} />));
    expect(host.querySelector('.cm-context-bar')).not.toBeNull();
    expect([...host.querySelectorAll('[data-ctx-add]')].map(b => b.textContent)).toEqual(['+ Zaman aralığı▾', '+ Ortam▾']);
  });
});
