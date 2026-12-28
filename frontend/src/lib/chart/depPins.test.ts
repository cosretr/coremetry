import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// depPins.test.ts — v0.10.283 (docs/audit/chart-layer.md Dilim 0, SÖZLEŞME).
//
// `@grafana/ui` `^13.1.2` caret'i npm `latest` 13.2.x'i kapsıyordu ve o
// sürümler React ≥19 peer istiyor; repo React 18.3.1 pin. Lock koruyordu,
// sözleşme korumuyordu: temiz `npm install` / `npm update` peer çakışması
// ya da `--legacy-peer-deps` ile React-19-hedefli ağaç. İkinci risk: uPlot
// çift kopyası — `@grafana/ui` exact 1.6.32, bizim caret drift ederse
// `uPlot.sync` registry'si modül düzeyinde ikiye bölünür; hata yok, uyarı
// yok, imleç sadece geçmez. Bu test package.json'u SÖZLEŞME olarak okur.
const pkg = JSON.parse(readFileSync(resolve(__dirname, '../../../package.json'), 'utf8')) as {
  dependencies: Record<string, string>;
  overrides?: Record<string, string | Record<string, string>>;
};

describe('chart layer dependency pins (Dilim 0)', () => {
  it('@grafana/* ve uplot TAM pin — caret/tilde yok', () => {
    for (const name of ['@grafana/ui', '@grafana/data', 'uplot']) {
      const v = pkg.dependencies[name];
      expect(v, name).toBeDefined();
      expect(v, `${name} caret/tilde taşımamalı (${v})`).toMatch(/^\d+\.\d+\.\d+$/);
    }
    expect(pkg.dependencies['@grafana/ui']).toBe(pkg.dependencies['@grafana/data']);
  });
  it('uplot override = @grafana/ui\'nin exact pin\'i (tek kopya)', () => {
    expect(pkg.overrides?.uplot).toBe(pkg.dependencies.uplot);
    expect(pkg.overrides?.uplot).toBe('1.6.32');
  });
  // v0.10.1600 — React 19'a geçildi. @grafana/ui + @grafana/data 13.1.x peer'ı
  // hâlâ `react ^18.0.0` (13.2+ `>=19` ister, 18'i bırakır). Uyumsuzluk global
  // --legacy-peer-deps ile DEĞİL, package.json `overrides`'ta paket-kapsamlı
  // `$react` / `$react-dom` ile çözülür → `npm ci` deterministik, ağaçta tek
  // React kopyası. CorePanel + tüm chart testleri React 19 altında yeşil.
  // Bu blok @grafana/ui 13.2+'ya geçince (peer >=19) silinmeli.
  it('React 19 exact pin; @grafana/* 13.1.x peer uyumsuzluğu overrides ile kapsamlı', () => {
    const deps = pkg.dependencies;
    expect(deps.react).toMatch(/^19\.\d+\.\d+$/);
    expect(deps['react-dom']).toBe(deps.react);
    expect(deps['@grafana/ui']).toMatch(/^13\.1\./);
    const ov = pkg.overrides ?? {};
    expect(ov['react-custom-scrollbars-2']).toEqual({ react: '$react', 'react-dom': '$react-dom' });
    // v0.10.2686 — react-router-dom-v5-compat 6.x, react-router 6.30.6'yı çekiyor (GHSA-x8j4-g9rr-8j87,
    // 6.x yaması yok). @grafana/ui ondan yalnız `Link` alıyor; 7.x aynı adı dışa aktarıyor.
    expect(ov['@grafana/ui']).toEqual({
      react: '$react', 'react-dom': '$react-dom', 'react-router-dom-v5-compat': 'npm:react-router@^7.18.5',
    });
    // v0.10.2681 — papaparse: @grafana/data 5.5.3'ü tam pinliyor; 5.7.1 öncesi
    // GHSA-2m3w-6mh6-8j3w (tırnaklı CSV'de karesel süre). Grafana yükseltince silinir.
    expect(ov['@grafana/data']).toEqual({ react: '$react', 'react-dom': '$react-dom', papaparse: '5.7.2' });
    expect(ov['react-table']).toEqual({ react: '$react' });
  });
  it('kilitte zafiyetli react-router (6.0.0 – 7.18.2) kopyası yok; Grafana compat\'tan yalnız Link alır', () => {
    const lock = JSON.parse(readFileSync(resolve(__dirname, '../../../package-lock.json'), 'utf8')) as {
      packages: Record<string, { name?: string; version?: string }>;
    };
    const copies = Object.entries(lock.packages)
      .filter(([k, v]) => (v.name ?? k.split('node_modules/').pop()) === 'react-router')
      .map(([k, v]) => ({ k, v: (v.version ?? '').split('.').map(Number) }));
    expect(copies.length).toBeGreaterThan(0);
    const bad = copies.filter(({ v: [M, m, p] }) => M === 6 || (M === 7 && (m < 18 || (m === 18 && p < 3))));
    expect(bad.map(b => b.k)).toEqual([]);
    const link = readFileSync(resolve(__dirname, '../../../node_modules/@grafana/ui/dist/esm/components/Link/Link.mjs'), 'utf8');
    expect(link).toMatch(/import \{ Link as [\w$]+ \} from 'react-router-dom-v5-compat'/);
  });
  // v0.10.1613 (shadcn Faz 1 R5, plan §5.5): DOM'u şekillendiren UI
  // kütüphaneleri TAM pin — minor sürüm işaretlemeyi/davranışı değiştirir
  // (Radix odak/Esc, cmdk filtre, sonner yığını). shadcn@4.21.5 `radix-ui`
  // tek paketini üretiyor (§12 Q8); @radix-ui/* doğrudan bağımlılık değil.
  it('radix-ui, cmdk, sonner tam pin; @radix-ui/* doğrudan değil', () => {
    const deps = pkg.dependencies;
    expect(deps['radix-ui']).toBe('1.10.1');
    expect(deps.cmdk).toBe('1.1.1');
    expect(deps.sonner).toBe('2.0.8');
    expect(Object.keys(deps).filter(n => n.startsWith('@radix-ui/'))).toEqual([]);
  });
});
