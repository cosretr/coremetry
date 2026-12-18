// traceIdJump.test.ts — v0.10.1423 (operatör, prod Traces ekranı: "Sağ üst
// köşedeki trace ID / function ID kısmına gerek yok artık. Search'ten zaten
// aranabiliyor."). Kutu kalktı; operasyon kutusu 32-hex trace id'ye atlar,
// function_id gibi kimlikleri arar. Eski `?traceId=` derin bağlantıları bir
// kez yönlenir ve param düşer. Saf çekirdek + kablolama pinleri; gerçek sayfa
// montajı: pages/Traces.traceIdBox.test.tsx.

import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { legacyTraceIdRedirect, traceIdJump } from './traceIdJump';

const HEX = '0af7651916cd43dd8448eb211c80319c';

describe('traceIdJump', () => {
  it('tam 32-hex → küçük harfli id (kırpılır)', () => {
    expect(traceIdJump(HEX)).toBe(HEX);
    expect(traceIdJump(`  ${HEX.toUpperCase()} `)).toBe(HEX);
  });
  it('32-hex olmayan her şey → null (kimlik / operasyon / önek / boş)', () => {
    expect(traceIdJump('KYC-ID-42')).toBeNull();
    expect(traceIdJump('GET /cart')).toBeNull();
    expect(traceIdJump(HEX.slice(0, 31))).toBeNull();
    expect(traceIdJump(HEX + '0')).toBeNull();
    expect(traceIdJump('g'.repeat(32))).toBeNull();
    expect(traceIdJump('')).toBeNull();
    expect(traceIdJump(undefined)).toBeNull();
  });
});

describe('legacyTraceIdRedirect — eski ?traceId= bir kez yönlenir', () => {
  it('param yoksa null (yönlendirme yok)', () => {
    expect(legacyTraceIdRedirect('')).toBeNull();
    expect(legacyTraceIdRedirect('?service=checkout&search=x')).toBeNull();
  });
  it('32-hex → /trace?id=… (sayfa range taşınır)', () => {
    expect(legacyTraceIdRedirect(`?traceId=${HEX.toUpperCase()}&range=1h&service=checkout`))
      .toBe(`/trace?id=${HEX}&range=1h`);
    expect(legacyTraceIdRedirect(`?traceId=${HEX}`)).toBe(`/trace?id=${HEX}`);
  });
  it('kimlik → ?search= (ham hâli, harf korunur); diğer paramlar sırasıyla kalır', () => {
    expect(legacyTraceIdRedirect('?service=checkout&traceId=Kyc-ID-42&range=3h'))
      .toBe('/traces?service=checkout&range=3h&search=Kyc-ID-42');
  });
  it('arama zaten doluysa o kazanır; kimlik yalnız düşer', () => {
    expect(legacyTraceIdRedirect('?search=timeout&traceId=KYC-ID-42')).toBe('/traces?search=timeout');
  });
  it('boş ?traceId= yalnız düşer', () => {
    expect(legacyTraceIdRedirect('?traceId=&service=a')).toBe('/traces?service=a');
    expect(legacyTraceIdRedirect('?traceId=')).toBe('/traces');
  });
  it('sonuç bir daha yönlenmez (tek seferlik)', () => {
    const next = legacyTraceIdRedirect('?traceId=KYC-ID-42')!;
    expect(legacyTraceIdRedirect(next.slice(next.indexOf('?')))).toBeNull();
  });
});

describe('kablolama (Traces.tsx)', () => {
  const src = readFileSync(resolve(__dirname, '../Traces.tsx'), 'utf8');
  it('Trace ID kutusu ve durumu yok', () => {
    expect(src).not.toMatch(/className="trace-lookup"/);
    expect(src).not.toContain('Trace ID veya function_id…');
    expect(src).not.toMatch(/draft\.traceId|filter\.traceId/);
    expect(src).not.toMatch(/\['traceId',/);
  });
  // Filtre çubuğu FAZ 3 — apply en son TASLAĞI okur. 2026-12-18: seçim anında
  // uygular (commitDraft); atlayış yalnız Ara'da ya da yeni yazılan terimde.
  it('apply operasyon kutusunun terimini atlayış için okur', () => {
    expect(src).toContain('const tid = traceIdJump(d.basic.search);');
    expect(src).toMatch(/if \(tid && \(!commit \|\| d\.basic\.search !== cur\.filter\.search\)\) \{ navigate\(traceHref\(tid, \{ pageRange: range \}\)\); return; \}/);
  });
  // FAZ 3 — operasyon kutusu "Operasyon" yuvasında (pages/traces/TracesFilterRow).
  it('operasyon yuvası yazılanı search’e, seçileni op’a yazar; 32 hane anında trace’e gider', () => {
    const row = readFileSync(resolve(__dirname, 'TracesFilterRow.tsx'), 'utf8');
    expect(row).toContain("onPick={v => { onDraft(d => patchBasic(d, { op: v, search: '' })); setOpen(null); }}");
    expect(row).toContain("onDraft(d => patchBasic(d, { search: q, op: '' }));");
    expect(row).toMatch(/const tid = traceIdJump\(q\);\s*if \(tid\) \{ p\.onTraceJump\(tid\); return; \}/);
    expect(row).toContain("placeholder={tl('tracesP.slot.opSearch', lang)}");
  });
  it('sarmalayıcı eski paramı iç sayfa monte olmadan, replace ile yönlendirir', () => {
    expect(src).toContain('const legacy = legacyTraceIdRedirect(search);');
    expect(src).toContain('if (legacy) return <Navigate to={legacy} replace />;');
  });
});
