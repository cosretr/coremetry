import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// v0.10.1229 — Services filtreleri URL'den türetilir; yerel kopya / yazıcı
// efekti geri gelmesin (tek-yön sınıfı).
// services-ui FAZ 3 — durum hook'ta; useState kopyası sayfanın hiçbir dosyasında yok.
const src = ['Services.tsx', 'services/useServicesPage.ts', 'services/ServicesFilters.tsx', 'services/ServiceRow.tsx']
  .map(f => readFileSync(resolve(__dirname, f), 'utf8')).join('\n');

describe('Services URL state', () => {
  it('useUrlParams(SERVICES_URL_SPEC) kullanır', () => {
    expect(src).toContain('useUrlParams(SERVICES_URL_SPEC)');
  });
  it('filtrelerin useState kopyası yok', () => {
    for (const k of ['errorsOnly', 'minSpans', 'minP99', 'ownerTeam', 'sreTeam', 'cluster', 'namespace', 'committedFilter']) {
      expect(src).not.toMatch(new RegExp(`const \\[${k}, set\\w+\\] = useState`));
    }
  });
});
