// İlişkiler çizimi (.svc-flow): telefon kuralları masaüstünün :has(...) seçicisiyle
// aynı olmalı. Daha hafif seçici top / width'i ezemiyor, çizgi servis adının üstünden geçiyordu.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const css = readFileSync(resolve(__dirname, 'globals.css'), 'utf8');
const UP = '.svc-flow:has(.svc-flow__list--up) .svc-flow__self::before';
const DOWN = '.svc-flow:has(.svc-flow__list--down) .svc-flow__self::after';

describe('.svc-flow', () => {
  it('telefon bloğundaki servis kolları masaüstü seçicisini kullanır', () => {
    const at = css.indexOf('  .svc-flow { display: flex; flex-direction: column;');
    const phone = css.slice(at, css.indexOf('\n}', at));
    expect(at).toBeGreaterThan(-1);
    expect(phone).toContain(`${UP}, ${DOWN} {`);
    expect(phone).toContain(`${UP} { top: -22px; }`);
    expect(phone).toContain(`${DOWN} { top: calc(100% + 4px); }`);
    expect(phone).not.toMatch(/\.svc-flow \.svc-flow__self::(before|after)/);
  });
  it('komşu adı kesilmez, sarar', () => {
    const name = /^\.svc-flow__name \{([^}]*)\}/m.exec(css)![1];
    expect(name).toContain('overflow-wrap: anywhere');
    expect(name).not.toContain('ellipsis');
  });
});
