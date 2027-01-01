// @vitest-environment jsdom
//
// 2026-12-18 — /traces sonuç satırı trace sayısının yanında span sayısını da
// yazar. Her durum: kesin toplam, tavan, sayılamıyor (reason), liste bitti,
// sayım yolda, eski sunucu (spans alanı yok), TR ve EN.
import { describe, it, expect } from 'vitest';
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { TraceCountLine } from './TraceCountLine';
import { pageSpanSum, realSpanTotal } from './traceCountSpans';
import type { TraceCountResponse } from '@/lib/types';
import type { Lang } from '@/lib/i18n';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const rows = [{ spanCount: 1000 }, { spanCount: 240 }];

function render(countRes: TraceCountResponse | null, lang: Lang, opts: { page?: number; hasMore?: boolean; rs?: typeof rows } = {}) {
  const host = document.createElement('div');
  document.body.appendChild(host);
  const root = createRoot(host);
  act(() => root.render(
    <TraceCountLine countRes={countRes} rows={opts.rs ?? rows} page={opts.page ?? 0} hasMore={opts.hasMore ?? true} lang={lang} />));
  const text = host.textContent ?? '';
  const spanTitle = host.querySelector('[data-trace-count-spans]')?.getAttribute('title') ?? null;
  const kind = host.querySelector('[data-trace-count-spans]')?.getAttribute('data-trace-count-spans') ?? null;
  act(() => root.unmount());
  host.remove();
  return { text, spanTitle, kind };
}

describe('TraceCountLine', () => {
  it('kesin toplam: trace sayısı tam, span kısa biçim, kesin değer title\'da', () => {
    const en = render({ value: 12345, atLeast: false, spans: 345000 }, 'en');
    expect(en.text).toBe('12,345 traces · 345.0K spans');
    expect(en.kind).toBe('total');
    expect(en.spanTitle).toBe('345,000 spans in the counted traces.');
    const tr = render({ value: 12345, atLeast: false, spans: 345000 }, 'tr');
    expect(tr.text).toBe('12.345 trace · 345,0 bin span');
    expect(tr.spanTitle).toBe('Sayılan trace\'lerdeki span sayısı: 345.000.');
  });

  it('tavan: span sayısı yalnız sayılanların, "+" taşımaz', () => {
    const en = render({ value: 10000, atLeast: true, spans: 97298 }, 'en');
    expect(en.text).toBe('10,000+ traces (97.3K spans in those)');
    expect(en.spanTitle).toBe('At least 97,298 spans — counting stopped at the trace cap.');
    expect(render({ value: 10000, atLeast: true, spans: 97298 }, 'tr').text).toBe('10.000+ trace (bunlarda 97,3 bin span)');
  });

  it('küçük toplam kısaltılmaz; 0 span da yazılır', () => {
    expect(render({ value: 3, atLeast: false, spans: 10 }, 'en').text).toBe('3 traces · 10 spans');
    expect(render({ value: 0, atLeast: false, spans: 0 }, 'en').text).toBe('0 traces · 0 spans');
  });

  it('sayılamıyor (reason): ekrandaki span toplamı + mevcut metin', () => {
    const en = render({ value: 0, atLeast: false, reason: 'duration-filter' }, 'en');
    expect(en.text).toBe('showing 2+ traces · 1,240 spans · total cannot be counted');
    expect(en.kind).toBe('page');
    const tr = render({ value: 0, atLeast: false, reason: 'duration-filter' }, 'tr');
    expect(tr.text).toBe('2+ trace gösteriliyor · 1.240 span · toplam sayılamıyor');
  });

  it('sayılamıyor ama liste bitti: kesin trace sayısı listeden; sonraki sayfada span "bu sayfada"', () => {
    expect(render({ value: 0, atLeast: false, reason: 'raw-path-filter' }, 'en', { hasMore: false }).text)
      .toBe('2 traces · 1,240 spans');
    expect(render({ value: 0, atLeast: false, reason: 'raw-path-filter' }, 'tr', { hasMore: false, page: 2 }).text)
      .toBe('102 trace · bu sayfada 1.240 span');
  });

  it('sayım yolda: ekrandaki trace ve span', () => {
    expect(render(null, 'en').text).toBe('showing 2+ traces · 1,240 spans');
    expect(render(null, 'tr', { hasMore: false }).text).toBe('2 trace gösteriliyor · 1.240 span');
  });

  it('eski sunucu / span toplamı olmayan yol: trace toplamı + "bu sayfada" span; undefined/NaN yok', () => {
    const en = render({ value: 12345, atLeast: false }, 'en');
    expect(en.text).toBe('12,345 traces · 1,240 spans on this page');
    expect(en.kind).toBe('page');
    expect(render({ value: 10000, atLeast: true }, 'tr').text).toBe('10.000+ trace · bu sayfada 1.240 span');
    const bad = render({ value: 5, atLeast: false, spans: Number.NaN }, 'en');
    expect(bad.text).not.toMatch(/undefined|NaN/);
    // Satırlarda spanCount yoksa span kısmı hiç yazılmaz.
    const none = render({ value: 5, atLeast: false }, 'en', { rs: [{} as { spanCount: number }] });
    expect(none.text).toBe('5 traces');
    expect(none.kind).toBeNull();
  });

  it('yardımcılar', () => {
    expect(pageSpanSum([])).toBeNull();
    expect(pageSpanSum([{ spanCount: 2 }, { spanCount: undefined }, { spanCount: 3 }])).toBe(5);
    expect(realSpanTotal(null)).toBeNull();
    expect(realSpanTotal({ value: 1, atLeast: false, reason: 'trace-exclude', spans: 9 })).toBeNull();
    expect(realSpanTotal({ value: 1, atLeast: false, spans: 9 })).toBe(9);
  });
});
