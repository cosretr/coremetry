// navNew — 2026-12-20: menü girişinin "Yeni" etiketi tarihe bağlı (NavNewTag).

/** `newUntil` gününden (UTC 00:00) önce mi? Geçersiz / boş tarih → hayır. */
export function isNavNew(newUntil: string | undefined, nowMs: number = Date.now()): boolean {
  if (!newUntil || !/^\d{4}-\d{2}-\d{2}$/.test(newUntil)) return false;
  const end = Date.parse(`${newUntil}T00:00:00Z`);
  return Number.isFinite(end) && nowMs < end;
}
