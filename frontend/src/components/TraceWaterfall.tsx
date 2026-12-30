import { MiddleEllipsis } from '@/components/coremetry/DataTable';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { Server } from 'lucide-react';
import { useVirtualizer, observeElementRect, observeElementOffset, elementScroll, observeWindowRect, observeWindowOffset, windowScroll, type VirtualizerOptions } from '@tanstack/react-virtual';
import { findScrollParent, offsetWithinScrollParent } from '@/lib/scrollParent';
import { Chip } from './ui/Chip';
import { DisclosureButton } from './ui/DisclosureButton';
import type { LogRow, SpanRow, TraceAnalysis, TraceNode, TraceServiceSummary } from '@/lib/types';
import { collectSubtreeIds, groupParentOf, clusterBadge, isServiceEntry, ancestorChain, expandForReveal, findRevealRow } from './traceWaterfall.tree';
import { resolveResource } from '@/lib/otel/semconv';
import { fmtNs, displaySpanName, sevClass, sevName, fmtMs, fmtFixed, fmtPct } from '@/lib/utils';
import { inkOn } from '@/lib/chartFmt';
import { wfBarAreaPx, wfLabelPlacement, wfOutsideRightLeft } from './traceWaterfall.label';
import { nameColWidth, NAME_MIN, NAME_MAX, INDENT_PX } from '@/lib/traceNameCol';
import type { CriticalSegments } from '@/lib/criticalSegments';
import { clampTraceZoom, clipBar, type TraceZoom } from '@/lib/traceZoom';
import { t, tf, useT, useLang, uiT } from '@/lib/i18n';
import { count } from '@/lib/format/number';

// v0.10.278 — sanal satır eşiği ve harita eşiği (ölçüm: 1000-1500 satır arası
// content-visibility ile açık basılıyordu, audit §1.3).
const VIRTUAL_MIN_ROWS = 400;
const ROW_EST_PX = 24;

// HH:MM:SS.mmm wall-clock formatter for the waterfall ruler +
// per-span tooltips. Locked to the browser's local timezone so
// the value matches whatever clock the operator's logs already
// show; UTC would require a mental shift mid-incident.
function fmtClock(ns: number): string {
  const d = new Date(ns / 1e6);
  const pad2 = (n: number) => n.toString().padStart(2, '0');
  const pad3 = (n: number) => n.toString().padStart(3, '0');
  return `${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}.${pad3(d.getMilliseconds())}`;
}

const TICKS = [0, 0.25, 0.5, 0.75, 1];

interface Row {
  span: SpanRow;
  depth: number;
  hasChildren: boolean;
  // For each ancestor depth (1..depth), whether the ancestor at that
  // depth still has later siblings in the visible tree. Drives the
  // continuation tree lines: at depths where the ancestor has more
  // siblings, the vertical guide line extends through this row.
  // Standard Tempo / Jaeger waterfall convention.
  ancestorContinues: boolean[];
  isLastSibling: boolean;
  // Group annotations — populated when `groupSimilar` is on AND
  // multiple sibling spans collapsed into this synthetic row.
  // Drives the "×N" badge + the aggregated tooltip stats.
  groupCount?: number;
  groupTotalDur?: number;  // ns, sum across members
  groupAvgDur?: number;    // ns
  groupMaxDur?: number;    // ns
  hasError?: boolean;      // any member errored — error stripe still wins
  // v0.8.537 — the representative's REAL span id on a synthetic group
  // row. The synthetic id encodes the group key, not the rep, so
  // Alt+click has no other way back to a node the children map knows.
  repSpanId?: string;
  // v0.9.1277 — the group's REAL member ids. Every id-keyed decoration
  // (filter match, critical path, focus, AI evidence, selection) is a
  // question about real spans, and a synthetic id answers `false` to all
  // of them. Before this, turning grouping on while a filter was active
  // dimmed the very rows the filter had just found.
  memberIds?: string[];
}

// Span kind is exposed via tooltips on the row name only — we
// used to render an emoji glyph (🖥 / 📡 / 📤 / 📥 / ⚙) per
// row, but the visual noise added more than it surfaced (the
// kind is rarely the operator's first question and the
// service-name + category-chip already separate request-side
// from infra-side spans).

// Span category chip — Uptrace/SigNoz convention. The eye scans the
// category column and immediately sees "this is a DB call vs an
// outbound HTTP vs a Kafka publish", which is faster than parsing
// the operation name.
//
// Detection runs against the OTel semantic conventions: presence of
// `db.system` is the tell for a DB span, `messaging.system` for a
// queue/topic span, etc. Order matters — e.g. an HTTP span calling a
// gRPC server has both `rpc.system` and (rarely) `http.method`; we
// pick RPC first because that's what's actually being executed.
// v0.10.922 (sade palet adım 1) — kategori RENKSİZ. v0.5.249'un
// kategori paleti (DB amber = --warn, MQ teal, RPC mor, HTTP mavi) söküldü:
// kategori bir sapma değil, sınıf — ayrımı etiketin KELİMESİ taşıyor.
// DB'nin --warn ile boyanması ayrıca "uyarı" gibi okunuyordu. Tüm
// etiketler nötr: metin --text2, --border ince çizgi (render yerinde).
type SpanCategory = { tag: 'DB' | 'MQ' | 'RPC' | 'HTTP' };
function categoryOf(s: SpanRow): SpanCategory | null {
  const a = s.attributes ?? {};
  if (a['db.system'])        return { tag: 'DB' };
  if (a['messaging.system']) return { tag: 'MQ' };
  if (a['rpc.system'])       return { tag: 'RPC' };
  if (a['http.method'] || a['http.request.method']) {
    return { tag: 'HTTP' };
  }
  return null;
}

// Stable per-service bar/stripe colour from the globals.css chart-token
// palette (token-only, light+dark safe). Hash the service name so every span
// from the same service shares a colour — the scan-handoffs convention. Five
// well-separated hues (blue/purple/teal/orange/green); collisions across a
// large service set are acceptable (the design's SVC_COLOR reuses hues too).
// v0.9.398 (grafik-audit Faz D, renk tekleştirme) — 5-token'lık ayrı
// hash SÖKÜLDÜ: aynı trace sayfasında MiniWaterfall (seriesColor 10'lu
// palet) ile tam waterfall AYNI servise iki farklı renk veriyordu.
// Ad korunur (çağıranlar dokunulmadı), gövde kanonik svcColor'a delege.
// (MiniWaterfall v0.10.216'da silindi — satır ön-izleme çerçevesi kalktı;
// delege yerinde kalıyor, kanonik renk hâlâ svcColor.)
// Trace içinde çakışma yok: renk useTraceSvcColors haritasından (S18);
// `svcColors` verilmezse bileşen kendi span'lerinden kurar.
import { svcColorIn, useTraceSvcColors } from './traces/shared';

