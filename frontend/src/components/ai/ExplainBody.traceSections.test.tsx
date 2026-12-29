// ExplainBody.traceSections.test.tsx — v0.10.2505 (operatör-bildirimli: "Trace
// açıklaması bu haliyle karışık gözüküyor, bazı CLIENT SERVER POST tekrar
// ediyor. Sadeleştirelim, daha okunabilir yapalım ve karar kısmındaki yazıyı
// da uzatalım.").
//
// Bölümlü trace açıklaması kartının METNİ üç örnek cevapta pinlenir (cevaplar
// fikstür: Go api/trace_explain_tidy_test.go altınlarıyla aynı metin, sunucu
// toparlamasından SONRAKİ hâl; model çıktısı değil): bağımlılıkta zaman aşımı
// (kök = en yavaş bileşen), kök ≠ en yavaş bileşen, hata yok. Arşivdeki eski
// biçim (Özet + Olası Neden'in ilk cümlesi şeritte) aynen çizilir.
import { describe, it, expect, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router';
import { ExplainBody, type ExplainEvidence } from './ExplainBody';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

/** Kartın görünen metni: blok öğeleri satır, madde "- " ile. */
function cardText(text: string, evidence?: ExplainEvidence): string[] {
  const html = renderToStaticMarkup(<MemoryRouter><ExplainBody text={text} busy={false} evidence={evidence} /></MemoryRouter>);
  return html
    .replace(/<li[^>]*>/g, '\n- ')
    .replace(/<\/(?:div|p|li|ul|ol|h[1-6])>/g, '\n')
    .replace(/<[^>]+>/g, '')
    .replace(/&quot;/g, '"').replace(/&#x27;/g, "'").replace(/&amp;/g, '&').replace(/&gt;/g, '>').replace(/&lt;/g, '<')
    .split('\n').map(l => l.replace(/\s+/g, ' ').trim()).filter(Boolean);
}

const TIMEOUT = `**Karar:** checkout, POST /api/checkout isteğini işlerken payments-api'yi çağırdı ve çağrı zaman aşımına uğradı ("Read timed out"). Çağrı 500 ms sürdü, 24 saatlik p50'si 120 ms (×4.2); payments-api kendi tarafında 1.58 s çalıştı. Kullanıcı 1.62 s sonra HTTP 504 aldı.

**Kritik Yol**
- Hata noktası: checkout · CLIENT · POST payments-api.example.test/v1/charge · 500 ms (24 sa p50 120 ms, ×4.2) · "Read timed out"
- Giriş ve en yavaş bileşen: checkout · SERVER · POST /api/checkout · öz 1.12 s (kök süresinin %69'u)

**Hata Kaynağı**
- Hata zinciri: payments-api çağrısı → zaman aşımı → kök istek HTTP 504
- Servis / pod: checkout
- Log kanıtı: log okunamadı

**Olası Neden**
- payments-api çağrısı olağan süresinin dört katından uzun sürdü; checkout beklemeyi kesti ve isteği 504 ile bitirdi.
- Dayanak: payments-api span'i çağrı kesildikten sonra da çalışmayı sürdürüyor.

**Önerilen Sonraki Adım**
- payments-api'nin bu istekte neden yavaşladığını kendi trace'i ve loglarında incele.
- checkout'ta zaman aşımından sonra dönen hatayı ve yeniden deneme davranışını gözden geçir.`;

const SLOW_DEP = `dış bağımlılık bekleme: inventory-api.example.test/v1/stock 780.5 ms

**Karar:** orders-api, GET /orders/{id} isteğinde inventory-api'yi çağırdı ve sürenin çoğu bu çağrıda geçti. Çağrı 780.5 ms sürdü; kök isteğin geri kalanı kısa. Kullanıcı 903 ms sonra HTTP 200 aldı; hata yok.

**Kritik Yol**
- Operasyon: orders-api · GET /orders/{id} · 903 ms
- En yavaş bileşen: orders-api · CLIENT · GET inventory-api.example.test/v1/stock · 780.5 ms (kök süresinin %86'sı)

**Olası Neden**
- Gecikme inventory-api çağrısında; orders-api'nin kendi işi kısa.

**Önerilen Sonraki Adım**
- inventory-api'nin bu çağrıdaki süresini kendi trace'inde incele.`;

const NO_ERROR = `**Karar:** offers-api, GET /offers isteğini 42 ms içinde HTTP 200 ile tamamladı. Sürenin tamamı offers-api'nin kendi işinde geçti; bağımlı çağrı yok. Hata ve belirgin yavaşlık yok.

**Kritik Yol**
- Operasyon ve en yavaş bileşen: offers-api · GET /offers · 42 ms (kök süresinin %100'ü)`;

// v0.10.2456–2501 biçimi (arşiv): Özet + Olası Neden; şerit Olası Neden'in ilk cümlesi.
const ARCHIVED = `**Özet:** checkout POST /api/checkout isteği HTTP 504 ile bitti.

**Kritik Yol**
- Operasyon: checkout · SERVER · POST /api/checkout
- En yavaş bileşen: checkout · SERVER · POST /api/checkout 1624.722704 ms (kök süresinin %100'ü)

**Hata Kaynağı**
- Log kanıtı: log okunamadı

**Olası Neden**
- SERVER span süresi CLIENT span'inin timeout aralığını aşarak isteği düşürdü. Bağımlılık yavaş.`;

describe('bölümlü trace açıklaması kartı (v0.10.2505)', () => {
  it('bağımlılıkta zaman aşımı: uzun Karar şeritte, gövde sade, log yokluğu bir kez', () => {
    const lines = cardText(TIMEOUT, { spans: 3, traces: 0, logs: { state: 'failed', reason: 'timeout' } });
    expect(lines).toEqual([
      'Kararcheckout, POST /api/checkout isteğini işlerken payments-api\'yi çağırdı ve çağrı zaman aşımına uğradı ("Read timed out"). Çağrı 500 ms sürdü, 24 saatlik p50\'si 120 ms (×4.2); payments-api kendi tarafında 1.58 s çalıştı. Kullanıcı 1.62 s sonra HTTP 504 aldı.',
      "Kanıt: 3 span · log okunamadı (zaman aşımı) · waterfall'da kutulu",
      'Kritik Yol',
      // hatalı trace: Kritik Yol kökle değil, waterfall'da işaretlenen hata span'iyle başlar
      '- Hata noktası: checkout · CLIENT · POST payments-api.example.test/v1/charge · 500 ms (24 sa p50 120 ms, ×4.2) · "Read timed out"',
      "- Giriş ve en yavaş bileşen: checkout · SERVER · POST /api/checkout · öz 1.12 s (kök süresinin %69'u)",
      'Hata Kaynağı',
      // çağrı zinciri mevcut ChainFlow ile adım adım (v0.10.2374): her halka bir satır
      '- Hata zinciri:',
      '- payments-api çağrısı',
      '- → zaman aşımı',
      '- → kök istek HTTP 504',
      '- Servis / pod: checkout',
      'Olası Neden',
      '- payments-api çağrısı olağan süresinin dört katından uzun sürdü; checkout beklemeyi kesti ve isteği 504 ile bitirdi.',
      "- Dayanak: payments-api span'i çağrı kesildikten sonra da çalışmayı sürdürüyor.",
      'Önerilen Sonraki Adım',
      "- payments-api'nin bu istekte neden yavaşladığını kendi trace'i ve loglarında incele.",
      "- checkout'ta zaman aşımından sonra dönen hatayı ve yeniden deneme davranışını gözden geçir.",
    ]);
    const all = lines.join('\n');
    // tekrar yok: tam çağrı, tür + metot, kök süresi ve log yokluğu kartta bir kez (Karar dışında)
    for (const [needle, max] of [['CLIENT · POST', 1], ['SERVER · POST', 1], ['payments-api.example.test/v1/charge', 1], ['log okunamadı', 1], ['1.62 s', 1], ['1.58 s', 1]] as const) {
      expect(all.split(needle).length - 1, needle).toBeLessThanOrEqual(max);
    }
    // Karar 2-3 cümle
    expect(lines[0].split(/[.!?](?:\s|$)/).filter(Boolean).length).toBeGreaterThanOrEqual(3);
  });

  it('kök ≠ en yavaş bileşen: Kritik Yol iki satır kalır; dış bekleme satırı gövdenin başında', () => {
    const lines = cardText(SLOW_DEP, { spans: 2, traces: 0, logs: { state: 'rows', rows: 4 } });
    expect(lines).toEqual([
      "Kararorders-api, GET /orders/{id} isteğinde inventory-api'yi çağırdı ve sürenin çoğu bu çağrıda geçti. Çağrı 780.5 ms sürdü; kök isteğin geri kalanı kısa. Kullanıcı 903 ms sonra HTTP 200 aldı; hata yok.",
      "Kanıt: 2 span · 4 log satırı · waterfall'da kutulu",
      'dış bağımlılık bekleme: inventory-api.example.test/v1/stock 780.5 ms',
      'Kritik Yol',
      '- Operasyon: orders-api · GET /orders/{id} · 903 ms',
      "- En yavaş bileşen: orders-api · CLIENT · GET inventory-api.example.test/v1/stock · 780.5 ms (kök süresinin %86'sı)",
      'Olası Neden',
      "- Gecikme inventory-api çağrısında; orders-api'nin kendi işi kısa.",
      'Önerilen Sonraki Adım',
      "- inventory-api'nin bu çağrıdaki süresini kendi trace'inde incele.",
    ]);
  });

  it('hata yok: Karar + tek satırlık Kritik Yol; boş bölüm çizilmez', () => {
    expect(cardText(NO_ERROR, { spans: 1, traces: 0 })).toEqual([
      "Kararoffers-api, GET /offers isteğini 42 ms içinde HTTP 200 ile tamamladı. Sürenin tamamı offers-api'nin kendi işinde geçti; bağımlı çağrı yok. Hata ve belirgin yavaşlık yok.",
      "Kanıt: 1 span · waterfall'da kutulu",
      'Kritik Yol',
      "- Operasyon ve en yavaş bileşen: offers-api · GET /offers · 42 ms (kök süresinin %100'ü)",
    ]);
  });

  it('arşivdeki eski cevap aynen çizilir: şerit Olası Neden\'in ilk cümlesi, Özet gövdede', () => {
    const lines = cardText(ARCHIVED, { spans: 3, traces: 0 });
    expect(lines[0]).toBe("KararSERVER span süresi CLIENT span'inin timeout aralığını aşarak isteği düşürdü.");
    expect(lines).toContain('Özet: checkout POST /api/checkout isteği HTTP 504 ile bitti.');
    expect(lines).toContain('- Log kanıtı: log okunamadı'); // Kanıt satırında log parçası yok → madde kalır
    expect(lines).toContain("- En yavaş bileşen: checkout · SERVER · POST /api/checkout 1624.722704 ms (kök süresinin %100'ü)");
    expect(lines).toContain('- Bağımlılık yavaş.');
  });
});
