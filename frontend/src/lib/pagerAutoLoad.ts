// v0.10.2529 — imleçli Pager'ın dip yüklemesi kuralı (saf çekirdek; bileşen
// modülünden export etmek react-refresh uyarı tabanını büyütürdü).

// AUTO_LOAD_DEFAULT_CAP — autoLoad açıkken autoLoadUntil verilmezse tavan.
export const AUTO_LOAD_DEFAULT_CAP = 1000;

// shouldAutoLoad — SAF: dibe gelindiğinde kendiliğinden istek atılır mı.
export function shouldAutoLoad(o: {
  autoLoad?: boolean; autoLoadUntil?: number; hasMore: boolean; loading?: boolean; loaded?: number; hidden?: boolean;
}): boolean {
  if (!o.autoLoad || !o.hasMore || o.loading || o.hidden) return false;
  return (o.loaded ?? 0) < (o.autoLoadUntil ?? AUTO_LOAD_DEFAULT_CAP);
}
