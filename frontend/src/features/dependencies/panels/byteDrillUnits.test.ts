// @vitest-environment jsdom
// byteDrillUnits — 2026-12-18 (A7). Motor panellerinin (Postgres / Oracle /
// Redis) metrik detay grafiği MultiLineChart → CorePanel (Grafana birim
// kataloğu) ile çizer. 'B' o katalogda bilinmeyen kimlik: eksen ve ipucu ham
// sayı + " B" basıyordu ("4670000000 B"). Bayt MİKTARI açan detaylar 'bytes'
// (IEC: "4.35 GiB") geçirir; bayt HIZLARI (ağ giriş/çıkış, temp io) A7 hızlar
// için karar vermediğinden eski 'B'de kalır.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { spanSeriesToFrames } from '@/lib/chart/dataFrame';
import { bytes } from '@/lib/format/bytes';

const src = (f: string) => readFileSync(resolve(__dirname, f), 'utf8');
const drillUnits = (f: string): Record<string, string> => {
  const out: Record<string, string> = {};
  for (const m of src(f).matchAll(/metric: '([^']+)',(?:(?!metric:)[\s\S]){0,200}?unit: '([^']+)'/g)) out[m[1]] = m[2];
  return out;
};

const RATES = ['redis.net.input', 'redis.net.output', 'postgresql.temp.io'];

// Stat kutucuğu: value={…} ifadesi ile aynı kutucuğun detay birimi. Bayt
// miktarı açan kutucuğun metni de lib/format `bytes` ile basılmalı; yoksa
// kutucuk "4.67 GB", detay grafiği "4.35 GiB" okur (inceleme bulgusu).
const statPairs = (f: string): Array<{ value: string; unit: string }> =>
  [...src(f).matchAll(/<Stat label="[^"]+"\s+value=\{([^\n]+?)\}\s*\n(?:(?!<Stat )[\s\S]){0,300}?unit: '([^']+)'/g)]
    .map(m => ({ value: m[1], unit: m[2] }));

describe('motor paneli detay grafiği bayt birimi', () => {
  const all = { ...drillUnits('PostgresPanel.tsx'), ...drillUnits('OraclePanel.tsx'), ...drillUnits('RedisPanel.tsx') };

  it('detaylar bulundu (kapı boşa düşmesin)', () => {
    expect(Object.keys(all).length).toBeGreaterThanOrEqual(15);
  });
  it('bayt miktarı → bytes; bayt hızı → B (değişmedi)', () => {
    for (const [metric, unit] of Object.entries(all)) {
      if (RATES.includes(metric)) expect(unit, metric).toBe('B');
      else if (unit === 'B' || unit === 'bytes') expect(unit, metric).toBe('bytes');
    }
    expect(all['redis.memory.used']).toBe('bytes');
    expect(all['postgresql.database.size']).toBe('bytes');
    expect(all['oracledb.tablespace_size.usage']).toBe('bytes');
  });
  it('bayt miktarı kutucuğunun metni de IEC: bytes(…, lang); hız kutucukları eski fmtBytes', () => {
    const pairs = ['PostgresPanel.tsx', 'OraclePanel.tsx', 'RedisPanel.tsx'].flatMap(statPairs);
    const byteTiles = pairs.filter(p => p.unit === 'bytes');
    expect(byteTiles.length).toBeGreaterThanOrEqual(10);
    for (const p of byteTiles) expect(p.value, p.value).toMatch(/^bytes\([^)]+, lang\)$/);
    for (const p of pairs.filter(p => p.unit === 'B')) expect(p.value, p.value).toMatch(/^fmtBytes\(/);
    // Tablo hücresi ve tablespace çubuğu da aynı yol.
    expect(src('PostgresPanel.tsx')).toContain('value={bytes(d.sizeBytes, lang)}');
    expect(src('OraclePanel.tsx')).toContain('{bytes(ts.usedBytes, lang)} / {bytes(ts.maxBytes, lang)}');
    for (const f of ['PostgresPanel.tsx', 'OraclePanel.tsx', 'RedisPanel.tsx']) {
      for (const m of src(f).matchAll(/fmtBytes\(([\w.]+)\)/g)) expect(m[1], f).toMatch(/PerSec$/);
    }
  });
  it('kutucuk metni = detay grafiği metni (EN ve TR birim aynı)', () => {
    expect(bytes(4.67e9, 'en')).toBe('4.35 GiB');
    expect(bytes(4.67e9, 'tr')).toBe('4,35 GiB');
  });
  it("'bytes' CorePanel'de IEC basar (sayfa metniyle aynı birim)", () => {
    const series = [{ groupKey: [], points: [{ time: 1e9, value: 4.67e9 }] }];
    const [frame] = spanSeriesToFrames(series, { unit: 'bytes' });
    const d = frame.fields[1].display!(4.67e9);
    expect(`${d.text}${d.suffix ?? ''}`.trim()).toBe(bytes(4.67e9, 'en'));
  });
});
