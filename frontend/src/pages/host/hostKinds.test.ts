import { describe, it, expect } from 'vitest';
import { osKind, rowKinds } from './hostKinds';

describe('osKind — yalnız bildirilen değer', () => {
  it.each([
    ['linux', 'Red Hat Enterprise Linux CoreOS 415.92.202402130021-0 (Plow)', 'RHCOS'],
    ['', 'Red Hat Enterprise Linux 8.9 (Ootpa)', 'RHEL'],
    ['linux', 'Redhat 8.9', 'RHEL'],
    ['windows', '', 'Windows'],
    ['', 'Microsoft Windows Server 2022 Standard', 'Windows'],
    ['linux', 'Ubuntu 22.04.3 LTS', 'Ubuntu'],
    ['linux', 'Rocky Linux 9.3', 'Rocky Linux'],
    // Çekirdek dizgisi dağıtım söylemez: aynı ek CentOS / Rocky / Oracle'da da var.
    ['linux', 'Linux 4.18.0-513.el8.x86_64', 'Linux'],
    ['linux', 'Linux 4.18.0-513.el8.x86_64 #1 SMP (Red Hat 8.5.0-20)', 'Linux'],
    ['linux', '', 'Linux'],
    ['aix', '', 'aix'],
    ['', '', ''],
  ])('%s | %s → %s', (type, text, want) => {
    expect(osKind(type, text, 'tr')).toBe(want);
  });
});

describe('rowKinds', () => {
  it('iki şey birden olan sunucu ikisini de yazar', () => {
    expect(rowKinds({ kind: { host: 'a', osText: 'Red Hat Enterprise Linux 8.9', middleware: ['jboss'] } }, 'tr')).toEqual(['RHEL', 'JBoss']);
    expect(rowKinds({ attention: 'iis' }, 'tr')).toEqual(['Windows', 'IIS']);
    expect(rowKinds({ attention: 'windows', kind: { host: 'a', osType: 'windows', middleware: ['jboss'] } }, 'en')).toEqual(['Windows', 'JBoss']);
  });
  it('pod işletim sistemi yazmaz (bildirdiği node çekirdeğidir)', () => {
    expect(rowKinds({ kind: { host: 'p', osType: 'linux', podMatches: 1, middleware: ['jboss'] } }, 'tr')).toEqual(['Pod', 'JBoss']);
    expect(rowKinds({ kind: { host: 'p', podMatches: 3 } }, 'tr')).toEqual(['Pod']);
  });
  it('pod olduğunu kendi bildiren satır Pod; belirsiz satır sunucu gibi yazılmaz', () => {
    expect(rowKinds({ kind: { host: 'p', podState: 'reported', middleware: ['jboss'] } }, 'tr')).toEqual(['Pod', 'JBoss']);
    expect(rowKinds({ kind: { host: 'p', podState: 'unknown' } }, 'tr')).toEqual([]);
    expect(rowKinds({ kind: { host: 'p', podState: 'unknown', middleware: ['jboss'] } }, 'tr')).toEqual(['JBoss']);
  });
  it('node os_image ile, bilinmeyen boş', () => {
    expect(rowKinds({ node: { osImage: 'Red Hat Enterprise Linux CoreOS 415' } }, 'tr')).toEqual(['Node', 'RHCOS']);
    expect(rowKinds({ node: {} }, 'tr')).toEqual(['Node']);
    expect(rowKinds({}, 'tr')).toEqual([]);
  });
});
