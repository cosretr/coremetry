// v0.10.1933 (operatörün mockup'ta seçtiği öneri: "etiket çerçevesi"): galaksi
// etiketleri zemin renginde çerçeveyle çizilir. Öneri 1 (merkez kartın dışında)
// REDDEDİLDİ — galaksi ortada kalır.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const src = readFileSync(resolve(__dirname, 'TopologyBackdrop.tsx'), 'utf8');

describe('login galaksisi etiketleri', () => {
  it('etiket zemin renginde çerçeveyle çizilir', () => {
    expect(src).toMatch(/strokeStyle = col\.bg/);
    expect(src).toContain('ctx.strokeText(text, x, y)');
  });
  it('galaksi merkezi ekranın ortası (kart dışına kaydırma yok)', () => {
    expect(src).toContain('cx: w / 2, cy: h / 2');
  });
  // v0.10.2508 (operatör: "bir nokta seçilince bağlantılı olduklarının isimleri çıkmıyor").
  it('odaktaki noktanın bağlıları adlarıyla yazılır (etiket kümesinden bağımsız, tam opak, yerleşimde önce)', () => {
    expect(src).toContain('const linked = new Set(hover >= 0 ? sparkTargets(g, hover) : [])');
    expect(src).toMatch(/pri = d\.i === hover \? 0 : linked\.has\(d\.i\) \? 1 : undefined/);
    expect(src).toContain('now = i === hover || linked.has(i) ||');
  });
  // v0.10.2508 (operatör-raporlu: VDI'da galaksi patlatma çalışmıyor) — hareketsiz kipte big bang döngüyü başlatır.
  it('big bang hareketsiz kipte de döngüyü başlatır; klavye efektleri hareketi-azalt kipinde kapanmaz', () => {
    expect(src).toMatch(/bangHandler = \(\) => \{ bangT0 = [^;]+; start\(\); \}/);
    expect(src).toContain('loopNeeded(animated, sparks.length, orbit !== null, bangT0 >= 0)');
    const page = readFileSync(resolve(__dirname, 'LoginPage.tsx'), 'utf8');
    expect(page).toContain("const eggOn = bd.kind === 'canvas';");
  });
  // v0.10.1938 (operatör: "açılış efekti olmasın, direkt açılsın") — 1936'nın açılış hareketi söküldü.
  it('açılış hareketi yok: galaksi doğrudan yerinde açılır', () => {
    expect(src).not.toMatch(/introProgress|intro:/);
  });
});
