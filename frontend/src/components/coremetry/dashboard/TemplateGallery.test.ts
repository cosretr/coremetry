import { expect, it } from 'vitest';
import { templateStatus, templateTitle } from './TemplateGallery';
import type { DashboardTemplate } from '@/lib/types';

const tpl = (missing: string[]) => ({ id: 'x', name: 'X', description: 'Açıklama', tags: [], panelCount: 6, checked: true, missing }) as unknown as DashboardTemplate;

it('rozet eksik SAYISINI yazar; adların tam listesi ipucunda, satır satır', () => {
  const t = tpl(['jvm_memory_used_bytes', 'jvm_gc_duration_seconds', 'jvm_threads_count']);
  expect(templateStatus(t, 'en')).toEqual({ tone: 'warn', text: '3 metrics missing' });
  expect(templateStatus(tpl(['a']), 'en').text).toBe('1 metric missing');
  expect(templateTitle(t, 'en')).toContain('Missing metrics:\njvm_memory_used_bytes\njvm_gc_duration_seconds\njvm_threads_count');
  expect(templateTitle(tpl([]), 'en')).not.toContain('Missing');
});
