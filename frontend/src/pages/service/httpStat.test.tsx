// O15: tek sayı kutusu düz zeminde; birim küçük, renk yalnız sapan değerde.
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { HttpStat, splitUnit } from './httpMetricsViz';

describe('HttpStat', () => {
  it('splitUnit: birim ayrılır, birimsiz değer aynen', () => {
    expect(splitUnit('167,49 req/s')).toEqual(['167,49', 'req/s']);
    expect(splitUnit('1,78 s')).toEqual(['1,78', 's']);
    for (const v of ['%2,06', '12,4M', '—', '…', '29.12 22:57', '6,5 bin', '4,2 mn']) expect(splitUnit(v)).toEqual([v, '']);
  });
  it('zemin hiçbir tonda boyanmaz; sapan değer renkli, sağlıklı değer nötr', () => {
    const at = (tone?: 'ok' | 'warn' | 'err') => renderToStaticMarkup(<HttpStat label="5xx" value="%2" tone={tone} />);
    for (const h of [at(), at('ok'), at('warn'), at('err')]) {
      expect(h).toContain('background:var(--bg1)');
      expect(h).not.toContain('color-mix');
    }
    expect(at('err')).toContain('color:var(--err)');
    expect(at('warn')).toContain('color:var(--warn)');
    expect(at('ok')).not.toMatch(/--ok|--err|--warn/);
  });
});
