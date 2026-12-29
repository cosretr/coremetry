// Tek bekleme dili: gecikmeler CSS'te, sayfa kendi soldurmasını yazmaz.
import { readdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const SRC = resolve(__dirname, '..');
const css = readFileSync(join(SRC, 'styles/globals.css'), 'utf8');

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap(e => {
    const p = join(dir, e.name);
    return e.isDirectory() ? files(p) : /\.tsx$/.test(e.name) && !/\.test\./.test(e.name) ? [p] : [];
  });
}

describe('soft-wait', () => {
  it('200 ms çizgi, 400 ms sonra 0.8', () => {
    expect(css).toMatch(/\.soft-wait\[aria-busy="true"\]::before \{[^}]*height: 2px;[^}]*wait-in 150ms 200ms both/);
    expect(css).toMatch(/\.soft-wait\[aria-busy="true"\] > \*,[^}]*opacity: \.8; transition-delay: 400ms/);
  });
  it('iskelet ve dönen halka da ilk 200 ms görünmez', () => {
    expect(css).toMatch(/skeleton-shimmer 1\.4s linear infinite, wait-in 150ms 200ms both/);
    expect(css).toMatch(/\.spinner \{[^}]*wait-in 150ms 200ms both/);
  });
  it('hareket azaltmada çizgi süpürmez', () => {
    const m = css.match(/@media \(prefers-reduced-motion: reduce\) \{ \.soft-wait[^}]*\}/)?.[0] ?? '';
    expect(m).toContain('background-size: 100% 100%');
    expect(m).not.toContain('wait-run');
  });
  it('sınıfı taşıyan her kap aria-busy de verir', () => {
    const bad = files(SRC).filter(f => {
      const s = readFileSync(f, 'utf8');
      const uses = (s.match(/['" ]soft-wait\b/g) ?? []).length;
      return uses > 0 && !s.includes('aria-busy=');
    });
    expect(bad).toEqual([]);
  });
  it('sayfa kendi soldurmasını yazmaz', () => {
    const bad = files(SRC).filter(f => /opacity: \w*([rR]efreshing|showingStale)\w* \?/.test(readFileSync(f, 'utf8')));
    expect(bad).toEqual([]);
  });
});
