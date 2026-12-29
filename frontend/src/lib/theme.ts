// theme.ts — v0.10.1177: tema seçimi (üst çubuk ThemeToggle + kullanıcı menüsü ortak).
// v0.10.1847 — tüm haritalar tema kaydından (lib/themeRegistry.ts) türer.
import { getRaw, setRaw } from '@/lib/storage';
import { CLASSIC_DEFAULT_THEME, DEFAULT_THEME, type Theme } from '@/lib/themeDefault';
import { SYSTEM_THEMES, THEME_IDS, THEME_REGISTRY, byTheme, isSadeTheme, isThemeId, themeEntry, type ThemeScheme } from '@/lib/themeRegistry';

// v0.10.1610 (shadcn Faz 1 R3) — tema OKUMANIN tek yeri burası: chartFmt,
// dataFrame ve gelecek okuyucular currentTheme()/isLightTheme() kullanır;
// <html data-theme>'i başka dosya okumaz (theme.singleSource.pin).
export { DEFAULT_THEME, type Theme, type ThemeScheme };

const STORAGE_KEY = 'coremetry-theme';

export const THEME_GLYPH: Record<Theme, string> = byTheme(e => e.glyph);

/** v0.10.1177 — kullanıcı menüsü de aynı döngüyü kullanır (Sidebar). */
export const THEME_LABEL: Record<Theme, string> = byTheme(e => e.label);

/** v0.10.1339 — `<meta name="theme-color">` değeri = temanın sayfa zemini
 *  (`--bg0`, globals.css). Mobil tarayıcı adres çubuğu / PWA başlığı bununla
 *  boyanır; index.html açılış betiği AYNI haritayı kayıttan alır
 *  (themeColor.test ikisini ve CSS'i birbirine çiviliyor). */
export const THEME_COLOR: Record<Theme, string> = byTheme(e => e.themeColor);

/** v0.10.1339 — theme-color meta'sını temaya eşitler (yoksa ekler). */
export function syncThemeColor(t: Theme): void {
  let meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]');
  if (!meta) {
    meta = document.createElement('meta');
    meta.name = 'theme-color';
    document.head.appendChild(meta);
  }
  meta.content = THEME_COLOR[t];
}

/** Saf okuyucu: geçerli tema adı aynen, başka her şey DEFAULT_THEME. */
export function readTheme(attr: string | null): Theme {
  return isThemeId(attr) ? attr : DEFAULT_THEME;
}

/** Şu anki tema (<html data-theme>); belge yoksa (node) DEFAULT_THEME. */
export function currentTheme(): Theme {
  if (typeof document === 'undefined') return DEFAULT_THEME;
  return readTheme(document.documentElement.getAttribute('data-theme'));
}

/** v0.10.1847 — temanın şeması (kayıttan). */
export const themeScheme = (t: Theme): ThemeScheme => themeEntry(t).scheme;

/** Açık zeminli tema mı (kayıttaki `scheme`). */
export const isLightTheme = (t: Theme): boolean => themeScheme(t) === 'light';

/** v0.10.1847 — kapsamlı tema kabı (/design hücresi, portal) öznitelikleri:
 *  `data-scheme` Tailwind `dark:` varyantını (tokens.css) sürer. */
export function themeScopeAttrs(t: Theme): { 'data-theme': Theme; 'data-scheme': ThemeScheme } {
  return { 'data-theme': t, 'data-scheme': themeScheme(t) };
}

// ── Sade temalar: bayrak ve "Sistemle aynı" ────────────────────
// Kural index.html açılış betiğiyle AYNI (themeColor.test ikisini de sınar).
const SADE_KEY = 'coremetry-sade';         // ui.sadeShell aynası (açılışta oturum gövdesi henüz yok)
const SADE_TRY_KEY = 'coremetry-sade-try'; // yalnız bu tarayıcıda deneme

/** Kayıtlı tercih: bir tema ya da "Sistemle aynı". */
export const SYSTEM_PREF = 'system';
export type ThemePref = Theme | typeof SYSTEM_PREF;

/** Sade temalar sunulur mu: kurulum bayrağı (varsayılan açık, yalnız '0' kapatır) ya da bu tarayıcıdaki deneme. */
export const sadeOn = (): boolean => getRaw(SADE_KEY) !== '0' || sadeTryOn();
export const sadeTryOn = (): boolean => getRaw(SADE_TRY_KEY) === '1';

