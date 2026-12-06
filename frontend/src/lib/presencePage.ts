// presencePage — v0.10.2601: çevrimiçi kullanıcının açık sayfası (yalnız admin).

/** SAF: gösterim için yüzde kodunu çöz (bozuk kodlamada ham yol). */
export function decodePagePath(p: string): string {
  try { return decodeURIComponent(p); } catch { return p; }
}
