// @vitest-environment jsdom
//
// O16: Radix `asChild` tetikleyicisi ui/Button ve ui/IconButton'a `data-slot` damgalıyordu;
// tokens.css shadcn sıfırlaması (button[data-slot]) kenarlığı ve iç boşluğu siliyordu.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, it } from 'vitest';
import { useDocumentLang } from '@/lib/i18n';
import { Button } from './Button';
import { IconButton } from './IconButton';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

function Probe() {
  useDocumentLang();
  const slot = { 'data-slot': 'popover-trigger', 'data-state': 'closed' };
  return <><Button variant="ghost" {...slot}>Diğer</Button><IconButton {...slot} aria-label="Menü" icon={<i />} /></>;
}

it('tetikleyici damgası DOM\'a yazılmaz, öteki tetikleyici öznitelikleri kalır; <html lang> seçili dil', () => {
  localStorage.setItem('coremetry.lang', 'tr');
  const host = document.createElement('div');
  const root = createRoot(host);
  act(() => { root.render(<Probe />); });
  const b = [...host.querySelectorAll('button')];
  expect(b.map(x => x.hasAttribute('data-slot'))).toEqual([false, false]);
  expect(b.map(x => x.getAttribute('data-state'))).toEqual(['closed', 'closed']);
  expect(document.documentElement.lang).toBe('tr');
  act(() => { root.unmount(); });
});
