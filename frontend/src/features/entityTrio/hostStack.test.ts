import { describe, it, expect } from 'vitest';
import { hostStackMode, k8sInstanceCount } from './hostStack';

// Sentetik adlar.
describe('hostStack — K8s dışı servis', () => {
  it('örnek adı entity host\'uysa pod sayılmaz', () => {
    expect(k8sInstanceCount(['win-host-01'], ['win-host-01'])).toBe(0);
    expect(k8sInstanceCount(['win-host-01', 'orders-5d9f7c6b8-abcde'], ['win-host-01'])).toBe(1);
    expect(k8sInstanceCount(['orders-5d9f7c6b8-abcde'], [])).toBe(1);
  });
  it('kip: host yok → k8s; yalnız host → host; ikisi → mixed', () => {
    expect(hostStackMode(['p-1'], [])).toBe('k8s');
    expect(hostStackMode([], [])).toBe('k8s');
    expect(hostStackMode(['win-host-01'], ['win-host-01'])).toBe('host');
    expect(hostStackMode([], ['win-host-01'])).toBe('host');
    expect(hostStackMode(['win-host-01', 'p-1'], ['win-host-01'])).toBe('mixed');
  });
});
