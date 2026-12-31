// useLoginSky — giriş ekranının gökyüzü: seçili tema açıksa gündüz, koyuysa gece (operatör 2026-12-31: "loginde
// neden light hali yok"). Gecede kök koyu `gece` temasına sabitlenir, ayrılınca kullanıcının teması döner; gündüzde
// seçili tema aynen kalır. İki yerde koşar: rota kabında (sayfa paketi inerken zemin parlamasın) ve sayfada.
import { useEffect, useLayoutEffect } from 'react';
import { DEFAULT_BRANDING, useBranding } from '@/lib/branding';
import { skyOn } from '@/lib/loginTopology/frame';
import { LOGIN_WIDE_QUERY } from '@/lib/loginWide';
import { getRaw, setRaw, STORAGE_KEYS } from '@/lib/storage';
import { isLightTheme, pinTheme, selectedTheme } from '@/lib/theme';
import { themeEntry } from '@/lib/themeRegistry';
import { useMediaQuery } from '@/lib/useMediaQuery';
import { useThemeTick } from '@/lib/useThemeTick';

export type LoginSky = 'day' | 'night' | null;

export function useLoginSky(): LoginSky {
  const brand = useBranding();
  const wide = useMediaQuery(LOGIN_WIDE_QUERY);
  useThemeTick(); // tema değişince yeniden hesapla
  // Marka ayarı henüz gelmediyse son bilinen hâl: arka planı kapalı kurulum her açılışta koyu parlamasın.
  const known = brand !== DEFAULT_BRANDING;
  const off = known ? brand.loginTopology === 'off' : getRaw(STORAGE_KEYS.loginSky) === '0';
  const on = skyOn({ setting: off ? 'off' : brand.loginTopology, wide, highContrast: themeEntry(selectedTheme()).contrast === 'aaa' });
  const theme = selectedTheme();
  const sky: LoginSky = !on ? null : isLightTheme(theme) ? 'day' : 'night';
  useEffect(() => { if (known) setRaw(STORAGE_KEYS.loginSky, off ? '0' : '1'); }, [known, off]);
  useLayoutEffect(() => (sky === 'night' ? pinTheme('gece') : undefined), [sky]);
  return sky;
}
