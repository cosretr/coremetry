// @vitest-environment jsdom
// v0.10.2546 — "Kesik" çipi ürün metni: arayüz İngilizceyken İngilizce, sayılar lib/format.
import { describe, it, expect, afterEach } from 'vitest';
import { createRoot } from 'react-dom/client';
import { act } from 'react';
import { setUserLang } from '@/lib/i18n';
import type { SpanRow } from '@/lib/types';
import { TraceHonesty } from './TraceHonesty';

const spans = Array.from({ length: 3 }, (_, i) => ({ spanId: `s${i}`, parentSpanId: i ? 's0' : '', attributes: {} })) as unknown as SpanRow[];

function render(lang: 'tr' | 'en') {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  setUserLang(lang);
  const host = document.createElement('div');
  const root = createRoot(host);
  act(() => root.render(<TraceHonesty spans={spans} capped totalSpans={842617} />));
  const txt = host.textContent ?? '';
  act(() => root.unmount());
  return txt;
}

describe('TraceHonesty kesik çipi', () => {
  afterEach(() => setUserLang(null));
  it('EN', () => { expect(render('en')).toContain('Truncated: showing 3 of 842,617 spans'); });
  it('TR', () => { expect(render('tr')).toContain('Kesik: 842.617 span’in 3 tanesi gösteriliyor'); });
});
