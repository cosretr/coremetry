import { Link } from 'react-router';
import { useNavigate, useLocation } from 'react-router';
import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import { useHealth } from '@/lib/queries/health';
import { useInboxCount } from '@/lib/queries/inbox';
import { usePresenceOnline } from '@/lib/queries/users';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useT, t as tt, useLang, uiT } from '@/lib/i18n';
import { getRaw, setRaw, getItem, setItem, STORAGE_KEYS } from '@/lib/storage';
import {
  Activity, Inbox, Boxes, Webhook, Workflow, Database, ClipboardList,
  MessageSquare, ListTree, ChartSpline, ScrollText, Compass, BookText,
  LayoutDashboard, Bell, Target, CircleGauge, Hash, Eye,
  Sparkles, LayoutGrid, FileClock, Terminal, Code, Server, Bug, Flag, Rocket, Globe, HardDrive, Flame, type LucideIcon,
} from 'lucide-react';
import { navHref } from '@/lib/navHref';
import { useAuth } from './AuthProvider';
import { applyTheme, currentTheme, SCHEME_LABEL, SYSTEM_PREF, THEME_LABEL, themeGroups, themePref } from '@/lib/theme';
import { MenuItem } from '@/components/ui/Menu';
import { IconButton } from '@/components/ui/IconButton';
import { DisclosureButton } from '@/components/ui/DisclosureButton';
import { BrandMark } from '@/components/coremetry/BrandMark';
import { NavNewTag } from '@/components/coremetry/NavNewTag';
import { isNavNew } from '@/lib/navNew';
import { requestTourRestart } from '@/features/tour/restart'; // v0.10.1334

// v0.10.1736 — "Kim çevrimiçi" listesi tembel: kabuk coremetry/overlay'i
// statik import edemez (eslint kabuk bloğu; Radix ilk yüke binerdi).
const ChangePasswordModal = lazy(() => import('./ChangePasswordModal').then(m => ({ default: m.ChangePasswordModal })));
const OnlineUsersSheet = lazy(() => import('./coremetry/OnlineUsersSheet'));

// adminOnly entries are hidden from non-admin users in the
// sidebar. The pages themselves still enforce admin-role at
// render time AND on the server side — this filter is purely a
// UX cleanup so the link doesn't show up to viewers/editors who
// would only get a "forbidden" page from clicking it.
type NavItem = {
  href: string;
  label: string;
  icon: LucideIcon;
  adminOnly?: boolean;
  // editorToo — v0.10.1484: adminOnly giriş editöre de görünür (sayfa editöre
  // kısıtlı görünüm çizer; /ai → yalnız "Şüpheli yönlendirmeler").
  editorToo?: boolean;
  // newUntil — 2026-12-20: "Yeni" etiketi bu günden (YYYY-MM-DD, UTC) önce
  // görünür, sonra kendiliğinden kalkar (NavNewTag).
  newUntil?: string;
};

// NavItem labels are i18n keys; the actual label is resolved
// from the t() catalog at render time so a language switch
// surfaces immediately.
type NavGroup = {
  // Group heading i18n key. Empty = ungrouped (no heading line).
  titleKey: string;
  items: NavItem[];
};

