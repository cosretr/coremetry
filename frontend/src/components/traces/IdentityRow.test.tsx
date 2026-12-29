// @vitest-environment jsdom
import '@/test/radixJsdom';
import { afterEach, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { IdentityRow } from './IdentityRow';
vi.mock('@/lib/i18n', async orig => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); document.body.innerHTML = ''; vi.restoreAllMocks(); });

it('alt satıra düşen çipler gizlenir, "+N" hepsini tam değeriyle listeler', async () => {
  vi.spyOn(HTMLElement.prototype, 'offsetTop', 'get').mockImplementation(function (this: HTMLElement) {
    return this.dataset.down ? 30 : 0;
  });
  const host = document.body.appendChild(document.createElement('div'));
  await act(async () => {
    root = createRoot(host);
    root.render(<IdentityRow>{full => <><i>a</i><i data-down="1">{full ? 'bbbb-tam' : 'bbbb'}</i></>}</IdentityRow>);
  });
  const more = host.querySelector<HTMLButtonElement>('[data-testid="trace-ids-more"]')!;
  expect(more.textContent).toBe('+1');
  expect([...host.querySelectorAll<HTMLElement>('i')].map(e => e.style.visibility)).toEqual(['', 'hidden']);
  await act(async () => { more.click(); });
  expect(document.body.textContent).toContain('bbbb-tam');
});

it('hepsi sığınca "+N" yok', async () => {
  const host = document.body.appendChild(document.createElement('div'));
  await act(async () => { root = createRoot(host); root.render(<IdentityRow>{() => <i>a</i>}</IdentityRow>); });
  expect(host.querySelector('button')).toBeNull();
});