// TraceServiceBreakdown — per-service SELF-time share of the trace
// (span duration minus the sum of its direct children, clamped to 0),
// rendered as a horizontal stacked strip + a top-5 legend. The Jaeger
// trace-summary pattern: "stripe-api ate 83% of these 4.8s" at a
// glance. Colours come from the same service map the waterfall
// stripes use so the strip and the rows read as one palette.
export function TraceServiceBreakdown({ spans, services, active, onPick, svcColors }: {
  spans: SpanRow[]; services?: TraceServiceSummary[];
  /** Servis → renk (useTraceSvcColors); sayfanın haritası, hap ve şelale ile aynı. */
  svcColors?: ReadonlyMap<string, string>;
  /** v0.10.1556 — seçili (odaktaki) servis; onPick verilirse lejant çip olur. */
  active?: string | null;
  /** v0.10.1556 — servise tık: o servisin span'lerine git (aynı servise ikinci tık kapatır). */
  onPick?: (service: string | null) => void;
}) {
  const [showAll, setShowAll] = useState(false);
  const lang = useLang();
  const ownColors = useTraceSvcColors(spans, services);
  const colors = svcColors ?? ownColors;
  const breakdown = useMemo(() => {
    // v0.10.276 — sunucu özeti varsa (aralık birleşimli öz süre) onu kullan;
    // naif çocuk-toplamı yalnız analysis'siz çağıranlar (Public/Compare) için.
    if (services && services.length > 0) {
      return services.map(sv => ({ svc: sv.service, ns: sv.selfNs, pct: sv.selfPct }));
    }
    // O(n): one pass to sum direct-child durations per parent,
    // one pass to fold self-time per service.
    const childSum = new Map<string, number>();
    for (const s of spans) {
      if (!s.parentSpanId) continue;
      childSum.set(s.parentSpanId,
        (childSum.get(s.parentSpanId) ?? 0) + (s.endTime - s.startTime));
    }
    const bySvc = new Map<string, number>();
    for (const s of spans) {
      const self = Math.max(0, (s.endTime - s.startTime) - (childSum.get(s.spanId) ?? 0));
      bySvc.set(s.serviceName, (bySvc.get(s.serviceName) ?? 0) + self);
    }
    const total = [...bySvc.values()].reduce((a, b) => a + b, 0) || 1;
    return [...bySvc.entries()]
      .sort((a, b) => b[1] - a[1])
      .map(([svc, ns]) => ({ svc, ns, pct: (ns / total) * 100 }));
  }, [spans, services]);

  if (breakdown.length === 0) return null;
  return (
    <div style={{ marginBottom: 10 }}>
      <div className="wf-svcbreak" role="img" aria-label={t('wf.selfShare', lang)}>
        {breakdown.map(b => (
          <i key={b.svc}
             style={{ width: `${b.pct}%`, background: svcColorIn(colors, b.svc) }}
             title={uiT('ui.m.selfTime', { a: b.svc, b: fmtNs(b.ns), c: fmtPct(b.pct, b.pct < 1 ? 1 : 0) })} />
        ))}
      </div>
      {/* v0.10.2467 (operatör: "ince servis şeridi yeter") — şerit 4px; tek
          servisli trace'te "svc · 100%" satırı bilgi taşımaz → yalnız şerit. */}
      {breakdown.length < 2 ? null : onPick ? (
        <div className="wf-svcbreak-legend wf-svcbreak-legend--pick" role="group" aria-label={t('wf.goService', lang)}>
          {(showAll ? breakdown : breakdown.slice(0, 5)).map(b => (
            <Chip key={b.svc} size="xs" pill active={active === b.svc}
              title={active === b.svc ? tf('wf.unfocusSvc', lang, { s: b.svc }) : tf('wf.focusSvc', lang, { s: b.svc })}
              onClick={() => onPick(active === b.svc ? null : b.svc)}>
              <span className="sw" style={{ background: svcColorIn(colors, b.svc) }} />
              {b.svc} <span className="ms">{fmtNs(b.ns)} · {fmtPct(b.pct, b.pct < 1 ? 1 : 0)}</span>
            </Chip>
          ))}
          {breakdown.length > 5 && (
            <Chip size="xs" pill onClick={() => setShowAll(v => !v)}>
              {showAll ? t('wf.less', lang) : tf('wf.moreSvc', lang, { n: breakdown.length - 5 })}
            </Chip>
          )}
          {active && (
            <Chip size="xs" pill onClick={() => onPick(null)} title={t('wf.clearFocusTip', lang)}>{t('wf.clearFocus', lang)}</Chip>
          )}
        </div>
      ) : (
      <div className="wf-svcbreak-legend">
        {breakdown.slice(0, 5).map(b => (
          <span className="it" key={b.svc}>
            <span className="sw" style={{ background: svcColorIn(colors, b.svc) }} />
            {b.svc} <span className="ms">{fmtNs(b.ns)} · {fmtPct(b.pct, b.pct < 1 ? 1 : 0)}</span>
          </span>
        ))}
        {breakdown.length > 5 && (
          <span className="it" style={{ color: 'var(--text3)' }}>
            +{breakdown.length - 5} {uiT('ui.m.more')}
          </span>
        )}
      </div>
      )}
    </div>
  );
}

/** v0.10.2554 (operatör: dev trace'te gruplu görünüm klasik satır içi ×N
 *  gibi olsun) — satırlar SUNUCU gruplarıdır (çağıran her grup için sentetik
 *  bir SpanRow verir). `info`: satır kimliği → grup özeti (×N rozeti ve ipucu);
 *  `lazy`: çocukları henüz yüklenmemiş satırlar (▸ çizilir, açılınca
 *  `onExpand`); `loading`: yüklenmekte olanlar. Verilmezse bileşen aynen. */
export interface WfServerGroups {
  info: ReadonlyMap<string, { count: number; totalNs: number; avgNs: number; maxNs: number; errors: number }>;
  lazy: ReadonlySet<string>;
  loading?: ReadonlySet<string>;
  onExpand: (id: string) => void;
}

// Sunucu grubu kipinde katlama durumu satır listesi büyüdükçe SIFIRLANMAZ
// (tembel yükleme her düzeyde `spans`i değiştirir); sabit boş başlangıç.
const NO_COLLAPSE: Set<string> = new Set();