// Grouped layout — pre-v0.4.87 the sidebar was 24 flat entries
// which made it hard to scan during a fast triage. Groups
// follow the operator's actual workflow: triage first (left
// of the eye), then the services / signals they investigate
// with, then the meta-operations (alerts, admin).
const NAV_GROUPS: NavGroup[] = [
  // 2026-12-28 — operatör: "Şu an" menünün en üstünde, grupsuz; açılış sayfası
  // Servisler olarak kalır (App.tsx HomeRedirect).
  { titleKey: '', items: [{ href: '/now', label: 'nav.now', icon: Activity, newUntil: '2027-01-28' }] },
  // Inbox lives ungrouped above everything else (v0.5.214) —
  // it's the daily landing surface for "anything needing a
  // human", so it shouldn't sit inside the Triage group with
  // the per-source drill-down pages. Empty titleKey suppresses
  // the heading.
  // v0.9.323 — triage merge, operator decision. /inbox above is now the ONE
  // queue: it aggregates Problems + Exception groups + Anomaly events +
  // Incidents, is SSE-live (v0.9.317), searches the candidate set rather than
  // a page (v0.9.318), sorts server-side (v0.9.319) and applies the same
  // occurrence floor its badge counts (v0.9.320/322). Until those five gaps
  // closed it was WEAKER than the pages it would replace, which is why the
  // merge waited on them rather than leading.
  //
  // Exceptions and Anomalies leave the sidebar but keep their routes: rows in
  // the queue still drill into them, shared links still resolve, and nothing
  // about them is deleted. Same shape as the v0.8.49x simplification pass
  // (monitors / external / hosts) — hidden from nav, code alive.
  //
  // Incidents STAYS. It is not a drill-down: declaring an incident and writing
  // a postmortem are jobs the queue does not offer, so hiding it would remove
  // the only way to reach them.
  //
  // v0.9.425 (operatör istegi, v0.9.323 kararının kısmi geri alımı):
  // Exceptions sidebar'a DÖNDÜ — "ben tüm exception'ları görmek
  // istiyorum; inbox yine kalsın". /problems tam listedir (v417:
  // tek-tük gruplar dahil, öncelik filtresi yok); inbox P1+P2 triage
  // görünümü olarak kalır, ikisi yarışan kuyruk değil.
  {
    titleKey: 'navGroup.triage',
    items: [
      // v0.9.1074 — Problems grubun ilk kalemi (operatör isteği).
      { href: '/inbox',     label: 'nav.inbox',     icon: Inbox },
      { href: '/problems',  label: 'nav.problems',  icon: Bug },
      // v0.10.2024 — Incidents kalıcı emekli (operatör 2026-11-12: "sen
      // default yap onu"). v0.10.2481 — Anomalies girişi de kalktı: liste
      // Problems sayfasının Sinyaller sekmesi (/inbox?tab=signals); Problems =
      // tek triyaj yüzeyi (rozet yalnız açık Problem'ler, değişmedi).
      { href: '/rollouts',  label: 'nav.rollouts',  icon: Rocket }, // v0.10.201 — Deployment Report → Rollouts (olay tabanlı)
    ],
  },
  {
    titleKey: 'navGroup.services',
    items: [
      { href: '/services',    label: 'nav.services',   icon: Boxes },
      { href: '/endpoints',   label: 'nav.endpoints',  icon: Webhook },
      // v0.8.581 — operatör isteği: Clusters ile Topology yer
      // değiştirdi (Clusters öne, Topology gruba sona).
      { href: '/clusters',    label: 'nav.clusters',   icon: Server }, // v0.8.578 — Thanos pod metrikleri
      // 2026-12-25 — operatör: Host'lar yan menüde "Yeni" etiketiyle (30 gün).
      { href: '/hosts',       label: 'nav.hosts',      icon: HardDrive, newUntil: '2027-01-25' },
      { href: '/databases',   label: 'nav.databases',  icon: Database },
      // v0.9.509 — /deploys sidebar'dan GİZLENDİ (operatör: "deploy kısmı
      // sağlıklı çalışmıyor, önümüzden gizleyelim şimdilik; daha sonra
      // belki Thanos ya da Argo'dan alırız"). v0.9.435'te eklenmişti.
      // Rota + sayfa + ⌘K girişi + deploy MARKER'ları (grafiklerdeki
      // dikey çizgiler, Problems/Anomalies deploy zenginleştirmesi)
      // YAŞIYOR — gizlenen yalnız gezinim girişi. Geri gelirse tek satır.
      // Kaynak değişikliği (Thanos/Argo) gelirse burası aynen açılır,
      // besleyen sorgu değişir.
      { href: '/messaging',   label: 'nav.messaging',  icon: MessageSquare },
      // v0.8.490 — External + Hosts sidebar'dan gizlenmişti (Hosts 2026-12-25'te döndü). 2026-12-20
      // (operatör: "menüde external gözüktüğünde new olduğu belli olsun") —
      // External tam host sayfasıyla geri döndü, 30 gün "Yeni" etiketiyle.
      { href: '/external',    label: 'nav.external',   icon: Globe, newUntil: '2027-01-20' },
      { href: '/service-map', label: 'nav.topology',   icon: Workflow }, // v0.8.219 — /topology retired → /service-map
    ],
  },
  {
    titleKey: 'navGroup.signals',
    items: [
      // v0.8.489 — Monitors sidebar'dan gizlendi (operatör), rotası yaşıyor.
      // Profiling aynı sürümde gizlenmişti, 2026-12-27'de geri geldi, 30 gün "Yeni" etiketiyle (operatör).
      // v0.9.490 (operatör) — sıra: Traces · Logs · Metrics.
      { href: '/traces',     label: 'nav.traces',    icon: ListTree },
      { href: '/logs',       label: 'nav.logs',      icon: ScrollText },
      { href: '/metrics',    label: 'nav.metrics',   icon: ChartSpline },
      { href: '/profiling',  label: 'nav.profiling', icon: Flame, newUntil: '2027-01-27' },
    ],
  },
  {
    titleKey: 'navGroup.workspaces',
    items: [
      { href: '/explore',    label: 'nav.explore',    icon: Compass },
      { href: '/runbooks',   label: 'nav.runbooks',   icon: BookText },
      { href: '/dashboards', label: 'nav.dashboards', icon: LayoutDashboard },
    ],
  },
  {
    titleKey: 'navGroup.alerting',
    items: [
      { href: '/alerts',   label: 'nav.alerts',   icon: Bell },
      // v0.9.196 — imported ES watcher fleet gets its own surface
      // (~300 watchers in prod); the Alerts page keeps its chip.
      { href: '/watchers', label: 'nav.watchers', icon: Eye },
      { href: '/slos',     label: 'nav.slos',     icon: Target },
      // /events görünürlük geçmişi — karar zinciri, silinmiyor:
      //   v0.8.517: sidebar'dan GİZLENDİ (operatör: "sadece gizle").
      //     Rota + sayfa + ⌘K'dan event oluşturma o sırada da YAŞIYORDU;
      //     deploy event'leri collector image-tag'iyle zaten otomatik.
      //   v0.9.974: GERİ DÖNDÜ (operatör kararı 2026-08-11: "Dönsün",
      //     UX denetimi G7-M). Yalnız bir GÖRÜNÜRLÜK kararı — rota,
      //     sayfa ve izinler değişmedi, adminOnly yok.
      { href: '/events',   label: 'nav.events',   icon: Flag },
    ],
  },
  {
    titleKey: 'navGroup.system',
    items: [
      // v0.8.9 — the ten former /admin/* pages (stats, clickhouse, elastic,
      // cluster, cardinality, catalog, audit, sql, query, status-page) are
      // consolidated into the System area's own left sub-nav, so the global
      // sidebar carries ONE "System" entry. AI stays a sibling (not a System tab).
      { href: '/system', label: 'nav.system', icon: CircleGauge },
      { href: '/ai',     label: 'nav.ai',     icon: Sparkles, adminOnly: true, editorToo: true }, // v0.10.1484
      // v0.9.1088 (operatör isteği): "shift summary şimdilik menüde
      // gözükmesin, adminler görebilsin sadece System altında."
      // v0.9.1072'de üst gruplanmamış alana konmuştu; sayfa/rota
      // değişmedi (sadeleştirme v489-499 emsali: menüden gizle, kod
      // yaşasın).
      { href: '/shift',  label: 'nav.shift',  icon: ClipboardList, adminOnly: true },
    ],
  },
  {
    titleKey: 'navGroup.community',
    items: [
    ],
  },
];

