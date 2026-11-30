// explainAnatomy.test.ts — v0.10.165 sözleşmesi (explainAnatomy.ts başlığı).
import { describe, it, expect } from 'vitest';
import { verdictLine, verdictSection, hoistCodeQuotes, dropVerdictSentence, dropLogStateBullet } from './explainAnatomy';

const ANSWER = [
  '**Hata ve Anlamı**',
  '- `PSQLException`: column "settlement_batch_id" does not exist.',
  '',
  '**Kök Neden ve Sonraki Adım**',
  '- **LedgerEntryDao.insertBatch** 246. satırda `settlement_batch_id` kolonuna yazıyor; migrasyon kolonu yeniden adlandırdı. Kontrol: `LedgerEntryMapper.xml:34`.',
  '  ```java',
  '  // src/main/java/com/payments/ledger/dao/LedgerEntryDao.java:240-252',
  '  240| public List<LedgerEntry> insertBatch(List<LedgerEntry> entries) {',
  '  >>> 246|   m.insert(e);',
  '  252| }',
  '  ```',
  '- Sonraki adım: mapper ve migrasyonu eşle.',
  '',
  '**Stacktrace Detayı**',
  '```',
  'org.postgresql.util.PSQLException: ERROR: column',
  '\tat org.postgresql.core.v3.QueryExecutorImpl.receiveErrorResponse(QueryExecutorImpl.java:2733)',
  '```',
].join('\n');

describe('verdictLine', () => {
  it('Kök Neden bölümünün ilk cümlesi, markdown soyulmuş', () => {
    expect(verdictLine(ANSWER)).toBe('LedgerEntryDao.insertBatch 246. satırda settlement_batch_id kolonuna yazıyor; migrasyon kolonu yeniden adlandırdı.');
  });
  it('düz «Olası neden:» (problem türü, prompts.go:172 — kalın DEĞİL) tanınır; bölüm tek cümleyse KOPYA → null', () => {
    expect(verdictLine('Olası neden: ledger-writer v2.14.0 deploy sonrası hata oranı arttı. Kanıt: deploy 13:52.')).toBe('ledger-writer v2.14.0 deploy sonrası hata oranı arttı.');
    expect(verdictLine('Özet: x.\nOlası neden: ledger-writer deploy sonrası hata oranı arttı.')).toBeNull();
    expect(verdictLine('**Olası neden:** ledger-writer deploy sonrası hata oranı arttı. Kanıt: deploy 13:52.')).toBe('ledger-writer v2.14.0 deploy sonrası hata oranı arttı.'.replace('v2.14.0 ', ''));
    // başlıksız türler (span/incident/anomaly/service-health: "no headers") → Karar yok
    expect(verdictLine('- gecikme 3× arttı.\n- db_query yavaş.')).toBeNull();
    expect(verdictLine('hiç başlık yok')).toBeNull();
    expect(verdictLine(null)).toBeNull();
  });
});

describe('dropVerdictSentence', () => {
  it('madde içindeki ilk cümle düşer, kalan (kalın/kod işaretleriyle) madde olarak kalır', () => {
    const v = verdictLine(ANSWER)!;
    const out = dropVerdictSentence(ANSWER, v);
    expect(out).not.toContain('kolonu yeniden adlandırdı.');
    expect(out).toContain('- Kontrol: `LedgerEntryMapper.xml:34`.');
    expect(out).toContain('**Hata ve Anlamı**');
    expect(out).toContain('  ```java'); // çit dokunulmadı
  });
  it('satır cümleden ibaretse satır gider; inline «Olası neden:» başlığı kalan cümleyle sürer; bulunamazsa aynen', () => {
    expect(dropVerdictSentence('**Kök Neden**\n- **X** çöktü.\n- Sonraki adım: y.', 'X çöktü.')).toBe('**Kök Neden**\n- Sonraki adım: y.');
    expect(dropVerdictSentence('Olası neden: deploy sonrası arttı. Kanıt: 13:52.', 'deploy sonrası arttı.')).toBe('Olası neden: Kanıt: 13:52.');
    expect(dropVerdictSentence('başlık yok', 'x.')).toBe('başlık yok');
  });
});

describe('hoistCodeQuotes', () => {
  it('oluklu/başlıklı çit Kanıt altına taşınır, yerinde işaret kalır; stack çiti yerinde kalır', () => {
    const { quotes, rest } = hoistCodeQuotes(ANSWER);
    expect(quotes.length).toBe(1);
    expect(quotes[0].lang).toBe('java');
    expect(quotes[0].lines[0]).toBe('// src/main/java/com/payments/ledger/dao/LedgerEntryDao.java:240-252');
    expect(quotes[0].lines[2]).toBe('>>> 246|   m.insert(e);');
    expect(rest).not.toContain('246|');
    expect(rest).toContain('  *↑ kod alıntısı yukarıda*');
    expect(rest).toContain('**Stacktrace Detayı**');
    expect(rest).toContain('QueryExecutorImpl.java:2733');
    expect(rest).toContain('- Sonraki adım: mapper ve migrasyonu eşle.');
  });
  it('kapanmamış çit taşınmaz; çitsiz metin aynen', () => {
    const t = 'metin\n```java\n240| a\n246| b';
    expect(hoistCodeQuotes(t)).toEqual({ quotes: [], rest: t });
    expect(hoistCodeQuotes('düz')).toEqual({ quotes: [], rest: 'düz' });
  });
});

