// theme.ts — v0.10.1177: tema seçimi (üst çubuk ThemeToggle + kullanıcı menüsü ortak).
// v0.10.1847 — tüm haritalar tema kaydından (lib/themeRegistry.ts) türer.
import { getRaw, setRaw } from '@/lib/storage';
import { DEFAULT_THEME, type Theme } from '@/lib/themeDefault';
import { SYSTEM_THEMES, THEME_IDS, THEME_REGISTRY, byTheme, isSadeTheme, isThemeId, themeEntry, type ThemeScheme } from '@/lib/themeRegistry';
import { langStrings } from '@/lib/langStrings';

// v0.10.1610 (shadcn Faz 1 R3) — tema OKUMANIN tek yeri burası: chartFmt,
// dataFrame ve gelecek okuyucular currentTheme()/isLightTheme() kullanır;
// <html data-theme>'i başka dosya okumaz (theme.singleSource.pin).
export { DEFAULT_THEME, type Theme, type ThemeScheme };

const STORAGE_KEY = 'coremetry-theme';

export const THEME_GLYPH: Record<Theme, string> = byTheme(e => e.glyph);

/** v0.10.1177 — kullanıcı menüsü de aynı döngüyü kullanır (Sidebar). */
export const THEME_LABEL: Readonly<Record<Theme, string>> = langStrings<Theme>(byTheme(e => `ui.g.theme.${e.id}`)); // arayüz dilinde; TR = kayıttaki `label`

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

// ── "Sistemle aynı" ─────────────────────────────────────────
// Kural index.html açılış betiğiyle AYNI (themeColor.test ikisini de sınar).
/** Kayıtlı tercih: bir tema ya da "Sistemle aynı". */
export const SYSTEM_PREF = 'system';
export type ThemePref = Theme | typeof SYSTEM_PREF;

const systemDark = () => (typeof window !== 'undefined' && typeof window.matchMedia === 'function'
  ? window.matchMedia('(prefers-color-scheme: dark)') : null);

/** Kayıtlı tercih, yoksa varsayılan. */
export function themePref(): ThemePref {
  const raw = getRaw(STORAGE_KEY);
  return raw === SYSTEM_PREF ? SYSTEM_PREF : readTheme(raw);
}

export const resolveTheme = (p: ThemePref): Theme =>
  p === SYSTEM_PREF ? SYSTEM_THEMES[systemDark()?.matches ? 'dark' : 'light'] : p;

// Giriş ekranı koyu temada gece gökyüzü üstündedir (operatör 2026-12-31): sayfa açıkken kök bir temaya sabitlenir,
// kullanıcının seçimi `chosen`da bekler ve sayfadan çıkınca geri gelir. Kök olması şart: grafikler ve
// portallı menüler renklerini <html>'den okur, kapsamlı bir kap onları açık temada bırakırdı.
let pinned: Theme | null = null;
let pins = 0; // rota kabı ve sayfa birlikte sabitler; son bırakan geri koyar
let chosen: Theme = DEFAULT_THEME;

/** Kökü `t` temasına sabitler; dönen işlev kullanıcının (bu arada değişmiş olabilir) temasını geri koyar. */
export function pinTheme(t: Theme): () => void {
  chosen = selectedTheme();
  pinned = t;
  pins++;
  setThemeOnRoot(chosen);
  return () => {
    if (--pins > 0) return;
    pinned = null;
    setThemeOnRoot(chosen);
  };
}
/** Kullanıcının seçtiği tema: sabitleme yokken kökteki. Seçici ve menü bunu gösterir. */
export const selectedTheme = (): Theme => (pinned ? chosen : currentTheme());

function setThemeOnRoot(sel: Theme): void {
  const t = pinned ?? sel;
  if (pinned) chosen = sel;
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

/** "Sistemle aynı" seçiliyken işletim sistemi açık/koyu değişimini izler; temizleyici döner. */
export function watchSystemTheme(): () => void {
  const mq = systemDark();
  const on = () => { if (themePref() === SYSTEM_PREF) setThemeOnRoot(resolveTheme(SYSTEM_PREF)); };
  mq?.addEventListener('change', on);
  return () => mq?.removeEventListener('change', on);
}

/** v0.10.1849 — seçici grup başlıkları (themes-proposal §1: "Açık" / "Koyu"). */
export const SCHEME_LABEL: Readonly<Record<ThemeScheme, string>> = langStrings<ThemeScheme>({ light: 'ui.g.scheme.light', dark: 'ui.g.scheme.dark' });

/** v0.10.1849 — seçici grupları (önce Açık, sonra Koyu); grup içinde sade temalar önde,
 *  sonra kayıt sırası. Üst şerit listesi (coremetry/ThemeMenu) ve kullanıcı menüsü ortak. */
export function themeGroups(): readonly { scheme: ThemeScheme; themes: readonly Theme[] }[] {
  const list = [...THEME_IDS].sort((a, b) => Number(isSadeTheme(b)) - Number(isSadeTheme(a)));
  return (['light', 'dark'] as const).map(scheme => ({ scheme, themes: list.filter(t => themeScheme(t) === scheme) }));
}
