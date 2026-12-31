import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';

// Operatör, 2026-12-31: profil sayfasındaki "Ask CoSRE" soluk kalıyordu;
// görünüm trace başlığındakiyle aynı (emphasis="strong").
it.each([['Trace', 'trace'], ['Profile', 'profile']])('%s: Ask CoSRE vurgulu', (page, kind) => {
  const src = readFileSync(`src/pages/${page}.tsx`, 'utf8');
  const tag = src.slice(src.indexOf(`<AIExplainButton subject={{ kind: '${kind}'`)).split('\n')[0];
  expect(tag).toContain('emphasis="strong"');
});

// Operatör, 2026-12-31: "bazı yerlerde mavi bazı yerlerde siyah o buton".
it('CoSRE düğmesinin yazılı hâli mavi tona dönmez', () => {
  expect(readFileSync('src/components/ai/AIExplainButton.tsx', 'utf8')).not.toContain("variant: 'accent'");
  expect(readFileSync('src/pages/pod/PodMetaRow.tsx', 'utf8')).toContain('<Button variant="default" size="sm"');
});
