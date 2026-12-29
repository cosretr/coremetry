// @vitest-environment jsdom
// Seçim yalnız j/k ve tık ile değişir; üzerine gelmek seçim değildir.
import { readdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { selectOnClick, useTableNav } from './useTableNav';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
Element.prototype.scrollIntoView = function noop() {};

const ROWS = ['a', 'b', 'c'];
let selected: Record<string, number> = {};
function T({ id }: { id: string }) {
  const nav = useTableNav(ROWS, { pageId: id });
  selected[id] = nav.selected;
  return <table><tbody>{ROWS.map((r, i) => (
    <tr key={r} id={`${id}-${r}`} data-table-id={id} data-row-idx={i} {...selectOnClick(nav, i)}><td><i onClick={e => e.stopPropagation()}>{r}</i><button type="button">x</button></td></tr>
  ))}</tbody></table>;
}
let host: HTMLDivElement; let root: Root;
beforeEach(() => {
  selected = {};
  host = document.createElement('div'); document.body.appendChild(host);
  root = createRoot(host);
  act(() => root.render(<><T id="t1" /><T id="t2" /></>));
});
afterEach(() => { act(() => root.unmount()); host.remove(); });
const fire = (el: Element, type: string) => act(() => { el.dispatchEvent(new MouseEvent(type, { bubbles: true })); });

describe('satır seçimi', () => {
  it('üzerine gelmek seçmez', () => {
    fire(host.querySelector('#t1-b')!, 'mouseover');
    expect(selected.t1).toBe(-1);
  });
  it('tık yalnız kendi tablosunda seçer; satır içi stopPropagation kesmez', () => {
    fire(host.querySelector('#t1-b i')!, 'click');
    expect(selected).toEqual({ t1: 1, t2: -1 });
  });
  it('satır içi düğme satırı seçmez', () => {
    fire(host.querySelector('#t1-b button')!, 'click');
    expect(selected.t1).toBe(-1);
  });
  it('hiçbir sayfa hover ile seçmez ya da veri ön yüklemez', () => {
    const files = (d: string): string[] => readdirSync(d, { withFileTypes: true }).flatMap(e =>
      e.isDirectory() ? files(join(d, e.name)) : /\.tsx$/.test(e.name) && !/\.test\./.test(e.name) ? [join(d, e.name)] : []);
    const bad = files(resolve(__dirname, '..')).filter(f => /onMouseEnter=\{[^}]{0,80}(nav\.setSelected|tableNav\.setSelected|prefetch|api\.)/i.test(readFileSync(f, 'utf8')));
    expect(bad).toEqual([]);
  });
});
