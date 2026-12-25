import { describe, expect, it } from 'vitest';
import { failedBundleSections, failedSections } from './failedSections';

const ok = { isError: false, data: {} };
const none = { problems: false, bundle: ok, pods: false, anomalies: false };

describe('failedSections', () => {
  it('hepsi okunduysa boş', () => expect(failedSections(none)).toEqual([]));
  it.each([
    ['problems', { problems: true }], ['pods', { pods: true }], ['anomalies', { anomalies: true }],
    ['service', { bundle: { isError: false, data: { failed: ['service'] } } }],
    ['operations', { bundle: { isError: false, data: { failed: ['operations'] } } }],
    ['endpoints', { bundle: { isError: false, data: { failed: ['endpoints'] } } }],
  ])('%s düşünce yalnız o', (name, patch) => expect(failedSections({ ...none, ...patch })).toEqual([name]));
  it('paket hiç okunamazsa üç bölümü de düşmüştür', () => {
    expect(failedBundleSections({ isError: true })).toEqual(['service', 'operations', 'endpoints']);
  });
  it('paketin kendi Problem listesi sayfada çizilmez, adı yazılmaz', () => {
    expect(failedBundleSections({ isError: false, data: { failed: ['problems', 'operations'] } })).toEqual(['operations']);
  });
});
