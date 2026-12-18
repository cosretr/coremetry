// @vitest-environment jsdom
//
// useScopedPin — FocusedNeighborhood'un düğüm pin'i (pin toplanması, operatör
// 2026-12-18). Odak ya da hop değişince ve sabitlenen düğüm graftan çıkınca pin
// AYNI render'da düşer: ilk boyamada bayat pin (toplanmış yerleşim) görünmez,
// düğüm sonraki bir tazelemede geri gelse de pin kendiliğinden dönmez.
import { describe, it, expect, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { useScopedPin } from './FocusedNeighborhood';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const seen: (string | null)[] = [];
let setter: ((u: string | null) => void) | null = null;
function Probe({ scope, present }: { scope: string; present: string[] | null }) {
  const [pin, setPin] = useScopedPin(scope, present ? (id => present.includes(id)) : null);
  setter = setPin;
  seen.push(pin);
  return null;
}
let root: Root | null = null;
const host = document.createElement('div');
const render = (scope: string, present: string[] | null) => act(() => { (root ??= createRoot(host)).render(<Probe scope={scope} present={present} />); });
afterEach(() => { act(() => { root?.unmount(); }); root = null; seen.length = 0; });

describe('useScopedPin', () => {
  it('kapsam (odak / hop) değişince ilk render\'da bile pin yok', () => {
    render('content-api|2', ['offer-api']);
    act(() => setter!('offer-api'));
    expect(seen.at(-1)).toBe('offer-api');
    seen.length = 0;
    render('content-api|1', ['offer-api']); // hop değişimi
    expect(seen).not.toContain('offer-api');
    render('offer-api|1', ['offer-api']);
    expect(seen).not.toContain('offer-api');
  });
  it('sabitlenen düğüm graftan çıkınca pin düşer; düğüm geri gelince pin geri gelmez', () => {
    render('content-api|2', ['offer-api', 'rules-engine']);
    act(() => setter!('rules-engine'));
    render('content-api|2', ['offer-api']);
    expect(seen.at(-1)).toBeNull();
    render('content-api|2', ['offer-api', 'rules-engine']);
    expect(seen.at(-1)).toBeNull();
  });
  it('veri yokken (yükleniyor) pin korunur', () => {
    render('content-api|2', ['offer-api']);
    act(() => setter!('offer-api'));
    render('content-api|2', null);
    expect(seen.at(-1)).toBe('offer-api');
  });
});
