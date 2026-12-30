import { describe, it, expect } from 'vitest';
import { readLegacyCss } from './legacyCss';
import { SERIES_PALETTES } from '../lib/chartFmt';
import { DEFAULT_RAMP_TOKENS } from '../lib/chart/heatmapRamp';
import { THEME_IDS, themeEntry, type Theme, type ThemeContrast } from '../lib/themeRegistry';
import { MEDIAN_COLOR, REST_COLOR } from '../pages/service/podLines';
import { contrastRatio, hexDecls, themeBlockBody } from './themeBlocks';

// contrastTokens — v0.10.920 (sade palet, operatör onayı 2026-09-25).
//
// Tokenlar OKLCH ile karşıtlık hedeflerine göre çözüldü ve dış bir betikle
// doğrulandı. İnceleme turu: o doğrulama repo DIŞINDAydı (scratch), kendi
// JSON modelini denetliyordu, CSS'i değil; bir kez kaydı bile (light
// --fatal). Bu kapı aynı çift tablosunu DOĞRUDAN globals.css'ten okur.
//
// Eşikler WCAG 2.x: normal metin 4.5, birincil metin 7 (AAA hedefi —
// hiyerarşinin tepesi), UI sınırı/odak/grafik işareti 3 (1.4.11),
// devre dışı metin 3 (1.4.3 muaf ama okunur taban).
//
// Kapsam dürüstçe: yalnız hex değerli tokenlar çözülür; color-mix/rgba
// (--accent-soft, gölgeler) burada ölçülmez.

