// v1.0.63: otomatik yenilemede çalışma zamanı kartları bir an kayboluyor, sayfa zıplıyordu.
// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useHeldQueries } from './useHeldQueries';

type Q = { isPending: boolean; isError?: boolean; data?: string };
const ok = (data: string): Q => ({ isPending: false, data });
const wait: Q = { isPending: true };
let root: Root;
let out: Q[] = [];
function Probe(p: { qs: Q[]; subject: string; from: number; to: number; each?: boolean }) {
  out = useHeldQueries(p.qs, p.subject, p.from, p.to, p.each);
  return null;
}
const show = (qs: Q[], from = 0, to = 100, subject = 'a', each = false) =>
  act(() => root.render(<Probe qs={qs} subject={subject} from={from} to={to} each={each} />));
const data = () => out.map(q => q.data);

beforeEach(() => { vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true); root = createRoot(document.createElement('div')); });
afterEach(() => { act(() => root.unmount()); vi.unstubAllGlobals(); });

it('ilk okumada tutulan veri yok: bekliyor görünür', () => {
  show([wait, wait]);
  expect(out.every(q => q.isPending)).toBe(true);
});

it('pencere kayınca eski cevap durur, hepsi gelince birlikte yenilenir', () => {
  show([ok('1'), ok('2')]);
  show([wait, wait], 10, 110);
  expect(data()).toEqual(['1', '2']);
  show([ok('3'), wait], 10, 110);
  expect(data()).toEqual(['1', '2']);
  show([ok('3'), ok('4')], 10, 110);
  expect(data()).toEqual(['3', '4']);
});

it('each: her satır kendi cevabı gelince yenilenir', () => {
  show([ok('1'), ok('2')], 0, 100, 'a', true);
  show([ok('3'), wait], 10, 110, 'a', true);
  expect(data()).toEqual(['3', '2']);
});

it('aralık gerçekten değişince ya da konu değişince eski veri taşınmaz', () => {
  show([ok('1')]);
  show([wait], 0, 1000);
  expect(out[0].isPending).toBe(true);
  show([wait], 0, 100, 'b');
  expect(out[0].isPending).toBe(true);
});

it('yenileme hata verirse hata görünür, eski veri arkasına saklanmaz', () => {
  show([ok('1')]);
  show([{ isPending: false, isError: true }], 10, 110);
  expect(out[0].isError).toBe(true);
});
