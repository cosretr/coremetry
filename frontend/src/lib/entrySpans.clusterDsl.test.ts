import { describe, expect, it } from 'vitest';
import { clusterDSL } from './entrySpans';

// v0.10.2721 — cluster değeri DSL'de tırnaktan taşamaz.
describe('clusterDSL', () => {
  it.each([
    ['', ''],
    ['cl-a', ' AND k8s.cluster.name = "cl-a"'],
    ['a"b', ' AND k8s.cluster.name = "a\\"b"'],
    ['a\\', ' AND k8s.cluster.name = "a\\\\"'],
  ])('%j', (value, want) => expect(clusterDSL(value)).toBe(want));
});
