// colorLeaks — Dalga 4 / mK6 kapısı (v0.9.906)
//
// Ne çiviliyor: `globals.css`in KURAL GÖVDELERİNDE hex/rgba renk
// literali kalmadığı. Tema blokları (`:root`, `[data-theme=…]`) tek
// meşru literal yeridir; dışarıda yazılan her literal ÜÇ temaya birden
// dayatılır ve pratikte "dark temanın rengi light sayfada" demektir.
//
// Neden ayrı bir kapı: tsc bir CSS dosyasına hiç bakmaz, eslint de
// öyle; `undefinedCssRefs` yalnız TANIMSIZ `var(--x)` arar — TANIMLI
// bir token yerine yazılmış bir literal onun için görünmez. `make
// audit`in CSS kuralı yok. Yani bu bozukluk sınıfı dört kapıdan da
// sessizce geçiyordu: ekranda bir şey "bozulmuyor", sadece yanlış
// renkte. Kanonik örnek `.s-fatal`ın dark-tema kırmızısıydı (#ff6b6b):
// beyaz light yüzeyinde ~2.8:1 ölçüyordu, yani üründeki EN yüksek
// önem seviyesi en okunmaz olanıydı.
//
// Muafiyet anahtarı GEREKÇEdir, satır numarası değil (v0.9.887 dersi:
// satıra bağlı muafiyet dosyaya bir import eklenince kayar ve test
// alakasız bir yerde kırmızıya döner). Bir muafiyet, gerekçesi
// ortadan kalktığında ÇIKARILMALI.
import { describe, it, expect } from 'vitest';
import { readLegacyCss } from './legacyCss';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const CSS = readLegacyCss();

