// v0.10.2529 — önyüz pod kimliği sırası Go runtimesig.PodGroupBy ile aynı (tek tanım, iki dil).
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { POD_METRIC_LABELS, POD_RESOURCE_KEYS } from './podIdentity';

describe('podIdentity', () => {
  it('Go PodGroupBy ile aynı sıra', () => {
    const go = readFileSync(resolve(__dirname, '../../../internal/runtimesig/read.go'), 'utf8');
    const m = go.match(/var PodGroupBy = \[\]string\{([^}]*)\}/);
    expect(m).not.toBeNull();
    expect(m![1].split(',').map(x => x.trim().replace(/"/g, ''))).toEqual([...POD_RESOURCE_KEYS]);
  });
  it('VM etiket adları: host_name önce', () => {
    expect(POD_METRIC_LABELS).toEqual(['host_name', 'k8s_pod_name', 'service_instance_id']);
  });
});
