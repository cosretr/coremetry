import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { t } from '@/lib/i18n';

const read = (p: string) => readFileSync(`src/${p}`, 'utf8');

// Operatör onayı 2026-12-31 (mockup cosre-dugmesi-yeri): CoSRE'ye sor başlığın
// altındaki eylem satırında İLK; kapalı "Teknik ayrıntı"nın ya da kutunun içinde değil.
it.each([
  ['features/anomalies/ProblemDetail.tsx', "kind: 'problem'"],
  ['features/anomalies/AnomalyEventDetail.tsx', "kind: 'anomaly'"],
])('%s: triyaj satırının ilk düğmesi', (file, kind) => {
  const src = read(file);
  const row = src.slice(src.indexOf('className="pd-triage"'));
  const ask = row.indexOf(`<AIExplainButton subject={{ ${kind}`);
  expect(ask).toBeGreaterThan(-1);
  expect(ask).toBeLessThan(row.indexOf('<Button'));
  expect(src.split(`<AIExplainButton subject={{ ${kind}`)).toHaveLength(2);
});

it('servis başlığında servis sağlığı öznesi; veritabanında soru sohbete yazılır', () => {
  expect(read('features/entityTrio/ServicePage.tsx')).toContain("<AIExplainButton subject={{ kind: 'service-health', id: service, fromNs: w.from, toNs: w.to }}");
  expect(read('pages/databases/detailSections.tsx')).toContain('emitAiPrefill({ question: tf(');
  expect(t('dbDetail.ask.q', 'tr')).toContain('{db}');
});
