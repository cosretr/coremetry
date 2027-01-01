// @vitest-environment jsdom
// v1.0.52 — operatör: İngilizce arayüzde "CoSRE'ye sor" soruyu İngilizce yazıyordu.
import { describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { tf } from '@/lib/i18n';
import { AI_PREFILL_EVENT, emitCosreQuestion } from './aiEvents';

describe('hazır soru sohbetin dilinde', () => {
  it('arayüz dilinden bağımsız Türkçe yazılır', async () => {
    const seen: string[] = [];
    const on = (e: Event) => seen.push((e as CustomEvent<{ question: string }>).detail.question);
    window.addEventListener(AI_PREFILL_EVENT, on);
    emitCosreQuestion(l => tf('now.ask', l, { s: 'sepet' }));
    await vi.waitFor(() => { expect(seen).toEqual(['sepet servisinde şu an ne oluyor, neden?']); });
    window.removeEventListener(AI_PREFILL_EVENT, on);
  });

  it('soru yazan düğmeler ortak yolu kullanır', () => {
    for (const f of ['components/coremetry/now/NowRowDetail.tsx', 'pages/databases/detailSections.tsx', 'pages/pod/PodMetaRow.tsx', 'features/tour/TourProvider.tsx']) {
      const src = readFileSync(resolve(__dirname, '../..', f), 'utf8');
      expect(src, f).toContain('emitCosreQuestion(');
      expect(src, f).not.toContain('emitAiPrefill({');
    }
  });
});
