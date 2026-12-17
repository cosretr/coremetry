// Kod sorusu kartı + kod bölümü (operatör, 2026-12-17).
import { describe, it, expect } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import type { ChatFollowup } from '@/lib/types';
import { codeAskReply, codeAskText } from './codeQuestion';
import { CodeFinding } from './CodeFinding';
import { hasFixBlock, hoistCodeQuotes } from './explainAnatomy';
import { parseTraceChain } from '@/lib/traceChain';
import { parseTraceNarrative } from '@/lib/traceNarrative';
import { t } from '@/lib/i18n';
import '@/lib/i18n.tr';

const tr = (k: string) => t(k, 'tr');
const F: ChatFollowup = { text: 'Kodu da incele', kind: 'code', explainAsk: { kind: 'trace', id: 'a', src: 'chip', code: true } };
const HINT = { file: 'OrderMapper.java', line: 42, method: 'OrderMapper.toRequest', exType: 'BadOrder', service: 'orders-api' };

describe('kod sorusu', () => {
  it('dosya ve satırı söyler; yoksa operasyon, o da yoksa genel soru', () => {
    expect(codeAskText({ ...F, codeHint: HINT }, k => k)).toEqual({ title: 'cosre.codeAsk.file', meta: 'BadOrder · OrderMapper.toRequest · orders-api' });
    expect(codeAskText({ ...F, codeHint: { operation: 'OP1', service: 'orders-api' } }, k => `${k} {operation}`)).toEqual({ title: 'cosre.codeAsk.operation OP1', meta: 'orders-api' });
    expect(codeAskText(F, k => k)).toEqual({ title: 'cosre.codeAsk.any', meta: '' });
  });

  it('yazıyla evet düğmeyle aynı isteği gönderir; başka soru göndermez', () => {
    for (const s of ['evet', 'Evet.', 'olur, incele', 'kodu göster', 'İNCELE']) expect(codeAskReply([F], s)).toEqual({ explainAsk: F.explainAsk });
    for (const s of ['evet ama loglara da bak', 'hayır', 'neden yavaş?']) expect(codeAskReply([F], s)).toBeUndefined();
    expect(codeAskReply(undefined, 'evet')).toBeUndefined();
    expect(codeAskReply([F, { text: 'evet', kind: 'offer' }], 'evet')).toBeUndefined();
  });
});

const SRC = '```java\n// src/OrderMapper.java:41-43\n41| a\n>>> 42| map(x);\n43| c\n```';
const TEXT = `Business hata\nKARAR: Bir.\nLOGLAR: x.\nBelirleyici satır: L2\nKod bulgusu: OrderMapper.java:42 boş geçiyor.\n${SRC}\n`
  + 'Önerilen düzeltme: Boş tutar reddedilir.\n```java\nif (x == null) {\n  // Sonraki adım: deneme\n  throw new BadOrder();\n}\n```\nSonraki adım:\n- İsteğe bakın.';

describe('kod bölümü', () => {
  it('iki ayrıştırıcı da kaynağı ve öneriyi ayırır; kodun içindeki satır başlık sayılmaz', () => {
    for (const p of [parseTraceChain(TEXT), parseTraceNarrative(TEXT)]) {
      expect(p.code).toBe('OrderMapper.java:42 boş geçiyor.');
      expect(p.codeBlock?.lines[2]).toBe('>>> 42| map(x);');
      expect(p.fix).toBe('Boş tutar reddedilir.');
      expect(p.fixBlock?.lines).toHaveLength(4);
      expect([p.next].flat()).toEqual([expect.stringContaining('İsteğe bakın.')]);
    }
  });

  it('kaynak satır numaralı ve işaretli, öneri denenmedi notuyla çizilir', () => {
    const p = parseTraceChain(TEXT);
    const h = renderToStaticMarkup(<CodeFinding code={p.code} codeBlock={p.codeBlock} fix={p.fix} fixBlock={p.fixBlock} tr={k => k} renderText={s => s} />);
    expect(h).toContain('src/OrderMapper.java:41-43');
    expect(h).toContain('cm-md-code-line hl');
    expect(h).toContain('throw new BadOrder();');
    expect(h).toContain('ai.tn.fixNote');
    const none = renderToStaticMarkup(<CodeFinding code="x" codeBlock={null} fix="kod değişikliği gerekmiyor" fixBlock={null} tr={k => k} renderText={s => s} />);
    expect(none).not.toContain('ai.tn.fixNote');
  });

  it('exception cevabında önerilen kod yerinde kalır, kaynak alıntısı yukarı taşınır', () => {
    const h = hoistCodeQuotes(`**Kök Neden:** x\n${SRC}\n**Önerilen düzeltme:** y\n\`\`\`java\n// OrderMapper.java:42\nmap(y);\n\`\`\``);
    expect(h.quotes).toHaveLength(1);
    expect(h.rest).toContain('map(y);');
    expect(hasFixBlock(h.rest)).toBe(true);
    expect(hasFixBlock('**Önerilen düzeltme:** kod değişikliği gerekmiyor.\n**Sonraki Adım**\n```\nselect 1\n```')).toBe(false);
  });

  it('metinler katalogda', () => {
    for (const k of ['cosre.codeAsk.file', 'cosre.codeAsk.yes', 'ai.tn.fix', 'ai.tn.fixNote']) expect(t(k, 'en')).not.toBe(k);
    expect(tr('cosre.codeAsk.any')).toBeTruthy();
  });
});
