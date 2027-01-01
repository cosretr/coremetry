import { apiErrorText } from '@/lib/apiErrorText';
import { readErrorKind, readErrorMessage } from '@/lib/readError';
import { useScreenWakeLock } from '@/lib/screenWakeLock';
import { loginStatusLine } from './statusLine'; // v0.10.1994
import { BH_TOTAL, createEggDetector, pickQuote, QUOTE_SHOW_MS, type SreQuote } from '@/lib/loginTopology/eggs'; // v0.10.1977
import { useEscLayer } from '@/lib/escLayer';
import { lazy, Suspense, useEffect, useMemo, useRef, useState, FormEvent } from 'react';
import { cn } from 'cn';
import { useAuth } from '@/components/AuthProvider';
import { TelescopeIcon } from '@/components/TelescopeIcon';
import { Wordmark } from '@/components/Wordmark';
import { Button } from '@/components/shadcn/button';
import { Separator } from '@/components/shadcn/separator';
import { Field } from '@/components/coremetry/Field';
import { api, type AuthConfigResponse } from '@/lib/api';
import { useBranding } from '@/lib/branding';
import { oidcStartHref } from '@/lib/postLoginRedirect';
import { useT, uiT, currentLang } from '@/lib/i18n';
import { LOGIN_WIDE_QUERY, panelEnabled, shouldFetchSummary, summaryUsable } from '@/lib/loginSummary';
import { useLoginSummary } from '@/lib/queries/loginSummary';
import { backdropMode, type GraphSource } from '@/lib/loginTopology/frame';
import { syntheticGraph } from '@/lib/loginTopology/synthetic';
import { paceFrom } from '@/lib/loginTopology/galaxy';
import { selectedTheme } from '@/lib/theme';
import { themeEntry } from '@/lib/themeRegistry';
import { useLoginSky } from '@/lib/useLoginSky';
import { useMediaQuery } from '@/lib/useMediaQuery';
import { useThemeTick } from '@/lib/useThemeTick';
import { LoginTopBar } from './LoginTopBar';
import { QuoteOfDay } from './QuoteOfDay';
import { LoginSummarySkeleton } from './SummaryShell';

// Özet sütunu lazy: ilk boyama yalnız form; chunk yalnız ≥ 1100 px ve özet hazırken iner.
const LoginSummary = lazy(() => import('./LoginSummary'));
// v0.10.1909 — topoloji arka planı lazy canvas (yalnız ≥ 1100 px, Yüksek Kontrast dışı, ayar `off` değil).
const TopologyBackdrop = lazy(() => import('./TopologyBackdrop'));

// v0.10.1906 — Login yeniden tasarımı dilim 2.1 (audit §3, §6.1, §6.4). Dosya
// `pages/login/` altında: Tailwind yalnız index.css `@source` dizinlerini tarar
// (`pages/Login.tsx` bunlardan biri değil); `pages/Login.tsx` ince yeniden-dışa-aktarımdır.
//
// shadcn + Tailwind, üst çubuk (marka · TR/EN · tema), sabit İngilizce kalan
// metinler i18n anahtarına bağlı. Davranış envanteri (audit §3) bire bir aynı:
// auth config + demo oto-giriş, SSO, LDAP bandı, hata paneli, marka alanları,
// sürüm satırı. Başarı sonrası yönlendirme Login'de DEĞİL AuthProvider'da.
// v0.10.1907 (dilim 2.2): ≥ 1100 px'te kart iki sütun (480px form + özet); özet
// kapalı/hatalı/429/`ready:false` ya da dar ekranda tek sütun ve özet çağrısı YOK.

/** Hata durumu: 401 metni dile bağlı çizilir (`invalid`), ham mesaj olduğu gibi. */
interface LoginError { text: string; invalid?: boolean }

