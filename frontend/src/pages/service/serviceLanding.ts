// Servis sayfasının açılış sekmesi (adreste ?tab= yokken) — SAF.
//
// Kural (operatör 2026-12-25): trace'i olmayan ve bir ajanlı sunucunun kendi
// servisi olan servis "Sunucu" sekmesinde açılır; başka her servis Overview'da.
// Karar servis başına bir kez verilir: aralık değişince sekme altından kaymaz.
export type LandingTab = 'overview' | 'server';

export interface LandingInput {
  /** Bu servisin bundle'ı okundu (hata değil). */
  settled: boolean;
  noTraces: boolean;
  /** Sunucu eşlemesi henüz bilinmiyor. */
  serversPending: boolean;
  isServer: boolean;
}

/** null = henüz karar yok (sayfa bugünkü gibi Overview gösterir, beklemez). */
export function decideLanding(i: LandingInput): LandingTab | null {
  if (!i.settled) return null;
  if (!i.noTraces) return 'overview';
  if (i.serversPending) return null;
  return i.isServer ? 'server' : 'overview';
}