// v0.10.986 — klasik üçlü cevap (İşlem Akışı ve Veri Özeti / Stacktrace
// Detayı / Kök Neden ve Sonraki Adım): «Kök Neden ve Sonraki Adım»ın ilk
// cümlesi Karar. v0.10.1036'dan beri "CoSRE'ye sor"un varsayılan biçimi.
describe('v0.10.986 — klasik üçlü cevap', () => {
  const answer = [
    '**İşlem Akışı ve Veri Özeti**', '- checkout POST /orders 1840 ms; payments 500 döndü.', '- Loglarda PoolExhaustedException.', '',
    '**Stacktrace Detayı**', '- Sınıf/metot: com.example.pay.PoolClient.acquire', '',
    '**Kök Neden ve Sonraki Adım**', '- payments-db bağlantı havuzu tükendi. Havuz 50/50 dolu.', '- Sonraki: payments-db havuz metriği.', '',
    '**Eksik veri**', '- Pod metrikleri: zaman aşımı — bellek baskısı doğrulanamadı.',
  ].join('\n');
  it('Karar = Kök Neden bölümünün ilk cümlesi; güven satırı gerekmez', () => {
    expect(verdictLine(answer)).toBe('payments-db bağlantı havuzu tükendi.');
    expect(dropVerdictSentence(answer, 'payments-db bağlantı havuzu tükendi.')).toContain('- Havuz 50/50 dolu.');
  });
});

// v0.10.1543 — gemma4 başlığı `###` ile yazar; Karar yine çıkar ve gövdeden düşer.
describe('verdictLine — markdown başlığı (gemma)', () => {
  const G = '### İşlem Akışı ve Veri Özeti\n- a oldu.\n\n### Kök Neden ve Sonraki Adım\n- `svc-a` bağımlılığa POST attı ve HTTP 400 aldı. Sonra ACMException fırlattı.\n- Bağımlılığın loglarına bak.\n';
  it('Karar ilk cümle', () => {
    expect(verdictLine(G)).toBe('svc-a bağımlılığa POST attı ve HTTP 400 aldı.');
  });
  it('gövdeden düşer, başlık ve kalan korunur', () => {
    const out = dropVerdictSentence(G, verdictLine(G)!);
    expect(out).toContain('### Kök Neden ve Sonraki Adım');
    expect(out).toContain('- Sonra ACMException fırlattı.');
    expect(out).not.toContain('HTTP 400 aldı');
  });
  it('### olmayan başlık eşleşmez', () => {
    expect(verdictLine('### Stacktrace Detayı\n- x oldu. y oldu.')).toBeNull();
  });
});

// v0.10.2505 — bölümlü trace açıklamasının açık **Karar:** paragrafı (2-3 cümle).
describe('verdictSection', () => {
  const body = '**Kritik Yol**\n- Operasyon: checkout · POST /api/checkout\n\n**Olası Neden**\n- Bağımlılık yavaş. Dayanak var.';
  it('cevabın ilk bölümü Karar ise paragrafın TAMAMI şerit, gövdeden düşer', () => {
    const s = verdictSection(`**Karar:** checkout, **payments-api**'yi çağırdı.\nÇağrı 500 ms sürdü. Kullanıcı HTTP 504 aldı.\n\n${body}`);
    expect(s?.verdict).toBe("checkout, payments-api'yi çağırdı. Çağrı 500 ms sürdü. Kullanıcı HTTP 504 aldı.");
    expect(s?.rest).toBe(body);
  });
  it('sunucunun dış bekleme satırı önde kalır; düz "Karar:" ve "### Karar" başlığı da tanınır', () => {
    const wait = 'dış bağımlılık bekleme: payments-api 500 ms';
    expect(verdictSection(`${wait}\n\nKarar: A çağırdı. B oldu.\n${body}`)).toEqual({ verdict: 'A çağırdı. B oldu.', rest: `${wait}\n\n${body}` });
    expect(verdictSection(`### Karar\n\nA çağırdı. B oldu.\n\n${body}`)?.verdict).toBe('A çağırdı. B oldu.');
  });
  it('Karar ilk bölüm değilse ya da boşsa null (arşiv: eski kural çalışır)', () => {
    expect(verdictSection(`**Özet:** bitti.\n\n${body}`)).toBeNull();
    expect(verdictSection(`${body}\n\n**Karar:** sonda.`)).toBeNull();
    expect(verdictSection(`**Karar:**\n\n${body}`)).toBeNull();
    expect(verdictSection('')).toBeNull();
    expect(verdictLine(`**Özet:** bitti.\n\n${body}`)).toBe('Bağımlılık yavaş.');
  });
});

describe('dropLogStateBullet', () => {
  it('yalnız log yokluğunu söyleyen madde düşer; içerikli log maddesi ve çit içi kalır', () => {
    for (const l of ['- Log kanıtı: log okunamadı', '- **Log kanıtı:** "log bulunamadı".', '* Log kanıtı: bu trace için log bulunamadı']) {
      expect(dropLogStateBullet(`- Servis / pod: checkout\n${l}\n- Ek hatalar: yok`)).toBe('- Servis / pod: checkout\n- Ek hatalar: yok');
    }
    const keep = '- Log kanıtı: 10:02:11.204 payments-api ERROR: "Read timed out" (×3)\n```\n- Log kanıtı: log okunamadı\n```\nLoglar okunamadı; karar span\'lere dayanıyor.';
    expect(dropLogStateBullet(keep)).toBe(keep);
  });
});
