import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import { IconButton } from '@/components/ui/IconButton';

// v0.8.268 — third palette: 'redhat' (PatternFly-flavoured light +
// OpenShift-style dark nav; operator: "tasarım Red Hat ürünlerine
// benzeyebilir").
// v0.10.1849 (operatör onayı 2026-11-06, themes-proposal §6.4) — düğme
// döngü yerine tema LİSTESİNİ açar (Açık / Koyu grupları, kayıttan).
// Liste tembel yüklenir: bu düğme kabukta (Topbar), Radix ilk yüke binmez.
import { applyTheme, selectedTheme, DEFAULT_THEME, resolveTheme, THEME_LABEL as LABEL, THEME_GLYPH as GLYPH, themePref, type Theme, type ThemePref } from '@/lib/theme';
import { uiT, useLang } from '@/lib/i18n';

const ThemeMenu = lazy(() => import('@/components/coremetry/ThemeMenu'));

/**
 * Opens the theme list; a pick sets `data-theme` + `data-scheme` on <html>
 * (lib/theme.ts applyTheme). Persisted in localStorage; the inline boot
 * script in index.html applies it pre-paint to avoid FOUC.
 */
export function ThemeToggle() {
  useLang(); // uiT kanca değil: dil değişince yeniden çiz
  // v0.8.285 — default matches the index.html boot default; the useEffect
  // below still reads the real applied attribute (a saved pref wins).
  const [theme, setTheme] = useState<Theme>(DEFAULT_THEME);
  const [open, setOpen] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);

  // Read the theme that the boot script already applied to <html>
  useEffect(() => { setTheme(selectedTheme()); }, []);

  const toggle = () => {
    if (open) { setOpen(false); return; }
    setLoaded(true);
    setTheme(selectedTheme()); // kullanıcı menüsü / ⌘K arada değiştirmiş olabilir
    setOpen(true);
  };
  const pick = (p: ThemePref) => { applyTheme(p); setTheme(resolveTheme(p)); setOpen(false); };

  // v0.10.924 — buton bütünlüğü Faz 2: IconButton (ghost, md = 28px kare).
  // `.theme-toggle` kalıyor: .topbar-prefs üçlüsünü tek bitişik grup yapan
  // kenarlık/radius kuralları ona bağlı (Lang/Density ile aynı kalıp).
  return (
    <>
      <IconButton ref={btn} variant="ghost" size="md" className="theme-toggle" onClick={toggle}
        aria-haspopup="menu" aria-expanded={open}
        aria-label={uiT('ui.m.themeChooseATheme', { a: LABEL[theme] })}
        // v0.10.926 — Tooltip; grup köşe kuralı `:last-of-type` (globals.css),
        // kardeş ipucu kutusu ve menü çapası (span) son düğmenin köşesini bozmaz.
        tooltip={uiT('ui.m.theme', { a: LABEL[theme] })}
        icon={GLYPH[theme]} />
      {loaded && (
        <Suspense fallback={null}>
          <ThemeMenu open={open} onOpenChange={setOpen} theme={themePref()} onPick={pick}
            onCloseFocus={() => btn.current?.focus()} />
        </Suspense>
      )}
    </>
  );
}
