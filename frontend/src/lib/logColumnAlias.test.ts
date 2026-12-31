import { describe, it, expect } from 'vitest';
import { canonicalLogColumns, logColumnIdOf, toggleLogColumn } from './logColumnAlias';
import { DEFAULT_LOG_COLUMNS, normalizeLogColumns } from '@/components/LogTable';
import { addLogColumn, addableLogColumns } from '@/pages/logs/logColumns';

// 2026-12-31 (operatör: "İki defa pod name var") — hazır Pod sütunu ile ham
// kubernetes.pod_name yan yana aynı değeri gösteriyordu.
describe('log sütunu takma adları', () => {
  it('kayıtlı tercihteki ham pod alanı ikinci sütun açmaz', () => {
    expect(normalizeLogColumns(['level', 'cluster', 'pod', 'container.name', 'message', 'kubernetes.pod_name']))
      .toEqual(['level', 'cluster', 'pod', 'container.name', 'message']);
  });
  it('yalnız ham alan seçiliyse Pod sütunu olur, yeri korunur', () => {
    expect(canonicalLogColumns(['k8s.pod.name', 'message'])).toEqual(['pod', 'message']);
  });
  it('cluster alanları da tek sütun', () => {
    expect(canonicalLogColumns(['cluster', 'openshift.labels.cluster', 'k8s.cluster.name'])).toEqual(['cluster']);
  });
  it('başka alanlara dokunulmaz', () => {
    for (const f of ['container.name', 'kubernetes.container_name', 'service.name', 'message']) expect(logColumnIdOf(f)).toBe(f);
  });
  it('ekleme: Pod varken ham alan eklenmez ve aday olarak çıkmaz', () => {
    expect(addLogColumn(DEFAULT_LOG_COLUMNS, 'kubernetes.pod_name')).toEqual(DEFAULT_LOG_COLUMNS);
    expect(addableLogColumns(DEFAULT_LOG_COLUMNS, [], ['kubernetes.pod_name', 'http.route'], '')).toEqual(['http.route']);
  });
  it('aç/kapa: ham alandan Pod sütunu kaldırılır ve geri gelir', () => {
    expect(toggleLogColumn(['pod', 'message'], 'kubernetes.pod_name')).toEqual(['message']);
    expect(toggleLogColumn(['message'], 'kubernetes.pod_name')).toEqual(['message', 'pod']);
  });
});
