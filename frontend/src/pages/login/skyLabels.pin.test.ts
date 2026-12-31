// Giriş gökyüzünde korunan operatör kararları (kaynak pinleri; saf davranış sky.test.ts'te).
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const src = readFileSync(resolve(__dirname, 'TopologyBackdrop.tsx'), 'utf8');

describe('giriş gökyüzü', () => {
  it('ad zemin renginde çerçeveyle çizilir (v0.10.1933)', () => {
    expect(src).toMatch(/strokeStyle = col\.bg/);
    expect(src).toContain('ctx.strokeText(text, x, y)');
  });
  // v0.10.2508 (operatör: "bir nokta seçilince bağlantılı olduklarının isimleri çıkmıyor").
  it('odaktaki yıldızın bağlıları adlarıyla yazılır (tam opak, yerleşimde önce)', () => {
    expect(src).toContain('const linked = new Set(hover >= 0 ? sparkTargets(g, hover) : [])');
    expect(src).toMatch(/pri = d\.i === hover \? 0 : linked\.has\(d\.i\) \? 1 :/);
    expect(src).toContain('now = i === hover || linked.has(i) ||');
  });
  // v0.10.2508 (operatör-raporlu: VDI'da patlatma çalışmıyor) — hareketsiz kipte big bang döngüyü başlatır.
  it('big bang hareketsiz kipte de döngüyü başlatır; klavye efektleri hareketi-azalt kipinde kapanmaz', () => {
    expect(src).toMatch(/bangHandler = \(\) => \{ bangT0 = [^;]+; start\(\); \}/);
    expect(src).toContain('loopNeeded(animated, sparks.length, orbit !== null, bangT0 >= 0)');
    expect(readFileSync(resolve(__dirname, 'LoginPage.tsx'), 'utf8')).toContain("const eggOn = bd.kind === 'canvas';");
  });
  it('açılış hareketi yok (v0.10.1938): takımyıldız ilk karede yerinde', () => {
    expect(src).not.toMatch(/introProgress|intro:/);
    expect(src).toContain('const k = dt > 0 ? Math.min(1, dt * 3) : 1;');
  });
});
