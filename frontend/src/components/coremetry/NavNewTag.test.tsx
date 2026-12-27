// @vitest-environment jsdom
// NavNewTag — 2026-12-20: menü "Yeni" etiketi tarihe bağlı; tarihten önce
// görünür, sonra kendiliğinden kalkar. Daraltılmış menüde nokta.
import { describe, it, expect, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { NavNewTag } from './NavNewTag';
import { isNavNew } from '@/lib/navNew';

const UNTIL = '2027-01-20';
const BEFORE = Date.parse('2027-01-19T23:59:00Z');
const AFTER = Date.parse('2027-01-20T00:00:00Z');

let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); root = null; document.body.innerHTML = ''; });
function render(el: React.ReactElement): HTMLElement {
  const host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => root!.render(el));
  return host;
}

describe('isNavNew', () => {
  it('tarihten önce evet, tarihte ve sonra hayır', () => {
    expect(isNavNew(UNTIL, BEFORE)).toBe(true);
    expect(isNavNew(UNTIL, AFTER)).toBe(false);
    expect(isNavNew(UNTIL, AFTER + 86_400_000)).toBe(false);
  });
  it('tarih yok / geçersiz → hayır', () => {
    expect(isNavNew(undefined, BEFORE)).toBe(false);
    expect(isNavNew('', BEFORE)).toBe(false);
    expect(isNavNew('20-01-2027', BEFORE)).toBe(false);
  });
});

describe('NavNewTag', () => {
  it('tarihten önce metin etiketi (sayaç rozeti sınıfı DEĞİL)', () => {
    const h = render(<NavNewTag newUntil={UNTIL} nowMs={BEFORE} />);
    const tag = h.querySelector('[data-testid="nav-new"]')!;
    expect(tag).not.toBeNull();
    expect(tag.className).toBe('nav-new');
    expect(tag.textContent).toMatch(/^(Yeni|New)$/);
    expect(tag.getAttribute('title')).toBeTruthy();
  });
  it('tarihten sonra hiçbir şey çizilmez', () => {
    const h = render(<NavNewTag newUntil={UNTIL} nowMs={AFTER} />);
    expect(h.querySelector('[data-testid="nav-new"]')).toBeNull();
    expect(h.innerHTML).toBe('');
  });
  it('daraltılmış menü: metinsiz nokta, ekran okuyucudan gizli (ad bağlantının aria-label’ında)', () => {
    const h = render(<NavNewTag newUntil={UNTIL} nowMs={BEFORE} collapsed />);
    const dot = h.querySelector('[data-testid="nav-new"]')!;
    expect(dot.className).toBe('nav-new-dot');
    expect(dot.getAttribute('aria-hidden')).toBe('true');
    expect(dot.textContent).toBe('');
  });
});

describe('Sidebar — External ve Host girişleri "Yeni" taşır', () => {
  const src = readFileSync(resolve(__dirname, '../Sidebar.tsx'), 'utf8');
  it('Host\'lar menüde, newUntil ile (operatör 2026-12-25)', () => {
    expect(src).toMatch(/\{ href: '\/hosts',\s+label: 'nav\.hosts',\s+icon: HardDrive, newUntil: '2027-01-25' \}/);
  });
  it('Profiling menüde, newUntil ile (operatör 2026-12-27)', () => {
    expect(src).toMatch(/\{ href: '\/profiling',\s+label: 'nav\.profiling',\s+icon: Flame, newUntil: '2027-01-27' \}/);
  });
  it('External menüde, newUntil ile', () => {
    expect(src).toMatch(/\{ href: '\/external',\s+label: 'nav\.external',\s+icon: Globe, newUntil: '2027-01-20' \}/);
  });
  it('daraltılmış bağlantı adı "Yeni"yi söyler (title + aria-label)', () => {
    expect(src).toContain("aria-label={isNavNew(n.newUntil) ? navTitle(n) : undefined}");
    expect(src).toContain('<NavNewTag newUntil={n.newUntil} collapsed />');
  });
});
