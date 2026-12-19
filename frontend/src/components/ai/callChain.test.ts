// v0.10.2374 — operatör: CoSRE trace açıklamasında çağrı zinciri tek satırda
// akıyordu. splitChain ≥2 oklu TEK satırı adımlara böler; metin kaybolmaz.
import { describe, it, expect } from 'vitest';
import { splitChain, isErrStep, type Chain } from './callChain';

const join = (c: Chain) => c.label + c.lead + c.steps.map((s, i) => s + (c.seps[i] ?? '')).join('');

describe('splitChain — zincir olan satırlar', () => {
  it.each([
    ['orders-api-prod çağırdı → gRPC status error döndü → kayıt bulunamadı', '', 3],
    ['Kritik hata noktası: orders-api-prod → customer-rel-prod-grpc · BagService/callBagService → status error', 'Kritik hata noktası:', 3],
    ['a -> b -> c -> d', '', 4],
    ['Akış: ACT (Active) → RCV (Received) → DIP (Dispatched)', 'Akış:', 3],
    ['`a → b` sonucu → **orders-api** → [belge](https://example.com/x)', '', 3],
    ['orders-api · HTTP 200 → checkout-api · HTTP 503 → status error', '', 3],
    ['Zincir: gateway-v2 → orders-api (p99 480 ms) → db', 'Zincir:', 3],
  ])('%s', (input, label, n) => {
    const c = splitChain(input);
    expect(c?.label).toBe(label);
    expect(c?.steps.length).toBe(n);
    expect(c && join(c)).toBe(input);
  });

  it('adımlar okları ve kenar boşluğunu taşımaz', () => {
    expect(splitChain('Akış: a → b  ->  c')?.steps).toEqual(['a', 'b', 'c']);
  });
});

describe('splitChain — zincir OLMAYAN metin', () => {
  it.each([
    '',
    'Operasyon: orders-api-prod · POST /WEB/orders/assessment/decision',
    'Window 19.11.2026 21:02:24.443 → 21:02:24.529',
    'tek oklu cümle: orders-api → checkout-api',
    'a→b→c boşluksuz oklar',
    'ilk satır a → b\nikinci satır → c',
    '`a → b → c` yalnız kod içinde',
    '**a → b → c** kalın ortasından bölünmez',
    '[a → b → c](https://example.com/x)',
    'a → → c',
    'sonu okla biten → satır → ',
    // Düzyazıdaki değişim okları (önce → sonra) zincir değil.
    '`mobile-bff`: trafik %37 artmış (1769 → 2427 span), hata sayısı 142\'den 233\'e çıkmış. Gecikme de kötüleşmiş: p95 1,82 s → 1,89 s, p99 2,99 s → 3,24 s.',
    'Replika 3 → 5 → 9 pod',
    'Hata oranı %2,1 → %4,8, p99 120 ms → 480 ms',
    'Sürüm r1 → r2 oldu. Ardından hata arttı → geri alındı. Şimdi durum normal → izleniyor.',
  ])('%s', input => {
    expect(splitChain(input)).toBeNull();
  });
});

describe('isErrStep', () => {
  it.each([
    ['gRPC status error döndü', true],
    ['com.example.core.exception.AppException: "Herhangi bir kayıt bulunamadı"', true],
    ['HTTP 503 ile sonuçlandı', true],
    ['"MCA-00029 döndü" mesajı', true],
    ['Bağlantı hatası oluştu', true],
    ['Hata: zaman aşımı', true],
    ['orders-api-prod · SERVER · POST /WEB/orders · HTTP 200', false],
    ['hatasız tamamlandı', false],
    ['customer-rel-prod içinde RelationService.getRelations', false],
  ])('%s → %s', (step, want) => {
    expect(isErrStep(step)).toBe(want);
  });
});
