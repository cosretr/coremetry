import { useLocation } from 'react-router';
import { RouteSkeleton } from '@/components/ui/RouteSkeleton';
import { navLabelKey } from '@/components/Sidebar';
import { useT } from '@/lib/i18n';
import { drawLastTopbar } from '@/lib/shellTopbar';

// Sayfa kodu inerken kabuğun İÇİNDE çizilir (AppShell'deki Suspense): son üst çubuk yerinde
// durur, başlık gidilen sayfanındır, altında iskelet (ilk 200 ms görünmez). `bare`: kromsuz
// dallar (giriş, kiosk, /cosre) yalnız iskelet.
export function RouteFallback({ bare = false }: { bare?: boolean }) {
  const { pathname } = useLocation();
  const t = useT();
  const key = navLabelKey(pathname);
  return (
    <>
      {/* Menüde olmayan sayfada başlık boş (NBSP): satır yüksekliği durur, içerik zıplamaz. */}
      {!bare && drawLastTopbar(key ? t(key) : '\u00a0')}
      <RouteSkeleton />
    </>
  );
}