export function TraceWaterfall({
  spans, selectedId, onSelect, defaultCollapsed, groupSimilar = false,
  onGroupSimilarChange, serverGroups,
  criticalPathIds, matchIds, focusIds, evidenceIds, logSignals, onLogsClick, linkedSpanIds, analysis, revealSpanId,
  renderDetail, logRows, criticalSegments, onlyIds, zoom, onZoom, hereIds, svcColors,
}: {
  spans: SpanRow[];
  /** Servis → renk (useTraceSvcColors); şeritle ya da karşı trace'le aynı olsun diye çağıran verir. */
  svcColors?: ReadonlyMap<string, string>;
  selectedId: string | null;
  onSelect: (id: string) => void;
  // v0.10.1889 (Log Search 3.6, audit §4 "Birleşik görünüm") — span id →
  // o span'e bağlı log satırları (zaman sırasıyla; çağıran gruplar —
  // lib/traceLogRows). Verilirse her satır kendi loglarını satırın içinde,
  // çubuğun altında "+ofset · seviye · mesaj" olarak çizer (sanal kipte
  // ölçülen eleman satırın kendisi → yükseklik doğru). Vermeyen çağıranlar
  // (Trace, kiosk, karşılaştırma) aynen.
  logRows?: ReadonlyMap<string, LogRow[]>;
  // v0.10.682 (kiosk; operatör: "detay aynı span'ın altında açılsın") —
  // verilirse SEÇİLİ satırın içinde, satır içeriğinin altında çizilir
  // (Tempo düzeni). Ölçülen eleman satırın kendisi olduğu için sanal kipte
  // yükseklik doğru; detaya tık satır seçimini tetiklemez. Vermeyen
  // çağıranlar (Trace.tsx, TraceCompare) aynen.
  renderDetail?: (spanId: string) => ReactNode;
  // When true, every span that has children starts collapsed —
  // the user sees only the root row(s) and clicks ▶ to drill in.
  // Used by the service-structure view so the operator scans
  // top-level shape first instead of being faced with a 200-span
  // waterfall on mount.
  defaultCollapsed?: boolean;
  // When true, sibling spans sharing the same (service, displayName)
  // collapse to a single "×N" row whose children come from the
  // longest member (representative subtree). Cuts noise on tight-
  // loop patterns like N+1 DB queries — used by the service-
  // structure waterfall, off by default in the regular trace view.
  groupSimilar?: boolean;
  // v0.9.1277 — when provided, the sticky header grows a "×N grupla"
  // toggle and the caller owns the state (URL-bound on /trace). Absent =
  // no toggle rendered, which is how the service-structure view keeps its
  // header clean while forcing grouping on.
  onGroupSimilarChange?: (v: boolean) => void;
  serverGroups?: WfServerGroups;
  // Optional set of span IDs on the trace's critical path. Rows
  // matching these get the .wf-critical class — left-edge red
  // accent stripe — so the operator sees at a glance which
  // spans actually drive the wall-clock latency. Computed once
  // per trace via lib/criticalPath.ts; we just take the result.
  criticalPathIds?: Set<string>;
  // v0.9.408 — Explain'in kanıt span'leri (hata + en yavaş; backend
  // deterministik döner): satır .wf-evidence kutusu alır — "kök neden
  // soruşturulacak kısım" waterfall'da GÖRÜNÜR.
  evidenceIds?: Set<string>;
  // v0.10.274 (Dilim 1a) — OTel span link'i olan span'ler; satırda ⛓ rozeti.
  linkedSpanIds?: ReadonlySet<string>;
  // v0.10.2530 — trace pod sayfasından açıldıysa (/trace?pod=) o pod'da koşan
  // span'ler: satır .wf-here (kaldırılan çekmecenin "bu pod" zemini). Yok = aynen.
  hereIds?: ReadonlySet<string>;
  // v0.10.276 (Dilim 1c) — sunucu analizi (chstore.BuildTraceAnalysis):
  // bar içinde öz-süre payı, katlanmış satırda alt ağaç özeti. Yoksa eski görünüm.
  analysis?: TraceAnalysis;
  // v0.10.278 (Dilim 1d) — ?span= derin bağlantısı: satır sanal modda mount
  // olmayabilir; şelale kendisi kaydırır (bir kez).
  revealSpanId?: string | null;
  // v0.5.383 — in-trace span filter. Matching span IDs get the
  // .wf-match class (highlight); non-matches get .wf-dim (low
  // opacity). Undefined = no filter active, every row renders
  // normally. Tree structure is unchanged so the operator can
  // still read the call hierarchy around each match.
  matchIds?: Set<string>;
  // v0.8.407 — trace↔log correlation chips. spanId → correlated-row
  // count (span events always; ES logs after the Logs tab's lazy
  // fetch has run once — react-query cache, zero extra queries).
  // Clicking the chip jumps to the Logs tab via onLogsClick.
  logSignals?: Map<string, { n: number; err: boolean }>;
  onLogsClick?: (spanId: string) => void;
  // Critical-path FOCUS mode — rows outside this set get .wf-dim,
  // on top of (not instead of) the .wf-critical left stripe.
  // Undefined = focus off. Independent from criticalPathIds so
  // the stripe toggle and the focus toggle compose freely.
  focusIds?: Set<string>;
  // Dalga 3 (2026-11-21, Grafana 12.4 kritik yol gölgesi) — span id → çubuğun
  // kritik KESİTLERİ (ns; lib/criticalSegments, worker'da). Yalnız o kısım
  // gölgelenir (.wf-bar-crit); verilmezse gölge yok.
  criticalSegments?: CriticalSegments;
  // Dalga 3 — "Yalnız kritik yol": verilirse YALNIZ bu kümedeki span'ler
  // satır olur (küme ata-kapalı: kritik span'in atası da kritik → ağaç
  // bozulmaz). undefined = süzgeç kapalı.
  onlyIds?: Set<string>;
  // Dalga 3 (Grafana 13 minimap) — zaman yakınlaştırması (trace başlangıcına
  // göre ns ofset; lib/traceZoom). onZoom verilirse harita her trace'te çizilir
  // ve yatay sürükleme dilim seçer; çağıran durumu sahiplenir (/trace: ?wz=).
  zoom?: TraceZoom;
  onZoom?: (z: TraceZoom) => void;
}) {
  const tt = useT();
  const lang = useLang();
  const serverMode = serverGroups !== undefined;
  // Memoise the parents-of-something set keyed by the spans array
  // identity. When defaultCollapsed is on, that set becomes the
  // initial collapsed Set; otherwise we start with an empty Set.
  // Keys depend on spans only — re-renders that just change
  // selectedId / nameWidth don't reset the user's expansions.
  // v0.8.199 (scale-audit) — auto-collapse a LARGE trace even when the caller
  // didn't pass defaultCollapsed. A batch/fan-out trace of thousands–tens of
  // thousands of spans (GetTrace returns up to 50k) painted FULLY EXPANDED locks
  // the main thread on first paint. content-visibility (row style below) lets the
  // browser skip off-screen rows, but at the worst case the DOM-node count alone
  // is too much, so collapse the parent subtrees and let the operator expand in.
  const initialCollapsed = useMemo(() => {
    const LARGE_TRACE = 1500;
    if (serverMode) return NO_COLLAPSE;
    if (!defaultCollapsed && spans.length <= LARGE_TRACE) return new Set<string>();
    const parents = new Set<string>();
    for (const s of spans) if (s.parentSpanId) parents.add(s.parentSpanId);
    return parents;
  }, [spans, defaultCollapsed, serverMode]);

  const [collapsed, setCollapsed] = useState<Set<string>>(initialCollapsed);
  // Re-sync when spans flip (a fresh trace replaces the previous
  // one) so the new structure also opens collapsed.
  useEffect(() => { setCollapsed(initialCollapsed); }, [initialCollapsed]);
  // Dalga 3 — "Yalnız kritik yol" açılınca yol üstündeki katlı satırlar açılır
  // (büyük trace otomatik katlı gelir; süzgeç tek satıra inmesin).
  useEffect(() => {
    if (!onlyIds) return;
    setCollapsed(prev => {
      let hit = false;
      for (const id of onlyIds) if (prev.has(id)) { hit = true; break; }
      if (!hit) return prev;
      const next = new Set(prev);
      for (const id of onlyIds) next.delete(id);
      return next;
    });
  }, [onlyIds]);
  const [nameWidth, setNameWidth] = useState<number | null>(null);
  const [containerWidth, setContainerWidth] = useState(0);
  const containerRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<{ startX: number; startW: number } | null>(null);

  useEffect(() => {
    if (!containerRef.current) return;
    setContainerWidth(containerRef.current.clientWidth);
    const ro = new ResizeObserver(entries => setContainerWidth(entries[0].contentRect.width));
    ro.observe(containerRef.current);
    return () => ro.disconnect();
  }, []);

  // v0.8.537 — the parent→children tree depends on `spans` ALONE, so it
  // lives in its own memo: `rows` below also keys on collapsed/groupSimilar
  // and was rebuilding this on every toggle click. Splitting it also gives
  // Alt+click subtree collection something to walk (it used to be trapped
  // inside the rows closure).
  const tree = useMemo(() => {
    const map = new Map(spans.map(s => [s.spanId, s]));
    const children = new Map<string, SpanRow[]>(spans.map(s => [s.spanId, []]));
    const roots: SpanRow[] = [];
    for (const s of spans) {
      if (s.parentSpanId && map.has(s.parentSpanId)) children.get(s.parentSpanId)!.push(s);
      else roots.push(s);
    }
    children.forEach(c => c.sort((a, b) => a.startTime - b.startTime));
    roots.sort((a, b) => a.startTime - b.startTime);
    // The time bounds key on `spans` alone too, so they belong here
    // rather than in `rows` — otherwise every collapse click re-scans
    // every span to recompute a window that cannot have moved.
    const minT = Math.min(...spans.map(s => s.startTime));
    const maxT = Math.max(...spans.map(s => s.endTime));
    // v0.8.549 — cluster per span, resolved ONCE. The chip needs a row's
    // cluster and its parent's, so resolving at render time would run
    // resolveResource twice per row; it keys on `spans` like the rest of
    // this memo, so a collapse click never recomputes it.
    const clusterById = new Map<string, string | undefined>(
      spans.map(s => [s.spanId, resolveResource(s.resourceAttributes).cluster]),
    );
    return { map, children, roots, clusterById, minT, totalNs: maxT - minT || 1 };
  }, [spans]);

  const { minT, totalNs } = tree;
  // Dalga 3 — görünür zaman penceresi (yakınlaştırma yoksa tam trace).
  const zoomC = useMemo(() => clampTraceZoom(zoom ?? null, totalNs), [zoom, totalNs]);
  const viewMin = zoomC ? minT + zoomC[0] : minT;
  const viewTotal = zoomC ? zoomC[1] - zoomC[0] : totalNs;
  // v0.10.276 — sunucu analizi düğümleri (spanId → TraceNode); yoksa boş.
  const nodeById = useMemo(() => {
    const m = new Map<string, TraceNode>();
    for (const n of analysis?.nodes ?? []) m.set(n.spanId, n);
    return m;
  }, [analysis]);

  const { rows, maxDepth } = useMemo(() => {
    const { map, children, roots } = tree;

    const out: Row[] = [];

    // Group sibling kids by (service, displayName) when groupSimilar
    // is on. Each output entry represents either a single span or a
    // group of N>1 siblings sharing the same identity. Order is
    // chronological by the earliest member's start time so the
    // wall-clock shape of the trace is preserved.
    type ChildEntry = { kind: 'single'; span: SpanRow }
                    | { kind: 'group'; members: SpanRow[]; rep: SpanRow;
                        minStart: number; maxEnd: number;
                        totalDur: number; maxDur: number;
                        anyError: boolean; key: string };
    const groupKey = (sp: SpanRow) => sp.serviceName + '\x01' + displaySpanName(sp);
    const groupChildren = (kids: SpanRow[]): ChildEntry[] => {
      if (!groupSimilar) {
        return kids.map(s => ({ kind: 'single', span: s }));
      }
      const buckets = new Map<string, SpanRow[]>();
      const order: string[] = [];
      for (const k of kids) {
        const key = groupKey(k);
        if (!buckets.has(key)) { buckets.set(key, []); order.push(key); }
        buckets.get(key)!.push(k);
      }
      // Order buckets by earliest member start time.
      order.sort((a, b) => {
        const aMin = buckets.get(a)!.reduce((m, x) => x.startTime < m ? x.startTime : m, Infinity);
        const bMin = buckets.get(b)!.reduce((m, x) => x.startTime < m ? x.startTime : m, Infinity);
        return aMin - bMin;
      });
      return order.map(key => {
        const members = buckets.get(key)!;
        if (members.length === 1) {
          return { kind: 'single', span: members[0] };
        }
        let minStart = Infinity, maxEnd = -Infinity, totalDur = 0, maxDur = 0;
        let rep = members[0]; let repDur = 0;
        let anyError = false;
        for (const m of members) {
          const dur = m.endTime - m.startTime;
          totalDur += dur;
          if (dur > maxDur)  maxDur = dur;
          if (dur > repDur)  { rep = m; repDur = dur; }
          if (m.startTime < minStart) minStart = m.startTime;
          if (m.endTime   > maxEnd)   maxEnd = m.endTime;
          if (m.statusCode === 'error') anyError = true;
        }
        return { kind: 'group', members, rep, minStart, maxEnd,
                 totalDur, maxDur, anyError, key };
      });
    };

    const keep = (sp: SpanRow) => onlyIds === undefined || onlyIds.has(sp.spanId);
    const kidsOf = (id: string) => {
      const k = children.get(id) ?? [];
      return onlyIds === undefined ? k : k.filter(keep);
    };
    const dfs = (id: string, depth: number, isLast: boolean, ancestorContinues: boolean[]) => {
      const s = map.get(id); if (!s) return;
      const kids = kidsOf(id);
      const sg = serverGroups?.info.get(id);
      out.push({
        span: s, depth, hasChildren: kids.length > 0 || !!serverGroups?.lazy.has(id), ancestorContinues, isLastSibling: isLast,
        ...(sg ? { groupCount: sg.count, groupTotalDur: sg.totalNs, groupAvgDur: sg.avgNs, groupMaxDur: sg.maxNs, hasError: sg.errors > 0 } : null),
      });
      if (collapsed.has(id)) return;
      const entries = groupChildren(kids);
      entries.forEach((entry, i) => {
        const last = i === entries.length - 1;
        if (entry.kind === 'single') {
          dfs(entry.span.spanId, depth + 1, last, [...ancestorContinues, !isLast]);
          return;
        }
        // Synthetic group row — represents N siblings with the same
        // (service, displayName). Children come from the longest
        // member's subtree (representative) so the operator still
        // sees a typical call shape under the group.
        const synthId = `group:${id}:${i}:${entry.key}`;
        const repKids = kidsOf(entry.rep.spanId);
        const synthSpan: SpanRow = {
          ...entry.rep,
          spanId: synthId,
          startTime: entry.minStart,
          endTime:   entry.maxEnd,
          // If any member errored, mark the group; otherwise inherit.
          statusCode: entry.anyError ? 'error' : entry.rep.statusCode,
        };
        out.push({
          span: synthSpan,
          depth: depth + 1,
          hasChildren: repKids.length > 0,
          ancestorContinues: [...ancestorContinues, !isLast],
          isLastSibling: last,
          groupCount: entry.members.length,
          groupTotalDur: entry.totalDur,
          groupAvgDur: entry.totalDur / entry.members.length,
          groupMaxDur: entry.maxDur,
          hasError: entry.anyError,
          repSpanId: entry.rep.spanId,
          memberIds: entry.members.map(m => m.spanId),
        });
        if (collapsed.has(synthId)) return;
        // Recurse into the rep's children directly (one level
        // deeper than the synthetic row).
        repKids.forEach((c, j) => {
          const lastChild = j === repKids.length - 1;
          dfs(c.spanId, depth + 2, lastChild,
              [...ancestorContinues, !isLast, !last]);
        });
      });
    };
    const shownRoots = roots.filter(keep);
    shownRoots.forEach((r, i) => dfs(r.spanId, 0, i === shownRoots.length - 1, []));

    const maxDepth = out.reduce((m, r) => Math.max(m, r.depth), 0);
    return { rows: out, maxDepth };
  }, [tree, collapsed, groupSimilar, onlyIds, serverGroups]);

  // v0.9.983 (denetim B1) — hesap `lib/traceNameCol.ts`e SAF fonksiyon
  // olarak çıkarıldı ve tablo-güdümlü test aldı. Eski hâlde `depthMin`
  // konteynerden BAĞIMSIZDI: 366px'lik telefonda derin bir trace'te isim
  // kolonu 320px alıp bar alanına 46px bırakıyordu, yani span süreleri
  // ayırt edilemiyordu. Masaüstü davranışı DEĞİŞMEDİ — yeni sınır ancak
  // konteyner 640px'in altındayken bağlayıcı (testte ispatlı).
  const defaultNameWidth = useMemo(
    () => nameColWidth(containerWidth, maxDepth),
    [containerWidth, maxDepth]);

  const colWidth = nameWidth ?? defaultNameWidth;

  // v0.9.983 (denetim B2) — Pointer Events. Tutamak `onMouseDown`-only
  // idi: dokunmatik bir cihazda isim kolonu ELLE düzeltilemiyordu, yani
  // B1'in dar ekran kurtarma yolu da kapalıydı. Pointer olayları fare +
  // dokunma + kalemi tek API'de topluyor.
  const onResizeStart = (e: React.PointerEvent) => {
    e.preventDefault();
    dragRef.current = { startX: e.clientX, startW: colWidth };
    document.body.style.cursor = 'col-resize';
    document.body.style.userSelect = 'none';
  };

  useEffect(() => {
    const onMove = (e: PointerEvent) => {
      if (!dragRef.current) return;
      const w = dragRef.current.startW + (e.clientX - dragRef.current.startX);
      setNameWidth(Math.max(NAME_MIN, Math.min(NAME_MAX, w)));
    };
    const onUp = () => {
      if (!dragRef.current) return;
      dragRef.current = null;
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onUp);
    return () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      window.removeEventListener('pointercancel', onUp);
    };
  }, []);

  const onResizeDoubleClick = () => setNameWidth(null);

  // v0.8.537 — plain click toggles one level (unchanged). Alt (Option on
  // Mac; e.altKey covers both) toggles the WHOLE subtree under the row.
  //
  // `id` may be synthetic ("group:<parent>:<i>:<key>"); the children map
  // only knows real spans, so realId resolves a group row to its
  // representative — the node whose kids that row actually renders.
  //
  // Collapsing adds every descendant that HAS children, not just the
  // clicked row: without that, re-expanding one level would show an open
  // subtree again and the "collapse everything below" gesture would only
  // look like it worked.
  //
  // Expanding must also drop the synthetic group ids living inside the
  // subtree, or the rows would reappear still-collapsed. groupParentOf
  // gives that for free off the id encoding — no second index.
  const toggle = (id: string, e: React.MouseEvent, repSpanId?: string) => {
    e.stopPropagation();
    const next = new Set(collapsed);
    // v0.10.2554 — çocukları yüklenmemiş sunucu grubu: açmak = yüklemek.
    if (serverGroups?.lazy.has(id)) {
      serverGroups.onExpand(id);
      if (next.delete(id)) setCollapsed(next);
      return;
    }
    const isCol = next.has(id);
    if (!e.altKey) {
      if (isCol) next.delete(id); else next.add(id);
      setCollapsed(next);
      return;
    }
    const realId = repSpanId ?? id;
    const sub = new Set(collectSubtreeIds(tree.children, realId));
    if (isCol) {
      next.delete(id);
      for (const c of Array.from(next)) {
        if (sub.has(c)) { next.delete(c); continue; }
        const p = groupParentOf(c);
        if (p !== null && sub.has(p)) next.delete(c);
      }
    } else {
      next.add(id);
      for (const d of sub) {
        if ((tree.children.get(d)?.length ?? 0) > 0) next.add(d);
      }
    }
    setCollapsed(next);
  };

  // Stable per-service colour (the left stripe + the bar + the
  // service badge). Hashing on serviceName ALONE means every span
  // emitted by `user-service` gets the same colour anywhere in the
  // trace — the standard Uptrace/Tempo convention for "scan the row
  // colours to spot service handoffs". (Earlier we hashed on
  // serviceName+name, which gave each operation in a service its
  // own colour and made traces look noisier than the topology
  // actually was.)
  // Token-only service palette (the design's SVC_COLOR map, generalised to
  // the dynamic service set via a name hash). Error spans keep their service
  // colour and get a red inset outline on the bar (see the bar style below) —
  // matching the mockup, where bars are coloured by service and the red edge
  // marks the error/critical path.
  const ownColors = useTraceSvcColors(spans, analysis?.services);
  const colors = svcColors ?? ownColors;
  const colorFor = (s: SpanRow) => svcColorIn(colors, s.serviceName);
  // Critical-path toggle is "on" exactly when the parent passes the id set;
  // then non-critical bars drop to 0.62 opacity (design: critOn && !crit).
  const criticalActive = criticalPathIds !== undefined;

  // v0.10.278 (Dilim 1d) — sanal satırlar: 400+ satırda pencere sanallaştırıcı
  // (sayfa kaydırması korunur; sabit yükseklikli scroller YOK — globals.css
  // .wf-row sözleşmesi). Altında content-visibility yolu aynen kalır.
  const virtual = rows.length >= VIRTUAL_MIN_ROWS;
  const listRef = useRef<HTMLDivElement>(null);
  // v0.10.324 (operatör, prod: "1000'den fazla trace'ler kesiliyor") —
  // PENCERE sanallaştırıcısı YANLIŞ kaptı: uygulama #content / .tc-wf içinde
  // kaydırır, window hiç scroll olayı görmez → scrollOffset 0'da kalır,
  // yalnız ilk ekran + overscan çizilir, gerisi boş (1065 span'lik trace).
  // Şimdi gerçek kaydırma kabı bulunur (findScrollParent), scrollMargin o
  // kabın içindeki ofset. Kap yoksa (jsdom) documentElement — ölçüm yok,
  // initialRect ile tahmin (testler satır sayısını pinler).
  const [scrollEl, setScrollEl] = useState<HTMLElement | null>(null);
  const [listTop, setListTop] = useState(0);
  useEffect(() => {
    if (!virtual || !listRef.current) return;
    const sp = findScrollParent(listRef.current);
    setScrollEl(sp);
    setListTop(sp ? offsetWithinScrollParent(listRef.current, sp)
      : listRef.current.getBoundingClientRect().top + (typeof window !== 'undefined' ? window.scrollY : 0));
  }, [virtual, rows.length]);
  // İki kip, tek hook: kaydırma kabı bulunduysa ELEMAN kipi; bulunamadıysa
  // (pencere kaydıran yerleşim / jsdom) PENCERE kipi — useWindowVirtualizer'ın
  // kendi bileşimi (react-virtual: getScrollElement=window + observeWindow* +
  // windowScroll). Hook koşullu olamaz; gözlemciler koşullu seçilir. Tipler:
  // Window Element değildir, react-virtual'ın kendi pencere sarmalayıcısı da
  // aynı boşluktan geçer — unknown üzerinden daraltılır (any yok).
  type VOpts = VirtualizerOptions<HTMLElement, Element>;
  const winMode = scrollEl === null;
  const virtualizer = useVirtualizer<HTMLElement, Element>({
    count: virtual ? rows.length : 0,
    getScrollElement: () => (winMode
      ? (typeof document !== 'undefined' ? (window as unknown as HTMLElement) : null)
      : scrollEl),
    observeElementRect: (winMode ? observeWindowRect : observeElementRect) as unknown as VOpts['observeElementRect'],
    observeElementOffset: (winMode ? observeWindowOffset : observeElementOffset) as unknown as VOpts['observeElementOffset'],
    scrollToFn: (winMode ? windowScroll : elementScroll) as unknown as VOpts['scrollToFn'],
    initialOffset: () => (winMode && typeof window !== 'undefined' ? window.scrollY : 0),
    estimateSize: () => ROW_EST_PX,
    overscan: 20,
    scrollMargin: listTop,
    initialRect: { width: 1200, height: 900 },
    // Yerleşimsiz ortamda (jsdom / gizli sekme) ölçüm 0 döner; 0 yüksekliğe
    // güvenmek sanallaştırıcıyı "hepsi sığıyor" sanısına düşürür → tahmin.
    measureElement: el => el.getBoundingClientRect().height || ROW_EST_PX,
  });
  const vItems = virtual ? virtualizer.getVirtualItems() : null;
  const rendered = vItems
    ? vItems.map(v => ({ row: rows[v.index], v }))
    : rows.map(row => ({ row, v: null as null }));
  const seekRow = (idx: number) => {
    if (idx < 0 || idx >= rows.length) return;
    if (virtual) { virtualizer.scrollToIndex(idx, { align: 'center' }); return; }
    const id = rows[idx].span.spanId;
    requestAnimationFrame(() => document.querySelector(`[data-span-id="${id}"]`)?.scrollIntoView?.({ block: 'center' }));
  };
  // Derin bağlantı: bir kez, satırlar gelince.
  const revealedRef = useRef<string | null>(null);
  useEffect(() => {
    // v0.10.1556 — hedef kalkınca hafıza sıfırlanır: aynı servise yeniden odak
    // yeniden kaydırır.
    if (!revealSpanId) { revealedRef.current = null; return; }
    if (rows.length === 0 || revealedRef.current === revealSpanId) return;
    // v0.10.1565 (operatör: "Spanler kapalı olduğunda seçtiğim servis
    // focuslanmıyor") — hedef görünmüyorsa ata yolu (ve yoldaki kapalı ×N
    // grup satırları) açılır; satırlar yeniden kurulunca efekt tekrar koşar.
    // Açılacak bir şey kalmadıysa (hedef bir ×N grubun temsilci olmayan
    // üyesinin altında) en yakın GÖRÜNEN ataya kaydırılır.
    const chain = ancestorChain(tree.map, revealSpanId);
    const hit = findRevealRow(rows, [revealSpanId, ...chain]);
    if (!hit.exact) {
      const next = expandForReveal(collapsed, chain);
      if (next) { setCollapsed(next); return; }
    }
    if (hit.idx < 0) return;
    revealedRef.current = revealSpanId;
    seekRow(hit.idx);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [revealSpanId, rows]);

  return (
    <div id="wf-outer" ref={containerRef}>
      <div className="wf-header">
        <div className="wf-col-name" style={{ width: colWidth, overflow: 'hidden' }}>
          Span
          {/* v0.9.1277 — ×N gruplama anahtarı. Yapışkan başlıkta duruyor
              çünkü uzun bir şelalede aşağı kaydırdıktan sonra "bu satırlar
              neden katlanmış?" sorusunun cevabı görünür kalmalı. Görsel
              dil kritik-yol çipiyle aynı (Chip pill). v0.10.924 — buton
              bütünlüğü Faz 2: eski span + `role=button` gerekçesi
              (`.facet:hover` element seviyesindeki `button:hover` kuralını
              yenemiyordu) Chip atomunda yok — `.btn-chip` her :hover'da
              zemini yeniden beyan ediyor. `wf-grp-toggle` yalnız yerleşim
              (margin-left:auto) için kalır. */}
          {onGroupSimilarChange && (
            <Chip pill size="xs" className="wf-grp-toggle" active={groupSimilar}
              title={groupSimilar
                ? tt('wf.groupOn')
                : tt('wf.groupOff')}
              onClick={e => { e.stopPropagation(); onGroupSimilarChange(!groupSimilar); }}>
              {tt('wf.group')}
            </Chip>
          )}
        </div>
        <div className="wf-resizer"
          title={uiT('ui.m.dragToResizeDoubleClickTo2')}
          onPointerDown={onResizeStart}
          onDoubleClick={onResizeDoubleClick} />
        <div className="wf-col-bar">
          {TICKS.map(t => {
            // Edge ticks need alignment overrides — the parent
            // has overflow:hidden, so the default centred
            // transform clips the trailing half of "583.45ms"
            // on the t=1 tick (which is the trace total!) and
            // the leading half of "0ms" on t=0. Datadog /
            // Tempo align-left at t=0 and align-right at t=1
            // so the edge labels stay readable in full.
            const transform =
              t === 0 ? 'translate(0, -50%)'
              : t === 1 ? 'translate(-100%, -50%)'
              : 'translate(-50%, -50%)';
            const offsetNs = (viewMin - minT) + t * viewTotal;
            return (
              <span key={`l${t}`}>
                <span className="wf-tick-label"
                      style={{ left: `${t * 100}%`, transform,
                               display: 'inline-flex',
                               flexDirection: 'column',
                               alignItems: t === 0 ? 'flex-start'
                                         : t === 1 ? 'flex-end'
                                         : 'center',
                               lineHeight: 1.1 }}
                      title={uiT('ui.m.absoluteOffset', { a: fmtClock(minT + offsetNs), b: fmtNs(offsetNs) })}>
                  {/* Absolute wall-clock — small, top line.
                      Operators correlate with logs / dashboards
                      that all show real time, not "+150ms". */}
                  <span className="wf-tick-abs" style={{ fontSize: 10, opacity: 0.7,
                                 fontVariantNumeric: 'tabular-nums' }}>
                    {fmtClock(minT + offsetNs)}
                  </span>
                  {/* Relative offset — primary label, same look
                      as before so the bar-layout scan still
                      anchors on it. */}
                  <span>{fmtNs(offsetNs)}</span>
                </span>
                {t > 0 && <div className="wf-vline" style={{ left: `${t * 100}%` }} />}
              </span>
            );
          })}
        </div>
      </div>

      {/* v0.10.2467 (operatör: "trace sayfasında büyük mavi çubuklar") — trace
          mini haritası (v0.10.278 canvas; v0.10.2411'den beri /trace'te hep
          görünür, tek span'de de tam genişlik mavi blok) KALDIRILDI: zaman
          cetvelinden doğrudan şelale satırlarına. ?wz yakınlaştırması eski
          linklerde çalışır (Sıfırla çubuğu). */}
      {zoomC && (
        <div className="wf-zoombar" data-testid="wf-zoombar">
          <span>{tt('trace.zoom.label')} <span className="mono">+{fmtNs(zoomC[0])} – +{fmtNs(zoomC[1])}</span> ({fmtNs(viewTotal)} / {fmtNs(totalNs)})</span>
          {onZoom && (
            <Chip pill size="xs" data-testid="wf-zoom-reset" onClick={() => onZoom(null)}>{tt('trace.zoom.reset')}</Chip>
          )}
        </div>
      )}
      <div ref={listRef} className="wf-rows" style={virtual ? { position: 'relative', height: virtualizer.getTotalSize() } : undefined}>
      {rendered.map(({ row: { span: s, depth, hasChildren, ancestorContinues,
                    groupCount, groupTotalDur, groupAvgDur, groupMaxDur, repSpanId,
                    memberIds }, v }) => {
        // v0.9.1277 — id kimliği İKİ soruya ayrıldı.
        //   • `s.spanId` DÜĞÜM kimliği: katlama anahtarı, React key,
        //     data-span-id. Sentetik grup satırında "group:…" olması
        //     DOĞRU — o satır gerçek bir span değil.
        //   • `realIds` / `pickId` GERÇEK span kimliği: seçim, filtre
        //     eşleşmesi, kritik yol, kanıt, log rozeti. Bunlar gerçek
        //     span'ler hakkında sorular; sentetik id hepsine `false`
        //     cevap verir. Gruplama açıkken bir filtre aktifse, filtrenin
        //     BULDUĞU satırlar sönükleşiyordu (v0.9.226'dan beri uyuyan
        //     kod olduğu için hiç görülmemiş bir kırık).
        const realIds = memberIds ?? [s.spanId];
        const pickId = repSpanId ?? s.spanId;
        const anyId = (set: ReadonlySet<string> | undefined) =>
          set !== undefined && realIds.some(id => set.has(id));
        const here = anyId(hereIds); // v0.10.2530
        const color = colorFor(s);
        const ink = inkOn(color); // v0.10.920 — etiket ve öz-süre gölgesi bu mürekkebe göre
        const cat = categoryOf(s);
        // v0.8.549 — the cluster chip marks SERVICE ENTRY, not just the
        // root: it rides the row where the trace hands off into a new
        // service, which is where "which cluster is this running in?" is
        // actually asked. Internal spans of the same service stay clean.
        // Resolved off the tree's per-span cache — recomputing
        // resolveResource() for a row AND its parent would run it twice per
        // row on traces that can be thousands of spans deep.
        const parentSvc = s.parentSpanId ? tree.map.get(s.parentSpanId)?.serviceName : undefined;
        const rootCluster = clusterBadge(tree.clusterById.get(s.spanId), s.serviceName, parentSvc, !!s.parentSpanId);
        // v0.10.2557 — servis adı yalnız servis girişinde (Tempo); iç span'de yalnız işlem adı.
        const svcEntry = isServiceEntry(s.serviceName, parentSvc, !!s.parentSpanId);
        // Dalga 3 — çubuk görünür pencereye kırpılır; pencere dışıysa çubuk yok.
        const clip = clipBar(s.startTime, s.endTime, viewMin, viewTotal);
        const clipped = !!clip && (clip.s > s.startTime || clip.e < s.endTime);
        const startPct = (clip?.leftPct ?? 0).toFixed(4);
        const widthPct = Math.max(0.15, clip?.widthPct ?? 0).toFixed(4);
        const dur = s.endTime - s.startTime;
        // Replace generic gRPC names ("grpc command", "rpc", bare method)
        // with a richer label derived from rpc.* / peer.service attrs.
        const displayName = displaySpanName(s);
        const durMs = dur / 1e6;
        const isCol = collapsed.has(s.spanId) || !!serverGroups?.lazy.has(s.spanId);
        const node = nodeById.get(s.spanId);
        const sel = selectedId !== null && realIds.includes(selectedId);
        const onCritical = anyId(criticalPathIds);
        // v0.5.383 — in-trace filter classes. matchIds undefined →
        // no filter active, every row is "neutral". matchIds set →
        // matches glow (.wf-match), non-matches dim (.wf-dim).
        const filterActive = matchIds !== undefined;
        const onMatch = anyId(matchIds);
        // Focus mode dims rows outside focusIds; the filter dims
        // non-matches. Either signal alone is enough to dim — a row
        // must survive BOTH active modes to stay full-opacity.
        const dimmed = (filterActive && !onMatch)
          || (focusIds !== undefined && !anyId(focusIds));
        const cls = [
          'wf-row',
          s.statusCode === 'error' ? 'wf-err' : '',
          sel ? 'wf-sel' : '',
          sel && renderDetail ? 'wf-has-detail' : '',
          logRows?.get(pickId)?.length ? 'wf-has-logs' : '', // v0.10.1889
          onCritical ? 'wf-critical' : '',
          anyId(evidenceIds) ? 'wf-evidence' : '',
          here ? 'wf-here' : '',
          filterActive && onMatch ? 'wf-match' : '',
          dimmed ? 'wf-dim' : '',
        ].filter(Boolean).join(' ');

        // Share of the trace's wall-clock total. Sub-1% spans keep one
        // decimal so a 0.4% hot path doesn't round to invisibility.
        const durPct = (dur / totalNs) * 100;
        const durPctLabel = fmtPct(durPct, durPct < 1 ? 1 : 0);

        // Exception marker — first `exception` event on the span. With
        // a usable timestamp the diamond sits at the exception moment;
        // otherwise it falls back to the bar's end.
        const exc = (s.events ?? []).find(e => e.name === 'exception');
        let excLeftPct: number | null = null;
        if (exc) {
          const at = exc.timeNano > 0 ? exc.timeNano : s.endTime;
          const clamped = Math.min(Math.max(at, s.startTime), s.endTime);
          const pct = ((clamped - viewMin) / viewTotal) * 100;
          excLeftPct = pct >= 0 && pct <= 100 ? Math.min(pct, 99) : null;
        }

        // v0.10.1643 — duration label: inside only when it fits in the
        // bar's PAINTED pixels; otherwise fully beside it (right, or left
        // when the track's right edge is tight — v0.8.536). Pure fn of
        // track px + bar % + label length; no per-row measuring.
        // .wf-row-bar's pixel width is exactly containerWidth - colWidth
        // (border-box globally, no padding on .wf-row/.wf-row-bar);
        // containerWidth is 0 until the ResizeObserver first fires.
        const durLabel = fmtNs(dur);
        const placement = wfLabelPlacement({
          barAreaPx: wfBarAreaPx(containerWidth, colWidth), // v0.10.1724 — sağ boşluk düşülür
          startPct: parseFloat(startPct), widthPct: parseFloat(widthPct), label: durLabel,
        });
        const labelInside = placement === 'inside';
        const labelLeft = placement === 'left';

        // data-span-id (v0.9.477): seekRow (derin bağlantı / harita tıklaması)
        // bu satırı bulup görünüme kaydırır. v0.10.1033 — AI çekmecesinin span
        // kanıt listesi kaldırıldı; kanıt artık yalnız `.wf-evidence` kutusu.
        return (
          <div key={s.spanId} data-span-id={pickId} data-index={v ? v.index : undefined}
            ref={v ? virtualizer.measureElement : undefined}
            className={cls} onClick={() => onSelect(pickId)}
            style={v
              ? { position: 'absolute', top: 0, left: 0, right: 0, transform: `translateY(${v.start - virtualizer.options.scrollMargin}px)` }
              : { contentVisibility: 'auto', containIntrinsicSize: 'auto 28px' }}>
            {/* Left stripe — solid 3px service-color marker so the eye
                can scan service handoffs down the trace. Selected row
                gets a brighter, wider stripe to mark focus. */}
            <div className="wf-stripe" style={{ background: color }} />

            <div className="wf-row-name" style={{ width: colWidth }}>
              {/* Kılavuz çizgileri — v0.10.2562 (operatör: Tempo'da girinti daha iyi):
                  her ata düzeyi için düz, sönük bir dikey çizgi (Tempo'nun
                  indent guide'ı); kesikli çizgi ve dirsek kalktı. */}
              {ancestorContinues.map((_, i) => (
                <span key={i} className="wf-tree-v" style={{ left: i * INDENT_PX + 4 }} />
              ))}

              {/* v0.10.2557 (operatör: "renkler nokta değil alt çizgi olsa, Tempo /
                  Grafana'daki gibi") — servis rengi ad hücresinin ALTINDA, satırın
                  girintisinden kolonun sonuna kadar 2px çizgi; nokta kalktı. */}
              <span className="wf-svc-line" aria-hidden="true" style={{ left: depth * INDENT_PX + 8, background: color }} />
              <div className="wf-row-name-inner" style={{ paddingLeft: depth * INDENT_PX + 8 }}>
                {/* v0.10.924 — buton bütünlüğü Faz 2: DisclosureButton
                    (aria-expanded + tek glif çifti ▸/▾). `wf-toggle` yalnız
                    16px kolon genişliği için kalır — `.wf-leaf` ile hizalı. */}
                {hasChildren
                  ? <DisclosureButton className="wf-toggle" expanded={!isCol}
                            onClick={e => toggle(s.spanId, e, repSpanId)}
                            aria-label={isCol ? uiT('ui.m.expandAltClickForWholeSubtree')
                                              : uiT('ui.m.collapseAltClickForWholeSubtree')}
                            title={isCol ? uiT('ui.m.expandAltClickForWholeSubtree')
                                         : uiT('ui.m.collapseAltClickForWholeSubtree')} />
                  : <div className="wf-leaf" />}
                {/* Servis adı düz, sönük metin; renk alt çizgide (wf-svc-line).
                    Yalnız servis girişinde yazılır; iç span'de ad ipucunda. */}
                {svcEntry && (
                  <span className="wf-svc"
                        title={`service.name: ${s.serviceName}`}>
                    <MiddleEllipsis className="svc-name__text" text={s.serviceName} title={`service.name: ${s.serviceName}`} />
                  </span>
                )}
                {/* Küme, ait olduğu servisin yanında (operatör, 2026-12-17: çağrı tipiyle yan
                    yana aynı gri yazı ayırt edilmiyordu). Küme özniteliği yoksa rozet yok. */}
                {rootCluster && (
                  <span lang="en" className="wf-cluster cluster-name" title={`Cluster: ${rootCluster}`}>
                    <Server size={10} aria-hidden="true" />
                    <span className="wf-cluster-t">{rootCluster}</span>
                  </span>
                )}
                {here && <span className="sr-only">{tt('trace.thisPod')}</span>}
                {linkedSpanIds?.has(s.spanId) && (
                  /* v0.10.274 — span link rozeti; detay panelinde Links bölümü. */
                  <span className="wf-link" title={tt('wf.linkTip')}>⛓</span>
                )}
                {isCol && hasChildren && node && node.subtreeCount > 1 && (
                  /* v0.10.276 — katlanmış alt ağaç özeti (sunucu analizi). */
                  <span className="wf-sub"
                        title={tf('ui.g.collapsedSubtreeSpansWallClock', lang, { n: node.subtreeCount - 1, d: fmtNs(node.subtreeNs) }) + (node.subtreeErrors ? tf('ui.g.errors2', lang, { c: node.subtreeErrors }) : '')}>
                    ▸ {node.subtreeCount - 1} · {fmtNs(node.subtreeNs)}{node.subtreeErrors ? ' ' + uiT('ui.m.err2', { a: node.subtreeErrors }) : ''}
                  </span>
                )}
                <span className="wf-name"
                      title={(svcEntry ? '' : `${s.serviceName} · `) + (s.name === displayName ? s.name : `raw: ${s.name}`)}>
                  {displayName}
                  {/* v0.10.2558 (operatör: "Tempo'da span parantez içinde süre de
                      yazıyordu") — adın yanında süre; ×N satırında ortalama | en uzun
                      (çubuk etiketi grubun duvar saati aralığıdır, tek çağrıyı anlatmaz). */}
                  {groupCount && groupCount > 1
                    ? <span className="wf-name-dur" title={tt('trace.wf.durAvgMax')}>({fmtNs(groupAvgDur ?? 0)} | {fmtNs(groupMaxDur ?? 0)})</span>
                    : <span className="wf-name-dur">({durLabel})</span>}
                </span>
                {/* Group multiplier — only when this row collapses
                    N>1 sibling spans. Tooltip carries total / avg /
                    max duration so the operator can read group cost
                    without expanding. */}
                {groupCount && groupCount > 1 && (
                  <span className="wf-group"
                        title={
                          `${groupCount}× ${displayName}\n` +
                          uiT('ui.m.total4', { a: fmtNs(groupTotalDur ?? 0) }) + '\n' +
                          uiT('ui.m.avg2', { a: fmtNs(groupAvgDur ?? 0) }) + '\n' +
                          uiT('ui.m.max2', { a: fmtNs(groupMaxDur ?? 0) }) +
                          (serverMode ? '' : '\n' + uiT('ui.m.representativeSubtreeShownClickToDrill'))
                        }>
                    ×{count(groupCount, lang)}
                  </span>
                )}
                {/* v0.10.2562 (operatör: deneme B) — çağrı tipi (RPC / DB / HTTP)
                    ADIN ARKASINDA: satır her türde adla başlar, adlar
                    aynı hizadan okunur (Tempo'da etiket yok; bizde sağda kalır). */}
                {/* v0.10.922 (sade palet adım 1) — kategori başına renk yok;
                    v0.10.2557 — kutusuz sönük yazı, ton globals.css .wf-cat'te. */}
                {cat && (
                  <span className="wf-cat" title={uiT('ui.m.category', { a: cat.tag })}>
                    {cat.tag}
                  </span>
                )}
                {serverGroups?.loading?.has(s.spanId) && <span className="wf-sub" aria-hidden="true">…</span>}
                {/* v0.9.217 — the red error dot is gone: the row already
                    carries the error twice (the .wf-err row tint and the red
                    bar), so this was a third encoding of the same fact. */}
                {(() => {
                  // v0.8.407 — "logs in context": correlated log/event
                  // count for THIS span; click opens the Logs tab.
                  const lc = logSignals?.get(pickId);
                  if (!lc || lc.n === 0) return null;
                  return (
                    <span
                      onClick={e => { e.stopPropagation(); onLogsClick?.(pickId); }}
                      title={uiT('ui.m.correlatedLogLineSpanEventOpen', { a: lc.n, b: lc.n === 1 ? '' : 's', c: lc.n === 1 ? '' : 's' })}
                      style={{
                        flexShrink: 0, cursor: onLogsClick ? 'pointer' : 'default',
                        fontSize: 10, lineHeight: 1, padding: '1px 4px',
                        borderRadius: 3, border: '1px solid var(--border)',
                        color: lc.err ? 'var(--err)' : 'var(--text3)',
                        fontFamily: 'var(--font-mono)',
                      }}>
                      ≡{lc.n}
                    </span>
                  );
                })()}
                {/* v0.9.217 — the % label is gone: it was the bar's own
                    length rendered as a number, and showing that ratio
                    visually is the whole point of a waterfall. The exact
                    share still rides the row tooltip alongside duration and
                    offset. */}
              </div>
            </div>

            <div className="wf-resizer-row" />

            <div className="wf-row-bar">
              {TICKS.filter(t => t > 0).map(t => (
                <div key={`v${t}`} className="wf-vline" style={{ left: `${t * 100}%` }} />
              ))}
              {clip && <div
                className="wf-bar"
                title={
                  `${displayName}\n${s.serviceName}\n` +
                  uiT('ui.m.start', { a: fmtClock(s.startTime), b: fmtNs(s.startTime - minT) }) + '\n' +
                  uiT('ui.m.end', { a: fmtClock(s.endTime) }) + '\n' +
                  // v0.9.217 — the share moved here from the row's inline
                  // % label. Removing that label must not lose the number.
                  uiT('ui.m.durOfTrace', { a: fmtNs(dur), b: fmtMs(durMs), c: durPctLabel }) +
                  (node ? '\n' + uiT('ui.m.selfOfSpan', { a: fmtNs(node.selfNs), b: dur > 0 ? Math.round((node.selfNs / dur) * 100) : 0 }) : '')
                }
                style={{
                  left: `${startPct}%`, width: `${widthPct}%`, background: color,
                  opacity: criticalActive && !onCritical ? 0.62 : 1,
                }}
              >
                {/* v0.10.276 — öz süre payı (sunucu analizi): koyu iç şerit. */}
                {node && dur > 0 && !clipped && node.selfNs < dur && (
                  <span className="wf-bar-self" style={{
                    width: `${Math.max(0, Math.min(100, (node.selfNs / dur) * 100))}%`,
                    // v0.10.920 — gölge mürekkepten UZAKLAŞIR: koyu mürekkepte açık, beyaz mürekkepte koyu.
                    background: ink === '#ffffff' ? 'color-mix(in srgb, black 30%, transparent)' : 'color-mix(in srgb, white 35%, transparent)',
                  }} />
                )}
                {/* Dalga 3 — kritik kesit gölgesi: çubuğun yalnız kritik yol
                    üstündeki kısmı (grup satırında yok — sentetik zaman aralığı). */}
                {!memberIds && clip && clip.e > clip.s && criticalSegments?.get(s.spanId)?.map(([a, b]) => {
                  const ca = Math.max(a, clip.s), cb = Math.min(b, clip.e);
                  if (cb <= ca) return null;
                  const w = clip.e - clip.s;
                  return (
                    <span key={a} className="wf-bar-crit" data-testid="wf-bar-crit" style={{
                      left: `${((ca - clip.s) / w) * 100}%`,
                      width: `${((cb - ca) / w) * 100}%`,
                    }} />
                  );
                })}
                {labelInside && (
                  // v0.10.920 — mürekkep bar rengine göre (inkOn); açık seri renklerinde beyaz okunmazdı.
                  <span className="wf-bar-label"
                    style={ink === '#ffffff' ? undefined : { color: ink, textShadow: 'none' }}>
                    {durLabel}
                  </span>
                )}
              </div>}
              {excLeftPct !== null && (
                <span className="wf-ev" style={{ left: `${excLeftPct}%` }}
                      title={exc!.attributes?.['exception.type'] || 'exception'} />
              )}
              {clip && !labelInside && (
                <span className={`wf-bar-label-outside${labelLeft ? ' wf-bar-label-outside-left' : ''}`}
                      style={{ left: labelLeft
                        ? `calc(${startPct}% - 4px)`
                        : wfOutsideRightLeft(startPct, widthPct) }}>
                  {durLabel}
                </span>
              )}
            </div>
            {(() => {
              // v0.10.1889 — birleşik görünüm: bu span'in logları (grup
              // satırında temsilcinin). Tık satırı seçmez (kendi kabı).
              const lr = logRows?.get(pickId);
              if (!lr || lr.length === 0) return null;
              return (
                <div className="wf-row-logs" data-testid="wf-row-logs" onClick={e => e.stopPropagation()}>
                  {lr.map(l => (
                    <div key={l.id} className="wf-log" title={l.body}>
                      <span className="wf-log-off">+{fmtNs(Math.max(0, l.timestamp - minT))}</span>
                      <span className={sevClass(l.severity)}>{l.severityText || sevName(l.severity)}</span>
                      <span className="wf-log-msg">{l.body}</span>
                    </div>
                  ))}
                </div>
              );
            })()}
            {sel && renderDetail && (
              /* v0.10.682 — satır-içi detay (Tempo): satır sarar, tam genişlik;
                 tık yayılımı kesik (× kapat düğmesi seçimi geri açmasın). */
              <div className="wf-row-detail" onClick={e => e.stopPropagation()}>
                {renderDetail(pickId)}
              </div>
            )}
          </div>
        );
      })}
      </div>
    </div>
  );
}
