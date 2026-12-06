// v0.10.2601 — istek başlığına açık sayfa (presence_page.go).
import { describe, expect, it } from 'vitest';
import { withPageHeader } from './api';

describe('withPageHeader', () => {
  it('yolu yazar, çağıranın başlıklarını ve kendi değerini korur, 200 karakterde keser', () => {
    const h = withPageHeader({ 'Content-Type': 'application/json' }, { pathname: '/trace/4bf9', search: '?x=1' });
    expect(h.get('X-Coremetry-Page')).toBe('/trace/4bf9?x=1');
    expect(h.get('Content-Type')).toBe('application/json');
    expect(withPageHeader({ 'X-Coremetry-Page': '/kendi' }, { pathname: '/a', search: '' }).get('X-Coremetry-Page')).toBe('/kendi');
    expect(withPageHeader(undefined, { pathname: '/' + 'a'.repeat(300), search: '' }).get('X-Coremetry-Page')?.length).toBe(200);
    expect(withPageHeader(undefined, undefined).has('X-Coremetry-Page')).toBe(false);
  });
});
