// "Şu an" sayfasının pencereleri; sunucu ikizi internal/api/now_page.go nowWindows.
export const NOW_WINDOWS = ['1h', '8h', '12h', '24h'] as const;
export type NowWindow = (typeof NOW_WINDOWS)[number];

/** `?w=` yokken ve tanınmayan değerde. Sunucu ısıtıcısı aynı değeri okur (now_page_test.go). */
export const NOW_DEFAULT: NowWindow = '1h';

const HOURS: Record<NowWindow, number> = { '1h': 1, '8h': 8, '12h': 12, '24h': 24 };

export function normalizeNowWindow(raw: string | null | undefined): NowWindow {
  return (NOW_WINDOWS as readonly string[]).includes(raw ?? '') ? (raw as NowWindow) : NOW_DEFAULT;
}

export const nowWindowSec = (w: NowWindow): number => HOURS[w] * 3600;
