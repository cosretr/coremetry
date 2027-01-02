import { AgentPromoGate } from '@/components/coremetry/host/AgentPromoGate';
import { AGENT_INSTALL_PATH } from '@/components/coremetry/host/agentPromo';
import { lazy, Suspense, useEffect } from 'react';
import { Outlet, useLocation, useNavigate } from 'react-router';
import { Sidebar } from './Sidebar';
import { AnnouncementBanner } from './AnnouncementBanner';
import { ShortcutsHelp } from './ShortcutsHelp';
import { CommandPalette } from './CommandPalette';
import { CopilotChatGate } from './CopilotChatGate'; // v0.10.1599 — sohbet tembel yüklenir
import { GlobalShortcuts } from './GlobalShortcuts';
import { Toaster } from './Toaster';
import { useAuth } from './AuthProvider';
import { SessionEndedCard } from './SessionEndedCard';
import { useEventStream } from '@/lib/queries/eventStream';
import { useAutoRefresh } from '@/lib/useAutoRefresh';
import { isPublicPath } from '@/lib/auth-paths';
import { isKioskBare } from '@/lib/kioskMode';
import { useKeyChannel } from '@/lib/keyboard';
import { isCosrePage } from '@/lib/cosrePage';
import { isSreReportPage } from '@/pages/sre/sreReportView';
import { useBranding } from '@/lib/branding';
import { useT } from '@/lib/i18n';
import { PageLoader } from './Spinner';
import { ErrorBoundary } from './ErrorBoundary';
import { routeIdentity } from '@/lib/routeIdentity';
import { useScrollMemory } from '@/lib/returnMemory';
import { RouteFallback } from './coremetry/RouteFallback';

// Rehberli tur açılış paketinde taşınmaz.
const TourProvider = lazy(() => import('@/features/tour/TourProvider').then(m => ({ default: m.TourProvider })));

// ALWAYS_ALLOWED — routes the custom-role guard NEVER blocks, even
// when the user has a restrictive role. Profile/Login/PublicStatus
// must stay reachable so the operator can change their password +
// log out + reach the public surface; / (Home) and /public/trace
// are likewise infrastructure rather than nav surfaces.
// v0.10.1125 — /cosre: CoSRE çekmecesi custom-rol dahil HER kimlikli sayfada
// mount ediliyor (sayfa ızgarasında bir girişi yok, API tarafı requireCopilot);
// bağımsız sohbet sayfası aynı RBAC'ı taşır, ilk izinli sayfaya ışınlanmaz.
const ALWAYS_ALLOWED = new Set(['/', '/login', '/profile', '/public-status', '/public/trace', '/cosre']);

// isPathAllowed mirrors the Sidebar's isActive() logic — a custom-
// role page `/traces` allows any `/trace*` URL (trace detail,
// compare); a `/dashboards` allows `/dashboard` (singular detail).
// Anything not in the allowed list (or in ALWAYS_ALLOWED) returns
// false → the guard redirects to the first allowed page.
export function isPathAllowed(pathname: string, allowedPages: string[]): boolean {
  if (ALWAYS_ALLOWED.has(pathname)) return true;
  for (const p of allowedPages) {
    if (pathname === p) return true;
    if (pathname.startsWith(p + '/')) return true;
    if (p === '/traces' && pathname.startsWith('/trace')) return true;
    if (p === '/dashboards' && pathname.startsWith('/dashboard')) return true;
    // v0.9.230 — was startsWith('/service'), which also matched
    // /service-map. Services and Topology are SEPARATE checkboxes in the
    // custom-role grid (internal/api/pages.go), so an admin who unchecked
    // Topology was still handing it over with Services.
    if (p === '/services' && (pathname === '/service' || pathname.startsWith('/service/'))) return true;
    // v0.9.230 — list pages whose detail route is a sibling, not a
    // sub-path: granting the list left every row click bouncing back to
    // the first allowed page. /clusters → /pod surfaced with v0.9.209,
    // which made /clusters grantable for the first time.
    if (p === '/incidents' && pathname === '/incident') return true;
    if (p === '/runbooks' && (pathname === '/runbook' || pathname === '/runbook-exec')) return true;
    // v0.10.135 — /entity (node/namespace/workload detayı) /pod'un kardeşi;
    // aynı sınıf: /clusters verilen custom-rol zincir linkinde ışınlanmasın.
    if (p === '/clusters' && (pathname === '/pod' || pathname === '/entity')) return true;
    // 2026-12-25 — host satırı /entity?id=host:… açar (aynı sınıf).
    if (p === '/hosts' && pathname === '/entity') return true;
    // v0.9.854 (UX denetimi K5) — v0.9.839/840'ta endpoint ve database
    // detayları çekmeceden SIBLING rotalara taşındı; istisna listesi
    // güncellenmedi. Yalnız /endpoints (ya da /databases) verilen
    // custom-rol kullanıcısı listeyi görüyor ama HER satır tıkı ilk
    // izinli sayfaya ışınlıyordu — iki detay sayfası o kullanıcı sınıfı
    // için tamamen ulaşılmaz. v0.9.230'un birebir tekrarı.
    if (p === '/endpoints' && pathname === '/endpoint') return true;
    if (p === '/databases' && pathname === '/database') return true;
  }
  return false;
}

