// TraceChainBody.tr.test.tsx — v0.10.2511: zincir kartının TR kataloğu (ürün
// ekranı; EN TraceChainBody.test.tsx'te). useT TR kataloğuna bağlanır.
import { describe, it, expect, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { TraceChainBody } from './TraceChainBody';
import type { TraceEvidenceView } from '@/lib/types';

vi.mock('@/lib/i18n', async (orig) => {
  const m = await orig<typeof import('@/lib/i18n')>();
  return { ...m, useLang: () => 'tr' as const, useT: () => (k: string) => m.t(k, 'tr') };
});

const VIEW: TraceEvidenceView = {
  style: 'zincir', spans: 2, totalSpans: 2, logRows: 1, logState: 'rows', oracleRows: 0, fallback: 'x',
  identity: { operation: 'Sipariş Oluşturma', functionCodes: ['FN1024'], channelCodes: ['MOB'], errorCode: 'PAY-401', failed: true, http: 400, durMs: 60 },
  flow: [{ spanId: 'a3', from: 'orders-bff', to: 'payments-api', op: 'POST /charge', result: 'HTTP 400', failed: true, durMs: 30, errOrigin: true }],
  logIndex: [{ id: 'L1', tsNs: 1, service: 'payments-api', level: 'WARN', key: 'amount must be positive' }],
};

describe('TraceChainBody (TR)', () => {
  it('TR katalog', () => {
    const h = renderToStaticMarkup(
      <MemoryRouter><TraceChainBody text={'Business hata\nKARAR: a.\nLOGLAR: b.\nBelirleyici satır: L1\nSonraki adım:\n- c.'} busy={false} view={VIEW} traceId="t" /></MemoryRouter>,
    );
    for (const s of ['İstek kimliği', 'Operasyon', 'Fonksiyon', 'Kanal', 'Hata kodu', 'Sonuç', 'Karar', 'Business hata', 'Ne oldu', 'hatanın kaynağı', 'Loglar ne diyor', 'Sonraki adım', 'Kanıt ve teknik ayrıntı']) {
      expect(h).toContain(s);
    }
  });
});