const SIDEBAR_WIDTH_KEY     = 'coremetry-sidebar-w';
const SIDEBAR_COLLAPSED_KEY = 'coremetry-sidebar-collapsed';
const COLLAPSED_W = 72;
const MIN_W = 160;
const MAX_W = 360;
// v0.9.980 (dar ekran denetimi D2) — eşikler globals.css'teki "DAR EKRAN
// KATMANI" ile TEK KAYNAK'tan gelmek zorunda. Eski hâlde JS 768'de
// off-canvas'a geçiyordu ama CSS hamburger payını 767'de veriyordu: tam
// 768px'te menü hamburgerle açılıyor, başlık hamburgerin ALTINDA kalıyordu.
// 640 = --bp-sm (telefon), 1024 = --bp-md (tablet).
const MOBILE_BP = 640;
// 640–1024 arası: sidebar off-canvas DEĞİL ama tam genişlik de değil —
// ikon-only ray. Tablet dikeyde/bölünmüş pencerede 220px'lik menü içerik
// alanının dörtte birini yiyordu (M7). Kullanıcının KAYITLI tercihi
// değişmiyor; yalnız o bantta ezliyoruz.
const TABLET_BP = 1024;

/** Menüdeki sayfanın ad anahtarı; menüde yoksa undefined. */
export const navLabelKey = (path: string): string | undefined =>
  NAV_GROUPS.flatMap(g => g.items).find(i => i.href === path)?.label;