// v0.10.1340 (Web Interface Guidelines, kabuk semantiği) — "İçeriğe atla":
// tam-kromlu kabuğun İLK odaklanabilir öğesi (sidebar'dan önce). Hedef her
// dalda var olan kaydırma kabı `#main` (`#content` yalnız PageShell'li
// sayfalarda var; sistem kabukları onu basmaz). Odak GEÇİCİ tabIndex=-1 ile
// taşınır, blur'da geri alınır (DataTableState landFocus deseni): kalıcı
// tabindex `#main`in içindeki her boş tıkı odağı ana kaba çekerdi ve
// "odak body'de mi" diye bakan yerleri (TracePodTable) sessizce değiştirirdi.
// preventDefault: `#main` URL'ye hash olarak yazılmaz (Copy link temiz kalır).
export const SKIP_TARGET_ID = 'main';

function focusSkipTarget(id: string = SKIP_TARGET_ID): boolean {
  const target = document.getElementById(id);
  if (!target) return false;
  if (!target.hasAttribute('tabindex')) {
    target.tabIndex = -1;
    target.addEventListener('blur', () => target.removeAttribute('tabindex'), { once: true });
  }
  target.focus();
  return document.activeElement === target;
}

function SkipToContent() {
  const t = useT();
  return (
    <a
      className="skip-link"
      href={`#${SKIP_TARGET_ID}`}
      onClick={e => { if (focusSkipTarget()) e.preventDefault(); }}
    >
      {t('shell.skipToContent')}
    </a>
  );
}

