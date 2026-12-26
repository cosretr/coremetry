// v0.10.2720 (H14) — grafikte bir sürüm bir işaret, adıyla.
import { describe, expect, it } from 'vitest';
import type { AnnotationItem } from '@/lib/types';
import { rolloutRegions } from './tabs';

const at = (sec: number, kind: AnnotationItem['kind'], version?: string): AnnotationItem => ({ ts: sec * 1e9, kind, title: kind, version });
const marks = (...items: AnnotationItem[]) => rolloutRegions(items, 'Rollout').map(r => [r.fromSec, r.label]);

describe('rolloutRegions', () => {
  it('deploy + iki cluster rollout aynı sürüm: tek işaret, en erken anda', () => {
    expect(marks(at(130, 'rollout', '1.4.2'), at(100, 'deploy', '1.4.2'), at(160, 'rollout', '1.4.2'), at(90, 'event')))
      .toEqual([[100, '▼ 1.4.2']]);
  });
  it('eski sürüme dönüş ayrı işaret; sürümsüz yeniden başlatma durur', () => {
    expect(marks(at(1, 'deploy', '1.4.1'), at(2, 'deploy', '1.4.2'), at(3, 'rollout'), at(4, 'rollout', '1.4.2'), at(5, 'rollout', '1.4.1')))
      .toEqual([[1, '▼ 1.4.1'], [2, '▼ 1.4.2'], [3, 'Rollout'], [5, '▼ 1.4.1']]);
  });
});
