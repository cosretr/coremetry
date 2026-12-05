import { describe, it, expect } from 'vitest';
import { runningVersion } from './runningVersion';

// v0.10.590 — öncelik ve yer tutucu kuralı effectiveVersionExpr ile aynı.
describe('runningVersion', () => {
  it('image tag service.version\'ın ÖNÜNDE (tag değişimi = rollout)', () => {
    expect(runningVersion({ 'service.version': '1.0.0', 'container.image.tag': 'release.20260817.1' })).toBe('release.20260817.1');
  });
  it('k8s.container.image.tag ikinci sırada', () => {
    expect(runningVersion({ 'k8s.container.image.tag': 'release.20260817.2', 'service.version': '1.0.0' })).toBe('release.20260817.2');
  });
  // v0.10.2564 — sürüm YALNIZ imaj tag'i: service.version asla sürüm değil.
  it('yer tutucu tag atlanır, service.version\'a DÜŞMEZ', () => {
    expect(runningVersion({ 'container.image.tag': 'latest', 'service.version': '2.3.4' })).toBe('');
    expect(runningVersion({ 'container.image.tag': '1.0.0-SNAPSHOT', 'k8s.container.image.tag': '2.3.4' })).toBe('2.3.4');
    expect(runningVersion({ 'service.version': '2.1.6.Final-redhat-00001' })).toBe('');
  });
  it('hiçbiri yoksa boş — uydurma yok', () => {
    expect(runningVersion({ 'service.version': '${project.version}' })).toBe('');
    expect(runningVersion(undefined)).toBe('');
  });
  // v0.10.1044 — SQL listesiyle eşit: dal adı / null bir sürüm değildir.
  it('main/master/HEAD/null/n/a yer tutucu', () => {
    for (const v of ['main', 'master', 'HEAD', 'null', 'n/a', 'NULL']) {
      expect(runningVersion({ 'container.image.tag': v, 'k8s.container.image.tag': '2.3.4' })).toBe('2.3.4');
    }
  });
});