// AppShell is the layout-route wrapper. React Router renders the
// active child route inside <Outlet/>.
//
// v0.9.981 — YORUM DÜZELTMESİ. Buradaki eski metin public sayfaların
// "App.tsx'te bu layout'un DIŞINDA kayıtlı" olduğunu, `isPublicPath`
// kontrolünün ise "yedek kemer" olduğunu söylüyordu. Rota listesi bunu
// YALANLIYOR: /login, /public-status ve /public/trace üçü de
// `<Route element={<AppShell/>}>`in İÇİNDE kayıtlı (App.tsx). Yani
// `isPublicPath` yedek değil, sidebar'ı basmayan TEK VE BİRİNCİL
// mekanizma — aşağıdaki erken dönüş kaldırılırsa giriş yapmamış bir
// ziyaretçi sidebar'ı görür. Yanlış yorum bir sonraki refactor'ü
// "zaten dışarıdalar, bu kontrol gereksiz" diye yanlış yönlendirirdi.
export function AppShell() {
  const { pathname, search } = useLocation();
  const routeKey = routeIdentity(pathname, search);
  useScrollMemory(routeKey);
  const navigate = useNavigate();
  const { user, loading, sessionEnded, relogin } = useAuth();
  const isPublic = isPublicPath(pathname);
  // v0.10.673 — kiosk-ÇIPLAK dal (yalnız /trace?kiosk=1, lib/kioskMode.ts):
  // kimlikli ama kromsuz; SSE aşağıda bu bayrakla kapanır, Sidebar (health
  // 5 s + inbox 30 s poll'ları), CopilotChat, kısayollar, Toaster mount
  // edilmez. Dashboard'un ?kiosk=1'i (v0.9.779, salt CSS) buraya GİRMEZ.
  const kioskBare = isKioskBare(pathname, search);
  // v0.10.2536 — Esc katmanı kanalı her dalda (kromsuz /cosre dahil; lib/keyboard).
  useKeyChannel();
  // v0.10.1125 — /cosre: kimlikli, kromsuz sohbet sayfası (lib/cosrePage.ts).
  // Kiosk gibi krom/akış bileşeni mount edilmez; farkı 401'de: normal /login
  // akışı + derin bağlantı dönüşü (oturum kartı yok).
  // CoSRE Faz C2 — /sre/report/:id de bu daldan: kromsuz, yazdırılabilir rapor
  // (ayrı sınıf .sre-report-bare: globals.css print bloğu kabuk kısıtını kaldırır).
  const reportBare = isSreReportPage(pathname);
  const cosreBare = isCosrePage(pathname) || reportBare;
  // Subscribe so a saved branding update (from Settings) flows
  // through document.title + --accent immediately. Return value
  // unused here — applyBranding() inside the hook is the
  // side-effect we care about at shell level.
  useBranding();

  // SSE event stream — opens once we're authed + outside the
  // public surface (login, public-status). Receives
  // problem.open / problem.resolve / anomaly.* events and
  // invalidates the matching React Query caches so live state
  // changes show up in <1s. Closes on logout / unmount.
  useEventStream(!!user && !isPublic && !kioskBare && !cosreBare);

  // v0.10.1430 — global auto-refresh saati (Topbar RefreshPicker'ın
  // arkasındaki TEK zamanlayıcı). Aynı kapı: kimlikli, kromlu kabuk.
  // Dashboard'un ?kiosk=1 TV görünümü tam kabuk olduğu için saat orada
  // çalışır (v0.9.779'un amacı); /trace?kiosk=1 çıplak kabuk + manuel rota.
  useAutoRefresh(!!user && !isPublic && !kioskBare && !cosreBare);

  // v0.8.525 — 'g <x>' navigation shortcuts consolidated into the
  // single GlobalShortcuts registry (mounted below). This inline block
  // was a SECOND registration that conflicted with GlobalShortcuts on
  // 'g o' / 'g m' and pointed at a hidden route ('g o' → Monitors) and
  // a retired path ('g c' → /admin/stats). One registry now — see
  // GlobalShortcuts.tsx.

  // Kiosk/TV modu (v0.9.779) — ?kiosk=1 kök elemana data-kiosk yazar,
  // gerisini CSS yapar (globals.css: sidebar + duyuru şeridi gizlenir,
  // #main artan genişliği kendiliğinden emer). DensityToggle'ın
  // data-density deseninin aynısı; body.classList bu kod tabanında
  // kullanılmıyor.
  //
  // Bilinçli olarak SADECE görsel: /kiosk PUBLIC_PATHS'e EKLENMEZ —
  // o bayrak auth kapısı + SSE anahtarı; kiosk kimlik doğrulamalı bir
  // oturumun içinde yaşar, yoksa bir TV linki panoları herkese açardı.
  //
  // Sayfadan çıkınca temizlenir (cleanup): kiosk /dashboard'a ait bir
  // görünüm; başka bir sayfaya gidip sol menüsüz kalmak hata olurdu.
  const kiosk = new URLSearchParams(search).get('kiosk') === '1';
  useEffect(() => {
    const el = document.documentElement;
    if (kiosk) el.setAttribute('data-kiosk', '1');
    else el.removeAttribute('data-kiosk');
    return () => el.removeAttribute('data-kiosk');
  }, [kiosk]);

  // Custom-role route guard (v0.5.251). When the user has a
  // customRolePages list, redirect any URL outside that set to
  // the first allowed page. Effect-based so the redirect doesn't
  // race the render; ALWAYS_ALLOWED keeps Profile / Home reachable
  // for password change + logout regardless of role restrictions.
  useEffect(() => {
    if (!user || isPublic) return;
    const allowed = user.customRolePages;
    if (!allowed) return; // unrestricted (admin/editor/plain viewer)
    if (isPathAllowed(pathname, allowed)) return;
    // Empty allowed list → strand on Profile so the operator can at
    // least change password / log out. Non-empty → first allowed.
    const target = allowed.length > 0 ? allowed[0] : '/profile';
    if (pathname !== target) navigate(target, { replace: true });
  }, [user, pathname, isPublic, navigate]);

  if (isPublic) {
    // v0.8.298 — route-scoped boundary on public pages too; key on the
    // path so navigating away from a crashed page auto-recovers.
    return <ErrorBoundary key={routeKey}><Suspense fallback={<RouteFallback bare />}><Outlet /></Suspense></ErrorBoundary>;
  }
  if (loading) {
    // v0.5.262 — centered OTel-mark loader instead of the bare
    // "Loading…" text. Matches the Suspense splash fallback used
    // for lazy routes so the app's initial paint reads as a
    // single coherent "loading" state, not two different
    // styles depending on whether the bundle or the auth check
    // is the slow path.
    return <PageLoader />;
  }
  if (!user) {
    // AuthProvider is in the middle of redirecting to /login.
    return null;
  }
  if (kioskBare) {
    // v0.10.673 — kiosk-çıplak kabuk: #app/#main kimlikleri kalır (sayfa
    // düzeni flex/overflow aynen), krom ve akış bileşenlerinin HİÇBİRİ
    // mount edilmez (appShellKiosk.test.ts pinler). Oturum bitince kart
    // donmuş görünümün üstünde; AuthProvider user'ı düşürmez.
    // v0.10.1340 — #main bir <main> landmark'ı (shellLandmarks.test.tsx).
    return (
      <div id="app" className="kiosk-bare">
        <main id="main">
          {sessionEnded && <SessionEndedCard onRelogin={relogin} />}
          <ErrorBoundary key={routeKey}>
            <Suspense fallback={<RouteFallback bare />}><Outlet /></Suspense>
          </ErrorBoundary>
        </main>
      </div>
    );
  }
  if (cosreBare) {
    // v0.10.1125 — /cosre kabuğu: yalnız sayfa (tam boy CoSRE sohbeti). Sidebar,
    // duyuru, ⌘K, kısayollar, FAB'lı CopilotChat, Toaster YOK (cosrePage.test pinler).
    // v0.10.1340 — #main burada BİLEREK <div>: tek <main> landmark'ı sayfanın
    // kendisi (CopilotChat variant="page" → <main className="cosre-page__body">);
    // kabuğu da <main> yapmak iç içe iki <main> olurdu (shellLandmarks.test.tsx).
    return (
      <div id="app" className={reportBare ? 'sre-report-bare' : 'cosre-bare'}>
        <div id="main">
          <ErrorBoundary key={routeKey}>
            <Suspense fallback={<RouteFallback bare />}><Outlet /></Suspense>
          </ErrorBoundary>
        </div>
      </div>
    );
  }
  return (
    <div id="app">
      {/* v0.10.1340 — İLK odaklanabilir öğe: sidebar'dan ÖNCE (shellLandmarks.test.tsx). */}
      <SkipToContent />
      <Sidebar />
      <main id="main">
        {/* v0.8.486 — admin'in Settings'ten yönettiği duyuru şeridi
            (kaldırılan What-changed'in yerinde, operatör-kontrollü). */}
        <AnnouncementBanner />
        {/* v0.8.298 (quality bar S1) — route-scoped boundary INSIDE the
            shell: a page-render crash no longer unmounts the sidebar/nav
            (the App.tsx global boundary stays as last resort, but before
            this the operator lost the whole console to one bad row and
            could only Reload). key={routeKey} remounts the boundary on
            navigation, so picking another page in the surviving sidebar
            auto-clears the fallback. */}
        <ErrorBoundary key={routeKey}>
          {/* Suspense kabuğun İÇİNDE: sayfa kodu inerken menü ve üst çubuk yerinde kalır. */}
          <Suspense fallback={<RouteFallback />}><Outlet /></Suspense>
        </ErrorBoundary>
      </main>
      {/* ShortcutsHelp owns its own '?' binding + the modal
          render. Mount once at the shell so the help modal
          is reachable from any page without per-page wiring. */}
      <ShortcutsHelp />
      {/* v0.10.1334 — rehberli tur (features/tour): yalnız bu tam-kromlu
          dalda; kiosk-/cosre-çıplak dallar ve public sayfalar çizmez. */}
      <Suspense fallback={null}><TourProvider /></Suspense>
      {/* Windows ajanı popup'ı: girişten sonra kişi başına bir kez (coremetry/host/agentPromo.ts). */}
      <AgentPromoGate allowed={!user?.customRolePages || isPathAllowed(AGENT_INSTALL_PATH, user.customRolePages)} />
      {/* CommandPalette (v0.5.162) — global Cmd-K / Ctrl-K
          spotlight. Self-contained: owns its hotkey binding +
          modal render; mounting here keeps it available on every
          authenticated page without per-page imports. */}
      <CommandPalette />
      {/* GlobalShortcuts (v0.5.444) — '/' to focus the page search
          input and 'g <x>' two-key sequences for fast page nav.
          Self-contained, renders null. Mounted here so every
          authenticated page inherits the bindings. */}
      <GlobalShortcuts />
      {/* CopilotChat (v0.6.53) — global in-app AI assistant. Fixed
          bottom-right launcher → drawer. Self-hides when no AI key
          is configured. Mounted here so it's reachable on every
          authenticated page, like CommandPalette.
          v0.10.1599 — kapı (CopilotChatGate) FAB'ı çizer, sohbet yığınını
          ilk açılma niyetinde tembel yükler (ana yığından çıktı). */}
      <CopilotChatGate />
      {/* v0.10.483 — ✨ Explain (`?ai=`) artık CopilotChat'in içinde açılır;
          ayrı AIDrawer mount'u YOK (iki çekmece = operatör raporu ×3). */}
      {/* Toaster (v0.5.455) — singleton notification surface.
          toast.success/error/info from anywhere in the app lands
          here. Renders null when empty so no overhead. */}
      <Toaster />
    </div>
  );
}