const RAW = readLegacyCss();
const CSS = RAW.replace(/\/\*[\s\S]*?\*\//g, '');

function block(re: RegExp): Map<string, string> {
  const m = re.exec(CSS);
  if (!m) throw new Error(`blok yok: ${re}`);
  return hexDecls(m[1]);
}
// Koyu kenar menüsü taşıyan açık temalar: Kurumsal ve Legacy.
const RAILS = (['redhat', 'legacy'] as const).map(t => [t, block(new RegExp(`\\[data-theme="${t}"\\] #sidebar\\s*\\{([\\s\\S]*?)\\n\\}`))] as const);

// v0.10.1847 — temalar kayıttan (lib/themeRegistry.ts); her blok kendi
// tokenlarını AÇIKÇA yazar (themeRegistry.pin tamlık kapısı), yani :root'a
// düşüş yok — eksik token burada fırlatır, koyu değer ölçülmez.
const BLOCKS = new Map(THEME_IDS.map(id => [id, hexDecls(themeBlockBody(RAW, id))] as const));
function tok(theme: Theme, name: string): string {
  const v = BLOCKS.get(theme)?.get(name);
  if (!v) throw new Error(`${theme} ${name} hex değil ya da yok`);
  return v;
}
const railTok = (theme: Theme, rail: Map<string, string>) => (name: string): string => rail.get(name) ?? tok(theme, name);

const ratio = contrastRatio;

const THEMES: readonly Theme[] = THEME_IDS;
const BGS = ['--bg0', '--bg1', '--bg2', '--bg3'];

// v0.10.1850 — eşik katmanı kayıttaki `contrast` alanından (themes-proposal
// §4 tablo, "YK" sütunu). 'aa' = repo eşikleri (değişmedi). 'aaa' = Yüksek
// Kontrast: birincil metin ≥15, tüm okunan metin + durum + vurgu üstü ≥7,
// devre dışı ≥4.5, çerçeve ≥3 (1.4.11), form kenarı ≥7, ikincil kenar ≥4.5,
// seri ≥4.5. --divider bandı her katmanda aynı (operatör: güç --border'dan).
const TIERS = {
  aa:  { text: 7,  body: 4.5, faint: 3,   borderStrong: 3, borderControl: 2,   border: 0, series: 3 },
  aaa: { text: 15, body: 7,   faint: 4.5, borderStrong: 7, borderControl: 4.5, border: 3, series: 4.5 },
} as const satisfies Record<ThemeContrast, Record<string, number>>;

function failures(theme: Theme): string[] {
  const t = (n: string) => tok(theme, n);
  const T = TIERS[themeEntry(theme).contrast];
  const out: string[] = [];
  const need = (label: string, fg: string, bg: string, min: number) => {
    const r = ratio(fg, bg);
    if (r < min) out.push(`${theme}: ${label} ${fg} / ${bg} = ${r.toFixed(2)} (< ${min})`);
  };
  for (const bg of BGS) {
    need(`--text on ${bg}`, t('--text'), t(bg), T.text);
    need(`--text2 on ${bg}`, t('--text2'), t(bg), T.body);
    need(`--text3 on ${bg}`, t('--text3'), t(bg), T.body);
    need(`--accent2 on ${bg}`, t('--accent2'), t(bg), T.body);
    need(`--focus vs ${bg}`, t('--focus'), t(bg), 3);
    for (const s of ['--ok', '--warn', '--err', '--info']) need(`${s} on ${bg}`, t(s), t(bg), T.body);
    // v0.10.1844 — sinyal türü rozet metni (ikon + metin) bg0–bg2'de normal metin eşiği
    // (v0.10.1850: katman eşiği — 'aaa' temada ≥7).
    if (bg !== '--bg3') for (const s of ['--sig-metric', '--sig-trace', '--sig-log']) need(`${s} on ${bg}`, t(s), t(bg), T.body);
  }
  need('--text3 on --accent-bg', t('--text3'), t('--accent-bg'), T.body);
  need('--accent2 on --accent-bg', t('--accent2'), t('--accent-bg'), T.body);
  need('--text-faint on --bg1 (devre dışı)', t('--text-faint'), t('--bg1'), T.faint);
  need('--border-strong vs --bg1 (form kenarı)', t('--border-strong'), t('--bg1'), T.borderStrong);
  if (T.border) need('--border vs --bg1 (çerçeve, YK)', t('--border'), t('--bg1'), T.border);
  // v0.10.928 (Y2) — iç ayraç BANTTA: görünür ama çerçeveden (--border)
  // yumuşak; bg2 hover satırında/şeritlerinde kaybolmaz. Ayraç dekoratif
  // (1.4.11 muaf) — alt sınır okunurluk, üst sınır "ikinci çerçeve olmasın".
  const div1 = ratio(t('--divider'), t('--bg1'));
  if (div1 < 1.15 || div1 > 1.3) out.push(`${theme}: --divider vs --bg1 = ${div1.toFixed(2)} (1.15–1.30 bandı dışında)`);
  if (div1 >= ratio(t('--border'), t('--bg1'))) out.push(`${theme}: --divider (${div1.toFixed(2)}) --border'dan yumuşak değil`);
  need('--divider vs --bg2 (hover satırı, bg2 şeritleri)', t('--divider'), t('--bg2'), 1.07);
  // v0.10.928 (Y4) — dolgusuz ikincil düğmenin kenarı: düğme şekli yalnız
  // bu çizgiden okunur; hover'daki --border-strong'dan hafif kalmalı.
  need('--border-control vs --bg1 (ikincil kenarı)', t('--border-control'), t('--bg1'), T.borderControl);
  need('--border-control vs --bg2 (bg2 yüzeydeki ikincil)', t('--border-control'), t('--bg2'), 1.75);
  if (ratio(t('--border-control'), t('--bg1')) >= ratio(t('--border-strong'), t('--bg1')))
    out.push(`${theme}: --border-control --border-strong'dan hafif değil (hover kademesi kaybolur)`);
  need('--on-accent on --accent', t('--on-accent'), t('--accent'), T.body);
  need('--on-accent on --accent-hover', t('--on-accent'), t('--accent-hover'), T.body);
  // Ana düğme rolü: sade tema --pri'yi kendi yazar, klasikte --accent (tokens.css).
  need('--on-accent on --pri', t('--on-accent'), BLOCKS.get(theme)?.get('--pri') ?? t('--accent'), T.body);
  need('--on-accent on --err-solid', t('--on-accent'), t('--err-solid'), T.body);
  for (const bg of ['--bg0', '--bg1', '--bg2']) need(`--warn-solid (dolgu) vs ${bg}`, t('--warn-solid'), t(bg), 3);
  for (const s of ['ok', 'warn', 'err', 'info']) {
    need(`--${s} on --${s}-bg`, t(`--${s}`), t(`--${s}-bg`), T.body);
    need(`--text on --${s}-bg`, t('--text'), t(`--${s}-bg`), 7);
    need(`--text3 on --${s}-bg`, t('--text3'), t(`--${s}-bg`), T.body);
  }
  const pal = SERIES_PALETTES[theme];
  for (const c of pal) for (const bg of ['--bg0', '--bg1', '--bg2']) need(`seri ${c} vs ${bg}`, c, t(bg), T.series);
  return out;
}

describe('token karşıtlığı (v0.10.920)', () => {
  for (const theme of THEMES) {
    it(`${theme}: WCAG çift tablosu`, () => {
      expect(failures(theme)).toEqual([]);
    });
  }

  it.each(RAILS)('%s koyu kenar çubuğu: metin ve seçili menü ≥4.5', (theme, rail) => {
    const sidebarTok = railTok(theme, rail);
    const out: string[] = [];
    for (const bg of ['--bg1', '--bg2', '--bg3']) {
      for (const fg of ['--text', '--text2', '--text3', '--accent2']) {
        const r = ratio(sidebarTok(fg), sidebarTok(bg));
        if (r < 4.5) out.push(`#sidebar ${fg} / ${bg} = ${r.toFixed(2)}`);
      }
    }
    expect(out).toEqual([]);
  });

  // v0.10.928 — --divider ve --border-control koyu raya da ELLE eşlenmeli:
  // hex tanım :root'ta bir kez çözülür, #sidebar'ın --bg1/--border
  // remap'ini görmez. Eşlenmezse redhat rayında #e9e9e9 ayraç (~14:1) ve
  // açık gri sb-collapse kenarı çizilir. Bant temalardan geniş: ray
  // zemini #151515 ve --border'ı da (1.72) temalarınkinden sert.
  it.each(RAILS)('%s koyu kenar çubuğu: --divider / --border-control remap', (theme, rail) => {
    const sidebarTok = railTok(theme, rail);
    const out: string[] = [];
    const b1 = sidebarTok('--bg1');
    const div = ratio(sidebarTok('--divider'), b1);
    if (div < 1.2) out.push(`#sidebar --divider / --bg1 = ${div.toFixed(2)} (< 1.2)`);
    if (div >= ratio(sidebarTok('--border'), b1)) out.push(`#sidebar --divider --border'dan yumuşak değil (${div.toFixed(2)})`);
    const div2 = ratio(sidebarTok('--divider'), sidebarTok('--bg2'));
    if (div2 < 1.05) out.push(`#sidebar --divider / --bg2 = ${div2.toFixed(2)} (< 1.05)`);
    // sb-collapse #sidebar-header'da, yani --bg1 üstünde; bg2 (1.61) ölçülmez.
    const ctl = ratio(sidebarTok('--border-control'), b1);
    if (ctl < 2) out.push(`#sidebar --border-control / --bg1 = ${ctl.toFixed(2)} (< 2)`);
    if (ctl >= ratio(sidebarTok('--border-strong'), b1)) out.push('#sidebar --border-control --border-strong\'dan hafif değil');
    expect(out).toEqual([]);
  });

  // Service › Metrics pod kartı (operatör 2026-12-30: "Other pods diyor ama göremiyorum").
  // Kart çizgileri 1 px; --border bg1 üstünde 1.2-1.7'de kalıyordu.
  it.each(THEMES)('%s: soluk pod çizgisi seçilir (≥2), renkli pod ve ortanca ondan belirgin', theme => {
    const name = (v: string) => /^var\((--[\w-]+)\)$/.exec(v)![1]; // canvas yalnız düz var(--x) çözer
    const bg = tok(theme, '--bg1');
    const rest = ratio(tok(theme, name(REST_COLOR)), bg);
    expect(rest).toBeGreaterThanOrEqual(2);
    expect(ratio(tok(theme, name(MEDIAN_COLOR)), bg)).toBeGreaterThan(rest * 2);
    for (const c of SERIES_PALETTES[theme]) expect(ratio(c, bg), c).toBeGreaterThan(rest);
  });

  it('kapı boşa dönmüyor: tokenlar gerçekten çözüldü', () => {
    for (const theme of THEMES) expect(tok(theme, '--bg1')).toMatch(/^#[0-9a-f]{6}$/);
    for (const [t, rail] of RAILS) expect(rail.get('--accent2'), t).toBeDefined();
    // v0.10.928 — tok() eksik temayı :root'a düşürür; yeni tokenlar her
    // blokta KENDİ değeriyle yazılı olmalı, yoksa koyu değer ölçülür.
    for (const name of ['--divider', '--border-control']) {
      for (const [label, b] of [...BLOCKS.entries(), ...RAILS.map(([t, r]) => [`${t} #sidebar`, r] as const)]) {
        expect(b.get(name), `${label} ${name} hex değil ya da yok`).toMatch(/^#[0-9a-f]{6}$/);
      }
    }
  });

  // v0.10.2467 — TraceMinimap kaldırıldı; kanvas yedeği yalnız heatmapRamp'te.
  it('kanvas yedek değerleri :root ile aynı (heatmapRamp)', () => {
    expect(DEFAULT_RAMP_TOKENS).toEqual({
      accent: tok('dark', '--accent'), warn: tok('dark', '--warn'), err: tok('dark', '--err'),
    });
  });
});
