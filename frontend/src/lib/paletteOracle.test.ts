import { describe, it, expect, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { oracleOperationQuery, oraclePaletteResults } from './paletteOracle';
import { functionCodeTracesHref } from './pivotHref';
import type { OracleOperationsResponse } from './types';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

// v0.10.1002 — operatör: "operasyon ismiyle trace bulabilir miyim". Operasyon
// adı trace'lerde yok; palet, Oracle hata satırlarındaki fonksiyon kodu
// üzerinden Traces'e (ve hata satırındaki son trace'e) götürür.

const win = { preset: '1h' } as const;

function filtersOf(href: string): unknown {
  const q = new URLSearchParams(href.slice(href.indexOf('?') + 1));
  return JSON.parse(q.get('filters') ?? 'null');
}

describe('functionCodeTracesHref', () => {
  it('tek kodda eşitlik, çok kodda IN; anahtar yazımı AYNEN gider; kök şartı yok', () => {
    const one = functionCodeTracesHref({ window: win, attrKey: 'function_code', codes: ['CLM0001'] });
    expect(one.startsWith('/traces?')).toBe(true);
    expect(filtersOf(one)).toEqual([{ k: 'function_code', op: '=', v: ['CLM0001'] }]);
    const q = new URLSearchParams(one.slice(one.indexOf('?') + 1));
    expect(q.get('rootOnly')).toBe('false');
    expect(q.get('range')).toBeTruthy();
    const many = functionCodeTracesHref({ window: win, attrKey: 'FUNCTION_CODE', codes: ['A1', 'B2'] });
    expect(filtersOf(many)).toEqual([{ k: 'FUNCTION_CODE', op: 'IN', v: ['A1', 'B2'] }]);
  });
});

describe('oraclePaletteResults', () => {
  const resp: OracleOperationsResponse = {
    enabled: true, spanAttrKey: 'function_code',
    operations: [
      { operation: 'TRANSFER_CONFIRM_SERVICE', rows: 370, lastSeen: 1, functionCodes: ['XFR001'], lastTraceId: 'ab12cd34ef56ab12cd34ef56ab12cd34', service: 'acme-localtransfer-prod' },
      { operation: 'OP_MANY', rows: 90, lastSeen: 1, functionCodes: ['A1', 'B2', 'C3'] },
      { operation: 'OP_SERVICE_ONLY', rows: 12, lastSeen: 1, functionCodes: [], service: 'acme-atm-core-prod' },
      { operation: 'OP_NOTHING', rows: 3, lastSeen: 1, functionCodes: [] },
    ],
  };

  it('fonksiyon kodu olan operasyon: Traces süzgeci + son hata trace\'i', () => {
    const r = oraclePaletteResults(resp, win);
    expect(r[0]).toMatchObject({ kind: 'operation', label: 'TRANSFER_CONFIRM_SERVICE', hint: "Operasyon · fonksiyon kodu XFR001 → trace'ler" });
    expect(filtersOf(r[0].to)).toEqual([{ k: 'function_code', op: '=', v: ['XFR001'] }]);
    expect(r[1]).toMatchObject({ kind: 'trace', label: 'TRANSFER_CONFIRM_SERVICE', hint: "Son hata trace'i" });
    expect(r[1].to).toContain('/trace?id=ab12cd34ef56ab12cd34ef56ab12cd34');
    expect(r[1].to).toContain('tab=logs');
  });

  it('çok kod kısaltılır ama süzgece hepsi girer; kod yoksa servisin hatalı trace\'leri; ikisi de yoksa sonuç YOK', () => {
    const r = oraclePaletteResults(resp, win);
    const many = r.find(x => x.label === 'OP_MANY');
    expect(many?.hint).toBe("Operasyon · fonksiyon kodu A1, B2 +1 → trace'ler");
    expect(filtersOf(many!.to)).toEqual([{ k: 'function_code', op: 'IN', v: ['A1', 'B2', 'C3'] }]);
    const svc = r.find(x => x.label === 'OP_SERVICE_ONLY');
    expect(svc?.hint).toBe("Operasyon · fonksiyon kodu yok → acme-atm-core-prod hatalı trace'leri");
    const q = new URLSearchParams(svc!.to.slice(svc!.to.indexOf('?') + 1));
    expect(q.get('service')).toBe('acme-atm-core-prod');
    expect(q.get('hasError')).toBe('true');
    expect(r.some(x => x.label === 'OP_NOTHING')).toBe(false);
    expect(r).toHaveLength(4);
  });

  it('kaynak yoksa / cevap boşsa sonuç yok; anahtar yazımı boşsa FUNCTION_CODE', () => {
    expect(oraclePaletteResults({ ...resp, enabled: false }, win)).toEqual([]);
    expect(oraclePaletteResults(null, win)).toEqual([]);
    const r = oraclePaletteResults({ ...resp, spanAttrKey: '' }, win);
    expect(filtersOf(r[0].to)).toEqual([{ k: 'FUNCTION_CODE', op: '=', v: ['XFR001'] }]);
  });
});

describe('oracleOperationQuery', () => {
  it('≥3 karakter, kırpılmış, harf KORUNUR; kısa / aşırı uzun reddedilir', () => {
    expect(oracleOperationQuery('  Digital_Eft ')).toBe('Digital_Eft');
    expect(oracleOperationQuery('ef')).toBeNull();
    expect(oracleOperationQuery('x'.repeat(81))).toBeNull();
  });
});

describe('CommandPalette kablosu', () => {
  it('Oracle isabetleri endpoint\'lerin ardından sıralanır ve kendi grubunu alır', () => {
    // v0.10.1658 (P2): arama lib/palette/usePaletteEndpoints, sıra lib/palette/results,
    // tür rozeti → grup başlığı "Operations" (v0.10.1573: "Oracle" yazısı yok).
    const hook = readFileSync(resolve(__dirname, 'palette/usePaletteEndpoints.ts'), 'utf8');
    expect(hook).toContain('api.oracleOperations(q, PALETTE_ORACLE_LIMIT)');
    expect(hook).toContain('PALETTE_ORACLE_LIMIT = 6');
    expect(readFileSync(resolve(__dirname, 'palette/results.ts'), 'utf8')).toContain('[...endpoints, ...oracleOps]');
    const groups = readFileSync(resolve(__dirname, 'palette/groups.ts'), 'utf8');
    expect(groups).toContain("case 'operation': return 'operations';");
    expect(groups).not.toMatch(/oracle/i);
  });
});