export function Sidebar() {
  const lang = useLang();
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const { user, logout } = useAuth();
  const t = useT();
  // Both queries auto-poll on their own intervals (5s / 30s) and
  // share their cache with anywhere else that consumes them.
  // Sönük Exceptions rozeti aile TOPLAMIDIR (exceptions + httpErrors,
  // v0.9.443) — /problems sayfası her grubu listeler; rozet ile sayfa
  // toplamı birebir aynı kalır (v0.9.219 drift sınıfına karşı).
  const healthQ = useHealth();
  const [env] = useUrlEnv();
  // v0.9.323 — the separate open-problems poll is GONE with the /problems nav
  // entry. Keeping the hook would have left a 30s query running forever for a
  // badge that no longer renders anywhere.
  // v0.8.288 (Option B) — the triage badge summed all four sources.
  // v0.9.442 — Dynatrace şekli: manşet rozet yalnız problems+anomalies+
  // incidents; exception grupları Exceptions girişinde AYRI, sönük
  // rozettir. Prod'da 3.1K canlı exception grubu manşeti 3607'ye
  // şişiriyor, sayı triage sinyali olmaktan çıkıyordu. Occurrence
  // tabanı sunucuda aynı (v0.9.322).
  // v0.10.1086 — manşet = Problems listesinin varsayılan görünümünün satır
  // sayısı (yalnız P1, incident katlaması dahil), sunucunun `count`u aynen.
  const inboxCounts = useInboxCount(env).data ?? { triage: 0, exceptions: 0 };
  // Footer only shows when the backend is unreachable — pre-v0.5.0
  // it always rendered the queue depths, which on a quiet
  // deployment read as a permanent "spans: 0 · logs: 0" line
  // that looked like a broken status indicator rather than a
  // live counter. Hide it when healthy; the System page is the
  // canonical place for queue depths anyway.
  const health = healthQ.isError ? 'Backend offline' : '';
  const [menuOpen, setMenuOpen] = useState(false);
  const [themeOpen, setThemeOpen] = useState(false); // v0.10.1182 — tema yan menüsü
  const [showChangePw, setShowChangePw] = useState(false);
  // v0.10.1736 — kim çevrimiçi (her rol): sayı yalnız menü açıkken çekilir,
  // staleTime 30 sn; poll yok. Liste aynı sorgu anahtarını paylaşır.
  const [onlineOpen, setOnlineOpen] = useState(false);
  const onlineQ = usePresenceOnline(menuOpen || onlineOpen);
  const menuRef = useRef<HTMLDivElement>(null);

  // Width + collapsed state hydrate from localStorage on mount only;
  // initial render uses safe defaults so SSR + client agree.
  const [width, setWidth] = useState(220);
  const [collapsed, setCollapsed] = useState(false);
  const [isMobile, setIsMobile] = useState(false);
  const [isTablet, setIsTablet] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  // Expanded nav groups — persists to localStorage so the
  // operator's preferred layout sticks across sessions. The
  // top-three "incident response surface" groups (Triage,
  // Services, Signals) start open by default since they're
  // what an SRE hits during a fast scan; Workspaces / Alerting
  // / System / Management stay collapsed for visual quiet. The
  // active route's group always auto-expands regardless of
  // stored state (see render below).
  const [expandedGroups, setExpandedGroups] = useState<Set<string>>(
    () => new Set(['navGroup.triage', 'navGroup.services', 'navGroup.signals']));
  useEffect(() => {
    const arr = getItem<string[] | null>(STORAGE_KEYS.sidebarGroups, null);
    if (Array.isArray(arr)) setExpandedGroups(new Set(arr));
  }, []);
  const toggleGroup = (k: string) => {
    setExpandedGroups(prev => {
      const next = new Set(prev);
      if (next.has(k)) next.delete(k); else next.add(k);
      setItem(STORAGE_KEYS.sidebarGroups, [...next]);
      return next;
    });
  };
  useEffect(() => {
    const w = parseInt(getRaw(SIDEBAR_WIDTH_KEY) ?? '', 10);
    if (Number.isFinite(w) && w >= MIN_W && w <= MAX_W) setWidth(w);
    setCollapsed(getRaw(SIDEBAR_COLLAPSED_KEY) === '1');
  }, []);
  // Track viewport so we can switch to mobile drawer mode below the breakpoint.
  useEffect(() => {
    const apply = () => {
      const w = window.innerWidth;
      setIsMobile(w < MOBILE_BP);
      setIsTablet(w >= MOBILE_BP && w < TABLET_BP);
    };
    apply();
    window.addEventListener('resize', apply);
    return () => window.removeEventListener('resize', apply);
  }, []);

  // ── Drag-to-resize ────────────────────────────────────────────────────────
  const dragRef = useRef<{ startX: number; startW: number } | null>(null);
  const onResizeStart = (e: React.MouseEvent) => {
    if (effCollapsed || isMobile) return;
    e.preventDefault();
    dragRef.current = { startX: e.clientX, startW: width };
    document.body.style.cursor = 'col-resize';
    document.body.style.userSelect = 'none';
  };
  useEffect(() => {
    const onMove = (e: MouseEvent) => {
      if (!dragRef.current) return;
      const next = Math.max(MIN_W, Math.min(MAX_W,
        dragRef.current.startW + (e.clientX - dragRef.current.startX)));
      setWidth(next);
    };
    const onUp = () => {
      if (!dragRef.current) return;
      dragRef.current = null;
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
      setRaw(SIDEBAR_WIDTH_KEY, String(width));
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
    return () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
  }, [width]);
  const toggleCollapsed = () => {
    setCollapsed(c => {
      const next = !c;
      setRaw(SIDEBAR_COLLAPSED_KEY, next ? '1' : '0');
      return next;
    });
    setMenuOpen(false);
  };

  // Close the user menu on outside click.
  useEffect(() => {
    if (!menuOpen) return;
    const onDoc = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', onDoc);
    return () => document.removeEventListener('mousedown', onDoc);
  }, [menuOpen]);

  // Seçili satır menünün görünür alanında dursun (uzun menüde altta kalıyordu).
  const navRef = useRef<HTMLDivElement>(null);
  const activeHref = activeNavHref(pathname, search);
  useEffect(() => {
    navRef.current?.querySelector('a.active')?.scrollIntoView?.({ block: 'nearest' });
  }, [activeHref, user]);

  // Close mobile drawer on route change.
  useEffect(() => { setDrawerOpen(false); }, [pathname]);

  // ── Effective layout values ──────────────────────────────────────────────
  // On mobile: sidebar is an off-canvas overlay (full label expanded), shown
  // only when the user taps the hamburger. On desktop: in-flow column whose
  // width depends on the collapsed flag and the drag-resized width.
  // v0.9.980 (M7) — 640–1024 bandında ray ZORLA ikon-only. Kullanıcının
  // kayıtlı `collapsed` tercihi DEĞİŞMİYOR (localStorage'a yazılmıyor);
  // yalnız bu bantta etkisi eziliyor, ≥1024'te tercih aynen geri geliyor.
  const effCollapsed = collapsed || isTablet;
  const showLabels = isMobile || !effCollapsed;
  const computedWidth = isMobile ? 240 : (effCollapsed ? COLLAPSED_W : width);

  return (
    <>
      {isMobile && (
        <IconButton aria-label={uiT('ui.m.openMenu')} icon="☰"
          variant="secondary" size="md" className="sb-hamburger"
          onClick={() => setDrawerOpen(true)} />
      )}
      {isMobile && drawerOpen && (
        // v0.9.980 (dar ekran denetimi M3) — perde `zIndex: 40` idi, yani
        // `--z-nav`: dropdown(50), popover(55), drawer(60) ve fab(80) onun
        // ÜSTÜNDE kalıyordu. Somut sonuç: mobil menü açıkken CopilotChat
        // launcher'ı perdeyi delip menünün üstünde duruyordu. Doğru rung
        // panelin TAM altı — perde ile panel arasına hiçbir şey giremez.
        <div onClick={() => setDrawerOpen(false)} style={{
          position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.5)',
          zIndex: 'var(--z-drawer-scrim)',
        }} />
      )}

      <nav id="sidebar"
        data-collapsed={effCollapsed && !isMobile ? 'true' : 'false'}
        data-mobile={isMobile ? 'true' : 'false'}
        data-open={isMobile && drawerOpen ? 'true' : 'false'}
        style={{
          width: computedWidth,
          ...(isMobile ? {
            position: 'fixed', top: 0, bottom: 0, left: 0, zIndex: 'var(--z-drawer)',
            transform: drawerOpen ? 'translateX(0)' : 'translateX(-100%)',
            transition: 'transform .2s ease',
            boxShadow: drawerOpen ? '4px 0 20px rgba(0,0,0,0.4)' : 'none',
          } : {}),
        }}>
        <div id="sidebar-header">
          {showLabels && <BrandMark />}
          {!isMobile && (
            // Tablet bandında düğme DEVRE DIŞI + dürüst ipuçlu, gizli
            // değil: gizlemek "bu sürümde kayboldu" gibi okunurdu.
            // EnvPicker'ın `applies=false` deseninin aynısı.
            <IconButton onClick={toggleCollapsed}
              disabled={isTablet}
              aria-label={effCollapsed ? uiT('ui.m.expandSidebar') : uiT('ui.m.collapseSidebar')}
              icon="☰"
              variant="secondary" size="md" className="sb-collapse"
              // v0.10.926 — Tooltip pilotu: tablet bandında düğme devre dışı ve
              // metin eylem değil SEBEP → yerel `title`da kalır; etkin hâlin
              // ipucu Tooltip'e geçer.
              tooltip={isTablet ? undefined : (collapsed ? uiT('ui.m.expandSidebar') : uiT('ui.m.collapseSidebar'))}
              title={isTablet
                ? tt('ui.g.inANarrowWindowThe', lang)
                : undefined} />
          )}
        </div>
        <div id="nav" ref={navRef}>
          {NAV_GROUPS.map((group, idx) => {
            // Two-stage filter (v0.5.251):
            //   (1) adminOnly entries hide for non-admins (unchanged).
            //   (2) Custom-role pages list, when present, restricts a
            //       viewer to ONLY the named entries. nil/undefined =
            //       no restriction (default viewer); empty array =
            //       explicit "no nav at all", surfaced as a banner
            //       state but no usable links.
            const allowed = user?.customRolePages;
            const items = group.items.filter(n => {
              if (n.adminOnly && user?.role !== 'admin' && !(n.editorToo && user?.role === 'editor')) return false;
              if (allowed && !allowed.includes(n.href)) return false;
              return true;
            });
            if (items.length === 0) return null;
            // Active route auto-expands its group so the operator
            // never loses the highlight when navigating.
            const groupActive = items.some(n => n.href === activeHref);
            const isOpen = expandedGroups.has(group.titleKey) || groupActive;
            // Ungrouped sections (empty titleKey) reuse the
            // index for the React key so multiple ungrouped
            // blocks don't collide.
            const key = group.titleKey || `_ungrouped:${idx}`;
            return (
              <NavGroupBlock key={key}
                titleKey={group.titleKey}
                items={items}
                isOpen={isOpen}
                onToggle={() => toggleGroup(group.titleKey)}
                showLabels={showLabels}
                activeHref={activeHref}
                counts={inboxCounts}
                t={t} />
            );
          })}
        </div>
        {user && (
          <div ref={menuRef} id="user-menu" style={{
            position: 'relative',
            borderTop: '1px solid var(--border)',
          }}>
            {/* v0.9.923 (Zincir E) — tetik artık gerçek bir <button>.
                Önce `<div onClick>`ti: role/tabIndex yok, yani kullanıcı
                menüsü — çıkış yolunun da bulunduğu tek yer — klavyeyle
                AÇILAMIYORDU. Fare olmadan oturum kapatılamıyordu.

                Menü tetiğin İÇİNE konamaz (buton içinde buton geçersiz),
                bu yüzden konumlandırma kabı dış <div>de kaldı ve tetik
                onun ilk çocuğu oldu.

                `.sb-user-trigger`in :hover kuralı `background` BİLDİRMEK
                ZORUNDA: element seviyesindeki
                `button:hover:not(:disabled) { background: var(--accent2) }`
                (özgüllük 0,2,1) aksi hâlde kazanır ve tetik üstüne
                gelindiğinde DOLU MAVİ olur — v0.9.895'in birebir aynısı. */}
            {/* eslint-disable-next-line ui/no-raw-element -- tam genişlik menü tetiği: avatar + iki satırlı kimlik bloğu; Button çocukları .row'a sarar, flex:1 kırpma ve dar raydaki ortalı avatar kurulamaz */}
            <button type="button" className="sb-user-trigger"
              aria-haspopup="menu" aria-expanded={menuOpen}
              aria-label={user.fullName || user.email}
              onClick={() => setMenuOpen(o => !o)}
              style={{
                padding: showLabels ? '8px 14px' : '8px 0',
                display: 'flex', alignItems: 'center', width: '100%',
                justifyContent: showLabels ? 'flex-start' : 'center',
                gap: 'var(--sp-4)', textAlign: 'left',
              }}>
            {/* v0.8.238 — LDAP directory photo when stored; initials
                fallback otherwise (and on a broken image byte-stream). */}
            {user.hasPhoto ? (
              <img src="/api/auth/me/photo" alt=""
                style={{
                  width: 26, height: 26, borderRadius: '50%',
                  objectFit: 'cover', flexShrink: 0,
                }}
                title={!showLabels ? user.email : undefined}
                onError={e => { (e.target as HTMLImageElement).style.display = 'none'; }} />
            ) : (
              <div style={{
                width: 26, height: 26, borderRadius: '50%',
                // v0.10.1848 — dolgu üstü yazı rol tokenı (açık vurgulu temada siyah).
                background: 'var(--accent)', color: 'var(--on-accent)',
                display: 'grid', placeItems: 'center', flexShrink: 0,
                fontSize: 12, fontWeight: 600, textTransform: 'uppercase',
              }} title={!showLabels ? user.email : undefined}>
                {user.email[0]}
              </div>
            )}
            {showLabels && (
              <>
                <div style={{ flex: 1, minWidth: 0 }}>
                  {/* v0.8.266 — directory identity: full name leads
                      when the directory provided one (email moves to
                      the tooltip); role line carries the org. Local
                      accounts render exactly as before. */}
                  <div style={{
                    fontSize: 12, color: 'var(--text2)',
                    overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                  }} title={user.fullName ? `${user.fullName} · ${user.email}` : user.email}>
                    {user.fullName || user.email}
                  </div>
                  <div style={{
                    fontSize: 10, color: 'var(--text3)', textTransform: 'uppercase',
                    overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                  }} title={user.org || undefined}>
                    <span lang="en">{user.role}</span>{user.org ? ` · ${user.org}` : ''}
                  </div>
                </div>
                <span style={{ color: 'var(--text3)', fontSize: 10 }} aria-hidden="true">{menuOpen ? '▾' : '▸'}</span>
              </>
            )}
            </button>

            {menuOpen && (
              <div onClick={e => e.stopPropagation()} style={{
                position: 'absolute', bottom: '100%', left: showLabels ? 8 : 4,
                right: showLabels ? 8 : 4, marginBottom: 4, minWidth: 180,
                background: 'var(--bg2)', border: '1px solid var(--border)',
                borderRadius: 6, boxShadow: '0 8px 24px rgba(0,0,0,0.3)',
                padding: 4, zIndex: 'var(--z-dropdown)',
              }}>
                <MenuItem icon="●" onClick={() => { setMenuOpen(false); setOnlineOpen(true); }}>
                  {t('user.online')} · {onlineQ.data ? onlineQ.data.length : onlineQ.isError ? '—' : '…'}
                </MenuItem>
                {user.role === 'admin' && (
                  <>
                    <MenuItem icon="◯" onClick={() => { setMenuOpen(false); navigate('/users'); }}>
                      {t('user.manageUsers')}
                    </MenuItem>
                    <MenuItem icon="⚙" onClick={() => { setMenuOpen(false); navigate('/settings'); }}>
                      {t('user.settings')}
                    </MenuItem>
                  </>
                )}
                {/* v0.10.1177 (operatör): viewer'a şifre değiştirme gösterilmez —
                    menüde yalnız tema + çıkış. Tema satırı her rolde. */}
                {/* v0.10.1182 (operatör: "sürekli basmak gerekiyor, başa dönüyor") —
                    döngü yerine yana açılan seçim: üzerine gelince / tıklayınca
                    temalar (v0.10.1849: Açık / Koyu gruplu), geçerli olan işaretli, tek tıkla uygulanır. */}
                <div style={{ position: 'relative' }}
                  onMouseEnter={() => setThemeOpen(true)} onMouseLeave={() => setThemeOpen(false)}>
                  <MenuItem icon="◐" aria-haspopup="menu" aria-expanded={themeOpen}
                    onClick={() => setThemeOpen(o => !o)}>
                    Tema: {themePref() === SYSTEM_PREF ? t('theme.system') : THEME_LABEL[currentTheme()]} <span aria-hidden style={{ marginLeft: 'auto', color: 'var(--text3)' }}>▸</span>
                  </MenuItem>
                  {themeOpen && (
                    <div role="menu" aria-label={tt('ui.t.chooseTheme', lang)} style={{
                      position: 'absolute', left: '100%', bottom: 0, marginLeft: 4, minWidth: 140,
                      background: 'var(--bg2)', border: '1px solid var(--border)', borderRadius: 6,
                      boxShadow: '0 8px 24px rgba(0,0,0,0.3)', padding: 4, zIndex: 'var(--z-dropdown)',
                    }}>
                      {/* v0.10.1849 — Açık / Koyu grupları, tema kaydından (üst şerit listesiyle aynı). */}
                      <MenuItem role="menuitemradio" aria-checked={themePref() === SYSTEM_PREF}
                        icon={themePref() === SYSTEM_PREF ? '✓' : ''}
                        onClick={() => { applyTheme(SYSTEM_PREF); setThemeOpen(false); setMenuOpen(false); }}>
                        {t('theme.system')}
                      </MenuItem>
                      {themeGroups().map(g => (
                        <div key={g.scheme} role="group" aria-label={SCHEME_LABEL[g.scheme]}>
                          <div className="menu-group-label" aria-hidden="true">{SCHEME_LABEL[g.scheme]}</div>
                          {g.themes.map(th => (
                            <MenuItem key={th} role="menuitemradio" aria-checked={themePref() === th}
                              icon={themePref() === th ? '✓' : ''}
                              onClick={() => { applyTheme(th); setThemeOpen(false); setMenuOpen(false); }}>
                              {THEME_LABEL[th]}
                            </MenuItem>
                          ))}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
                {/* v0.10.1334 — rehberli turu baştan başlat (her rol; oto-başlatma
                    kapılarından bağımsız). Tema ile şifre değiştirme arasında. */}
                <MenuItem icon="➜" onClick={() => { setMenuOpen(false); requestTourRestart(); }}>
                  {t('tour.chrome.restart')}
                </MenuItem>
                {user.role !== 'viewer' && (
                  <MenuItem icon="⚿" onClick={() => { setMenuOpen(false); setShowChangePw(true); }}>
                    {t('user.changePassword')}
                  </MenuItem>
                )}
                <MenuItem icon="⏻" onClick={() => { setMenuOpen(false); logout(); }}>
                  {t('user.signOut')}
                </MenuItem>
              </div>
            )}
          </div>
        )}
        {showLabels && health && <div id="nav-footer">{health}</div>}

        {!effCollapsed && !isMobile && (
          <div className="sidebar-resizer"
            title={uiT('ui.m.dragToResize')}
            onMouseDown={onResizeStart} />
        )}

        {showChangePw && (
          <Suspense fallback={null}><ChangePasswordModal onClose={() => setShowChangePw(false)} /></Suspense>
        )}
        {onlineOpen && user && (
          <Suspense fallback={null}>
            <OnlineUsersSheet open={onlineOpen} onOpenChange={setOnlineOpen} isAdmin={user.role === 'admin'} />
          </Suspense>
        )}
      </nav>
    </>
  );
}

// NavGroupBlock renders one collapsible group — a small header
// row with chevron + group name, then the child Link rows when
// expanded. When the sidebar is in collapsed (icon-only) mode
// we hide the header line and just render every group's
// children stacked since the chevron interaction makes no
// sense at 56px wide.
function NavGroupBlock({
  titleKey, items, isOpen, onToggle, showLabels, activeHref, counts, t,
}: {
  titleKey: string;
  items: NavItem[];
  isOpen: boolean;
  onToggle: () => void;
  showLabels: boolean;
  activeHref: string | null;
  counts: { triage: number; exceptions: number };
  t: (key: string) => string;
}) {
  // v0.9.932 (UX denetimi K2) — sidebar bağlantıları operatörün BAKTIĞI
  // mutlak pencereyi taşıyor. Çıplak `to={n.href}` iken custom bir pencere
  // her sinyal geçişinde düşüyordu: hedef sticky/varsayılan pencereyi
  // yükleyip boş liste çiziyor, o da "veri yok" diye okunuyordu.
  const { search } = useLocation();
  // navBadge — the count rendered on a nav entry. v0.9.442: manşet
  // (/inbox) yalnız triage toplamı; Exceptions girişi (/problems) kendi
  // sayısını SÖNÜK rozetle taşır — bilgi, alarm değil. 0 renders nothing.
  const navBadge = (href: string): number =>
    href === '/inbox' ? counts.triage : href === '/problems' ? counts.exceptions : 0;
  const navBadgeClass = (href: string): string =>
    href === '/problems' ? 'nav-badge nb-dim' : 'nav-badge';
  // 2026-12-20 — daraltılmış menüde "Yeni" yalnız nokta: adı title + aria-label söyler.
  const navTitle = (n: NavItem): string =>
    isNavNew(n.newUntil) ? `${t(n.label)} · ${t('nav.new')}` : t(n.label);
  // Icon-only sidebar: skip the group header (no place for it),
  // render every link inline. Operator still navigates by icon
  // memory in this mode.
  if (!showLabels) {
    return (
      <>
        {items.map(n => (
          <Link key={n.href} to={navHref(n.href, search)}
            className={n.href === activeHref ? 'active' : ''}
            title={navTitle(n)}
            aria-label={isNavNew(n.newUntil) ? navTitle(n) : undefined}
            style={{ justifyContent: 'center', padding: '10px 0' }}>
            <span className="icon"><n.icon size={16} strokeWidth={1.75} /></span>
            {n.href === '/inbox' && navBadge(n.href) > 0 && (
              <span className="nav-dot" title={uiT('ui.m.triageItems', { a: navBadge(n.href) })} />
            )}
            <NavNewTag newUntil={n.newUntil} collapsed />
          </Link>
        ))}
      </>
    );
  }
  // Empty titleKey = ungrouped (no header, no chevron, always
  // expanded). v0.5.214 lifts Inbox out of Triage to top-level.
  if (titleKey === '') {
    return (
      <>
        {items.map(n => (
          <Link key={n.href} to={navHref(n.href, search)}
            className={n.href === activeHref ? 'active' : ''}>
            <span className="icon"><n.icon size={16} strokeWidth={1.75} /></span>
            <span className="nav-label">{t(n.label)}</span>
            <NavNewTag newUntil={n.newUntil} />
            {navBadge(n.href) > 0 && (
              <span className={navBadgeClass(n.href)}>{navBadge(n.href)}</span>
            )}
          </Link>
        ))}
      </>
    );
  }
  return (
    <div>
      {/* Geometry lives in `.nav-group-header` (globals.css): the glyph
          column and gap mirror the link rows below so the header title
          lines up with every label. It used to be inline here, and the
          class name was a dangling reference with no CSS behind it. */}
      <DisclosureButton expanded={isOpen} onClick={onToggle}
        className="nav-group-header">
        <span>{t(titleKey)}</span>
      </DisclosureButton>
      {/* Kapalı grup yerinde kalır ama erişilmez (inert); açılıp kapanma kısa bir yükseklik hareketidir. */}
      <div className="nav-group-items" data-open={isOpen} inert={!isOpen}><div>
      {items.map(n => (
        <Link key={n.href} to={navHref(n.href, search)}
          className={n.href === activeHref ? 'active' : ''}>
          <span className="icon"><n.icon size={16} strokeWidth={1.75} /></span>
          <span className="nav-label">{t(n.label)}</span>
          <NavNewTag newUntil={n.newUntil} />
          {navBadge(n.href) > 0 && (
            <span className={navBadgeClass(n.href)}>{navBadge(n.href)}</span>
          )}
        </Link>
      ))}
      </div></div>
    </div>
  );
}

// Ayrıntı yolu → menüdeki üst sayfa. Menüde kendi satırı olan yollar ve onların
// alt yolları (/databases/slow-queries) tabloya girmez: aşağıda önek ile çözülür.
const DETAIL_PARENT: Record<string, string> = {
  '/service': '/services', '/endpoint': '/endpoints', '/pod': '/clusters',
  '/database': '/databases', '/trace': '/traces', '/dashboard': '/dashboards',
  '/runbook': '/runbooks', '/runbook-exec': '/runbooks', '/anomalies': '/inbox',
};

/** Açık sayfanın menü satırı; menüde karşılığı yoksa null. */
export function activeNavHref(pathname: string | null, search = ''): string | null {
  if (!pathname) return null;
  if (pathname === '/entity') {
    return new URLSearchParams(search).get('id')?.startsWith('host:') ? '/hosts' : '/clusters';
  }
  const under = (base: string) => pathname === base || pathname.startsWith(`${base}/`);
  for (const g of NAV_GROUPS) for (const n of g.items) if (under(n.href)) return n.href;
  for (const [detail, parent] of Object.entries(DETAIL_PARENT)) if (under(detail)) return parent;
  return null;
}
