// entityTrio/frame — ÜÇ SAYFANIN ORTAK İSKELETİ (mockup "ortak iskelet"):
// iz yolu → başlık (tür ikonu, ad, sağlık noktası, 3 ölçü, Yığın, Şurada aç,
// ⓘ) + sahip / ortam / cluster satırı + kapsam çipleri → tek satır Problem
// şeridi → İstek · Hata · Süre şeridi (ortak imleç) → sabit sıralı sekmeler →
// sekme gövdesi → yan panel (satır ayrıntısı, veri kaynakları; trace → /trace).
import { RED_CHART_HEIGHT } from '@/lib/chart/redChart';
import { lazy, Suspense, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { PageShell } from '@/components/coremetry/PageShell';
import { DetailSheet } from '@/components/coremetry/DetailSheet';
import { KeyValue, type KeyValueItem } from '@/components/coremetry/KeyValue';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/coremetry/overlay';
import { Button } from '@/components/shadcn/button';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { Tabs, TabsList, TabsTrigger } from '@/components/shadcn/tabs';
import { CopyButton } from '@/components/CopyButton';
import { Spinner } from '@/components/Spinner';
import { HealthDot, healthFromProblems } from '@/components/coremetry/HealthDot';
import { fmtPctLang, tf, useLang, useT } from '@/lib/i18n';
import { problemDescription } from '@/lib/metricRuleProblem';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { absTime, clock } from '@/lib/format/time';
import { clusterHref, namespaceHref } from '@/lib/entityHref';
import type { TimeRange, Problem } from '@/lib/types';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { dbTrendPanelTitle } from '@/pages/databases/trendBucket';
import { refName, tabGroups, type Kind, type Ref, type TrioTab } from './model';
import { TabWithViews, useTabMenu } from '@/components/coremetry/TabWithViews';
import type { TrioNav } from './nav';
import type { Health } from './health';
import { redEmptyText, type RedSeries } from './data';
import type { RouteCardsCtx } from './PodRouteCards';
import { INFO, type InfoRow, type InfoState } from './info';
import { durText, pctText, rateText } from './tables';
import { useS, type TrioKey } from './i18n';

const CorePanelMulti = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

// ── ikonlar (mockup ICO; currentColor, tema-canlı) ──
const ICO: Record<Kind | 'node' | 'workload' | 'cluster' | 'host' | 'os' | 'process', string> = {
  service: 'M8 1.5l5.5 3.2v6.6L8 14.5l-5.5-3.2V4.7z M8 6a2 2 0 1 0 0 4a2 2 0 1 0 0-4',
  endpoint: 'M2 5h9M8 2l3 3-3 3M14 11H5M8 8l-3 3 3 3',
  pod: 'M8 1.5l5.5 3v7L8 14.5l-5.5-3v-7zM2.5 4.5L8 7.5l5.5-3M8 7.5v7',
  node: 'M2 2.5h12v4.5H2zM2 9h12v4.5H2z',
  cluster: 'M2 2h5v5H2zM9 2h5v5H9zM2 9h5v5H2zM9 9h5v5H9z',
  workload: 'M8 2l6 3-6 3-6-3zM2 8l6 3 6-3M2 11l6 3 6-3',
  // K8s dışı servis yığını (hostStack.ts): host · işletim sistemi · süreç.
  host: 'M2 3h12v7H2zM5 13h6M8 10v3',
  os: 'M3 3h10v10H3zM3 6h10',
  process: 'M3 4l4 4-4 4M8 12h5',
};
export function KindIcon({ kind }: { kind: keyof typeof ICO }) {
  return <svg className="trio-ic" viewBox="0 0 16 16" aria-hidden="true"><path d={ICO[kind]} /></svg>;
}

export function Card({ id, title, count, badges, right, children }: { id?: string; title: string; count?: ReactNode; /** Başlığın hemen sağı. */ badges?: ReactNode; right?: ReactNode; children?: ReactNode }) {
  return (
    <section className="trio-card">
      <h2 id={id} className="trio-card__h" style={badges ? { flexWrap: 'wrap' } : undefined}>{title}{count != null && <span className="trio-card__n">{count}</span>}{badges}{right && <span className="trio-card__r">{right}</span>}</h2>
      {children}
    </section>
  );
}

/** "Kaynak doğrulanacak" boş durumu (mockup TQ). */
export function VerifyEmpty({ title, body }: { title?: string; body?: string }) {
  const s = useS();
  return (
    <div className="trio-empty" role="status">
      <b>{title ?? s('e.verify')}</b>
      <span>{body ?? s('e.verifyBody')}</span>
      <span className="trio-tagq">{s('e.verify')}</span>
    </div>
  );
}
/** Kısa kapsam / durum satırı (ör. "şeride uygulanmayan kapsam", "metrik yok → span"): açıklama
 *  paragrafı değil, sayfanın ilan etmek zorunda olduğu durum. Uzun açıklamalar HelpTip'te. */
export function Note({ children }: { children: ReactNode }) { return <div className="trio-note" role="note">{children}</div>; }
export function Facts({ items }: { items: KeyValueItem[] }) { return <KeyValue items={items} />; }

// ── iz yolu ──
function Crumbs({ nav, name }: { nav: TrioNav; name: string }) {
  const s = useS();
  const { state } = nav;
  const listHref = state.kind === 'service' ? '/services' : state.kind === 'endpoint' ? '/endpoints' : '/clusters';
  return (
    <nav className="trio-crumbs" aria-label={s('crumbs')}>
      <ol>
        {state.trail.length === 0 && <li><Link to={`${listHref}${nav.keepQs ? `?${nav.keepQs}` : ''}`}>{s(`list.${state.kind}` as TrioKey)}</Link></li>}
        {state.trail.map((c, i) => (
          <li key={`${i}-${c.kind}-${c.id}`}><Link to={nav.crumbHref(i)}><KindIcon kind={c.kind} />{refName(c)}</Link></li>
        ))}
        <li aria-current="page"><KindIcon kind={state.kind} />{name}</li>
      </ol>
    </nav>
  );
}

// ── başlık ──
export interface Kpi { label: string; value: ReactNode; tone?: 'err' | 'warn' }
export interface StackLine { kind: 'cluster' | 'node' | 'workload' | 'host' | 'os' | 'process' | Kind; label: string; value: ReactNode; here?: boolean }
export interface HeadInfo {
  name: string;
  kpis: Kpi[];
  owner?: string | null;
  /** v0.10.2529 — sahip düzenlenebilir çipte (servis: ServiceCatalogPill) görünüyorsa meta satırı tekrarlamaz. */
  ownerInChip?: boolean;
  /** Varlığın seçili kapsamda koştuğu TÜM cluster'lar (varlık modeli; kapsam tek cluster'a daraltırsa o). */
  clusters?: string[];
  namespaces?: string[];
  status?: ReactNode;
  health: Health;
  stack: StackLine[];
  /** "Yığın" menüsü açıldı: yalnız orada görünen sayılar o zaman okunur. */
  onStackOpen?: () => void;
  /** endpoint sayfasında servis çipi (karar 7-A: sabit). */
  fixedChip?: Ref;
  /** Tür ikonunun yerine (servis: klasik ServiceRuntimeBadge'in LanguageIcon'u); yoksa tür ikonu. */
  icon?: ReactNode;
  /** Servis kataloğu etiketleri (sahip, SRE, nöbet, runbook …): eni değişken olduğu için düğmelerle değil bilgi satırında. */
  catalog?: ReactNode;
  /** Sayfa kapsamı seçici (endpoint: cluster) — eni cluster sayısıyla değişir, düğmelerin arasında durmaz. */
  scope?: ReactNode;
  /** Klasik sayfanın başlık eylemleri (CoSRE'ye sor, alarm, sağlık kontrolü …) — aynı bileşenler. */
  actions?: ReactNode;
  /** v0.10.2501 — grubun EN SAĞINDA duran eylem (servis: "⋮ Traces", Open in'in yanında). */
  actionsEnd?: ReactNode;
  /** v0.10.2529 — başlık düğmeleri: Logs / Traces SAYFASI bu varlığa süzülü, sayfa aralığıyla (gerçek <a href>). */
  logsHref?: string;
  tracesHref?: string;
  /** Diğer sayfa bağlantıları: ≤ 2 ise düz bağlantı düğmesi, fazlası tek "Şurada aç ▾" menüsünde. */
  extraLinks?: { label: string; href: string; title?: string }[];
}

/** Sağlık: TEK nokta tanımı (components/coremetry/HealthDot — yalnız açık Problem'den, klasik
 *  başlıkla aynı seviye kuralı) + durum metni. Problem durumu okunamadıysa nokta çizilmez. */
function HealthLabel({ h }: { h: Health }) {
  const s = useS();
  const lang = useLang();
  const text = h.chronicPct != null ? tf(h.chronicFromSpans ? 'hd.chronicSpan' : 'hd.chronic', lang, { pct: fmtPctLang(h.chronicPct, lang) }) : h.state === 'open' ? s('hd.open') : h.state === 'inherited' ? s('hd.inherited') : h.state === 'unknown' ? s('hd.unknown') : s('hd.none');
  const level = h.state === 'unknown' ? undefined : healthFromProblems(h.problems);
  return <span className="trio-hd" title={h.chronicPct != null && h.chronicFromSpans ? tf('hd.chronicSpanTip', lang, {}) : undefined}><HealthDot level={level} title={text} size={10} />{text}</span>;
}

function Chips({ nav, fixed }: { nav: TrioNav; fixed?: Ref }) {
  const s = useS();
  const { state } = nav;
  const kl = (k: Kind) => s(`kindl.${k}` as TrioKey);
  if (!fixed && !state.scope.length && state.t == null) return null;
  return (
    <span className="trio-chips" aria-label={s('h.scope')}>
      {fixed && (
        <span className="trio-chip trio-chip--fixed" title={s('chip.fixedTip')}>
          {s('chip.only', { kind: kl(fixed.kind) })} <Link to={nav.hopHref(fixed.kind, fixed.id)} className="trio-chip__v">{refName(fixed)}</Link>
        </span>
      )}
      {state.scope.map(r => (
        <span key={`${r.kind}:${r.id}`} className="trio-chip">
          {s('chip.only', { kind: kl(r.kind) })} <span className="trio-chip__v">{refName(r)}</span>
          <Link className="trio-chip__x" to={nav.href({ scope: state.scope.filter(x => x !== r), panel: '' })}
            aria-label={s('chip.remove', { kind: kl(r.kind), name: refName(r) })}>×</Link>
        </span>
      ))}
      {state.t != null && (
        <span className="trio-chip trio-chip--time">
          <time dateTime={new Date(state.t * 1000).toISOString()} title={absTime(state.t * 1e9)}>{s('chip.moment', { t: clock(state.t * 1000) })}</time>
          <Link className="trio-chip__x" to={nav.href({ t: null })} aria-label={s('chip.removeMoment')}>×</Link>
        </span>
      )}
    </span>
  );
}

export function Header({ nav, head, env }: { nav: TrioNav; head: HeadInfo; env: string }) {
  const s = useS();
  const k = nav.state.kind;
  // v0.10.2529 (operatör: "Logs page, Traces page gelsin; diğer tab'lara gerek yok") — başlıktan
  // sekmeye geçiş yok (sekme şeridi zaten yapar); Logs / Traces sayfaları düğme, kalan sayfa
  // bağlantıları ≤ 2 ise düz bağlantı, fazlası tek menü.
  const extra = head.extraLinks ?? [];
  return (
    // 2026-12-30 — düğmelerin yeri addan bağımsız: ad tek başına ilk satırda, düğmeler hep
    // ikinci satırın sağında, durum hep ikinci satırın başında (operatör: "bazı servislerde
    // butonlar aynı hizada, bazılarında değil"). Eni değişken her şey üçüncü satırda.
    <header data-tour="trio-head" className={k === 'pod' ? 'trio-eh trio-eh--pod' : 'trio-eh'}>
      <div className="trio-eh__r1">
        <span className="trio-eh__ico">{head.icon ?? <KindIcon kind={k} />}</span>
        {k === 'pod' && <span className="trio-eh__kind">{s('kind.pod')}</span>}
        <h1 className={k === 'service' ? '' : 'mono'} title={head.name}>{head.name}</h1>
        <CopyButton value={head.name} title={s('h.copyName')} copiedTitle={s('h.copied')} />
        {head.kpis.length > 0 && <div className="trio-eh__kpis">
          {head.kpis.map(x => (
            <div key={x.label} className="trio-kpi"><span className="trio-kpi__l">{x.label}</span><span className={x.tone ? `trio-kpi__v cell-${x.tone}` : 'trio-kpi__v'}>{x.value}</span></div>
          ))}
        </div>}
      </div>
      <div className="trio-eh__bar">
        <HeadMeta nav={nav} head={head} env={env} />
        <div className="trio-eh__act">
          {head.actions}
          <Button type="button" variant="outline" size="icon-sm" aria-label={s('h.info')} title={s('h.info')} aria-pressed={nav.state.panel === 'info'}
            onClick={() => nav.go(nav.href({ panel: nav.state.panel === 'info' ? '' : 'info' }), true)}>ⓘ</Button>
          {/* v0.10.2501 — operatör: gezinme menüleri grubun sağ ucunda, Traces en sağda. */}
          <Menu label={`${s('h.stack')} ▾`} wide onOpen={head.onStackOpen}><StackList lines={head.stack} /></Menu>
          {head.logsHref && <Button asChild variant="outline" size="sm"><Link to={head.logsHref} data-head="logs">{s('h.logs')}</Link></Button>}
          {head.tracesHref && <Button asChild variant="outline" size="sm"><Link to={head.tracesHref} data-head="traces">{s('h.traces')}</Link></Button>}
          {extra.length > 2 ? (
            <Menu label={`${s('h.openIn')} ▾`}>
              {extra.map(l => <DropdownMenuItem key={l.href} asChild><Link to={l.href}>{l.label}</Link></DropdownMenuItem>)}
            </Menu>
          ) : extra.map(l => <Button key={l.href} asChild variant="ghost" size="sm"><Link to={l.href} title={l.title}>{l.label}</Link></Button>)}
          {head.actionsEnd}
        </div>
      </div>
      <HeadExtras nav={nav} head={head} />
    </header>
  );
}

/** İkinci satırın solu: sağlık · sahip · ortam · cluster · namespace · durum.
 *  v0.10.2529 (operatör: "Owner iki defa gözüküyor") — her olgu bir kez, her değer etiketli. */
export function HeadMeta({ nav, head, env }: { nav: TrioNav; head: HeadInfo; env: string }) {
  const s = useS();
  return (
    <div className="trio-eh__r2">
      <HealthLabel h={head.health} />
      {!head.ownerInChip && <span><b>{s('h.owner')}</b>{head.owner || '—'}</span>}
      <span><b>{s('h.env')}</b>{env || s('h.allEnv')}</span>
      {!!head.clusters?.length && <span><b>{s('h.cluster')}</b><CappedList items={head.clusters} href={c => clusterHref(c, nav.keep.range)} /></span>}
      {!!head.namespaces?.length && <span><b>{s('f.ns')}</b><CappedList items={head.namespaces}
        href={head.clusters?.length === 1 ? ns => namespaceHref(head.clusters![0], ns, nav.keep.range) : undefined} /></span>}
      {head.status && <span><b>{s('h.status')}</b>{head.status}</span>}
    </div>
  );
}

/** Üçüncü satır: eni varlığa göre değişen her şey (katalog etiketleri, cluster kapsamı, kapsam çipleri). */
function HeadExtras({ nav, head }: { nav: TrioNav; head: HeadInfo }) {
  const { scope, t } = nav.state;
  if (!head.catalog && !head.scope && !head.fixedChip && !scope.length && t == null) return null;
  return (
    <div className={head.catalog ? 'trio-eh__r3 trio-eh__r3--cat' : 'trio-eh__r3'}>
      {head.catalog}
      {head.scope}
      <Chips nav={nav} fixed={head.fixedChip} />
    </div>
  );
}

/** v0.10.2529 — başlık meta satırında çok değerli alan: ilk iki değer + "+N"; tam liste ipucunda. */
export function CappedList({ items, href, hrefAt, max = 2 }: { items: string[]; href?: (v: string) => string; /** Sıraya göre adres; null → düz metin (aynı ad iki cluster'da olabilir). */ hrefAt?: (i: number) => string | null; max?: number }) {
  const shown = items.slice(0, max);
  const rest = items.length - shown.length;
  return (
    <span className="mono" title={items.length > 1 ? items.join(', ') : undefined}>
      {shown.map((v, i) => {
        const to = hrefAt ? hrefAt(i) : href?.(v);
        return <span key={hrefAt ? i : v}>{i > 0 && ', '}{to ? <Link to={to}>{v}</Link> : v}</span>;
      })}
      {rest > 0 && <span className="trio-faint">{` +${rest}`}</span>}
    </span>
  );
}

function Menu({ label, wide, onOpen, children }: { label: string; wide?: boolean; onOpen?: () => void; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <DropdownMenu open={open} onOpenChange={o => { setOpen(o); if (o) onOpen?.(); }}>
      <DropdownMenuTrigger asChild><Button type="button" variant="outline" size="sm">{label}</Button></DropdownMenuTrigger>
      <DropdownMenuContent align="end" className={wide ? 'trio-menu-wide' : undefined}>{children}</DropdownMenuContent>
    </DropdownMenu>
  );
}

export function StackList({ lines }: { lines: StackLine[] }) {
  const s = useS();
  return (
    <ol className="trio-vstack">
      {lines.map(l => (
        <li key={l.kind} className={l.here ? 'trio-vstack__cur' : undefined}>
          <KindIcon kind={l.kind} /><span className="trio-vstack__k">{l.label}{l.here ? s('stack.here') : ''}</span><span className="trio-vstack__v">{l.value}</span>
        </li>
      ))}
    </ol>
  );
}

function ProblemStrip({ nav, problems }: { nav: TrioNav; problems: Problem[] }) {
  const s = useS();
  const lang = useLang();
  if (!problems.length) return null;
  const p = [...problems].sort((a, b) => b.startedAt - a.startedAt)[0];
  return (
    <Link className="trio-pstrip" to={nav.href({ tab: 'problem', panel: '' })}>
      <b>{s('ps.title')}</b>
      <span className="trio-pstrip__s">{p.ruleName}{p.description ? ` — ${problemDescription(p, lang)}` : ''}</span>
      {problems.length > 1 && <span>{s('ps.more', { n: problems.length - 1 })}</span>}
      <time title={absTime(p.startedAt)}>{clock(p.startedAt / 1e6)}</time>
    </Link>
  );
}

// ── RED şeridi ──
/**
 * Grafiğe tık → an sabitlenir (mockup "imleç anı"). CorePanel'in onBucketClick
 * ipucu "örnek trace" der; burada an seçimi olduğundan imleç zamanı
 * (onCursorTime) + kap tıkı kullanılır; sürükleme (yakınlaştırma) tık sayılmaz.
 */
export function usePickMoment(nav: TrioNav) {
  const cur = useRef<number | null>(null);
  const down = useRef<number | null>(null);
  return {
    onCursorTime: (t: number | null) => { if (t != null) cur.current = t; },
    wrap: {
      onMouseDown: (e: React.MouseEvent) => { down.current = e.clientX; },
      onMouseUp: (e: React.MouseEvent) => {
        const moved = down.current == null ? 99 : Math.abs(e.clientX - down.current);
        down.current = null;
        if (moved < 4 && cur.current != null) nav.go(nav.href({ t: Math.round(cur.current) }));
      },
    },
  };
}

export function momentRegions(regions: ChartTimeRegion[], t: number | null, label: string): ChartTimeRegion[] {
  return t == null ? regions : [...regions, { fromSec: t, toSec: t + 1, color: 'var(--accent)', label }];
}

export function RedStrip({ nav, red, regions, syncKey, emptyText, xRange, onZoom, onZoomReset, onRegionClick, routes }: { nav: TrioNav; red: RedSeries; regions: ChartTimeRegion[]; syncKey: string; emptyText: string; xRange: { from: number; to: number }; onZoom?: (a: number, b: number) => void; onZoomReset?: () => void; onRegionClick?: (r: ChartTimeRegion) => void; routes?: RedRoutes }) {
  const s = useS();
  const lang = useLang();
  const t = nav.state.t;
  const regs = useMemo(() => momentRegions(regions, t, t == null ? '' : s('chip.moment', { t: clock(t * 1000) })), [regions, t, s]);
  const pick = usePickMoment(nav);
  const loading = red.state === 'pending';
  const empty = redEmptyText(red, emptyText, s);
  const isPod = red.source === 'pod-seen';
  const noP95 = isPod || (red.win.p95Ms == null && red.win.avgMs != null && red.p95.length === 0);
  const panels: { key: string; title: string; unit: string; items: { series: typeof red.rps; name: string; role?: 'error' | 'muted' }[] }[] = [
    { key: 'req', title: `${s('s.req')}  ${rateText(red.win.rps, lang)}`, unit: 'reqps', items: [{ series: red.rps, name: s('s.req') }] },
    { key: 'err', title: `${s('s.err')}  ${pctText(red.win.errPct, lang)}`, unit: 'percent', items: [{ series: red.errPct, name: s('s.err'), role: 'error' }] },
    { key: 'dur', title: `${s('s.dur')}  ${durText(red.win.p95Ms ?? red.win.avgMs, lang)}`, unit: 'ms',
      items: noP95 && isPod ? [{ series: red.p50, name: s('l.avg') }] : [{ series: red.p95, name: s('l.p95') }, { series: red.p50, name: s('l.p50'), role: 'muted' }] },
  ];
  // v0.10.2530 — pod VM'den çözülünce İstek / Süre yerine servis Overview'unun by-route kartları
  // (aynı bileşen); Hata kartı kalır. Yoksa şerit v0.10.2529 ile aynı.
  const shown = routes ? panels.filter(p => p.key === 'err') : panels;
  return (
    <>
      {red.src && <SourceBar nav={nav} red={red} extra={routes?.bar} />}
      <div className="trio-redrow">
        {routes?.cards({ regions: regs, syncKey, xRange, onZoom, onZoomReset, onRegionClick })}
        <Suspense fallback={<Spinner />}>
          {shown.map(p => (
            <div key={p.key} className="trio-redrow__cell" {...pick.wrap}>
              <CorePanelMulti title={dbTrendPanelTitle(p.title, (p.key === 'req' && red.fine?.req) || (p.key === 'err' && red.fine?.err) ? 1 : red.bucketSec, lang)} storageKey={`trio-red-${p.key}`} height={RED_CHART_HEIGHT} unit={p.unit} syncKey={syncKey} xRange={xRange}
                items={p.items} bridgeNullRuns={p.key === 'dur' ? red.bridge : undefined} loading={loading} emptyReason={empty} regions={regs} onCursorTime={pick.onCursorTime} hideLegend={p.key !== 'dur'}
                onZoom={onZoom} onZoomReset={onZoomReset} onRegionClick={onRegionClick} />
            </div>
          ))}
        </Suspense>
      </div>
      {red.unapplied && red.unapplied.length > 0 && <Note>{s('e.unapplied', { what: red.unapplied.join(', ') })}</Note>}
    </>
  );
}

/** Metrik sekmesi (servis / endpoint): imleç çubuğu + VM yüzdelik ve hata payı panelleri (şeritle aynı seriler). */
export function RedMetricPanels({ nav, red, regions, syncKey, xRange, emptyText, withRate, onRegionClick, onZoom, onZoomReset }: { nav: TrioNav; red: RedSeries; regions: ChartTimeRegion[]; syncKey: string; xRange: { from: number; to: number }; emptyText: string; /** İstek sayısı da üçüncü panel (Windows düzeni). */ withRate?: boolean; onZoom?: (a: number, b: number) => void; onZoomReset?: () => void; onRegionClick?: (r: ChartTimeRegion) => void }) {
  const s = useS();
  const t = nav.state.t;
  const regs = useMemo(() => momentRegions(regions, t, t == null ? '' : s('chip.moment', { t: clock(t * 1000) })), [regions, t, s]);
  const pick = usePickMoment(nav);
  const empty = redEmptyText(red, emptyText, s);
  return (
    <>
      <div className="trio-curbar">
        {t != null ? <><span>{s('mt.cursor', { t: absTime(t * 1e9) })}</span><Link to={nav.href({ tab: 'log', panel: '' })}>{s('mt.toLog')}</Link></> : <span>{s('mt.pick')}</span>}
      </div>
      <div className={withRate ? 'ov-grid ov-charts-3' : 'trio-grid2'}>
        <Suspense fallback={<Spinner />}>
          <div {...pick.wrap}>
            <CorePanelMulti quickLegend={withRate} plain={withRate} title={s('mt.pct')} bridgeNullRuns={red.bridge} storageKey="trio-mt-pct" height={220} unit="ms" syncKey={syncKey} xRange={xRange} regions={regs} onRegionClick={onRegionClick}
              loading={red.state === 'pending'} emptyReason={empty} onCursorTime={pick.onCursorTime} onZoom={onZoom} onZoomReset={onZoomReset}
              items={red.source === 'pod-seen' ? [{ series: red.p50, name: s('l.avg') }] : [{ series: red.p95, name: s('l.p95') }, { series: red.p50, name: s('l.p50'), role: 'muted' }]} />
          </div>
          {withRate && (
            <div {...pick.wrap}>
              <CorePanelMulti quickLegend={withRate} plain={withRate} title={s('s.req')} storageKey="trio-mt-req" height={220} unit="reqps" syncKey={syncKey} xRange={xRange} regions={regs} onRegionClick={onRegionClick}
                loading={red.state === 'pending'} emptyReason={empty} onCursorTime={pick.onCursorTime} onZoom={onZoom} onZoomReset={onZoomReset}
                items={[{ series: red.rps, name: s('s.req') }]} />
            </div>
          )}
          <div {...pick.wrap}>
            <CorePanelMulti quickLegend={withRate} plain={withRate} title={s('mt.err5')} storageKey="trio-mt-err" height={220} unit="percent" syncKey={syncKey} xRange={xRange} regions={regs} onRegionClick={onRegionClick}
              loading={red.state === 'pending'} emptyReason={empty} onCursorTime={pick.onCursorTime} onZoom={onZoom} onZoomReset={onZoomReset}
              items={[{ series: red.errPct, name: s('s.err'), role: 'error' }]} />
          </div>
        </Suspense>
      </div>
    </>
  );
}

/** v0.10.2530 — şeridin by-route kartları (pod Overview'u) + kaynak satırına eklenen denetim (tesisat rotaları). */
export interface RedRoutes { cards: (ctx: RouteCardsCtx) => ReactNode; bar?: ReactNode }

/** Klasik kaynak seçicisi (EndpointDetail "Kaynak", Overview ?src=): otomatik / span / metrik + seçimin nedeni. */
function SourceBar({ nav, red, extra }: { nav: TrioNav; red: RedSeries; extra?: ReactNode }) {
  const s = useS();
  const src = red.src!;
  if (src.why === 'rpc') return <Note>{s('src.rpc')}</Note>;
  return (
    <div className="trio-srcbar">
      <span className="trio-faint">{s('src.label')}</span>
      <SegmentedControl<'' | 'span' | 'metric'> aria-label={s('src.label')} size="sm" value={nav.state.src}
        options={[{ value: '', label: s('src.auto') }, { value: 'metric', label: s('src.metric') }, { value: 'span', label: s('src.span') }]}
        onChange={v => nav.go(nav.href({ src: v }), true)} />
      {/* v0.10.2529 — etkin kaynak rozeti + denenen pod etiketi ipucunda (açıklama cümlesi yok). */}
      <span className="badge b-gray" title={src.podSel ? s('src.podSel', { sel: src.podSel }) : undefined}>{s(red.source === 'vm' ? 'src.metric' : 'src.span')}</span>
      <span className="trio-faint" title={src.podSel ? s('src.podSel', { sel: src.podSel }) : undefined}>{s(`src.why.${src.why}` as TrioKey)}</span>
      {extra}
    </div>
  );
}

// ── yan panel ──
export interface PanelView { kind: string; title: ReactNode; body: ReactNode; pageHref?: string }

const STATE_KEY: Record<InfoState, TrioKey> = { real: 'info.real', span: 'info.span', new: 'info.new', empty: 'info.empty' };
function InfoBody({ kind }: { kind: Kind }) {
  const s = useS();
  const lang = useLang();
  const li = lang === 'tr' ? 0 : 1;
  const cols: ColumnDef<InfoRow>[] = [
    { id: 'item', label: s('info.item'), width: 180 },
    { id: 'src', label: s('info.src'), width: 360, truncate: 'wrap' },
    { id: 'state', label: s('info.state'), width: 110, keepWidth: true },
  ];
  return (
    <>
      {INFO[kind].map(g => (
        <div key={g.title[1]} className="trio-info-g">
          <h3>{g.title[li]}</h3>
          <DataTable<InfoRow> storageKey={`trio-info-${kind}`} columns={cols} rows={g.rows} getRowKey={r => r.item[1]}
            state={{ kind: 'empty', message: '—' }}
            renderCell={(r, c) => c.id === 'item' ? r.item[li] : c.id === 'src' ? r.src[li]
              : <span className={r.state === 'empty' ? 'trio-tagq' : r.state === 'new' ? 'trio-tagnew' : undefined}>{s(STATE_KEY[r.state])}</span>} />
        </div>
      ))}
    </>
  );
}

// ── çerçeve ──
export interface FrameProps {
  nav: TrioNav;
  range: TimeRange;
  xRange: { from: number; to: number };
  setRange: (r: TimeRange) => void;
  env: string;
  head: HeadInfo;
  red: RedSeries;
  redEmpty: string;
  regions: ChartTimeRegion[];
  tabBody: (tab: TrioTab) => ReactNode;
  panel: (key: string) => PanelView | null;
  problemCount: number;
  /** Sekme adının yanındaki sayaç (klasik servis sekme şeridi: Operations satır sayısı). */
  tabCounts?: Partial<Record<TrioTab, number>>;
  /** Bu varlıkta gösterilmeyen sekmeler (servis: sunucusu olmayan serviste "Sunucu"). */
  hiddenTabs?: readonly TrioTab[];
  /** true: RED şeridi çizilmez (servis çipsizken golden signals Genel gövdesinin kendisinde). */
  hideRedStrip?: boolean;
  /** Başlık / Problem şeridi ile sekmeler arası (klasik Service.tsx: "trace yok" notu). */
  aboveTabs?: ReactNode;
  /** Tek satırlık Problem şeridinin yerine (servis: Inbox sıralı çok satırlı şerit). */
  problemStrip?: ReactNode;
  /** Adlı yol (pod: Cluster › Node › … › Servis); gelinen izin yoksa liste kırıntısının yerini alır. */
  path?: ReactNode;
  /** Başlığın altındaki cümle (pod). */
  lead?: ReactNode;
  /** Sekme şeridinin altı, gövdenin üstü (klasik Service.tsx: BrushCompare). */
  belowTabs?: ReactNode;
  /** Şerit grafiklerinde sürükle-yakınlaştır → sayfa aralığı (klasik usePageZoomRange). */
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
  /** Banda tık (klasik Overview: anomali bandı → olay; rollout işareti kimliksiz, no-op). */
  onRegionClick?: (r: ChartTimeRegion) => void;
  /** v0.10.2530 — şeritte İstek / Süre yerine by-route kartları (pod VM'den çözülünce). */
  redRoutes?: RedRoutes;
}

/** Gövdesi kartsız (çıplak tablo) sekmeler: sayfa grisi üstünde kalmasın diye
 *  beyaz yüzeye oturur (operatör 2026-11-28: "arka planı yine gri kalmış"). */
// v0.10.2498 (ekran görüntüsüyle bakıldı): klasikten gömülen Altyapı / GitOps / HTTP / Mesajlaşma gövdeleri
// de bölüm başlıklarını, süzgeçlerini ve notlarını çıplak bırakıyordu — onlar da yüzeyde.
// HTTP / gRPC görünümü kendi kartlarını çizer (gelen istekler, downstream).
// i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
const SURFACE_TABS: ReadonlySet<TrioTab> = new Set<TrioTab>(['backtrace', 'problem', 'trace', 'log', 'degisiklik', 'operasyon', 'altyapi', 'gitops', 'mesaj', 'sunucu']);

// Topbar başlığı klasik sayfalarla aynı katalog anahtarından (page.*).
const PAGE_KEY: Record<Kind, string> = { service: 'page.service', endpoint: 'page.endpoint', pod: 'page.pod' };

export function TrioFrame(p: FrameProps) {
  const s = useS();
  const tn = useT();
  const [env] = useUrlEnv(); // ortam seçicisi bu sayfada uygulanır (envApplies)
  const { nav } = p;
  const { state } = nav;
  const groups = tabGroups(state.kind, p.hiddenTabs);
  const views = groups.find(g => g.includes(state.tab)) ?? groups[0];
  const viewOptions = (g: readonly TrioTab[]) => g.map((k, i) => ({ value: k, label: s((i === 0 ? `view.${k}` : `tab.${k}`) as TrioKey) }));
  const viewsLabel = (g: readonly TrioTab[]) => s('views.aria', { tab: s(`tab.${g[0]}` as TrioKey) });
  const tabMenu = useTabMenu();
  const openTab = (tab: TrioTab) => nav.go(nav.href({ tab, panel: '' }));
  const count = (k: TrioTab) => (p.tabCounts?.[k] ?? 0) > 0 && <span className="tab-count" title={`${s(`tab.${k}` as TrioKey)}: ${p.tabCounts![k]}`}>{p.tabCounts![k]}</span>;
  // Klasik başlıklar: "Servis · ad", "Pod · ad"; endpoint yalnız sayfa adı.
  const pageName = tn(PAGE_KEY[state.kind]);
  const topbarTitle = state.kind === 'endpoint' ? pageName : `${pageName} · ${p.head.name}`;
  const pv: PanelView | null = state.panel === 'info'
    ? { kind: s('panel.page', { kind: s(`kind.${state.kind}` as TrioKey) }), title: s('info.title'), body: <InfoBody kind={state.kind} /> }
    : state.panel ? p.panel(state.panel) : null;
  // Sekmeler sığmazsa çubuk kendi içinde kayar; seçili sekme görünür alana gelir.
  const tabsRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const box = tabsRef.current;
    const list = box?.querySelector<HTMLElement>('[role="tablist"]');
    if (!box || !list) return;
    const reveal = () => {
      const on = list.querySelector<HTMLElement>('[role="tab"][data-state="active"]');
      if (!on) return;
      const b = box.getBoundingClientRect(), r = on.getBoundingClientRect();
      if (r.left < b.left) box.scrollLeft -= b.left - r.left + 24;
      else if (r.right > b.right) box.scrollLeft += r.right - b.right + 24;
    };
    reveal();
    // Sayaçlar ve yazı tipi sonradan gelir, sekmeler kayar; genişlik değişince yeniden bakılır.
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(reveal);
    ro.observe(list);
    return () => ro.disconnect();
  }, [state.tab]);
  return (
    <>
      <Topbar title={topbarTitle} range={p.range} onRangeChange={p.setRange} envApplies
        sampling={state.kind === 'service' ? 'services' : undefined} />
      <PageShell>
        <div className="trio">
          {(!p.path || state.trail.length > 0) && <Crumbs nav={nav} name={p.head.name} />}
          {p.path}
          <Header nav={nav} head={p.head} env={env} />
          {p.lead}
          {p.problemStrip ?? <ProblemStrip nav={nav} problems={p.head.health.state === 'open' ? p.head.health.problems : []} />}
          {p.aboveTabs}
          <div className="trio-tabs" ref={tabsRef}>
            <Tabs value={views[0]} onValueChange={tab => openTab(tab as TrioTab)}>
              <TabsList variant="line" aria-label={s('tabs.aria', { kind: s(`kind.${state.kind}` as TrioKey) })}>
                {groups.map(g => {
                  // Radix seçili sekmeye tıkta olay üretmez: grubun ilk görünümüne dönüş buradan.
                  const onClick = () => { if (g === views && state.tab !== g[0]) openTab(g[0]); };
                  return g.length > 1 ? (
                    <TabWithViews key={g[0]} value={g[0]} onClick={onClick} menu={tabMenu} views={viewOptions(g)} current={state.tab}
                      menuLabel={viewsLabel(g)} onPick={k => { if (k !== state.tab) openTab(k); }}>
                      {s(`tab.${g[0]}` as TrioKey)}
                      {count(g[0])}
                    </TabWithViews>
                  ) : (
                    <TabsTrigger key={g[0]} value={g[0]} onClick={onClick}
                      {...(g[0] === 'operasyon' ? { 'data-tour': 'trio-tab-operations' } : {})}>
                      {s(`tab.${g[0]}` as TrioKey)}
                      {g[0] === 'problem' && p.problemCount > 0 && <span className="trio-cnt">{p.problemCount}</span>}
                      {count(g[0])}
                    </TabsTrigger>
                  );
                })}
              </TabsList>
            </Tabs>
          </div>
          {views.length > 1 && (
            // Operatör 2027-01-01: alt görünümler sağ uçta fark edilmiyordu; şeridin hemen altında, solda.
            // manual: ok tuşu yalnız odağı taşır; her alt görünüm kendi okumalarını başlatır.
            <div className="trio-views">
              <SegmentedControl<TrioTab> aria-label={viewsLabel(views)} activation="manual" value={state.tab}
                options={viewOptions(views)}
                onChange={k => { if (k !== state.tab) openTab(k); }} />
            </div>
          )}
          {p.belowTabs}
          {/* Klasik düzen (operatör 2026-11-28): başlık → sekmeler → gövde; RED şeridi yalnız Genel'in başında. */}
          <div className={SURFACE_TABS.has(state.tab) ? 'trio-tb trio-tb--surface' : 'trio-tb'} role="tabpanel">
            {state.tab === 'genel' && !p.hideRedStrip && (
              <section className="trio-card">
                <RedStrip nav={nav} red={p.red} regions={p.regions} syncKey={`trio:${state.kind}:${state.id}`} emptyText={p.redEmpty} xRange={p.xRange} onZoom={p.onZoom} onZoomReset={p.onZoomReset} onRegionClick={p.onRegionClick} routes={p.redRoutes} />
              </section>
            )}
            {p.tabBody(state.tab)}
          </div>
        </div>
        <DetailSheet open={!!pv} onOpenChange={o => { if (!o) nav.go(nav.href({ panel: '' }), true); }} modal={false}
          title={pv ? <span className="trio-tp-t"><span className="trio-tp-k">{pv.kind}</span>{pv.title}</span> : ''}
          pageHref={pv?.pageHref} width={560} resizeKey="trio-panel-w">
          {pv?.body}
        </DetailSheet>
      </PageShell>
    </>
  );
}