export default function LoginPage() {
  const { login } = useAuth();
  // Admin-set branding overlay (logo, login title, button label,
  // username field label, footer line). Falls back to the
  // bundled defaults for any field left empty.
  const brand = useBranding();
  const t = useT();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<LoginError | null>(null);
  const [config, setConfig] = useState<AuthConfigResponse | null>(null);

  // Pull auth config + auto-sign-in when demo mode is on. The demo
  // viewer creds are intentionally public (they're returned by an
  // unauth'd endpoint) so the user lands directly in the app
  // without seeing this form. On non-demo deployments the form
  // renders normally and the operator types their own creds.
  useEffect(() => {
    api.authConfig().then(c => {
      setConfig(c);
      if (c.demo?.enabled && c.demo.email && c.demo.password) {
        setEmail(c.demo.email);
        setPassword(c.demo.password);
        // Auto-submit. Don't block on user interaction.
        setBusy(true);
        login(c.demo.email, c.demo.password).catch((err: unknown) => {
          setError({ text: apiErrorText(err, t('login.demoFailed')) });
          setBusy(false);
        });
      }
    }).catch(() => setConfig({
      local: { enabled: true }, oidc: { enabled: false },
    }));
    // t yalnız hata yedek metni için; dil değişimi config isteğini YENİDEN koşturmasın.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [login]);

  // Surface OIDC failure messages bubbled back via ?error=…
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const params = new URLSearchParams(window.location.search);
    const e = params.get('error');
    if (e) setError({ text: t('login.ssoFailed').replace('{e}', e) });
    // Yalnız açılışta okunur (URL'den bir kez).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      await login(email.trim(), password);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : '';
      const text = readErrorKind(err) === 'network' ? readErrorMessage(err, currentLang(), true, true) : apiErrorText(err, t('login.failed'));
      setError(msg.includes('invalid credentials') || msg.includes('401')
        ? { text, invalid: true }
        // Parola doğru olabilir: kayıt okunamadı (ldap_user_row.go userUnreadMsg).
        : { text: msg.includes('account record unreadable') ? t('login.unread') : text });
    } finally {
      setBusy(false);
    }
  };

  const oidcEnabled = !!config?.oidc.enabled;
  const oidcName = config?.oidc.displayName ?? '';
  const oidcLabel = oidcName
    ? t('login.ssoLabel').replace('{name}', oidcName)
    : t('login.ssoNoName');
  const demoEnabled = !!config?.demo?.enabled;
  const ldapEnabled = !!config?.ldap?.enabled;

  // Build version is unauthenticated so we can show it before the
  // operator has a session — useful for support / matching a
  // running instance to a release tag.
  //
  // v0.9.339 — TWO independent sources, because one of them is failing in
  // prod. /api/version is authoritative at runtime (it honours
  // COREMETRY_VERSION); the bundle constant is baked at build time and is
  // available even when the API is unreachable. The seed means the line
  // renders immediately and never blanks; the fetch overwrites it when it
  // succeeds. A failure now costs freshness, not the whole affordance.
  const buildVersion = (import.meta.env.VITE_APP_VERSION as string | undefined) ?? '';
  const [version, setVersion] = useState<string>(buildVersion);
  useEffect(() => {
    api.version()
      .then(v => { if (v?.version) setVersion(v.version); })
      .catch(err => {
        // Not silent: whoever is asking "why does prod show nothing" gets the
        // actual reason here instead of an empty element.
        console.warn('[login] /api/version unreachable — showing the build-time version instead:', err);
      });
  }, []);

  // v0.10.1907 — özet sütunu. Dar ekranda sorgu hiç kurulmaz (enabled:false).
  const wide = useMediaQuery(LOGIN_WIDE_QUERY);
  // v0.10.1917 — topoloji panelden bağımsız: panel kapalıyken de topoloji için
  // çağrılır; sağ sütun YALNIZ panel ayarı açıkken. Panel kapalıyken cevap
  // yalnız topoloji taşır (sunucu: enabled=false, ready=true).
  const sumOn = shouldFetchSummary(wide, brand.loginSummary, brand.loginTopology);
  const panelOn = sumOn && panelEnabled(brand.loginSummary);
  const summary = useLoginSummary(sumOn);
  const sumData = panelOn && summaryUsable(summary.data) ? summary.data : null;
  const showSide = panelOn && (summary.isPending || !!sumData);
  // v0.10.1943 — yıldız adları kartın altına girmesin (TopologyBackdrop avoidRef).
  const cardRef = useRef<HTMLDivElement>(null);
  // Sol alt durum satırı: yıldızlar bu satırın arkasında söner (TopologyBackdrop calmRef).
  const statusRef = useRef<HTMLDivElement>(null);

  // v0.10.1909 — arka plan. Veri: özetteki topoloji (varsa ≥ 1 düğüm); özet sonuçlandı ama
  // topoloji yoksa (kapalı/hata/429/ready:false/loginTopology=off değilken veri yok) SENTETİK
  // graf; özet sonuçlanmadıysa bekler (yerleşim ilk gelen grafikle BİR KEZ kurulur).
  const reduced = useMediaQuery('(prefers-reduced-motion: reduce)');
  const themeTick = useThemeTick();
  const highContrast = useMemo(() => themeEntry(selectedTheme()).contrast === 'aaa',
    // themeTick: tema değişince yeniden hesapla (data-theme gözlemcisi).
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [themeTick]);
  const topoData = sumOn && summary.data?.ready ? summary.data.topology : undefined;
  const realTopo = topoData && topoData.nodes.length > 0 ? topoData : null;
  const source: GraphSource = realTopo ? 'real' : (!sumOn || !summary.isPending) ? 'synthetic' : 'pending';
  const bd = backdropMode({ setting: brand.loginTopology, wide, highContrast, reducedMotion: reduced, source });
  // Gökyüzü seçili temayı izler: açıkta gündüz, koyuda gece (operatör 2026-12-31).
  const sky = useLoginSky();
  // v0.10.2151 — gökyüzü çizilirken (pano kullanımı) ekran uyanık kalır; sınırları lib/screenWakeLock.
  useScreenWakeLock(bd.kind === 'canvas');
  const synth = useMemo(() => syntheticGraph(), []);
  const backdropGraph = realTopo ?? synth;
  // v0.10.1928 — gökyüzünün kayma/akış temposu: toplam throughput (son / 24 sa tepe).
  const http = summary.data?.ready ? summary.data.http_24h : undefined;
  const pace = useMemo(() => paceFrom((http?.throughput ?? http?.grpc ?? http?.kafka)?.points.map(p => p.value)), [http]);

  // v0.10.1977 — easter egg'ler (yazı alanı dışındayken): Space × 3 → yalnız gökyüzü (tekrar Space × 3
  // ya da Esc geri getirir); S R E → kara delik + big bang. Gökyüzü yoksa (dar ekran, Yüksek Kontrast…) yok.
  // v0.10.2508 (operatör-raporlu: VDI'da patlatma çalışmıyor) — uzak masaüstü `prefers-reduced-motion`
  // bildirir; tuşla istenen efekt kullanıcının başlattığı harekettir, o kipte de çalışır (v0.10.2150 ile aynı kural).
  const [zen, setZen] = useState(false);
  const [bang, setBang] = useState(0);
  const eggOn = bd.kind === 'canvas';
  useEffect(() => {
    if (!eggOn) return;
    const feed = createEggDetector();
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable)) return;
      const egg = feed(e.key, performance.now());
      if (egg === 'zen') { e.preventDefault(); setZen(z => !z); }
      else if (egg === 'bigbang') setBang(n => n + 1);
      else if (e.key === ' ') e.preventDefault(); // boşluk sayfayı kaydırmasın
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [eggOn]);
  useEscLayer(zen, () => setZen(false));
  // v0.10.1978 (operatör: "SRE yazınca login de gitsin, özlü söze gerek yok") — kara delik + big bang
  // süresince kart da söner, bitince geri gelir.
  const [banging, setBanging] = useState(false);
  // Patlama bitince ortada rastgele bir SRE sözü (İngilizce; lib/loginTopology/sreQuotes.json).
  const [quote, setQuote] = useState<SreQuote | null>(null);
  const lastQuote = useRef<SreQuote | null>(null);
  useEffect(() => {
    if (bang === 0) return;
    setBanging(true); setQuote(null);
    const a = window.setTimeout(() => {
      setBanging(false);
      const q = pickQuote(Math.random, lastQuote.current); lastQuote.current = q; setQuote(q);
    }, BH_TOTAL * 1000);
    const b = window.setTimeout(() => setQuote(null), BH_TOTAL * 1000 + QUOTE_SHOW_MS);
    return () => { window.clearTimeout(a); window.clearTimeout(b); };
  }, [bang]);

  // v0.10.1994 (operatör) — sol alt durum satırı: izlenen servis · ClickHouse sıkıştırılmamış · durum.
  const statusLine = bd.kind === 'canvas'
    ? loginStatusLine(summary.data, realTopo ? realTopo.nodes.filter(n => n.tier !== 'db' && n.tier !== 'queue').length + (realTopo.stars?.length ?? 0) : 0)
    : null;

  const invalidMsg = t('login.invalid');
  const ldapParts = t('login.ldapNote').split('{account}');

  return (
    // v0.9.981 (D3.4/D3.5) — kaydırma kaçışı: `min-h-dvh` + `overflow-auto`
    // ortalamayı verir, taşmayı kaydırılabilir bırakır (`fixed inset-0` telefonda
    // SSO + hata + bilgi bandı birlikte görününce alt kısmı erişilemez yapıyordu;
    // `dvh` iOS araç çubuğunu sayar). Zemin `--bg0` (redhat'te `--bg` ≠ uygulama
    // zemini; giriş → uygulama geçişinde zemin sıçramasın).
    <div className={cn('relative grid min-h-dvh place-items-center overflow-auto px-6 pb-6 pt-16', sky ? `login-sky is-${sky}` : 'bg-(--bg0)')}>
      {bd.kind === 'canvas' && (
        <Suspense fallback={null}>
          <TopologyBackdrop graph={backdropGraph} animated={bd.animated} pace={pace} avoidRef={cardRef} calmRef={statusRef} bigBang={bang} bare={zen} />
        </Suspense>
      )}
      {!zen && !banging && <LoginTopBar />}
      {quote && (
        <figure role="status" className="login-egg-quote pointer-events-none absolute inset-x-0 top-[14%] z-20 m-0 px-6 text-center">
          <blockquote className="m-0 text-[length:var(--fs-xl)] font-semibold text-(--text)">“{quote}”</blockquote>
        </figure>
      )}
      {/* 340px SABİTTİ: 320px'lik viewport'ta form yatay taşıyordu. Tavan aynı,
          taban akışkan. */}
      <div ref={cardRef} aria-hidden={zen || banging || undefined} className={cn(
        'login-card relative z-10 border border-border bg-card shadow-pop transition-opacity duration-500',
        (zen || banging) && 'pointer-events-none opacity-0', // v0.10.1977 — Space × 3 / S R E: yalnız gökyüzü
        // Koyu şemada kart %86 opak + blur: arkadaki siluet yazıya karışmadan sezilir (açıkta düz).
        bd.kind === 'canvas' && 'dark:bg-card/86 dark:backdrop-blur-[6px]',
        showSide
          // v0.10.1920 (operatör: kart sayfayı tam kaplıyor gibi) — 1120 → 1040 px, kenarda en az 80 px
          // boşluk, form sütunu 480 → 420 px: arka plandaki topoloji kartın çevresinde görünür kalır.
          // v0.10.1921 — overflow-hidden YOK: grafik ipucu kart kenarında kırpılıyordu; köşeyi sağ sütun kendisi yuvarlar.
          ? 'grid w-[min(1040px,calc(100vw-160px))] grid-cols-[420px_1fr] rounded-2xl'
          : 'w-[min(340px,100%)] rounded-lg',
      )}>
        <form onSubmit={onSubmit} className={showSide ? 'px-10 pb-7 pt-9' : 'p-8'}>
          <div className="mb-5 text-center">
            <h1 className="m-0 flex items-center justify-center gap-2 text-[length:var(--fs-xl)] font-bold tracking-tight">
              <Wordmark name={brand.appName} />
              {/* Operatör logosu üst çubukta; OpenTelemetry işareti ürün adının
                  ARKASINDA (v0.5.196 eş-marka sırası) logo yüklüyken kalır. */}
              {brand.logoDataUri && <TelescopeIcon size={22} />}
            </h1>
            <div className="mt-1 text-[length:var(--fs-xs)] text-(--text3)">
              {brand.loginTitle === `Sign in to ${brand.appName}`
                ? t('login.signInToContinue')
                : brand.loginTitle}
            </div>
            {brand.loginSubtitle && (
              <div className="mt-2 text-[length:var(--fs-sm)] leading-normal text-muted-foreground">
                {brand.loginSubtitle}
              </div>
            )}
          </div>

          {demoEnabled && (
            // v0.10.929 (K5) — bilgi notu ne geçiş ne veri: yeşil değil, nötr token.
            <div className="mb-3.5 rounded-md border border-border bg-secondary px-3 py-2 text-[length:var(--fs-sm)] leading-snug text-muted-foreground">
              <b className="text-foreground">{t('login.demoTitle')}</b> — {t('login.demoBody')}
            </div>
          )}

          {oidcEnabled && (
            <>
              <Button variant="secondary" size="lg" className="mb-3.5 w-full"
                onClick={() => { window.location.href = oidcStartHref(); }}>
                ⚿ {oidcLabel}
              </Button>
              <div className="mx-0 mb-3.5 mt-1.5 flex items-center gap-2 text-[length:var(--fs-xs)] text-(--text3)">
                <Separator className="flex-1 bg-(--divider)" />
                <span>{t('login.orLocal')}</span>
                <Separator className="flex-1 bg-(--divider)" />
              </div>
            </>
          )}

          {ldapEnabled && (
            <div className="mb-3.5 rounded-md border border-(--accent-border) bg-(--accent-bg) px-2.5 py-1.5 text-[length:var(--fs-xs)] leading-snug text-muted-foreground">
              {ldapParts[0]}
              <b className="text-foreground">{t('login.ldapAccount')}</b>
              {ldapParts[1]}
            </div>
          )}

          {/* Always text — `type="email"` triggered HTML5 @-validation
              which blocked LDAP users typing a bare sAMAccountName, and
              before /api/auth/config resolved the flag flipped briefly
              anyway. Backend owns the format check; the input type
              doesn't add safety beyond a soft hint, so we drop it. */}
          <Field id="login-username" type="text" autoComplete="username" required autoFocus
            className="mb-3.5" controlClassName="h-9"
            label={ldapEnabled
              ? (brand.usernameLabel === 'Email' ? t('login.usernameOrEmail') : brand.usernameLabel)
              : (brand.usernameLabel === 'Email' ? t('login.email') : brand.usernameLabel)}
            value={email} onChange={e => setEmail(e.target.value)} />

          <Field id="login-password" type="password" autoComplete="current-password" required
            className="mb-[18px]" controlClassName="h-9" label={t('login.password')}
            value={password} onChange={e => setPassword(e.target.value)} />

          {error && (
            <div role="alert" className="mb-3 rounded border border-status-critical-border bg-status-critical-bg px-2.5 py-1.5 text-[length:var(--fs-sm)] text-status-critical">
              <div>{error.invalid ? invalidMsg : error.text}</div>
              {error.invalid && (
                <div className="mt-1.5 text-[length:var(--fs-xs)] font-normal text-muted-foreground">
                  {t('login.invalidHint')}
                </div>
              )}
            </div>
          )}

          <Button variant="default" size="lg" type="submit" disabled={busy} className="w-full">
            {busy
              ? t('login.signingIn')
              : (brand.signInButtonLabel === 'Sign in' ? t('login.signIn') : brand.signInButtonLabel)}
          </Button>

          {brand.footerText && (
            <div className="mt-3.5 text-center text-[length:var(--fs-xs)] leading-normal text-muted-foreground">
              {brand.footerText}
            </div>
          )}

          <QuoteOfDay />

          {/* Build version — the "OpenTelemetry-native platform" tag stays even
              with a custom brand override: it positions Coremetry as native to
              the open standard, not a vendor attribution watermark (v0.5.196). */}
          {version && (
            <div className="mt-[18px] text-center font-mono text-[length:var(--fs-3xs)] tracking-[0.3px] text-(--text3)">
              {brand.appName} {version}
              <span className="ml-1.5">
                {uiT('ui.m.an')}{' '}
                <a href="https://opentelemetry.io/ecosystem/adopters/"
                   target="_blank" rel="noopener"
                   className="text-(--accent2) no-underline">
                  OpenTelemetry
                </a>
                {uiT('ui.m.nativePlatform')}
              </span>
            </div>
          )}
        </form>
        {showSide && (
          <Suspense fallback={<LoginSummarySkeleton />}>
            {sumData ? <LoginSummary data={sumData} /> : <LoginSummarySkeleton />}
          </Suspense>
        )}
      </div>
      {statusLine && !banging && (
        <div ref={statusRef} className="absolute bottom-7 left-10 z-10 text-[length:var(--fs-xs)] text-(--text3)" data-testid="login-status-line">{statusLine}</div>
      )}
    </div>
  );
}