const systemDark = () => (typeof window !== 'undefined' && typeof window.matchMedia === 'function'
  ? window.matchMedia('(prefers-color-scheme: dark)') : null);

/** Kayıtlı tercih, yoksa varsayılan; bayrak kapalıyken sade tema (ve "Sistemle aynı") yok sayılır ama silinmez. */
export function themePref(): ThemePref {
  const raw = getRaw(STORAGE_KEY);
  if (raw === SYSTEM_PREF && sadeOn()) return SYSTEM_PREF;
  const t = readTheme(raw);
  return isSadeTheme(t) && !sadeOn() ? CLASSIC_DEFAULT_THEME : t;
}

export const resolveTheme = (p: ThemePref): Theme =>
  p === SYSTEM_PREF ? SYSTEM_THEMES[systemDark()?.matches ? 'dark' : 'light'] : p;

const sadeSubs = new Set<() => void>();
/** Bayrak / deneme değişimini dinler (useSadeShell). */
export function subscribeSade(cb: () => void): () => void {
  sadeSubs.add(cb);
  return () => { sadeSubs.delete(cb); };
}

function setThemeOnRoot(t: Theme): void {
  const el = document.documentElement;
  el.setAttribute('data-theme', t);
  el.setAttribute('data-scheme', themeScheme(t));
  syncThemeColor(t);
}

/** v0.10.1182 — seçilen temayı doğrudan uygular (kullanıcı menüsünün yan menüsü). */
export const THEMES: readonly Theme[] = THEME_IDS;
export function applyTheme(p: ThemePref): void {
  setRaw(STORAGE_KEY, p);
  setThemeOnRoot(resolveTheme(p));
}

/** Oturum gövdesindeki bayrağı aynalar; durum değiştiyse temayı kayıtlı tercihe eşitler. */
export function syncSadeFlag(on: boolean): void { changeSade(SADE_KEY, on); }
/** "Yalnız bu tarayıcıda dene" (Ayarlar › Branding). */
export function setSadeTry(on: boolean): void { changeSade(SADE_TRY_KEY, on); }
function changeSade(key: string, on: boolean): void {
  const before = sadeOn();
  if (getRaw(key) !== (on ? '1' : '0')) setRaw(key, on ? '1' : '0');
  if (sadeOn() === before) return;
  setThemeOnRoot(resolveTheme(themePref()));
  // Yeni kabuğun bütün kuralları bu özniteliğe bağlı (styles/sadeShell.css); açılışta index.html yazar.
  document.documentElement.toggleAttribute('data-sade-shell', sadeOn());
  sadeSubs.forEach(cb => cb());
}

/** "Sistemle aynı" seçiliyken işletim sistemi açık/koyu değişimini izler; temizleyici döner. */
export function watchSystemTheme(): () => void {
  const mq = systemDark();
  const on = () => { if (themePref() === SYSTEM_PREF) setThemeOnRoot(resolveTheme(SYSTEM_PREF)); };
  mq?.addEventListener('change', on);
  return () => mq?.removeEventListener('change', on);
}

/** v0.10.1849 — seçici grup başlıkları (themes-proposal §1: "Açık" / "Koyu"). */
export const SCHEME_LABEL: Record<ThemeScheme, string> = { light: 'Açık', dark: 'Koyu' };

/** Seçicide sunulan temalar (bayrak kapalıyken sade temalar yok). */
export const offeredThemes = (sade = sadeOn()): readonly Theme[] =>
  THEME_REGISTRY.filter(e => sade || !e.sade).map(e => e.id);

/** v0.10.1849 — seçici grupları (önce Açık, sonra Koyu); grup içinde sade temalar önde,
 *  sonra kayıt sırası. Üst şerit listesi (coremetry/ThemeMenu) ve kullanıcı menüsü ortak. */
export function themeGroups(sade = sadeOn()): readonly { scheme: ThemeScheme; themes: readonly Theme[] }[] {
  const list = [...offeredThemes(sade)].sort((a, b) => Number(isSadeTheme(b)) - Number(isSadeTheme(a)));
  return (['light', 'dark'] as const).map(scheme => ({ scheme, themes: list.filter(t => themeScheme(t) === scheme) }));
}
