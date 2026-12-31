import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { problemsRedirect } from './problemsRedirect';

describe('problemsRedirect', () => {
  it.each([
    ['?problem=p1', '/inbox?problem=p1'],
    ['?problem=p1&src=notify&env=prod', '/inbox?problem=p1&src=notify&env=prod'],
    ['', null],
    ['?service=svc-a&tab=new', null],
    ['?exc=fp1&problem=p1', null],
  ])('%s → %s', (search, want) => { expect(problemsRedirect(search)).toBe(want); });
  it('/problems rotası yönlendirmeyi replace ile yapar', () => {
    const app = readFileSync(resolve(__dirname, '../App.tsx'), 'utf8');
    expect(app).toContain('path="/problems"       element={<ProblemsRoute />}');
    expect(app).toContain('return to ? <Navigate to={to} replace /> : <Problems />;');
  });
});
