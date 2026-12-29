// Metrics sekmesinin düzeni: Windows düzeni yalnız bütün örnekleri Windows sunucusu olan serviste.
import { describe, expect, it } from 'vitest';
import { metricsLayout, type LayoutInput } from './metricsLayout';

const win: LayoutInput = { hosts: ['win-demo-01', 'win-demo-02'], instances: ['win-demo-01', 'win-demo-02'], os: 'windows', hostKind: undefined };

describe('metricsLayout', () => {
  it.each<[string, Partial<LayoutInput>, string]>([
    ['Windows sunucuları', {}, 'windows'],
    ['os.type büyük harfle', { os: 'Windows' }, 'windows'],
    ['Kubernetes', { hosts: [], instances: ['demo-web-abc'], os: 'linux' }, 'classic'],
    ['Kubernetes, os yok', { hosts: [], instances: ['demo-web-abc'], os: '' }, 'classic'],
    ['Kubernetes Windows container', { hosts: [], instances: ['demo-web-abc'] }, 'classic'],
    ['Linux sunucusu', { os: 'linux' }, 'classic'],
    ['karma: pod da var', { instances: ['win-demo-01', 'demo-web-abc'] }, 'classic'],
    ['örnek listesi okunamadı', { instances: null }, 'classic'],
    ['hiçbir şey okunmadı: öteki servisler beklemesin', { hosts: undefined, instances: undefined, os: undefined }, 'classic'],
    ['Linux, host listesi okunuyor', { hosts: undefined, os: 'linux' }, 'classic'],
    ['Windows, host listesi okunuyor', { hosts: undefined }, 'pending'],
    ['Windows, örnekler okunuyor', { instances: undefined }, 'pending'],
    ['os yok, tür okunuyor', { os: '' }, 'pending'],
    ['os yok, sunucu IIS', { os: '', hostKind: 'iis' }, 'windows'],
    ['os yok, sunucu Windows değil', { os: '', hostKind: '' }, 'classic'],
  ])('%s', (_n, patch, want) => { expect(metricsLayout({ ...win, ...patch })).toBe(want); });
});
