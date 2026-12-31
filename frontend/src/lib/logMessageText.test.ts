import { describe, expect, it } from 'vitest';
import { logMessageText } from './logMessageText';

describe('logMessageText', () => {
  it.each([
    ['JSON gövdeden mesaj', '{"@timestamp":"t","@version":"1","message":"I/O error on \\"https://belge.example.com\\""}', 'I/O error on "https://belge.example.com"'],
    ['msg anahtarı', '{"level":"error","msg":"bağlantı koptu"}', 'bağlantı koptu'],
    ['düz metin aynen', 'failed to respond', 'failed to respond'],
    ['JSON olmayan süslü parantez aynen', '{clientIp:10.0.0.12} istek', '{clientIp:10.0.0.12} istek'],
    ['kesik JSON aynen', '{"message":"yarım', '{"message":"yarım'],
    ['mesajsız JSON aynen', '{"a":1}', '{"a":1}'],
    ['boş mesaj aynen', '{"message":" "}', '{"message":" "}'],
    ['nesne mesaj aynen', '{"message":{"a":1}}', '{"message":{"a":1}}'],
    ['dizi aynen', '[{"message":"x"}]', '[{"message":"x"}]'],
    ['boş', '', ''],
  ])('%s', (_, body, want) => expect(logMessageText(body)).toBe(want));

  it('aranan sözcük yalnız başka alandaysa ham gövde; mesajdaysa mesaj', () => {
    const b = '{"message":"istek düştü","logger_name":"com.acme.Odeme"}';
    expect(logMessageText(b, ['odeme'])).toBe(b);
    expect(logMessageText(b, ['istek'])).toBe('istek düştü');
    expect(logMessageText(b, ['yok'])).toBe('istek düştü');
  });
});
