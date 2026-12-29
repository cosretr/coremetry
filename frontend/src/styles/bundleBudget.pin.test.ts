import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// bundleBudget.pin — v0.10.1609 (shadcn Faz 1 R2, plan §1.3). İlk-yük
// kapısı üç parçadan oluşur ve biri kablosuz kalırsa kapı YEŞİL ama
// işe yaramaz ("test edilmiş ama ulaşılamaz"): vite.config.ts'teki
// radix/toast grupları (Radix tembel kalsın; catch-all yok, v0.10.2427),
// sourcemap (betik sources[] tarar), betiğin yasak regex'i + bütçesi,
// CI adımı ve npm betiği, ve kabuğun no-restricted-imports bloğu.
const FE = resolve(__dirname, '..', '..');
const read = (p: string) => readFileSync(resolve(FE, p), 'utf8');

describe('bundle bütçe kapısı kablolu', () => {
  it('vite.config.ts: radix + toast grupları catch-all yok, sourcemap açık', () => {
    const cfg = read('vite.config.ts');
    expect(cfg).toContain("{ name: 'toast', test: /node_modules\\/sonner[\\/]/, priority: 86 },");
    // v0.10.1613 (R5, §12 Q8 + operatör): `radix-ui` tek paketi; öncelik 92 =
    // grafana (90) üstü, charts (95) altı.
    expect(cfg).toContain(
      "{ name: 'radix', test: /node_modules\\/(radix-ui|@radix-ui|cmdk|@floating-ui|react-remove-scroll(-bar)?|react-style-singleton|use-callback-ref|use-sidecar|detect-node-es|aria-hidden|get-nonce)[\\/]/, priority: 92 },",
    );
    const prio = (name: string) => Number(new RegExp(`name: '${name}',[^}]*priority: (\\d+)`).exec(cfg)?.[1]);
    expect(prio('radix')).toBeGreaterThan(prio('grafana'));
    expect(prio('radix')).toBeLessThan(prio('charts'));
    expect(cfg).toMatch(/sourcemap:\s*true/);
    // v0.10.2427: node_modules catch-all (`vendor`, 10) KALDIRILDI — tek grup
    // olduğundan yalnız tembel sayfaların lucide ikonlarını + virtual-core'u
    // eager vendor chunk'ına topluyordu (~13 KB gz ilk yük). Geri gelmesin.
    expect(cfg).not.toMatch(/name: 'vendor', test: \/node_modules\/, priority/);
  });

  // v0.10.1647 (CoSRE v2 Faz 2b B1, plan §1.3 / §5.3): AI SDK kapanışı kendi
  // tembel grubunda; grafana (90) altı, 80'li grupların (otel @opentelemetry/api
  // dahil) üstü.
  it('vite.config.ts: ai grubu regex\'i + öncelik 88 + ayrı zod grubu (91)', () => {
    const cfg = read('vite.config.ts');
    expect(cfg).toContain(
      "{ name: 'ai', test: /node_modules\\/(ai|@ai-sdk|swr|throttleit|@standard-schema|eventsource-parser|@vercel\\/oidc|json-schema|use-stick-to-bottom)[\\/]/, priority: 88 },",
    );
    const prio = (name: string) => Number(new RegExp(`name: '${name}',[^}]*priority: (\\d+)`).exec(cfg)?.[1]);
    // zod ayrı grup, grafana üstü (ölçüldü: ai regex'indeyken grafana yuttu → ai → grafana statik import).
    expect(cfg).toContain("{ name: 'zod', test: /node_modules\\/zod[\\/]/, priority: 91 },");
    expect(prio('zod')).toBeGreaterThan(prio('grafana'));
    expect(prio('zod')).toBeLessThan(prio('radix'));
    expect(prio('ai')).toBe(88);
    expect(prio('ai')).toBeLessThan(prio('grafana'));
    expect(prio('ai')).toBeGreaterThan(prio('otel'));
    const re = /node_modules\/(ai|@ai-sdk|swr|throttleit|@standard-schema|eventsource-parser|@vercel\/oidc|json-schema|use-stick-to-bottom)[/]/;
    for (const p of ['node_modules/ai/dist/index.mjs', 'node_modules/@ai-sdk/provider-utils/dist/index.mjs', 'node_modules/json-schema/lib/validate.js']) expect(re.test(p), p).toBe(true);
    for (const p of ['node_modules/zod/v4/index.js', 'node_modules/aria-hidden/dist/index.js', 'node_modules/json-schema-traverse/index.js', 'node_modules/@opentelemetry/api/build/index.js']) expect(re.test(p), p).toBe(false);
  });

  it('scripts/bundle-budget.mjs: yasak kaynak regex\'i, 175 KB, zlib, index.html kümesi', () => {
    const s = read('scripts/bundle-budget.mjs');
    expect(s).toContain('/node_modules\\/(radix-ui|@radix-ui|cmdk|sonner|@floating-ui|react-remove-scroll|aria-hidden|use-sidecar|use-callback-ref|react-style-singleton|get-nonce|detect-node-es)\\//');
    expect(s).toContain('/src\\/components\\/shadcn\\//');
    expect(s).toContain('process.env.BUNDLE_BUDGET_KB || 175'); // 2026-12-28 operatör "büyüyebilir" 170 → 175; önce v0.10.2486 — operatör onaylı artış 164 → 170 (dilim 2); önce v0.10.2427 205.2 → 161.6 KB
    expect(s).toContain('process.env.CSS_BUDGET_KB || 60'); // 2026-12-29 56 → 60 (sade kabuk + denetimler, aynı onay); 2026-12-28 operatör 52 → 56 (sade temalar); önce 2026-12-14 — operatör onaylı artış 50 → 52 (pay kalmadı); önce v0.10.2427 54.0 → 49.3 KB
    expect(s).toContain('gzipSync(buf)');
    expect(s).toContain("'modulepreload'");
    expect(s).toContain("'bundle-budget.txt'");
  });

  it('radix → grafana statik import KAPISI (operatör, R5): ayrıştırma + FAIL', () => {
    const s = read('scripts/bundle-budget.mjs');
    expect(s).toContain("a.startsWith('radix-') && a.endsWith('.js')");
    expect(s).toContain('/^grafana-/.test(m[1])');
    expect(s).toContain('if (radixToGrafana.length) fail(');
    // Ayrıştırıcının kendisi: statik biçimler yakalanır, dinamik import yakalanmaz.
    const re = new RegExp(/STATIC_IMPORT = (\/.*\/g);/.exec(s)![1].slice(1, -2), 'g');
    const hits = (t: string) => [...t.matchAll(re)].map(m => m[1]);
    expect(hits('import{a as b,c}from"./grafana-X1.js";')).toEqual(['grafana-X1.js']);
    expect(hits('x();import"./grafana-Y.js";')).toEqual(['grafana-Y.js']);
    expect(hits('import*as R from"./grafana-Z.js"')).toEqual(['grafana-Z.js']);
    expect(hits('import{a}from"./vendor-Q.js";')).toEqual(['vendor-Q.js']);
    expect(hits('const q=import("./grafana-D.js")')).toEqual([]);
  });

  it('yardımcı ↔ eski sınıf adı çakışma KAPISI (R5): izin listesi değerleri eşit olanlar', () => {
    const s = read('scripts/bundle-budget.mjs');
    // Faz 2 dilim 1 R15 — gap-6'nın son eski tüketicisi (Argo CD) geçti: kural silindi, listeden düştü.
    expect(s).toContain("const ALLOWED_LEGACY_COLLISIONS = ['gap-1', 'gap-2', 'gap-3', 'gap-4', 'sr-only'];");
    expect(s).toContain("css.indexOf('@layer utilities{')");
    expect(s).toContain('if (badCollisions.length) fail(');
    // İzinli gap-* çakışmalarının değeri ancak ölçek px'e çiviliyse eşit.
    expect(read('src/styles/tokens.css')).toMatch(/@theme inline reference \{[\s\S]*--spacing: 4px;[\s\S]*\}/);
    // Faz 2 dilim 1 R1 — izinli gap-N'in eski değeri N×4px (yardımcıyla eşit).
    const g = read('src/styles/globals.css');
    for (const n of [1, 2, 3, 4]) expect(g).toMatch(new RegExp(`\\.gap-${n} \\{ gap: ${n * 4}px; \\}`));
    expect(g).not.toMatch(/\.gap-6 \{/);
  });

  it('ilk yükte izinli liste (R10, operatör): cva/clsx/tailwind-merge çivili, yasakla çakışmıyor', () => {
    const s = read('scripts/bundle-budget.mjs');
    expect(s).toContain('const ALLOWED_IN_ENTRY = [/node_modules\\/(class-variance-authority|clsx|tailwind-merge)\\//];');
    expect(s).toContain('allowed in entry (cva/clsx/tailwind-merge)');
    const forbidden = /const FORBIDDEN_SOURCES = \[([\s\S]*?)\n\];/.exec(s)![1];
    for (const pkg of ['class-variance-authority', 'clsx', 'tailwind-merge']) expect(forbidden).not.toContain(pkg);
  });

  it('CI frontend işi Vite build\'den hemen sonra betiği koşar', () => {
    const ci = readFileSync(resolve(FE, '..', '.github/workflows/ci.yml'), 'utf8');
    const build = ci.indexOf('run: npx vite build');
    const step = ci.indexOf('run: node scripts/bundle-budget.mjs');
    expect(build).toBeGreaterThan(0);
    expect(step).toBeGreaterThan(build);
    // Arada başka adım yok: build ile bütçe adımı arasında tek "- name:".
    expect(ci.slice(build, step).match(/- name:/g)?.length).toBe(1);
  });

  it('npm betiği bundle:check build + ölçüm', () => {
    const pkg = JSON.parse(read('package.json')) as { scripts: Record<string, string> };
    expect(pkg.scripts['bundle:check']).toBe('vite build && node scripts/bundle-budget.mjs');
  });

  it('eslint: kabuk dosyaları Radix/shadcn overlay import edemez', () => {
    const e = read('eslint.config.js');
    const block = e.slice(e.indexOf("'src/components/AppShell.tsx'"));
    for (const f of ['src/App.tsx', 'src/main.tsx', 'src/components/Topbar.tsx', 'src/components/Sidebar.tsx', 'src/components/Toaster.tsx', 'src/components/ContextBar/**']) {
      expect(e).toContain(`'${f}'`);
    }
    expect(block).toContain("'no-restricted-imports'");
    for (const p of ["'radix-ui'", "'@radix-ui/*'", "'cmdk'", "'sonner'", "'**/components/shadcn/**'", "'**/coremetry/overlay/**'",
      // v0.10.1647 (Faz 2b B1): v2 sohbet ağacı + AI SDK kabukta statik yasak.
      "'**/components/cosre/**'", "'./cosre/**'", "'**/components/ai-elements/**'", "'@ai-sdk/*'", "regex: '^ai(/.*)?$'"]) {
      expect(block).toContain(p);
    }
  });

  // v0.10.2348: kabuk dosyaları `@/lib/queries` barrel'ını içe aktarırsa 39
  // sorgu modülü + sayfa modelleri giriş chunk'ına düşer (ölçülen 291 → 271 KB gz).
  it('kabuk dosyaları sorgu barrel\'ını içe aktarmaz', () => {
    for (const f of ['src/components/Sidebar.tsx', 'src/components/CopilotChatGate.tsx', 'src/components/AppShell.tsx']) {
      expect(read(f), f).not.toMatch(/from '@\/lib\/queries'/);
    }
  });
});
