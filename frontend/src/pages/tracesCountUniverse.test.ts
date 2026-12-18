// v0.10.520 — operatör (prod): "2.4M span diyor ama 5 trace getirdi; 10,000+
// demesine rağmen diğer trace'ler gelmiyor." Sayım isteği `search`i
// taşımıyordu: sayım servisin tüm evrenini sayıp "10,000+" basarken liste
// aramayla 5 trace buluyordu (v0.9.638 "sayım listeyle AYNI evreni sayar"
// sözleşmesinin ihlali). Kaynak pinleri: sayım aramayı taşır, effect
// bağımlılığında; liste son sayfadaysa kesin toplam listeden.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const src = readFileSync(resolve(__dirname, './Traces.tsx'), 'utf8');
const line = readFileSync(resolve(__dirname, './traces/TraceCountLine.tsx'), 'utf8');
const cat = readFileSync(resolve(__dirname, '../lib/i18n.tr.ts'), 'utf8'); // v0.10.2314

describe('/traces sayımı listeyle aynı evren', () => {
  it('sayım isteği search taşır ve effect search değişince yeniden koşar', () => {
    const i = src.indexOf('api.tracesCount({');
    expect(i).toBeGreaterThan(0);
    const call = src.slice(i, src.indexOf('}, ctl.signal)', i));
    expect(call).toContain('search: effectiveTraceSearch(filter)'); // v0.10.523 tek terim
    expect(call).toContain('service: filter.service || undefined');
    expect(call).toContain('filters: advGroupParam ? undefined');
    const deps = src.slice(src.indexOf('}, [view, listRangeNs', i), src.indexOf(']);', src.indexOf('}, [view, listRangeNs', i)));
    expect(deps).toContain('filter.search');
    // v0.10.1423 — kimlik kutusu kalktı; kimlik `search` terimi (yukarıda).
    expect(deps).not.toContain('filter.traceId');
  });
  it('liste bitmişse (hasMore=false) kesin toplam listeden; sayılamıyor metni yalnız devam eden listede', () => {
    // 2026-12-18 — satır TraceCountLine'a taşındı (span sayısı eklendi); dallar aynı.
    expect(src).toContain('<TraceCountLine countRes={countRes} rows={traces} page={page} hasMore={hasMore} lang={lang} />');
    expect(line).toContain("if (countRes?.reason && !hasMore) {");
    expect(line).toContain("{tf('trc.count.traces', lang, { n: count(page * PAGE_SIZE + rows.length, lang) })}");
    // v0.10.2314 — metin katalogda (trc.count.noTotal); TR değeri aynen.
    expect(line).toContain("{tf('trc.count.showingTraces', lang, { n: showing })}{pagePart(false)}{tl('trc.count.noTotal', lang)}");
    expect(cat).toContain("'trc.count.noTotal': ' · toplam sayılamıyor',");
  });
});

// v0.10.522 — teşhis (explain) linki dolu listede de (admin): operatör dolu
// sayfada explain'e ulaşamadı ("steps rows göremedim"); link yalnız boş
// sonuç bileşenindeydi.
describe('/traces teşhis linki', () => {
  it('sonuç bilgisinde (FAZ 4: Pager extras → ListPage resultInfo) explainHref varsa "teşhis" linki; boş sonuç bileşeninde de kalır', () => {
    // Liste şablonu FAZ 4 — sayım + teşhis linki + rozetler Pager'ın `extras`
    // yuvasından `const resultInfo = …` düğümüne taşındı; sınır düğümün kapanışı.
    const i = src.indexOf('const resultInfo = ');
    expect(i).toBeGreaterThan(0);
    const close = src.indexOf('\n  );\n', i);
    expect(close, 'resultInfo düğümünün kapanışı bulunamadı').toBeGreaterThan(i);
    const extras = src.slice(i, close);
    expect(src).toContain(': resultInfo}'); // inceltme notu varsa önüne eklenir
    expect(extras).toContain('{explainHref && (');
    // v0.10.2314 — link metinleri katalogda (trc.explain / trc.explainLink); TR değerleri aynen.
    expect(extras).toContain(">{tl('trc.explain', lang)}</a>");
    expect(src).toContain("{tl('trc.explainLink', lang)}");
    expect(cat).toContain("'trc.explain': 'teşhis',");
    expect(cat).toContain("'trc.explainLink': 'Teşhis (explain) →',");
  });
});
