import { describe, it, expect, vi, afterEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { logsRequestWindow, logsUseTimeRange } from './logsTraceWindow';

// v0.10.690 — Logs sayfası traceId + mutlak aralıkta pencereyi gönderir
// (derin bağlantı), göreli aralıkta göndermez (sunucu türetir).
describe('logsUseTimeRange (v0.10.690)', () => {
  it('traceId yok → aralık her zaman', () => {
    expect(logsUseTimeRange('', { preset: '30m' })).toBe(true);
  });
  it('traceId + custom mutlak → aralık gönderilir', () => {
    expect(logsUseTimeRange('abc', { preset: 'custom', fromMs: 1, toMs: 2 })).toBe(true);
  });
  it('traceId + göreli ya da sınırsız custom → gönderilmez', () => {
    expect(logsUseTimeRange('abc', { preset: '30m' })).toBe(false);
    expect(logsUseTimeRange('abc', { preset: 'custom' })).toBe(false);
  });
});

// Karar 11 (log-search-v2-audit §4) — örneklenmiş trace + göreli aralık ES'e
// zaman süzgeçsiz gidiyordu: göreli aralık fallbackFrom/fallbackTo olarak
// gider (sunucu yalnız trace'in penceresi çözülemezse uygular).
describe('logsRequestWindow (karar 11)', () => {
  afterEach(() => { vi.useRealTimers(); });
  const nowMs = Date.UTC(2026, 9, 17, 12, 0, 0);
  it('traceId + göreli aralık → from/to yok, göreli aralık geri düşüş olarak gider', () => {
    vi.useFakeTimers(); vi.setSystemTime(nowMs);
    const w = logsRequestWindow('abc', { preset: '30m' });
    expect(w.from).toBeUndefined();
    expect(w.to).toBeUndefined();
    expect(w.fallbackTo).toBe(nowMs * 1_000_000);
    expect(w.fallbackFrom).toBe((nowMs - 30 * 60_000) * 1_000_000);
  });
  it('traceId yok → sayfanın aralığı from/to, geri düşüş yok', () => {
    vi.useFakeTimers(); vi.setSystemTime(nowMs);
    expect(logsRequestWindow('', { preset: '30m' })).toEqual({ from: (nowMs - 30 * 60_000) * 1_000_000, to: nowMs * 1_000_000 });
  });
  it('traceId + mutlak aralık → from/to aynen (derin bağlantı), geri düşüş yok', () => {
    expect(logsRequestWindow('abc', { preset: 'custom', fromMs: 1000, toMs: 2000 })).toEqual({ from: 1000 * 1_000_000, to: 2000 * 1_000_000 });
  });
});

describe('BAĞLANMA (Logs.tsx)', () => {
  const src = readFileSync(resolve(__dirname, '../pages/Logs.tsx'), 'utf8');
  it('pencere kuralı yardımcıdan; eski "aralık her zaman yok sayılır" yazımı yok', () => {
    expect(src).toContain('return logsRequestWindow(traceId, range);');
    expect(src).toContain('() => logsWindowNs(filter.traceId, range, nowTick),');
    expect(src).not.toContain('const useTimeRange = !filter.traceId;');
    expect(src).not.toContain('searches across full retention');
  });
  it('geri düşüş liste, seviye sayımı, histogram ve alan istatistiğine gider', () => {
    expect(src).toContain('const { from, to, fallbackFrom, fallbackTo } = useMemo(');
    expect(src).toContain("queryKey: ['logs', 'sev-volume', from, to, fallbackFrom, fallbackTo,");
    expect(src).toContain('<LogsHistogram range={{ from, to, fallbackFrom, fallbackTo }}');
    expect((src.match(/fallbackFrom, fallbackTo, \/\/ karar 11/g) ?? []).length).toBeGreaterThanOrEqual(3); // alan kapsamı + liste + seviye sayımı
    const hist = readFileSync(resolve(__dirname, '../components/LogsHistogram.tsx'), 'utf8');
    expect(hist).toContain('fallbackFrom: range.fallbackFrom, fallbackTo: range.fallbackTo,');
  });
});
