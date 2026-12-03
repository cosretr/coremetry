// v0.10.2529 (operatör: "Problems sekmesinde exceptions en yukarıda olsun") — yeni görünümün
// Problems sekmesinde exception grupları ilk bölüm (servis: dikkat şeridinin hemen altı);
// diğer bölümler önceki göreli sırasıyla altta. Pod sayfasında exception bölümü yok.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function problemCase(file: string): string[] {
  const src = readFileSync(resolve(__dirname, file), 'utf8');
  const at = src.indexOf("case 'problem':");
  const body = src.slice(at, src.indexOf('case ', at + 5));
  return [...body.matchAll(/<([A-Z]\w+)/g)].map(m => m[1]);
}

describe('Problems sekmesi bölüm sırası', () => {
  it('servis: dikkat şeridi → exception grupları → problemler → anomaliler → SLO', () => {
    expect(problemCase('ServicePage.tsx')).toEqual(['ServiceAttentionStrip', 'ServiceExceptions', 'ProblemsTab', 'ServiceAnomalies', 'ServiceSlos']);
  });
  it('endpoint: exception\'lar → problemler', () => {
    expect(problemCase('EndpointPage.tsx')).toEqual(['ExceptionsSection', 'ProblemsTab']);
  });
  it('pod: yalnız problemler (exception bölümü yok)', () => {
    expect(problemCase('PodPage.tsx')).toEqual(['ProblemsTab']);
  });
});
