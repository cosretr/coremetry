import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { podCpuText, podMemText, podLimitHint, podStatusText, podReadyText, podReadyTone, podReadySortValue,
  podReadyTimeText, podReadyTimeSortValue, podReadySummaryText } from './podUsage';

// v0.10.2194 — pod kullanımı OpenShift Console gibi mutlak; limit yüzdesi ipucu.
describe('pod kullanım hücreleri', () => {
  it('CPU çekirdek, 3 ondalık', () => {
    expect(podCpuText(0.0041, 'en')).toBe('0.004 cores');
    expect(podCpuText(1.25, 'en')).toBe('1.250 cores');
    expect(podCpuText(1.25, 'tr')).toBe('1,250 çekirdek');
    expect(podCpuText(undefined, 'en')).toBe('');
  });
  it('bellek ikili birim, 1 ondalık', () => {
    expect(podMemText(248.3 * 1024 ** 2)).toBe('248.3 MiB');
    expect(podMemText(1.2 * 1024 ** 3)).toBe('1.2 GiB');
    expect(podMemText(0)).toBe('0 B');
  });
  it('limit yüzdesi yalnız limit varken', () => {
    expect(podLimitHint(45.4, 'en')).toBe('· 45% of limit');
    expect(podLimitHint(45.4, 'tr')).toBe('· limit: %45');
    expect(podLimitHint(undefined, 'en')).toBe('');
    expect(podLimitHint(0, 'tr')).toBe('');
  });
  it('durum i18n: EN faz adı, TR Türkçe', () => {
    expect(podStatusText({ phase: 'Running' }, 'en')).toBe('Running');
    expect(podStatusText({ phase: 'Pending' }, 'en')).toBe('Pending');
    expect(podStatusText({ phase: 'Failed' }, 'en')).toBe('Failed');
    expect(podStatusText({ phase: 'Running' }, 'tr')).not.toBe('Running');
  });
  it('Pods sekmesi ve namespace detayı bu yardımcılardan geçer', () => {
    const page = readFileSync(new URL('../Clusters.tsx', import.meta.url), 'utf8');
    expect(page).toContain("case 'phase': return podStatusText(r, lang)");
    expect(page).toContain("podCpuText(r.cpuCores, lang)");
    expect(page).toContain("hidden: ['cluster', 'cpuPct', 'memPct',");
    const ns = readFileSync(new URL('./NamespaceDetail.tsx', import.meta.url), 'utf8');
    expect(ns).toContain("podMemText(r.memBytes)");
    expect(ns).not.toContain("'Mem / limit'");
  });
});

// v0.10.2245 — Ready kolonu: hazır / toplam container, eksikte uyarı tonu.
describe('pod Ready hücresi', () => {
  it('"2/2", eksikte warn, bilinmiyorsa boş', () => {
    expect(podReadyText({ readyContainers: 2, containers: 2 })).toBe('2/2');
    expect(podReadyTone({ readyContainers: 2, containers: 2 })).toBeUndefined();
    expect(podReadyText({ containers: 3 })).toBe('0/3');
    expect(podReadyTone({ readyContainers: 1, containers: 3 })).toBe('warn');
    expect(podReadyText({})).toBe('');
    expect(podReadyTone({})).toBeUndefined();
  });
  it('sıralama: oran, bilinmeyen en sonda', () => {
    expect(podReadySortValue({ readyContainers: 1, containers: 2 })).toBe(0.5);
    expect(podReadySortValue({})).toBe(-1);
  });
  it('iki pod tablosu da Ready kolonunu taşır', () => {
    for (const f of ['../Clusters.tsx', './NamespaceDetail.tsx']) {
      const src = readFileSync(new URL(f, import.meta.url), 'utf8');
      expect(src).toMatch(/id: 'ready',\s+label: ('Ready'|'clusters\.wl\.ready'|t\()/);
      expect(src).toContain('tone: podReadyTone');
    }
  });
});

// v0.10.2622 — hazır olma süresi biçimi ve servis özeti.
describe('hazır olma süresi', () => {
  it('iki dilde açık süre', () => {
    expect(podReadyTimeText(42, 'tr')).toBe('42 sn');
    expect(podReadyTimeText(42, 'en')).toBe('42 s');
    expect(podReadyTimeText(130, 'tr')).toBe('2 dk 10 sn');
    expect(podReadyTimeText(130, 'en')).toBe('2 min 10 s');
    expect(podReadyTimeText(120, 'tr')).toBe('2 dk');
    expect(podReadyTimeText(725, 'tr')).toBe('12 dk');
    expect(podReadyTimeText(3900, 'tr')).toBe('1 sa 5 dk');
    expect(podReadyTimeText(3600, 'en')).toBe('1 h');
    expect(podReadyTimeText(0.4, 'en')).toBe('1 s');
  });
  it('bilinmiyorsa boş', () => {
    expect(podReadyTimeText(undefined, 'tr')).toBe('');
    expect(podReadyTimeText(0, 'tr')).toBe('');
    expect(podReadyTimeText(-3, 'tr')).toBe('');
    expect(podReadyTimeText(Number.NaN, 'tr')).toBe('');
  });
  it('sıralama: bilinmeyen en sonda', () => {
    expect(podReadyTimeSortValue({ readySeconds: 12 })).toBe(12);
    expect(podReadyTimeSortValue({})).toBe(-1);
  });
  it('özet: medyan · en uzun · N pod; değer yoksa boş', () => {
    expect(podReadySummaryText([30, 130, 40, undefined], 'tr')).toBe('Hazır olma süresi: medyan 40 sn · en uzun 2 dk 10 sn (3 pod)');
    expect(podReadySummaryText([30, 50], 'en')).toBe('Time to Ready: median 40 s · longest 50 s (2 pods)');
    expect(podReadySummaryText([30], 'en')).toBe('Time to Ready: median 30 s · longest 30 s (1 pod)');
    expect(podReadySummaryText([undefined, 0], 'tr')).toBe('');
  });
});
