// chipText — Geri al ve son kullanılan çipte düz dil işleç (filtre çubuğu FAZ 3).
import { describe, it, expect } from 'vitest';
import { exprPlainText } from './chipText';

describe('exprPlainText', () => {
  it('IN / NOT IN çipteki adla, ham işleç yok', () => {
    expect(exprPlainText({ k: 'http.method', op: 'IN', v: ['GET', 'POST'] }, 'tr')).toBe('http.method şunlardan biri GET, POST');
    expect(exprPlainText({ k: 'http.method', op: 'NOT IN', v: ['GET'] }, 'en')).not.toMatch(/NOT IN/);
  });
  it('= ≠ simgeyle; EXISTS adıyla', () => {
    expect(exprPlainText({ k: 'kind', op: '=', v: ['server'] }, 'tr')).toBe('kind = server');
    expect(exprPlainText({ k: 'kind', op: '!=', v: ['server'] }, 'tr')).toBe('kind ≠ server');
    expect(exprPlainText({ k: 'db.system', op: 'EXISTS', v: [] }, 'tr')).not.toMatch(/EXISTS/);
  });
  it('çipe dönüşemeyen ifade ham kalır (çip de ham gösterir)', () => {
    expect(exprPlainText({ k: 'duration_ms', op: '>', v: ['500'] }, 'tr')).toBe('duration_ms > 500');
  });
});
