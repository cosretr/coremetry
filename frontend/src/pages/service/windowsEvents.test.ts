import { describe, expect, it } from 'vitest';
import type { WindowsEvent } from '@/lib/types';
import { TR } from '@/lib/i18n.tr';
import { EN } from '@/lib/i18n.en';
import { clampRegion } from '@/lib/chart/overlays';
import { eventMarks, eventText, incidentLine } from './windowsEvents';

const T = 1_700_000_000e9;
const ev = (kind: string, atSec: number, p: Partial<WindowsEvent> = {}): WindowsEvent => ({ time: T + atSec * 1e9, host: 'win-demo-01', kind, provider: 'P', eventId: 1, text: '', belongs: true, pool: 'demo-web', ...p });

describe('windowsEvents', () => {
  it('bir çöküşün olayları tek işaret; planlı yenileme ve başka sitenin olayı işaretlenmez', () => {
    const m = eventMarks([
      ev('pool_crash', 3), ev('app_crash', 0), ev('dotnet_exception', 1), ev('pool_crash', 600),
      ev('pool_recycle', 1200), ev('pool_crash', 1800, { belongs: false }), ev('service_crash', 2400, { belongs: false }),
    ]);
    expect(m.map(x => x.fromSec)).toEqual([T / 1e9, T / 1e9 + 600]);
    expect(m.every(x => clampRegion(x.fromSec, x.toSec, T / 1e9 - 60, T / 1e9 + 3600) !== null)).toBe(true);
  });
  it('üst cümle son kesintinin en açıklayıcı olayı; sunucunun kapanması siteye de yazılır', () => {
    expect(incidentLine([ev('app_crash', 0), ev('pool_stopped', 2)], 'tr')).toContain('demo-web: havuz kapandı');
    expect(incidentLine([ev('unclean_restart', 0, { belongs: false, pool: undefined })], 'tr')).toContain('Sunucu beklenmedik biçimde kapandı');
    expect(incidentLine([ev('pool_recycle', 0), ev('pool_crash', 0, { belongs: false })], 'tr')).toBeNull();
  });
  it('havuzu bilinmeyen w3wp çökmesi siteye mal edilmez', () => {
    const x = eventText(ev('app_crash', 0, { pool: undefined, belongs: false, app: 'w3wp.exe', module: 'demo.dll' }), 'tr');
    expect(x.title).toBe('w3wp.exe çöktü');
    expect(x.detail).toContain('hangi siteye ait olduğu bilinmiyor');
  });
  it('bilinmeyen tür kaynağıyla yazılır', () => {
    expect(eventText(ev('yeni', 0), 'tr')).toEqual({ title: 'P 1', detail: '', tone: undefined });
  });
  it('sunucunun bütün nedenleri iki dilde var', () => {
    for (const r of ['repeated_failures', 'identity', 'start_failure', 'ping', 'startup_timeout', 'age', 'requests', 'schedule', 'virtual_memory', 'private_memory', 'unhealthy', 'manual', 'config_change'])
      for (const c of [TR, EN]) expect(c).toHaveProperty([`svcwin.ev.reason.${r}`]);
  });
});
