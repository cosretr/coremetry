import { describe, it, expect } from 'vitest';
import { readLegacyCss } from '@/styles/legacyCss';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// v0.10.681 — KioskSpanPanel kaynak pini: kromsuz (Link / AI / sayfa linki
// yok), EK İSTEK yok (api importu yok; loglar bundle'dan span_id ile süzülür),
// attribute grupları lib/spanAttrGroups'tan (ikinci gruplama yazımı olmasın).
const src = readFileSync(resolve(__dirname, 'KioskSpanPanel.tsx'), 'utf8');

describe('KioskSpanPanel (v0.10.681)', () => {
  it('krom ve fetch yok', () => {
    for (const bad of ["from 'react-router'", 'AIExplainButton', "from '@/lib/api'", 'useQuery(', "from '@/components/SpanDetail'"]) {
      expect(src).not.toContain(bad);
    }
  });
  it('gruplama tek kaynaktan; loglar span_id ile süzülür', () => {
    expect(src).toContain("import { groupSpanAttrs, groupResourceAttrs, resourceGroupOpen, attrValueMono } from '@/lib/spanAttrGroups'");
    expect(src).toContain('.filter(r => r.spanId === span.spanId)');
    expect(src).toContain('<LogTable logs={spanLogs} hideTraceColumn />');
  });
});

// v0.10.686 — Tempo: attribute sütunları çerçeveli.
describe('KioskSpanPanel sütun çerçevesi (v0.10.686)', () => {
  it('iki sütun ince kenarlıkla kutulu (globals.css)', () => {
    const css = readLegacyCss();
    expect(css).toContain('.kiosk-span__cols > div { border: 1px solid var(--border);');
  });
});
