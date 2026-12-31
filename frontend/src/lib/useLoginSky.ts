// useLoginSky — giriş ekranı koyu gökyüzünde mi (operatör 2026-12-31)? Öyleyse kökü koyu temaya sabitler,
// ayrılınca kullanıcının teması döner. İki yerde koşar: rota kabında (sayfa paketi inerken açık → koyu
// parlaması olmasın) ve sayfanın kendisinde.
import { useEffect, useLayoutEffect } from 'react';
import { DEFAULT_BRANDING, useBranding } from '@/lib/branding';
import { skyOn } from '@/lib/loginTopology/frame';
import { LOGIN_WIDE_QUERY } from '@/lib/loginWide';
import { getRaw, setRaw, STORAGE_KEYS } from '@/lib/storage';
import { pinTheme, selectedTheme } from '@/lib/theme';
import { themeEntry } from '@/lib/themeRegistry';
import { useMediaQuery } from '@/lib/useMediaQuery';
import { useThemeTick } from '@/lib/useThemeTick';

export function useLoginSky(): boolean {
  const brand = useBranding();
  const wide = useMediaQuery(LOGIN_WIDE_QUERY);
  useThemeTick(); // Yüksek Kontrast seçilince yeniden hesapla
  // Marka ayarı henüz gelmediyse son bilinen hâl: arka planı kapalı kurulum her açılışta koyu parlamasın.
  const known = brand !== DEFAULT_BRANDING;
  const off = known ? brand.loginTopology === 'off' : getRaw(STORAGE_KEYS.loginSky) === '0';
  const sky = skyOn({ setting: off ? 'off' : brand.loginTopology, wide, highContrast: themeEntry(selectedTheme()).contrast === 'aaa' });
  useEffect(() => { if (known) setRaw(STORAGE_KEYS.loginSky, off ? '0' : '1'); }, [known, off]);
  useLayoutEffect(() => (sky ? pinTheme('gece') : undefined), [sky]);
  return sky;
}
