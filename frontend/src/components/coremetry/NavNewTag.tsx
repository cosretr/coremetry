// NavNewTag — 2026-12-20 (operatör: "menüde external gözüktüğünde new olduğu
// belli olsun"). Menü girişinin "Yeni / New" etiketi, VERİ güdümlü: giriş
// `newUntil` (YYYY-MM-DD, UTC gün başı) taşır; o tarihten sonra etiket kendi
// kendine kaybolur — kod temizliği gerekmez.
//
// Sayaç rozetinden (.nav-badge, kırmızı hap) bilinçli AYRI görünüm: nötr
// vurgu tonu (--accent-bg zemin, --accent2 metin), köşeli küçük etiket; alarm
// rengi değil. Daraltılmış menüde (yalnız ikon) metne yer yok → köşede vurgu
// renginde küçük nokta (.nav-new-dot), adı bağlantının aria-label / title'ında.
import { useT } from '@/lib/i18n';
import { isNavNew } from '@/lib/navNew';

export function NavNewTag({ newUntil, collapsed = false, nowMs }: {
  newUntil?: string;
  /** Daraltılmış menü: metin yerine nokta. */
  collapsed?: boolean;
  /** Test kancası; verilmezse şimdi. */
  nowMs?: number;
}) {
  const t = useT();
  if (!isNavNew(newUntil, nowMs)) return null;
  if (collapsed) return <span className="nav-new-dot" aria-hidden="true" data-testid="nav-new" />;
  return <span className="nav-new" title={t('nav.newTitle')} data-testid="nav-new">{t('nav.new')}</span>;
}
