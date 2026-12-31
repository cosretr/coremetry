import { describe, it, expect } from 'vitest';
import type { AnnotationItem } from '@/lib/types';
import { changesState, HISTORY_LEAD_NS, HISTORY_TAIL_NS, historyChanges, historyWindow, PENDING_MAX, withPendingTries, type HistoryAnswer } from './problemHistory';
import { causeTarget } from './causeTarget';

const MIN = 60e9;
const T0 = 1_700_000_000e9;
const P = { service: 'checkout', startedAt: T0 };
const a = (kind: AnnotationItem['kind'], min: number, version?: string): AnnotationItem => ({ ts: T0 + min * MIN, kind, title: `${kind} ${version ?? ''}`, version });

describe('historyWindow', () => {
  it('başlangıçtan 30 dk önce; açık Problem 5 dakika içinde aynı pencere', () => {
    const w = historyWindow(P, T0 + 61 * MIN);
    expect(w.fromNs).toBe(T0 - HISTORY_LEAD_NS);
    expect(historyWindow(P, T0 + 61.5 * MIN)).toEqual(w);
  });
  it('günlerce süren Problem\'de okuma sınırlı', () => {
    expect(historyWindow(P, T0 + 100 * 24 * 60 * MIN).toNs).toBeLessThanOrEqual(T0 + HISTORY_TAIL_NS + 5 * MIN);
  });
});

describe('historyChanges', () => {
  it('yalnız deploy ve rollout; aynı sürüm bir kez; zaman sırasında', () => {
    const got = historyChanges([a('rollout', 4, 'v2'), a('deploy', 3, 'v2'), a('alert_fired', 0), a('rollout', -5), a('event', 1)], P, 9);
    expect(got.map(x => [x.kind, x.version])).toEqual([['rollout', undefined], ['deploy', 'v2']]);
  });
  it('Problem\'in kendi deploy satırı tekrarlanmaz; bitişten sonrası yok', () => {
    const own = { ...P, resolvedAt: T0 + 10 * MIN, recentDeploy: { version: 'v2', timeUnixNs: 1, ageSeconds: 600 } };
    expect(historyChanges([a('rollout', -9, 'v2'), a('deploy', 12, 'v3'), a('deploy', 5, 'v2b')], own, 9).map(x => x.version)).toEqual(['v2b']);
  });
  it('sınır: başlangıca en yakın olanlar kalır', () => {
    expect(historyChanges([a('deploy', -20, 'a'), a('deploy', -2, 'b'), a('deploy', 30, 'c'), a('deploy', 3, 'd')], P, 2).map(x => x.version)).toEqual(['b', 'd']);
    expect(historyChanges(null, P, 4)).toEqual([]);
  });
});

describe('changesState', () => {
  const pend = { items: [], truncated: false, changesPending: true };
  it('sürüyor → sınırda okunamadı; yeniden deneme baştan sayar', () => {
    let a: HistoryAnswer | undefined;
    for (let i = 1; i < PENDING_MAX; i++) { a = withPendingTries(pend, a); expect(changesState(a)).toBe('pending'); }
    a = withPendingTries(pend, a);
    expect(changesState(a)).toBe('failed');
    expect(changesState(withPendingTries(pend, a))).toBe('pending');
  });
  it('kaynak hatası okunamadı, işaretsiz yanıt tamam', () => {
    expect(changesState(withPendingTries({ items: [], truncated: false, changesFailed: true }, undefined))).toBe('failed');
    expect(changesState(withPendingTries({ items: [], truncated: false }, undefined))).toBe('ok');
    expect(changesState(undefined)).toBe('ok');
  });
});

describe('causeTarget', () => {
  const win = { fromNs: T0, toNs: T0 + 60 * MIN };
  it('servis: kendi sayfası, problem penceresiyle', () => {
    expect(causeTarget('payments', win)?.href).toMatch(/^\/service\?name=payments&.*range=/);
  });
  it('dış host: kendi sayfası', () => {
    expect(causeTarget('ext:api.example.com', win)?.href).toMatch(/^\/external\/host\?.*host=api\.example\.com/);
  });
  it.each(['db:oracle@db-1', 'ext:influx/a', 'queue:kafka:orders', ''])('%s: sayfası yok → null', s => {
    expect(causeTarget(s, win)).toBeNull();
  });
});
