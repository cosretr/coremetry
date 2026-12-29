// O11: ayrıntı sayfasında menüde üst sayfa seçili görünür.
import { describe, expect, it } from 'vitest';
import { activeNavHref } from './Sidebar';

describe('activeNavHref', () => {
  it.each([
    ['/services', '', '/services'], ['/service', '?name=a', '/services'], ['/service/backtrace', '', '/services'],
    ['/service-map', '', '/service-map'], ['/endpoint', '', '/endpoints'], ['/pod', '', '/clusters'],
    ['/database', '', '/databases'], ['/databases/slow-queries', '', '/databases'], ['/messaging/topic', '', '/messaging'],
    ['/external/host', '', '/external'], ['/entity', '?id=host:win-01', '/hosts'], ['/entity', '?id=host%3Awin-01', '/hosts'],
    ['/entity', '?id=node:c/w1', '/clusters'], ['/trace', '', '/traces'], ['/trace/compare', '', '/traces'],
    ['/dashboard', '', '/dashboards'], ['/system/sql', '', '/system'], ['/anomalies/a1', '', '/inbox'],
    ['/runbook-exec', '', '/runbooks'], ['/slos', '', '/slos'],
  ])('%s%s → %s', (path, search, want) => { expect(activeNavHref(path, search)).toBe(want); });
  it('menüde karşılığı olmayan sayfada hiçbir satır seçili değil', () => {
    for (const p of ['/profile', '/settings/smtp', '/users', '/']) expect(activeNavHref(p)).toBeNull();
    expect(activeNavHref(null)).toBeNull();
  });
});
