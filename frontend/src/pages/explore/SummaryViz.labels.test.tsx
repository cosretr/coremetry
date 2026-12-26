// S2/S3 — özet görünümleri tabloyla aynı adı yazar: boş cluster ve "Diğer".
import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { SummaryViz } from './SummaryViz';
import type { PanelData } from './PanelStack';

const point = (value: number) => [{ time: 1, value }];
const panels = [{
  key: 'A', letter: 'A', desc: 'count', isFormula: false, state: 'ready', unit: '', more: 0,
  series: [
    { label: 'cluster=', color: 'red', points: point(5) },
    { label: 'Diğer', color: 'gray', points: point(9), others: 4 },
  ],
}] as unknown as PanelData[];

describe('SummaryViz etiketleri', () => {
  for (const mode of ['stat', 'toplist', 'pie'] as const) {
    it(mode, () => {
      const text = renderToStaticMarkup(<SummaryViz panels={panels} mode={mode} />).replace(/<[^>]*>/g, ' ');
      expect(text).not.toContain('cluster=');
      expect(text).toMatch(/cluster belli değil|cluster unknown/);
      expect(text).toMatch(/Diğer \(4 grup\)|Other \(4 groups\)/);
    });
  }
});