// Yorumları BOŞALT, silme — satır numaraları rapora giriyor.
function stripComments(src: string): string {
  return src.replace(/\/\*[\s\S]*?\*\//g, m => m.replace(/[^\n]/g, ' '));
}

// Tema bildirim blokları literal'in meşru evi. `:root { … }` ve
// `[data-theme="x"] { … }` gövdelerini (iç içe kapsamlı olanlar dahil,
// örn. `[data-theme="redhat"] #sidebar`) ayıklıyoruz.
// Her satır, İÇİNDE bulunduğu kuralın seçicisiyle birlikte dönüyor:
// muafiyet gerekçeleri seçiciye bağlı, oysa sızıntı çoğu zaman
// seçiciden birkaç satır AŞAĞIDA (`box-shadow:` kendi satırında).
// Satır-yerel eşleşme burada yanlış cevabı verirdi.
function outsideThemeBlocks(src: string): { line: number; text: string; selector: string }[] {
  const out: { line: number; text: string; selector: string }[] = [];
  let depth = 0;
  let inTheme = false;
  let selector = '';
  let pending = '';
  src.split('\n').forEach((raw, idx) => {
    if (!inTheme && /^\s*(:root|\[data-theme)/.test(raw) && raw.includes('{')) {
      inTheme = true;
      depth = 0;
    }
    if (inTheme) {
      depth += (raw.match(/\{/g) ?? []).length - (raw.match(/\}/g) ?? []).length;
      if (depth <= 0) inTheme = false;
      return;
    }
    if (raw.includes('{')) {
      selector = (pending + ' ' + raw.slice(0, raw.indexOf('{'))).trim();
      pending = '';
    }
    out.push({ line: idx + 1, text: raw, selector });
    if (raw.includes('}')) selector = '';
    if (!raw.includes('{') && !raw.includes('}') && raw.trim() && !raw.includes(':')) {
      pending = raw.trim(); // çok satırlı seçici listesi
    }
  });
  return out;
}

// Kural gövdesinde renk literali imzası. Parçalardan kuruluyor ki bu
// dosyanın KENDİ düzyazısı bir kural sanılmasın (depoda yedi kez ısıran
// tuzak) — ama burada taranan globals.css olduğu için bu yalnız
// tutarlılık; asıl koruma stripComments.
const HEX = '#' + '[0-9a-fA-F]{3,8}' + '\\b';
const RGBA = 'rgba?' + '\\([0-9\\s,.]+\\)';
const LEAK = new RegExp(`(${HEX}|${RGBA})`);

// GEREKÇEYE göre anahtarlanmış muafiyetler. Anahtar = seçici + neden.
const ALLOWED: { selector: string; why: string }[] = [
  {
    selector: '.wf-bar-label',
    why:
      'Etiket bir SPAN ÇUBUĞUNUN üstünde duruyor — zemin sayfa yüzeyi ' +
      'değil, doygun bir waterfall rengi. Beyaz her üç temada da doğru; ' +
      '--text token ailesi burada yanlış olurdu (light temada çubuğun ' +
      'üstüne koyu gri yazardı).',
  },
  {
    selector: 'th.sticky-right, td.sticky-right',
    why:
      'Yönlü örtme gölgesi (-6px 0 8px -8px). --shadow-* ailesinin ' +
      'tamamı aşağı-doğru yayılıyor; yatay bir kademe yok ve bu tek ' +
      'kullanım için token açmak ölü token üretir.',
  },
  {
    selector: 'th.sticky-left, td.sticky-left',
    why:
      'v0.9.1256 — sticky-right ile AYNI gerekçenin ayna hâli: yönlü ' +
      'örtme gölgesi (6px 0 8px -8px), yatay kademeli tek kullanım.',
  },
  {
    selector: '.login-sky',
    why:
      'Giriş ekranının gökyüzü (operatör 2026-12-31): seçili temadan ' +
      'BAĞIMSIZ, tek kullanımlık koyu sahne ve onun ana düğmesi; temaya ' +
      'göre değişen bir değer değil, token açmak ölü token üretir.',
  },
];

describe('globals.css renk literalleri', () => {
  it('kural gövdelerinde hex/rgba literali kalmadı', () => {
    const lines = outsideThemeBlocks(stripComments(CSS));
    const leaks = lines
      .filter(l => LEAK.test(l.text))
      .filter(l => !ALLOWED.some(a => l.selector.includes(a.selector.split(',')[0].trim())));
    expect(
      leaks.map(l => `globals.css:${l.line} ${l.text.trim().slice(0, 100)}`),
    ).toEqual([]);
  });

  it('muafiyetlerin hepsi hâlâ CANLI (bayat girdi = yanlış sebeple yeşil)', () => {
    for (const a of ALLOWED) {
      expect(CSS.includes(a.selector), `${a.selector} kayboldu — muafiyeti ÇIKAR`).toBe(true);
    }
  });
});

// ── mT8: süpürülmüş TSX yüzeyleri DONMUŞ liste olarak korunuyor ────────
// Neden tüm depo değil: `DependenciesTable`ın motor marka renkleri,
// flame/heatmap palet rampaları ve canvas'a `fillStyle` ile basılan
// renkler BİLİNÇLİ istisna (Dalga 4 kapsam sınırı). Hepsini tarayan bir
// kural, muafiyet listesi kadar büyük olur ve hiçbir şeyi çivilemez.
// Bunun yerine: v0.9.907'de temizlenen 15 dosya donduruldu — buralara
// YENİ bir literal girerse regresyondur.
const SWEPT = [
  'pages/Users.tsx', 'pages/AdminSql.tsx', 'pages/settings/PipelineTab.tsx',
  'pages/settings/MaintenanceTab.tsx', 'pages/settings/RolesTab.tsx',
  'pages/adminstats/panels.tsx', 'pages/Events.tsx', 'pages/AdminElastic.tsx',
  'pages/AdminCluster.tsx', 'pages/Watchers.tsx', 'components/RootCausePanel.tsx',
  'features/dependencies/panels/PostgresPanel.tsx', 'pages/service/TopEndpointsCard.tsx',
  'pages/AdminClickhouse.tsx', 'pages/settings/ZoomChannelPicker.tsx',
];

// Dosya-içi muafiyetler, yine GEREKÇEYE göre.
const SWEPT_ALLOW: Record<string, { literal: string; why: string }[]> = {
  'features/dependencies/panels/PostgresPanel.tsx': [
    {
      literal: '#5b8fb9',
      why:
        'PostgreSQL MARKA mavisi (PG_BRAND). Motor kimliği temaya göre ' +
        'değişmemeli; zemin/kenarlık tint\'leri artık BUNDAN türüyor.',
    },
  ],
};

describe('mT8 — süpürülmüş TSX yüzeyleri temiz kaldı', () => {
  const SRC = resolve(__dirname, '..');
  const TSX_LEAK = new RegExp(`(${HEX}|${RGBA}|rgb\\([0-9][0-9\\s,.]*\\))`);

  it.each(SWEPT)('%s', file => {
    const src = stripComments(readFileSync(resolve(SRC, file), 'utf8'))
      .split('\n')
      .map(l => l.replace(/^\s*\/\/.*$/, ''));
    const allow = SWEPT_ALLOW[file] ?? [];
    const leaks = src
      .map((text, i) => ({ line: i + 1, text }))
      .filter(l => TSX_LEAK.test(l.text))
      .filter(l => !allow.some(a => l.text.includes(a.literal)));
    expect(leaks.map(l => `${file}:${l.line} ${l.text.trim().slice(0, 90)}`)).toEqual([]);
  });

  it('muafiyetler hâlâ CANLI', () => {
    for (const [file, list] of Object.entries(SWEPT_ALLOW)) {
      const src = readFileSync(resolve(SRC, file), 'utf8');
      for (const a of list) {
        expect(src.includes(a.literal), `${file} → ${a.literal} kayboldu, muafiyeti ÇIKAR`).toBe(true);
      }
    }
  });
});

describe('mK6 token tanımları', () => {
  // Rol token'ları üç temada da ÇÖZÜLEBİLİR olmalı. --on-accent ve
  // --backdrop bilinçli olarak yalnız :root'ta: değeri üç temada aynı,
  // ve devralınan değeri yeniden yazan bir override ileride sessizce
  // ayrışır. Burada aranan "her temada tanımlı" değil, ":root'ta
  // tanımlı VE tema-bağımlı olanların her temada karşılığı var".
  const rootBlock = CSS.slice(CSS.indexOf(':root'), CSS.indexOf('[data-theme="light"]'));

  it('rol token\'ları :root\'ta tanımlı', () => {
    for (const t of ['--on-accent', '--backdrop', '--fatal', '--shadow-modal']) {
      expect(rootBlock.includes(`${t}:`), `${t} :root'ta yok`).toBe(true);
    }
  });

  it('tema-bağımlı olanlar her üç temada override edilmiş', () => {
    const light = CSS.slice(CSS.indexOf('[data-theme="light"]'), CSS.indexOf('[data-theme="redhat"]'));
    const redhatStart = CSS.indexOf('[data-theme="redhat"]');
    const redhat = CSS.slice(redhatStart, CSS.indexOf('[data-theme="redhat"] body'));
    for (const t of ['--fatal', '--shadow-modal']) {
      expect(light.includes(`${t}:`), `${t} light temada override edilmemiş`).toBe(true);
      expect(redhat.includes(`${t}:`), `${t} redhat temasında override edilmemiş`).toBe(true);
    }
  });

  it('--fatal, --err\'den AYRI bir değer (yoksa seviye ayrımı kaybolur)', () => {
    // .s-fatal'ın tek işi --err'in bir tık üstünü göstermek. Token
    // eklerken en kolay hata onu var(--err)'e bağlamaktır; o durumda
    // "fatal" ile "error" ekranda ayırt edilemez hâle gelir.
    expect(/--fatal:\s*var\(--err\)/.test(CSS)).toBe(false);
  });

  // v0.10.920 — koyu temada --fatal ile --err aynı literal (daha kırmızısı AA
  // geçmiyor). Ayrım o yüzden RENGE değil biçime bağlı: `.s-fatal` dolu
  // --err-solid hap. İnceleme turu: yukarıdaki iddia yalnız `var(--err)`
  // yazımını reddediyordu, literal eşitliği göremiyordu.
  it('.s-fatal, .s-error\'dan BİÇİMLE ayrışır (dolu --err-solid hap)', () => {
    const m = /\.s-fatal\s*\{([^}]*)\}/.exec(CSS);
    expect(m, '.s-fatal kuralı yok').not.toBeNull();
    expect(m![1]).toMatch(/background:\s*var\(--err-solid\)/);
    expect(m![1]).toMatch(/color:\s*var\(--on-accent\)/);
  });

  // v0.10.920 — yeni rol token'ları: bir temada eksik kalırsa o tema KOYU
  // değeri devralır (redhat rozeti koyu zeminle çizilir) ve hiçbir kapı
  // kızarmaz. Her renk token'ı light ve redhat'te de yazılı olmalı.
  it('v0.10.920 rol token\'ları her üç temada tanımlı', () => {
    const light = CSS.slice(CSS.indexOf('[data-theme="light"]'), CSS.indexOf('[data-theme="redhat"]'));
    const redhat = CSS.slice(CSS.indexOf('[data-theme="redhat"]'), CSS.indexOf('[data-theme="redhat"] body'));
    // v0.10.928 — --divider (Y2 iç ayraç) ve --border-control (Y4 ikincil kenarı) eklendi.
    for (const t of ['--accent-hover', '--focus', '--ok-bg', '--warn-bg', '--err-bg', '--info-bg', '--err-solid', '--warn-solid', '--divider', '--border-control']) {
      expect(rootBlock.includes(`${t}:`), `${t} :root'ta yok`).toBe(true);
      expect(light.includes(`${t}:`), `${t} light'ta yok`).toBe(true);
      expect(redhat.includes(`${t}:`), `${t} redhat'te yok`).toBe(true);
    }
  });
});

// v0.10.1611 (shadcn Faz 1 R4) — kapsam globals.css'ten bölünen iki dosyaya
// genişledi. chart.css: uPlot/CorePanel kuralları (globals'tan taşındı) —
// tema bloğu YOK, dolayısıyla hiçbir literal meşru değil. tokens.css:
// shadcn adları globals'a REFERANS; tek literal evi --series-N aynası
// (lib/chartFmt.ts SERIES_PALETTES, tokens.pin eşitliği çiviliyor).
describe('colorLeaks — chart.css ve tokens.css', () => {
  const read = (f: string) => stripComments(readFileSync(resolve(__dirname, f), 'utf8'));
  it('chart.css kural gövdelerinde renk literali yok', () => {
    const leaks = read('chart.css').split('\n').map((t, i) => ({ line: i + 1, t })).filter(l => LEAK.test(l.t));
    expect(leaks).toEqual([]);
  });
  it('tokens.css literali yalnız --series-N bildirimi', () => {
    const leaks = read('tokens.css').split('\n')
      .map((t, i) => ({ line: i + 1, t: t.replace(/--series-\d:\s*#[0-9a-f]{6};/g, '') }))
      .filter(l => LEAK.test(l.t));
    expect(leaks).toEqual([]);
  });
});
