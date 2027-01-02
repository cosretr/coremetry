// 2027-01-02 — Operations trend grafiği: p99 çizgisi OpenTelemetry sarısı (operatör: "çok mavi olmuş").
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { SERIES_C } from './TrendSpark';

const css = readFileSync(resolve(__dirname, '../styles/globals.css'), 'utf8');
const rule = (sel: string) => new RegExp(sel.replace(/[.]/g, '\\.') + '\\s*\\{([^}]*)\\}').exec(css)?.[1] ?? '';

describe('TrendSpark renkleri (v0.10.2153)', () => {
  it('okuma (ipucu) renkleri: çağrı gri (normal trafik uyarı rengi taşımaz), hata err, p99 OTel sarısı', () => {
    expect(SERIES_C).toEqual({ calls: 'var(--text3)', errors: 'var(--err)', p99: 'var(--trend-p99)' });
  });
  it('çizim renkleri CSS\'te aynı token\'lar; token tanımlı', () => {
    expect(rule('.trend-spark .ts-bar')).toContain('var(--text3)');
    expect(rule('.trend-spark .ts-err')).toContain('var(--err)');
    expect(rule('.trend-spark .ts-p99')).toContain('var(--trend-p99)');
    expect(rule('.trend-spark .ts-cur')).toContain('var(--trend-p99)');
    expect(css).toMatch(/--trend-p99:\s*#f5a800/);
    expect(css).toMatch(/--otel-blue:\s*#425cc7/);
  });
});
