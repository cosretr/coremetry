import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { activeLang } from '@/lib/format/lang';
import { useSearchParams } from 'react-router';
import { ROW_PITCH } from '@/lib/topoLayout';
import { bfsBarycenterLayout, routeKind } from '@/lib/topoBfsLayout';
import { reachPath } from '@/lib/topoReach';
import type { ServiceMap, ServiceMapNode, ServiceMapEdge } from '@/lib/types';
import { isMessagingDep, fmtNum, fmtPct, fmtFixed } from '@/lib/utils';
import { edgeWeights } from '@/lib/edgeWeight';
import { edgePathD, lanePathD, pathArrow, cubicD, cubicArrow, type TopoPt, type EdgeArrow } from '@/lib/topoArrow';
import { fitViewport, readableFit, zoomAt, zoomRange, columnsFit, anchorAxis, OPEN_MIN_K, ZOOMCTL_W, COLUMNS_PAD, type Viewport } from '@/lib/topoViewport';
import { depPillLinesMap } from '@/lib/topoLabels';
import { Button } from '@/components/ui/Button';
import { useServicesMetadata } from '@/lib/queries';
import { seriesPalette } from '@/lib/chartFmt';
import { useThemeTick } from '@/lib/useThemeTick';
import { t, tf, useLang, useT, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { duration } from '@/lib/format/duration';
import { errorTone } from '@/lib/format/tone';
import { ratePerMinText } from '@/lib/topoRate';
import {
  foldTopology, defaultCollapsed, parseNsFold, encodeNsFold,
  isNsNode, nsOfNodeId,
} from '@/lib/topoFold';
import { serviceBands, dependencyBands, bandServiceCounts } from '@/lib/topoBands';
import {
  focusColumnLayout, focusPath, edgeVisibility, focusColumnLabel, windowX,
  isMoreNode, moreNodeCol, HEADER_H, noCallersHeader, noCallersLabel, type EdgeClass,
} from '@/lib/topoFocusLayout';
import {
  gatherPinned, pillBounds, pinSwitchShift, revealPanBeside, fitGatheredChips, chipWidth, chipCompactText, CHIP_ERR_FRAC, CHIP_FONT, PILL_CHROME, type GatheredLayout, type TopoRect,
} from '@/lib/topoPinGather';
import { useEscLayer } from '@/lib/escLayer';
import { fmtInt } from '@/lib/format/number';

// TopologyFlowGraph — prototipteki "pill düğüm + akış animasyonlu
// bezier kenar" topoloji görünümü. (Öncülü ServiceMapGraph'ın props
// sözleşmesini devraldı; o bileşen v0.9.1114'te söküldü.)
//
// Görsel dil — prototipten birebir:
//   • Düğümler HTML pill'leri (.topo-node): sağlık noktası + isim +
//     mono alt satır (req/s veya span sayısı). Dış bağımlılıklar
//     (db/queue/ext) kesikli çerçeve alır.
//   • Kenarlar SVG kübik bezier; kalınlık ∝ trafik, renk hata
//     durumunda --err. stroke-dasharray akış animasyonu
//     (globals.css'teki topo-edge-flow) canlı trafiği okutur;
//     yoğun kenar daha hızlı akar. prefers-reduced-motion global
//     kuralı animasyonu otomatik kapatır.
//   • Hover: 1-hop komşuluk dışındaki her şey .dim ile söner.
//   • Yerleşim (v0.10.1261): en uzun yol katmanlı soldan-sağa (kapalı
//     form, fizik yok) — her kenar kesin soldan sağa, aynı sütunda
//     birbirini çağıran servis yok; açık namespace'ler tam genişlikte
//     yatay şerit (lib/topoBfsLayout.ts). Döngüyü kapatan geri kenar
//     sağdan sola, noktalı desenle çizilir.
//   • v0.10.1269: >1 sütun atlayan ileri kenar, yerleşimin ara sütun
//     noktalarından (`routes`) geçen yatay-tanjantlı kübik zincirdir —
//     ara düğümlerin arkasından geçmez. Ok, offset-path ve RED chip'i aynı
//     yolu okur (chip yolun orta noktasında).
//
//   • v0.10.1294 — `columns` verilirse (servis Topology sekmesi ve
//     /service-map?focus=, FocusedNeighborhood) yerleşim ODAK SÜTUN
//     yerleşimidir (lib/topoFocusLayout): sabit sütunlar −2 | −1 | odak | +1 |
//     +2, odak ortada, komşu sütun kenarı tek eğri, peer/skip/back kenarlar
//     varsayılan gizli (`showSecondary`), sütun başına "+N more ▸" pili,
//     sütun başlıkları, namespace renk şeridi + ayraç + lejant (şerit/katlama
//     YOK — bayat ?nsfold= yok sayılır, yeniden yazılmaz). animate="hover":
//     akış kenarları durağan düz çizgi, kesik akış yalnız hover/yol vurgusunda.
//
//   • v0.10.1392 — `compact` (CoSRE sohbet kartı; operatör: "Bunu galiba eski
//     service map'ten getiriyor. Onun yerine 1 hop topology getirebilir."):
//     odak kipinin AYNI yerleşimi salt-okur — kutu içerik boyutunda (ölçek 1,
//     viewport/pan/tekerlek-zoom/zoom düğmeleri/lejant yok; sohbetin kaydırması
//     kaçırılmaz), "+N more" tıklanamaz etiket. Taşma çağıranın kabında kayar.
//
//   • v0.10.1305 — Genel servis haritası: sabit sütun, düz zincir, statik
//     kenar. Global yerleşim sütunları sabit 240 px (görünüme gerilmez),
//     şerit hücreleri üstten hizalı, uzun kenar zinciri düzleştirilir
//     (lib/topoBfsLayout routeKind: 'single' → tek eğri, 'lane' → lanePathD).
//     animate varsayılanı artık 'hover' (her çağıran): kenarlar durağan,
//     kesik akış yalnız vurguda. Genel haritada hover YOL vurgusu
//     (lib/topoReach reachPath: ±2 hop, ileri kenarlar, ≤60 düğüm). >150
//     servisli haritada ≥3 üyeli her namespace katlı açılır (lib/topoFold
//     AUTO_FOLD_ALL_GRAPH); "Tümünü aç" ?nsfold=- yazar.
//
//   • v0.10.2491 — Topology v2 (operatör onaylı mockup
//     docs/frontend/mockups/topology-v2.html, 1dc246582) — YALNIZ odak kipi:
//     küçük dolu ok ucu hedef pilin kenarında (SVG marker; yol ortasında
//     akan ok yok), kalınlık görünen en yoğun kenara göre 1/2/3 px, renk
//     yalnız sapan kenarda (hata ≥%1 --err, p99 > 1 sn --warn-solid, gerisi
//     --border-strong), kenar etiketi vurguda ya da "hep" kipinde, kenar
//     hover/tık vurgusu (gerisi %18), tek tık sabitler, boşluğa tık bırakır,
//     servise çift tık o servisin topology'si (onOpenNode). Düğüm: tür ikonu
//     + ad + tek satır özet (çağrı/dk · hata · p99). Kenarda p95 yok (MV
//     yalnız p99 taşır) → etiket ve yavaş eşiği p99'dan.
//
//   • Pin toplanması (operatör 2026-12-18, mockup topoloji-secim-toplanma.html
//     A) — YALNIZ odak kipi, odak dışı DÜĞÜM pin'i: aydınlık piller sütunlarında
//     sabitlenen satıra bitişik blok olur, tam adlarını gösterir, kenarlar yeni
//     yerlere çizilir (saf çekirdek lib/topoPinGather). Hover hiçbir şeyi
//     oynatmaz. Taban koordinatları ve görünüm aynı kalır → sabitlenen pil
//     ekranda kıpırdamaz; pin kalkınca taban yerleşim AYNEN döner. Esc bırakır.
//
// CSS bağımlılıkları globals.css'te zaten mevcut: .topo, .topo-edges,
// .topo-node (+ .focus/.dim), .topo-name, .topo-sub, .topo-dot,
// @keyframes topo-edge-flow. Tek ekleme (aşağıya bakın):
//   .topo-node.ext { border-style: dashed; background: var(--bg0); }

// v0.10.929 (K5) — "yeni" (baseline'dan beri) kenarın kesik deseni: uzun
// çizgi + kısa boşluk, normal akışın kısa kesiklerinden (4 6) okunur biçimde
// ayrı. Periyot 16 = @keyframes topo-edge-flow'un dashoffset'i (-16) → akış
// döngüsü dikişsiz. Inline style gerekli: sınıfın stroke-dasharray'ini SVG
// öznitelik değil yalnız inline stil ezer.
const NEW_EDGE_DASH = '12 4';

export function TopologyFlowGraph({
  data: rawData, focus, hoverNode, onHoverNode, onSelectNode, height = 560,
  dropMessaging = true, columns, animate = 'hover', showSecondary = false, onExpandColumn, legend, compact = false,
  pinnedNode = null, onClearPin, onOpenNode, edgeLabels = 'hover', occluder = null,
}: {
  data: ServiceMap;
  focus: string | null;
  hoverNode: string | null;
  onHoverNode: (s: string | null) => void;
  onSelectNode: (s: string) => void;
  height?: number;
  // /topology'nin odaklı 1-hop görünümü kuyrukları GÖSTERİR (operatör
  // servisi zaten seçti, hairball riski yok) — false geçer. Global
  // /service-map varsayılanı korur: broker düğümleri düşer.
  dropMessaging?: boolean;
  /** v0.10.1294 — odak sütunları (assignFocusColumns, "+N more" dahil): Focus Column Layout */
  columns?: ReadonlyMap<string, number>;
  /** 'hover' = akış kenarları durağan; kesik akış animasyonu yalnız vurguda */
  animate?: 'always' | 'hover';
  /** odak kipinde peer/skip/back kenarlar ("Yan bağlantılar") */
  showSecondary?: boolean;
  /** odak kipinde "+N more ▸" pili tıklandı */
  onExpandColumn?: (col: number) => void;
  /** odak kipi lejant satırı (sağlık + kenar türleri); ns renkleri buraya eklenir */
  legend?: ReactNode;
  /** v0.10.1392 — salt-okur kompakt kip (sohbet kartı): içerik boyutu, ölçek 1, sayfa kontrolü yok */
  compact?: boolean;
  /** v0.10.2491 — odak kipi: sabitlenmiş düğüm (çağıranın pin'i); hover yokken vurguyu taşır */
  pinnedNode?: string | null;
  /** v0.10.2491 — boşluğa tık ya da kenar sabitleme: çağıranın düğüm pin'ini bırak */
  onClearPin?: () => void;
  /** v0.10.2491 — servis düğümüne çift tık (odak ve bağımlılık düğümleri hariç) */
  onOpenNode?: (id: string) => void;
  /** v0.10.2491 — odak kipi kenar etiketi: 'hover' = vurguda/sabitte, 'always' = hep */
  edgeLabels?: 'hover' | 'always';
  /**
   * Tuvalin üstünde yüzen detay kartı (FocusedNeighborhood). Pin toplanmasında
   * kartın dikdörtgeni görünür alan SAYILMAZ: altında kalan aydınlık pil için
   * görünüm kayar (lib/topoPinGather revealPanBeside). Yoksa davranış aynen.
   */
  occluder?: HTMLElement | null;
}) {
  const lang = useLang();
  const tn = useT();
  const focusMode = !!columns && !!focus;
  const wrapRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(900);

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const ro = new ResizeObserver(entries => {
      for (const e of entries) setWidth(Math.max(1, e.contentRect.width));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Mesajlaşma broker'larını düşür — ServiceMapGraph'taki davranışın aynısı
  // (broadcast topic'ler topolojiyi hairball'a çevirir; messaging'in kendi
  // yüzeyi var).
  const preFold = useMemo<ServiceMap>(() => {
    if (!dropMessaging) return rawData;
    if (!rawData.nodes.some(n => isMessagingDep(n.kind, n.subkind))) return rawData;
    const drop = new Set(
      rawData.nodes.filter(n => isMessagingDep(n.kind, n.subkind)).map(n => n.service),
    );
    return {
      ...rawData,
      nodes: rawData.nodes.filter(n => !drop.has(n.service)),
      edges: rawData.edges.filter(e => !drop.has(e.caller) && !drop.has(e.callee)),
    };
  }, [rawData]);

  // ── v0.8.447 (operatör-seçimi Varyant C) — katlanabilir namespace
  // grup kutuları. Katlanmış namespace'in üyeleri layout'tan ÖNCE tek
  // süper-düğüme iner (pure çekirdek lib/topoFold.ts, vitest-pinli) —
  // BFS/barycenter yerleşimi, zoom/pan ve hover kodu küçülmüş düz bir
  // graf görür. Katla/aç state'i URL'de (?nsfold=, house rule §4):
  // param yokken kalabalık haritada büyük namespace'ler otomatik katlı
  // başlar (operatör şikâyeti "çok deployment'lı topolojide hull'lar
  // küçük kalıyor"); herhangi bir toggle açık listeyi yazar, kopyalanan
  // link aynı görünümü açar. Focus'lu servisin namespace'i asla
  // katlanmaz (1-hop görünümde seçili düğüm kaybolmasın).
  const metaQ = useServicesMetadata();
  const nsOf = useCallback(
    (svc: string) => (metaQ.data ?? {})[svc]?.namespace || undefined,
    [metaQ.data],
  );
  const [params, setParams] = useSearchParams();
  const explicitFold = useMemo(() => parseNsFold(params.get('nsfold')), [params]);
  // v0.10.1294 — odak kipinde katlama YOK (sütun başına "+N more" onun
  // yerini aldı); bayat ?nsfold= yok sayılır, URL'e geri yazılmaz. Global
  // haritada odak hiç yok (focus=null) — v0.10.1265'in odak-ns istisnası
  // ölü kod olarak kalktı.
  const collapsed = useMemo(
    () => (focusMode ? NO_FOLD : explicitFold ?? defaultCollapsed(preFold, nsOf)),
    [focusMode, explicitFold, preFold, nsOf],
  );
  const { data, groups, bundled } = useMemo(
    () => foldTopology(preFold, nsOf, collapsed),
    [preFold, nsOf, collapsed],
  );

  // v0.10.837 (Operatör-bildirimli, prod: "altı Oracle düğümü, hepsinin
  // başlığı aynı") — bağımlılık pili etiketleri KÜME-DUYARLI hesaplanır.
  // Tek düğüme bakan depPillLines "bu db.name ayırt edici mi?" sorusunu
  // cevaplayamıyordu; aynı db.name farklı sunucularda tekrarlanınca altı pil
  // aynı yazıyı taşıyordu. Eşlem render edilen KÜMENİN tamamından doğar
  // (katlama sonrası `data.nodes`) — bu yüzden TopologyFlowGraph'ın her
  // çağrı yeri (/service-map ve servis Topology sekmesi) aynı yoldan geçer.
  const depPills = useMemo(
    () => depPillLinesMap(data.nodes, n => depLabel(n.kind!, lang)),
    [data.nodes, lang],
  );
  const writeFold = (next: ReadonlySet<string>) => setParams(prev => {
    const p = new URLSearchParams(prev);
    p.set('nsfold', encodeNsFold(next));
    return p;
  }, { replace: true });
  const collapseNs = (ns: string) => writeFold(new Set([...collapsed, ns]));
  // v0.10.1305 — "Tümünü aç": boş küme '-' (açık "hiçbiri katlı değil").
  const expandAll = () => writeFold(new Set());
  const expandNs = (ns: string) => {
    const c = new Set(collapsed);
    c.delete(ns);
    writeFold(c);
  };

  // Deterministik namespace rengi — TÜM (katlı + açık) ≥2 üyeli
  // namespace'lerin sıralı listesi üzerinden indekslenir ki bir grubun
  // katlanması diğerlerinin rengini kaydırmasın.
  // v0.10.929 (K5) — ad alanı bir KATEGORİ: durum tokenları (--warn/--ok)
  // yerine seri paleti (tema-farkında hex; tema değişince yeniden çözülür).
  const themeTick = useThemeTick();
  const nsColor = useMemo(() => {
    const meta = metaQ.data ?? {};
    const counts = new Map<string, number>();
    for (const n of preFold.nodes) {
      if (n.kind) continue;
      const ns = meta[n.service]?.namespace;
      if (ns) counts.set(ns, (counts.get(ns) ?? 0) + 1);
    }
    const palette = seriesPalette();
    const m = new Map<string, string>();
    [...counts.entries()].filter(([, c]) => c >= 2).map(([ns]) => ns).sort()
      .forEach((ns, i) => m.set(ns, palette[i % palette.length]));
    return m;
    // eslint-disable-next-line react-hooks/exhaustive-deps -- themeTick: palet tema değişiminde yeniden çözülsün
  }, [preFold.nodes, metaQ.data, themeTick]);

  // Çift yönlü kenarları tek çizgiye indir (A→B + B→A) — ServiceMapGraph deseni.
  type RenderedEdge = { forward: ServiceMapEdge; reverse?: ServiceMapEdge };
  const renderedEdges = useMemo<RenderedEdge[]>(() => {
    const byKey = new Map<string, RenderedEdge>();
    for (const e of data.edges) {
      const canon = e.caller < e.callee ? `${e.caller}|${e.callee}` : `${e.callee}|${e.caller}`;
      const ex = byKey.get(canon);
      if (!ex) byKey.set(canon, { forward: e });
      else ex.reverse = e;
    }
    return Array.from(byKey.values());
  }, [data.edges]);

  // Hover sönümü için 1-hop komşuluk.
  const neighbours = useMemo(() => {
    const m = new Map<string, Set<string>>();
    for (const n of data.nodes) m.set(n.service, new Set([n.service]));
    for (const e of data.edges) {
      m.get(e.caller)?.add(e.callee);
      m.get(e.callee)?.add(e.caller);
    }
    return m;
  }, [data]);
  // v0.8.447 review-fix: hover id'si mevcut grafta yoksa hover YOK say.
  // Eski fallback (tek elemanlı set) katlı süper-düğüm genişletilince
  // unmount olur, mouseleave hiç ateşlenmez ve bayat sentetik id her
  // düğümü .dim'e, her kenarı 0.12 opaklığa kilitliyordu. neighbours
  // render edilen HER düğüm için kayıt taşır — fallback yalnız bayat
  // id durumunda tetiklenirdi, güvenle null'a iner.
  // v0.10.2491 — odak kipi kenar vurgusu (hover / tık-sabit). Anahtar
  // ileri kenarın `caller|callee`'si (indeks değil: 30 sn'lik tazelemede kayar).
  // Öncelik: hover düğüm > hover kenar > sabit düğüm > sabit kenar; düğüm ve
  // kenar sabiti birbirini dışlar (kenara tık düğüm pin'ini bırakır).
  // Kenar hover'ı kapsamıyla (pin + toplanma anahtarı) tutulur: yerleşim imlecin
  // altından kayınca mouseleave gelmez; kapsam değişince bayat hover düşer.
  const [hoverEdgeAt, setHoverEdgeAt] = useState<{ key: string; scope: string } | null>(null);
  const [pinnedEdge, setPinnedEdge] = useState<string | null>(null);
  useEffect(() => { setPinnedEdge(null); setHoverEdgeAt(null); }, [focus]);
  const pinNode = pinnedNode && neighbours.has(pinnedNode) ? pinnedNode : null;

  // ── Katmanlı + namespace şeritli yerleşim ───────────────────────────
  // v0.10.1261 (operatör 2026-10-17: "aynı sütunda birbirini çağıran
  // servisler" + iç içe namespace kutuları) — sütun = döngüsü kırılmış
  // DAG'de en uzun yol katmanı; AÇIK namespace (≥2 üye, hull kuralı) tam
  // genişlikte yatay şerit, üyeleri şeridin içinde. Grupsuzlar (bağımlılık,
  // ns'siz, katlı süper-düğüm) en alttaki şeritte. Odaklı servisin şeridi
  // en üstte. Saf çekirdek + değişmez testleri: lib/topoBfsLayout(.test).ts.
  //
  // v0.8.296 — yerleşim artık VIEW alanına değil LAYOUT alanına açılır:
  // kalabalık bir sütun (ör. 30 servis) 560px'e sıkışıp pill'leri üst üste
  // bindirmek yerine sütun başına ~46px satır yüksekliğiyle büyür; viewport
  // transform'u (fit/zoom/pan) bu alanı ekrana sığdırır. Operatör-raporlu
  // "çok fazla servis ekrana sığmıyor" düzeltmesinin yarısı budur (diğer
  // yarısı zoom/pan).
  // Şerit üyeliği hull kuralının aynısı: kind'lı bağımlılık ve katlı
  // süper-düğüm serbest; namespace'i grafta ≥2 servisle temsil edilen
  // servis o namespace'in şeridine girer.
  // v0.10.1268 — operatör 2026-10-17: tek namespace'in bağımlılıkları o
  // namespace şeridinde. Tüm çağıranları aynı adlı şeritte olan db/queue/ext
  // o şeride girer; karışık/grupsuz çağıranlı olan grupsuz kalır. Saf
  // çekirdek + testler: lib/topoBands(.test).ts. Başlık sayısı (`svcCount`)
  // yalnız servisleri sayar — bağımlılık "N svc"yi şişirmez.
  const { bandNs, svcCount } = useMemo(() => {
    if (focusMode) return { bandNs: new Map<string, string>(), svcCount: new Map<string, number>() };
    const meta = metaQ.data ?? {};
    const svc = serviceBands(data.nodes, s => meta[s]?.namespace || undefined);
    const all = new Map(svc);
    for (const [dep, ns] of dependencyBands(data.nodes, data.edges, svc)) all.set(dep, ns);
    return { bandNs: all, svcCount: bandServiceCounts(svc) };
  }, [focusMode, data.nodes, data.edges, metaQ.data]);

  // v0.10.1294 — odak kipi: Focus Column Layout (saf çekirdek + değişmez
  // testleri lib/topoFocusLayout(.test).ts). Genişlik/yükseklik İÇERİKTEN
  // (sütunlar gerilmez); viewport sığdırır.
  // Dar tuvalde oluk ve pil daralır, yazı boyu kalır (focusMetrics).
  const focusAvailW = compact ? undefined : width - ZOOMCTL_W - 2 * COLUMNS_PAD;
  const focusLayout = useMemo(
    () => (focusMode
      ? focusColumnLayout({ nodes: data.nodes, edges: data.edges, colOf: columns!, focus: focus!, nsOf, pitch: ROW_PITCH, availW: focusAvailW })
      : null),
    [focusMode, data, columns, focus, nsOf, focusAvailW],
  );

  // Pin toplanması — yalnız odak dışı düğüm pin'i (hover ve kenar pin'i
  // yerleşimi oynatmaz). Aydınlık küme sönümdeki kuralın aynısı: 1-hop ∪ odağa
  // yol (aşağıdaki `active`). Doğal genişlik yalnız aydınlık piller için ölçülür.
  const gatherPin = !compact && focusLayout && pinNode && pinNode !== focus && !isMoreNode(pinNode) ? pinNode : null;
  const pinLit = useMemo(() => {
    const one = gatherPin ? neighbours.get(gatherPin) : undefined;
    if (!gatherPin || !one) return null;
    return new Set([...one, ...focusPath(gatherPin, data.edges, columns!).nodes]);
  }, [gatherPin, neighbours, data.edges, columns]);
  const pinWidths = useMemo(() => {
    if (!pinLit) return null;
    const m = new Map<string, number>();
    for (const n of data.nodes) {
      if (!pinLit.has(n.service) || isMoreNode(n.service)) continue;
      const label = n.kind ? (depPills.get(n.service)?.title ?? displayLabel(n)) : displayLabel(n);
      m.set(n.service, PILL_CHROME + textWidth(label, NAME_FONT) + (n.env ? ENV_CHIP_PAD + textWidth(n.env.toUpperCase(), ENV_FONT) : 0));
    }
    return m;
  }, [pinLit, data.nodes, depPills]);
  const shownLayout = useMemo<GatheredLayout | null>(
    () => (focusLayout && gatherPin && pinLit
      ? gatherPinned({
        base: focusLayout, colOf: columns!, focus: focus!, pinned: gatherPin, lit: pinLit,
        edges: data.edges, naturalWidth: pinWidths ?? undefined, showSecondary, pitch: ROW_PITCH,
      })
      : focusLayout),
    [focusLayout, gatherPin, pinLit, pinWidths, data.edges, columns, focus, showSecondary],
  );
  // Hareket yalnız pin değişiminde (≈180 ms, globals.css .pin-move); veri
  // tazelemesi ve ilk çizim sıçrar. Önceki değer state'te tutulur (render'da
  // karşılaştırma): sınıf, konumların değiştiği AYNI commit'te gelmeli. `n`
  // her pin değişiminde artar → kenar katmanının beliriş canlandırması yeniden
  // başlar (katman yeniden KURULMAZ: kurulsaydı imlecin altındaki kenar
  // mouseleave almadan sökülür, bayat kenar vurgusu kalırdı).
  const gatherKey = shownLayout !== focusLayout ? gatherPin : null;
  const [motion, setMotion] = useState({ base: focusLayout, key: gatherKey, on: false, n: 0 });
  if (motion.base !== focusLayout || motion.key !== gatherKey) {
    setMotion({ base: focusLayout, key: gatherKey, on: motion.base === focusLayout, n: motion.n + 1 });
  }
  const hoverScope = `${pinNode ?? ''}|${gatherKey ?? ''}`;
  const hoverEdge = hoverEdgeAt && hoverEdgeAt.scope === hoverScope ? hoverEdgeAt.key : null;
  const setHoverEdge = (k: string | null) => setHoverEdgeAt(k ? { key: k, scope: hoverScope } : null);
  const hl = hoverNode ?? (hoverEdge ? null : pinNode);
  const litEdge = hl ? null : (hoverEdge ?? pinnedEdge);
  const oneHop = hl ? (neighbours.get(hl) ?? null) : null;

  const { positioned, layoutW, layoutH, bands, backEdges, routes } = useMemo(() => {
    if (focusLayout) {
      return {
        positioned: (shownLayout ?? focusLayout).pos, layoutW: focusLayout.lw, layoutH: focusLayout.lh,
        bands: [], backEdges: new Set<string>(), routes: new Map<string, TopoPt[]>(),
      };
    }
    // v0.10.133 — komşuluk indeksi, O(E + n log n) (perf probe 500/20k).
    // v0.10.1261 — katman + şerit; aynı karmaşıklık sınıfı.
    const { pos, lw, lh, bands: bs, backEdges: be, routes: rt } = bfsBarycenterLayout(
      data.nodes, data.edges, 0, 0, ROW_PITCH,
      { bandOf: s => bandNs.get(s) },
    );
    return { positioned: pos, layoutW: lw, layoutH: lh, bands: bs, backEdges: be, routes: rt };
    // v0.10.1305 — yerleşim içerikten (sabit sütun); width/height verilmez →
    // pencere yeniden boyutlanınca 500/20k yeniden yerleşmez.
  }, [focusLayout, shownLayout, data, bandNs]);

  // v0.10.1294 — yol vurgusu (odak kipi): hover edilen düğümden odağa giden
  // flow zinciri (2-hop → ±1 ebeveyn → odak). Hover başına bir BFS (≤61 düğüm).
  // v0.10.1305 — genel haritada da yol: reachPath (±2 hop, ileri kenarlar,
  // ≤60 düğüm; lib/topoReach).
  const path = useMemo(() => {
    if (!hl || !oneHop) return null;
    if (focusMode) return focusPath(hl, data.edges, columns!);
    return reachPath(hl, data.edges, backEdges);
  }, [focusMode, hl, oneHop, data.edges, columns, backEdges]);
  const litPair = litEdge ? litEdge.split('|') : null;
  const active = oneHop && path ? new Set([...oneHop, ...path.nodes]) : oneHop ?? (litPair ? new Set(litPair) : null);

  // v0.10.1269 — operatör 2026-10-17: çok sütun atlayan kenarlar düğümlerin
  // arkasından geçiyordu. Her çizilen kenarın nokta dizisi (a, ara sütun
  // noktaları, b) ve path `d`si bir kez hesaplanır; çizgi, ok offset-path'i,
  // ok yedek konumu ve RED chip'i (yolun ortası) AYNI geometriyi okur.
  // Çift yönlü çizgide ileri yön geri kenar olabilir — o zaman ters yönün
  // rotası tersine çevrilerek kullanılır. Rota yoksa iki nokta = eski eğri.
  //
  // v0.10.1294 — odak kipinde geometri yerleşimden gelir: uçlar pil kenarında
  // (port), skip/back tek şerit noktası, peer dış olukta tek kübik yay (ctrl).
  type Geom = { pts: TopoPt[]; d: string; cls?: EdgeClass; ctrl?: [TopoPt, TopoPt]; label?: TopoPt };
  const edgeGeom = useMemo<(Geom | null)[]>(() => renderedEdges.map(re => {
    const e = re.forward;
    if (shownLayout) {
      const g = shownLayout.edges.get(`${e.caller}|${e.callee}`);
      if (!g) return null;
      const d = g.ctrl ? cubicD(g.pts[0], g.ctrl[0], g.ctrl[1], g.pts[1]) : edgePathD(g.pts);
      return { pts: g.pts, d, cls: g.cls, ctrl: g.ctrl, label: g.label };
    }
    const a = positioned.get(e.caller), b = positioned.get(e.callee);
    if (!a || !b) return null;
    const fwd = routes.get(`${e.caller}|${e.callee}`);
    const rev = !fwd && re.reverse ? routes.get(`${re.reverse.caller}|${re.reverse.callee}`) : undefined;
    const mid = fwd ?? (rev ? [...rev].reverse() : []);
    const pts: TopoPt[] = [a, ...mid, b];
    // v0.10.1305 — düzleşmiş zincir a→b doğrusuna yakınsa tek eğri; değilse
    // şerit yolu (≤2 büküm). pts çizilen yolla aynı → ok/chip aynı geometri.
    if (routeKind(pts, ROW_PITCH) === 'single') {
      const two: TopoPt[] = [a, b];
      return { pts: two, d: edgePathD(two) };
    }
    return { pts, d: lanePathD(pts) };
  }), [renderedEdges, positioned, routes, shownLayout]);

  // ── v0.8.296 — zoom/pan viewport ─────────────────────────────────────
  // Transform matematiği pure seam'de (lib/topoViewport.ts, vitest-pinli).
  // Fit-guard: yalnız düğüm-kümesi imzası (veya boyutlar) değişince auto-Fit —
  // 30sn'lik refetch operatörün zoom/pan'ını asla sıfırlamaz.
  // v0.8.544 — OPEN at a readable scale, not a fitted one. fitViewport has
  // no floor, so a busy neighbourhood used to open at k≈0.4 and read as one
  // clump. readableFit lets the graph overflow instead; kMin below still
  // rides the true fit, so zooming out to "everything" stays available, and
  // ⛶ jumps straight there.
  // v0.10.1294 — odak kipinde açılış ODAĞI ortalar (readableFit centerOn).
  // v0.10.1307 — yerleşim artık asimetrik (her taraf kendi hop sayısı kadar
  // sütun): odak içerik ortasında değil, readableFit sığan içerikte de onu
  // görünümün ortasına koyar (kenara kıstırılı).
  const centerOn = focusLayout?.focusPt;
  // Pencere kipi: sütunlar okunur ölçekte sığmıyor (telefon). Tuval yalnız bütün
  // sütunlarla açılır; ötekilere üstteki sütun düğmeleriyle gidilir.
  const windowed = !compact && focusLayout?.metrics.win ? focusLayout : null;
  const noCallers = focusLayout && !windowed ? noCallersHeader(focusLayout) : null;
  const openFit = (): Viewport => {
    if (!centerOn) return readableFit(layoutW, layoutH, width, height, 24, OPEN_MIN_K);
    if (windowed) return { k: 1, x: windowX(windowed, 0, width), y: anchorAxis(layoutH, height, 24, 1, centerOn.y) };
    return columnsFit(layoutW, layoutH, width, height, centerOn);
  };
  const [vp, setVp] = useState<Viewport>(openFit);
  const fitK = useMemo(() => fitViewport(layoutW, layoutH, width, height).k, [layoutW, layoutH, width, height]);
  const { kMin, kMax } = zoomRange(fitK);
  const sig = useMemo(
    () => data.nodes.map(n => n.service).sort().join('|') + `@${layoutW}x${layoutH}:${width}x${height}`,
    [data.nodes, layoutW, layoutH, width, height],
  );
  useEffect(() => {
    setVp(openFit());
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sig]);
  // Pin toplanması görünüm kuralı: aydınlık piller görünüyorsa kaydırma YOK;
  // değilse onları gösterecek en az öteleme; sığmıyorsa sabitlenen pil tam
  // görünür kalır (lib/topoPinGather revealPan). Yalnız pin değişiminde koşar —
  // tazeleme ve pin'in bırakılması görünümü oynatmaz.
  // Pin A → B: B, A'nın toplanmış yerleşiminde çizildiği yerden kendi
  // toplanmasının taban satırına kayardı (imlecin altından kaçar). Görünüm o
  // farkı karşılar ve pillerle aynı 180 ms'de kayar (.vp-glide) → B ekranda
  // yerinde, pin bırakılınca da taban yerleşim AYNEN döner.
  // Son işlenen pin ref'te: effect tazelemede değil yalnız pin değişiminde iş yapar.
  const panKeyRef = useRef<string | null>(null);
  const prevShownRef = useRef<GatheredLayout | null>(shownLayout);
  const [glide, setGlide] = useState(false);
  // Detay kartı: boyutu değişince (dış düğümün yol tablosu yüklenir) yeniden
  // değerlendirilir. Kart pin'le AYNI commit'te gelirse (önce hover kartı yoksa)
  // FocusedNeighborhood'un ref geri çağrısı onu commit sırasında verir → ikinci
  // değerlendirme boyamadan önce koşar, görünüm tek seferde yerine oturur.
  const [occRev, setOccRev] = useState(0);
  useEffect(() => {
    if (!occluder || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => setOccRev(r => r + 1));
    ro.observe(occluder);
    return () => ro.disconnect();
  }, [occluder]);
  const occKeyRef = useRef(-1);
  const cardPanRef = useRef<{ from: typeof vp; to: typeof vp } | null>(null);
  useLayoutEffect(() => {
    const prev = prevShownRef.current;
    prevShownRef.current = shownLayout;
    // kart yok = 0; varken her boyut bildirimi (ilk gözlem dahil) yeni anahtar
    const occKey = occluder ? occRev + 1 : 0;
    const pinChanged = panKeyRef.current !== gatherKey;
    const occChanged = occKeyRef.current !== occKey;
    if (!pinChanged && !occChanged) return;
    panKeyRef.current = gatherKey;
    occKeyRef.current = occKey;
    if (!gatherKey || !shownLayout || !pinLit) {
      // Pin bırakıldı: KARTIN yol açtığı kayma geri alınır (kart da kapanıyor) —
      // kullanıcı arada görünümü elle oynatmadıysa. Kart kaynaklı olmayan
      // kaymalar (görünüm dışı pil, pin A → B) eskisi gibi yerinde kalır.
      const cp = cardPanRef.current;
      cardPanRef.current = null;
      if (pinChanged && cp && cp.to === vp) { setGlide(true); setVp(cp.from); }
      return;
    }
    const wrap = wrapRef.current;
    // kart kapandıysa ya da pin aynıyken kart yoksa yapılacak bir şey yok (bırakma görünümü oynatmaz)
    if (!pinChanged && !occluder) return;
    // "+N more" kümede olsa da sönük sayılır: görünüm onun için kaymaz
    const litIds = [...pinLit].filter(s => !isMoreNode(s));
    const nearIds = [gatherKey, ...[...(neighbours.get(gatherKey) ?? [])].filter(s => pinLit.has(s) && !isMoreNode(s))];
    const all = pillBounds(shownLayout, litIds), must = pillBounds(shownLayout, [gatherKey]);
    const near = pillBounds(shownLayout, nearIds);
    if (!all || !must || !near) return;
    const pills: TopoRect[] = [];
    for (const s of litIds) {
      const r = pillBounds(shownLayout, [s]);
      if (r) pills.push(r);
    }
    const dy = pinChanged && motion.on && prev ? pinSwitchShift(prev, shownLayout, gatherKey) : 0;
    const w = wrap?.clientWidth || width;
    let card: TopoRect | null = null;
    if (occluder && wrap) {
      const o = occluder.getBoundingClientRect(), r = wrap.getBoundingClientRect();
      card = { x0: o.left - r.left, y0: o.top - r.top, x1: o.right - r.left, y1: o.bottom - r.top };
    }
    const sets = { pills, all, near, must };
    const next = revealPanBeside(dy ? { ...vp, y: vp.y + dy * vp.k } : vp, sets, w, height, card);
    if (next === vp) return;
    // Yalnız kartın yol açtığı kayma hatırlanır: kart olmasa görünüm kıpırdamayacaktı
    // ve pin değişim farkı (dy) yok. Zincirde (kart büyür, yeniden kayar) ilk çıkış yeri korunur.
    if (card && !dy && revealPanBeside(vp, sets, w, height, null) === vp) {
      const cp = cardPanRef.current;
      cardPanRef.current = { from: cp && cp.to === vp ? cp.from : vp, to: next };
    } else cardPanRef.current = null;
    // pin A→B farkı ve kartın yol açtığı kayma pillerle aynı eğride kayar (sıçramaz)
    if (dy || card) setGlide(true);
    setVp(next);
  }, [gatherKey, shownLayout, pinLit, neighbours, motion.on, width, height, occluder, occRev, vp]);
  useEffect(() => {
    if (!glide) return;
    const t = setTimeout(() => setGlide(false), 220);
    return () => clearTimeout(t);
  }, [glide]);
  // Esc sabit vurguyu (düğüm ya da kenar) bırakır — Esc katmanı (lib/escLayer;
  // tek document dinleyicisi keyboard.ts). Yalnız bir pin varken yığında.
  const hasPin = focusMode && !compact && (!!pinNode || !!pinnedEdge);
  useEscLayer(hasPin, () => { setPinnedEdge(null); onClearPin?.(); });

  // Wheel zoom — native listener: React'in onWheel'i passive olduğundan
  // preventDefault sayfa scroll'unu ancak böyle keser.
  useEffect(() => {
    const el = wrapRef.current;
    // v0.10.1392 — kompakt kipte tekerlek sohbetin/kabın kaydırmasıdır.
    if (!el || compact) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const r = el.getBoundingClientRect();
      const factor = Math.exp(-e.deltaY * 0.002);
      const { kMin: lo, kMax: hi } = zoomRange(fitViewport(layoutW, layoutH, r.width, height).k);
      setVp(v => zoomAt(v, e.clientX - r.left, e.clientY - r.top, factor, lo, hi));
    };
    el.addEventListener('wheel', onWheel, { passive: false });
    return () => el.removeEventListener('wheel', onWheel);
  }, [layoutW, layoutH, height, compact]);

  // Drag pan — pill üstünde başlamaz (tıklama/focus davranışı bozulmaz).
  const [panning, setPanning] = useState(false);
  const panRef = useRef<{ px: number; py: number; moved: number } | null>(null);
  const onPointerDown = (e: React.PointerEvent) => {
    if ((e.target as Element).closest('.topo-node, .topo-zoomctl, .topo-nshdr, .topo-more, .topo-foldbar, .topo-hit')) return;
    panRef.current = { px: e.clientX, py: e.clientY, moved: 0 };
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    setPanning(true);
  };
  const onPointerMove = (e: React.PointerEvent) => {
    const p = panRef.current;
    if (!p) return;
    const dx = e.clientX - p.px, dy = e.clientY - p.py;
    panRef.current = { px: e.clientX, py: e.clientY, moved: p.moved + Math.abs(dx) + Math.abs(dy) };
    setVp(v => ({ ...v, x: v.x + dx, y: v.y + dy }));
  };
  const endPan = () => { panRef.current = null; setPanning(false); };
  // v0.10.2491 — boşluğa tık (sürüklemeden bırakılan pan): sabit vurgu kalkar.
  const onPointerUp = () => {
    const p = panRef.current;
    if (p && p.moved < 4 && focusMode) { setPinnedEdge(null); onClearPin?.(); }
    endPan();
  };
  const goToColumn = (col: number) => {
    if (!windowed) return;
    setGlide(true);
    setVp(v => ({ k: 1, x: windowX(windowed, col, width), y: v.k === 1 ? v.y : openFit().y }));
  };
  // düğmede seçili = sütunun pilleri şu an tuvalde bütün görünüyor
  const columnShown = (x: number) => {
    const half = (windowed?.metrics.pill ?? 0) / 2;
    return vp.x + (x - half) * vp.k >= -1 && vp.x + (x + half) * vp.k <= width + 1;
  };
  const zoomStep = (factor: number) => {
    const el = wrapRef.current;
    const w = el?.clientWidth ?? width;
    setVp(v => zoomAt(v, w / 2, height / 2, factor, kMin, kMax));
  };

  // v0.8.281 — trafik ağırlığı: örneklenmiş global görünümde traceCount
  // (eski davranış birebir), MV-backed focus görünümünde spanCount (orada
  // traceCount hep 0 → tüm kenarlar minimum kalınlıkta çiziliyordu).
  const { weightOf, max: edgeMax } = useMemo(() => edgeWeights(data.edges), [data.edges]);

  // v0.8.437 (Varyant A) → v0.8.447 (Varyant C): AÇIK namespace'ler
  // hâlâ yarı saydam kutuyla sarılır ama etiket artık TIKLANABİLİR
  // başlık — katlar. Katlı olanlar burada hiç görünmez (üyeleri
  // fold'da süper-düğüme indi). Kurallar aynı: ≥2 üye, kind'lı
  // bağımlılıklar ve namespace'siz servisler SERBEST (operatör
  // kararı: "diğer" kovası yok). Renk nsColor'dan — katla/aç
  // toggle'ı diğer grupların rengini kaydırmaz.
  // v0.10.1261 — kutu artık üye sınırlayıcı kutusu DEĞİL, şeridin kendisi:
  // tam genişlik, şeritler çakışmaz → iç içe/üst üste binen kutu yok.
  const hulls = useMemo(() => {
    const INSET = 6;
    return bands
      .filter((b): b is typeof b & { key: string } => b.key !== null)
      .map(b => ({
        ns: b.key,
        n: svcCount.get(b.key) ?? 0,
        x: INSET,
        y: b.y0,
        w: layoutW - 2 * INSET,
        h: b.y1 - b.y0,
        color: nsColor.get(b.key) ?? 'var(--accent)',
      }));
  }, [bands, layoutW, nsColor, svcCount]);

  // Yoğunluk kapısı (ServiceGraph slice-4 kuralının aynısı): az kenarlı
  // grafikte chip'ler hep açık, kalabalıkta yalnız hover'da.
  const labelAlways = renderedEdges.length < 8;

  // v0.10.2491 — odak kipi kalınlığı: görünen grafın en yoğun kenarına göre
  // 3 kademe (yarısından çok = 3 px, %15'inden çok = 2 px, gerisi 1 px).
  // Sabit eşik yüksek hacimli ortamda her kenarı kalın gösterirdi. Varsayılan
  // görünürlükten (hover'dan bağımsız) ölçülür: vurgu kalınlığı oynatmaz.
  const volOf = (re: RenderedEdge) => weightOf(re.forward) + weightOf(re.reverse);
  const volMax = useMemo(() => {
    if (!focusMode) return 0;
    let m = 0;
    renderedEdges.forEach((re, i) => {
      const g = edgeGeom[i];
      if (g && (!g.cls || edgeVisibility(g.cls, { showSecondary, incident: false }) !== null)) m = Math.max(m, volOf(re));
    });
    return m;
    // eslint-disable-next-line react-hooks/exhaustive-deps -- volOf yalnız weightOf'a bağlı
  }, [focusMode, renderedEdges, edgeGeom, showSecondary, weightOf]);
  const markId = 'tm' + useId().replace(/[^A-Za-z0-9_-]/g, '');
  // Düğüm özeti (odak kipi): çağrı/dk düğümün kendi oranı (yoksa gelen
  // kenarların toplamı), p99 = gelen kenarların en büyüğü (yoksa giden).
  const nodeStats = useMemo(() => {
    const m = new Map<string, { inRate: number; outRate: number; inP99: number; outP99: number }>();
    if (!focusMode) return m;
    const at = (id: string) => m.get(id) ?? m.set(id, { inRate: 0, outRate: 0, inP99: 0, outP99: 0 }).get(id)!;
    for (const e of data.edges) {
      const t = at(e.callee), s = at(e.caller);
      t.inRate += e.rate ?? 0; s.outRate += e.rate ?? 0;
      t.inP99 = Math.max(t.inP99, e.p99Ms ?? 0); s.outP99 = Math.max(s.outP99, e.p99Ms ?? 0);
    }
    return m;
  }, [focusMode, data.edges]);

  // v0.10.1294 — odak kipi: yol vurgusundaki kenar (iki yön anahtarı da).
  const onPath = (re: RenderedEdge) => !!path && (
    path.edges.has(`${re.forward.caller}|${re.forward.callee}`) ||
    (!!re.reverse && path.edges.has(`${re.reverse.caller}|${re.reverse.callee}`)));
  // Kenarın görünürlük çarpanı (null = çizilmez): global haritada hep 1.
  const visOf = (g: Geom, hot: boolean) => (g.cls ? edgeVisibility(g.cls, { showSecondary, incident: hot }) : 1);
  // Ok/chip konumu kenarın KENDİ geometrisinden (peer yayı ya da nokta zinciri).
  const geomAt = (g: Geom, t: number, rev = false): EdgeArrow =>
    (g.ctrl ? cubicArrow(g.pts[0], g.ctrl[0], g.ctrl[1], g.pts[1], t, rev) : pathArrow(g.pts, t, rev));
  // Namespace renk şeridi + lejant (odak kipi): yalnız renkli (≥2 üyeli) ns.
  // v0.10.1392 — kompakt kip: sabit görünüm (ölçek 1, öteleme yok).
  const view = compact ? COMPACT_VIEW : vp;
  // Sütun başlığı görünümün üstünde kalır: yukarı kaydırılınca içerikle birlikte çıkmaz.
  const hdrTop = Math.max(HEADER_H / 2, (HEADER_H / 2 - view.y) / view.k);
  const nsLegend = useMemo(() => {
    if (!focusMode) return [];
    const seen = new Set<string>();
    for (const n of data.nodes) {
      if (n.kind || isMoreNode(n.service)) continue;
      const ns = nsOf(n.service);
      if (ns && nsColor.has(ns)) seen.add(ns);
    }
    return [...seen].sort().map(ns => ({ ns, color: nsColor.get(ns)! }));
  }, [focusMode, data.nodes, nsOf, nsColor]);

  // Kenar chip'i çizilir mi (null = çizilmez) ve vurgulu mu — chip döngüsü ile
  // toplanmış chip yerleşimi aynı kuralı okur.
  const chipShown = (re: RenderedEdge, g: Geom | null): { hot: boolean } | null => {
    const e = re.forward;
    if (e.p99Ms == null || !g) return null;
    const incident = !!hl && (e.caller === hl || e.callee === hl);
    const hot = incident || onPath(re) || `${e.caller}|${e.callee}` === litEdge;
    if (visOf(g, incident) === null) return null; // gizli ikincil kenar
    const dimmed = active && (!active.has(e.caller) || !active.has(e.callee));
    // v0.10.2491 — odak kipi: etiket vurguda/sabitte ya da "hep" kipinde.
    if (dimmed || (focusMode ? edgeLabels !== 'always' && !hot : !labelAlways && !hot)) return null;
    return { hot };
  };
  const dPctOf = (e: ServiceMapEdge) => (e.priorP99Ms && e.priorP99Ms > 0
    ? ((e.p99Ms ?? 0) - e.priorP99Ms) / e.priorP99Ms * 100
    : null);
  // Odak kipi chip yazısı (JSX ile aynı içerik): tam ve kısa (hız; hata ≥ %1 ise + hata).
  const chipText = (e: ServiceMapEdge) => {
    const ef = errFracOf(e);
    const rate = `${ratePerMinText(e.rate, lang)}${tn('topo.perMin')}`;
    const pct = percent(ef, lang, { from: 'ratio' });
    const d = dPctOf(e);
    return {
      full: `${rate} · ${pct} · ${tn('p99.peak5m')} ${duration(e.p99Ms, lang)}` +
        (d != null && Math.abs(d) >= 5 ? ` · Δ${d > 0 ? '+' : ''}${percent(d, lang, { from: 'pct', digits: 0 })}` : ''),
      compact: chipCompactText(rate, pct, ef),
    };
  };
  // Pin toplanması: bitişik sütunlar arası chip'ler oluğa sığdırılır (saf kural
  // lib/topoPinGather fitGatheredChips); taban yerleşimde null → bugünkü davranış.
  const chipMeasure = (t: string) => textWidth(t, CHIP_FONT);
  const chipFit = focusMode && gatherKey && shownLayout && columns
    ? fitGatheredChips(shownLayout, columns, focus!, renderedEdges.flatMap((re, i) => {
      const g = edgeGeom[i];
      if (!chipShown(re, g) || !g) return [];
      const e = re.forward, tx = chipText(e);
      return [{
        key: `${e.caller}|${e.callee}`, caller: e.caller, callee: e.callee,
        at: g.label ?? geomAt(g, 0.5), full: chipWidth(tx.full, chipMeasure), compact: chipWidth(tx.compact, chipMeasure),
        weight: volOf(re),
      }];
    }))
    : null;

  // v0.8.296 — zoom kontrolleri (transform DIŞINDA, sabit köşe); kompakt kipte yok,
  // pencere kipinde tuvalin üstündeki satırda (pilleri örtmesin)
  const zoomCtl = (
    <div className="topo-zoomctl">
      <Button variant="secondary" size="sm" aria-label={tn('topo.zoomIn')} title={tn('topo.zoomIn')} onClick={() => zoomStep(1.3)}>+</Button>
      <span className="pct">{fmtPct(vp.k * 100, 0)}</span>
      <Button variant="secondary" size="sm" aria-label={tn('topo.zoomOut')} title={tn('topo.zoomOut')} onClick={() => zoomStep(1 / 1.3)}>−</Button>
      <Button variant="secondary" size="sm" aria-label={tn('topo.fit')} title={tn('topo.fit')}
        onClick={() => setVp(fitViewport(layoutW, layoutH, wrapRef.current?.clientWidth ?? width, height))}>⛶</Button>
    </div>
  );

  return (
    <>
    {windowed && (
      <div className="topo-colnav">
        {windowed.hops.left === 0 && <span className="topo-tb-count">{noCallersLabel(lang)}</span>}
        {windowed.columns.map(c => (
          <Button key={c.col} variant="secondary" size="sm" active={columnShown(c.x)} onClick={() => goToColumn(c.col)}>
            {focusColumnLabel(c.col, lang)}{c.col !== 0 ? ` · ${c.count}` : ''}
          </Button>
        ))}
        {zoomCtl}
      </div>
    )}
    <div
      ref={wrapRef}
      className={'topo ' + (compact ? 'compact' : panning ? 'panning' : 'pannable') + (focusMode ? ' focus-cols' : '') + (animate === 'hover' ? ' anim-hover' : '') + (gatherKey ? ' gathered' : '') + (motion.on ? ' pin-move' : '') + (glide ? ' vp-glide' : '')}
      style={{ ...(compact ? { height: layoutH, width: layoutW } : { height }), ...(focusLayout ? { ['--pill' as string]: `${focusLayout.metrics.pill}px` } : null) }}
      onPointerDown={compact ? undefined : onPointerDown}
      onPointerMove={compact ? undefined : onPointerMove}
      onPointerUp={compact ? undefined : onPointerUp}
      onPointerCancel={compact ? undefined : endPan}
      onDoubleClick={compact ? undefined : e => {
        if ((e.target as HTMLElement).closest('.topo-node, .topo-zoomctl, .topo-nshdr, .topo-more, .topo-foldbar')) return;
        const r = e.currentTarget.getBoundingClientRect();
        const cx = e.clientX - r.left, cy = e.clientY - r.top;
        setVp(v => zoomAt(v, cx, cy, 1.5, kMin, kMax));
      }}>
      <div
        className="topo-viewport"
        style={{ width: layoutW, height: layoutH, transform: `translate(${view.x}px, ${view.y}px) scale(${view.k})` }}>
      {/* pin toplanması: kenarlar yeni geometride belirir (.settle-a/-b dönüşümlü → canlandırma yeniden başlar) */}
      <svg className={motion.on ? `topo-edges settle-${motion.n % 2 ? 'a' : 'b'}` : 'topo-edges'} width={layoutW} height={layoutH}>
        {/* v0.10.2491 — odak kipi ok uçları: tona göre küçük dolu üçgen, ucu
            hedef pil kenarından 1.5 px önce (refX 9 > uç 7.5). */}
        {focusMode && (
          <defs>
            {(Object.keys(EDGE_TONE) as EdgeTone[]).map(k => (
              <marker key={k} id={`${markId}-${k}`} viewBox="0 0 8 8" refX={9} refY={4}
                markerWidth={7} markerHeight={7} markerUnits="userSpaceOnUse" orient="auto-start-reverse">
                <path d="M0.5,0.8 L7.5,4 L0.5,7.2 Z" style={{ fill: EDGE_TONE[k] }} />
              </marker>
            ))}
          </defs>
        )}
        {hulls.map(h => (
          <rect key={`hull-${h.ns}`} x={h.x} y={h.y} width={h.w} height={h.h} rx={12}
            fill={`color-mix(in srgb, ${h.color} 7%, transparent)`}
            stroke={`color-mix(in srgb, ${h.color} 30%, transparent)`}
            strokeWidth={1} />
        ))}
        {/* v0.10.1294 — odak kipi ns ayracı: ±1 sütununda ≥2 üyeli bitişik
            koşunun yanında ince köşeli çizgi (şerit/kutu yok). */}
        {shownLayout?.brackets.map(b => (
          <path key={`br-${b.col}-${b.ns}-${b.y0}`} className="topo-nsbracket"
            d={`M ${b.x - b.side * 4} ${b.y0} L ${b.x} ${b.y0} L ${b.x} ${b.y1} L ${b.x - b.side * 4} ${b.y1}`}
            stroke={nsColor.get(b.ns) ?? 'var(--text3)'} fill="none" />
        ))}
        {renderedEdges.map((re, i) => {
          const e = re.forward;
          const g = edgeGeom[i];
          if (!g) return null;
          const { d } = g;
          const t = (weightOf(e) + weightOf(re.reverse)) / edgeMax;
          const w = 1 + 2.2 * t;
          const errorish = e.errorCount > 0 || (re.reverse?.errorCount ?? 0) > 0;
          // Hover vurgusu: hover edilen düğüme DOĞRUDAN bağlı kenarlar maviye
          // döner ve kalınlaşır. Semantik renk hiyerarşisi: hata kırmızısı >
          // hover mavisi > nötr — hatalı kenar hover'da kırmızı KALIR.
          const incident = !!hl && (e.caller === hl || e.callee === hl);
          const ekey = `${e.caller}|${e.callee}`;
          const hot = incident || onPath(re) || ekey === litEdge;
          const vis = visOf(g, incident);
          if (vis === null) return null;
          const dimmed = active && (!active.has(e.caller) || !active.has(e.callee));
          // Demet sayıları yön başına tutulur (fold sonrası key'ler yönlü);
          // çift yönlü çizgide ters yönün demeti de raporlanır.
          const fwdBundle = bundled.get(`${e.caller}|${e.callee}`) ?? 0;
          const revBundle = re.reverse ? (bundled.get(`${re.reverse.caller}|${re.reverse.callee}`) ?? 0) : 0;
          // v0.10.929 (K5) — "yeni" kenar bir değişim, iyileşme değil: vurgu --accent2.
          // Hiyerarşi: hata kırmızısı > yeni (accent2) > hover mavisi > nötr —
          // YENİ ama hatalı kenar kırmızı kalır (sapma, değişimden önce gelir).
          // accent2 light/redhat temalarında hover'ın --accent'ine çok yakın;
          // bu yüzden yeni kenar RENKTEN bağımsız, kendi kesik deseniyle de
          // ayrışır (hatalı olsa bile "yeni" bilgisi kaybolmasın).
          const stroke = errorish ? 'var(--err)' : e.isNew ? 'var(--accent2)' : hot ? 'var(--accent)' : 'var(--border-strong)';
          const newDash = e.isNew ? NEW_EDGE_DASH : undefined;
          // v0.10.2491 — odak kipi rengi yalnız SAPAN kenarda (hata ≥ %5 >
          // hata ≥ %1 ya da p99 > 1 sn > yeni > vurgu > nötr); ok ucu aynı
          // tonun marker'ı. 2026-12-28: eşik kutu noktası ve lejantla aynı.
          const pairErr = Math.max(errFracOf(e), errFracOf(re.reverse));
          const tone: EdgeTone | null = focusMode
            ? (errToneOf(pairErr) === 'err' ? 'err'
              : errToneOf(pairErr) === 'warn' || Math.max(e.p99Ms ?? 0, re.reverse?.p99Ms ?? 0) > SLOW_EDGE_MS ? 'warn'
              : e.isNew ? 'new' : hot ? 'hi' : 'neu')
            : null;
          const paint = tone ? EDGE_TONE[tone] : stroke;
          // v0.10.1261 — döngüyü kapatan geri kenar (sağdan sola) noktalı
          // desen alır (.topo-edge-flow.back). Çift yönlü çizgide zaten iki
          // ok var; orada ayrıca işaretlenmez.
          // v0.10.1294 — odak kipinde sınıf yerleşimden (pairClass: çift yönlü
          // çift asla back değil).
          const back = g.cls ? g.cls === 'back' : !re.reverse && backEdges.has(`${e.caller}|${e.callee}`);
          // vis < 1 = hover edilen düğümün kendi ikincil kenarı (soluk).
          const opacity = (tone
            ? (dimmed ? DIM_OPACITY : tone === 'neu' ? 0.7 : 1)
            : (dimmed ? 0.12 : hot ? 0.95 : errorish ? 0.85 : 0.55)) * vis;
          // animate="hover": yalnız vurgulu kenar akar (globals.css .anim-hover).
          const live = animate === 'hover' && hot ? ' live' : '';
          // peer: ince, yan bilgi.
          // v0.10.2491 — odak kipi: hacim kademesi (vurgu kalınlaştırmaz).
          const v = volOf(re);
          const sw = g.cls === 'peer' ? 1
            : tone ? (v > volMax * 0.5 ? 3 : v > volMax * 0.15 ? 2 : 1)
            : hot ? w + 0.8 : w;
          // v0.9.1031 — yön oku (operatör isteği). Uca (t=1) konan ok HTML
          // pilinin ALTINDA kalır (düğümler SVG'nin üstünde); hedefe yakın
          // t=0.78 kolon boşluğunda görünür ve t=0.5'teki RED chip'iyle
          // çakışmaz. Çift yönlü kenar kaynak ucunda (t=0.22) ters ok alır.
          // Boyut kenar kalınlığıyla ölçekli; pointer-events yok (dekor).
          // v0.10.1269 — rotalı kenarda ok yolun kendisi üzerinde (pathArrow;
          // iki noktada edgeArrow'un aynısı).
          // v0.10.2491 — odak kipinde ok yol üstünde DEĞİL: hedef pil kenarında
          // marker (aşağıda markerEnd/markerStart); akan ok çizilmez.
          const arrows = [geomAt(g, 0.78)];
          if (re.reverse) arrows.push(geomAt(g, 0.22, true));
          if (tone) arrows.length = 0;
          const as = 3.2 + 1.6 * sw;
          return (
            <g key={i}>
            <path
              d={d}
              fill="none"
              stroke={paint}
              strokeWidth={sw}
              opacity={opacity}
              markerEnd={tone ? `url(#${markId}-${tone})` : undefined}
              markerStart={tone && re.reverse ? `url(#${markId}-${tone})` : undefined}
              className={(back ? 'topo-edge-flow back' : 'topo-edge-flow') + live}
              style={{ animationDuration: `${(2.8 - 1.8 * t).toFixed(2)}s`, transition: 'opacity 120ms, stroke 120ms, stroke-width 120ms', strokeDasharray: newDash }}>
              <title>
                {`${e.caller} → ${e.callee}\n${tf('topo.edge.counts', lang, { tr: e.traceCount, sp: e.spanCount })}` +
                  (e.errorCount > 0 ? ` · ${tf('topo.edge.errors', lang, { e: e.errorCount })}` : '') +
                  (re.reverse ? `\n${re.reverse.caller} → ${re.reverse.callee} (${tn('topo.edge.both')})` : '') +
                  (fwdBundle > 1 ? `\n${tf('topo.edge.bundled', lang, { c: fwdBundle })}` : '') +
                  (revBundle > 1 ? `\n${tf('topo.edge.bundledRev', lang, { c: revBundle })}` : '') +
                  (back ? `\n${tn('topo.edge.cycle')}` : '') +
                  (g.cls && g.cls !== 'flow' ? `\n${tn(SECONDARY_LABEL_KEY[g.cls])}` : '') +
                  (e.isNew ? `\n${tn('topo.edge.new')}` : '')}
              </title>
            </path>
            {arrows.map((ar, j) => (
              // v0.10.729 — ok kenarı boyunca akar (globals.css topo-edge-arrow).
              // Konum/açı CSS değişkenlerinde: offset-path destekleyen tarayıcı
              // yolu kullanır, desteklemeyen aynı noktada sabit çizer.
              // Gecikme kenar indeksinden türer (deterministik): yakınsayan
              // kenarların okları aynı fazda olmasın, hiza dağılsın.
              <path key={`ar-${j}`} className={(j === 0 ? 'topo-edge-arrow' : 'topo-edge-arrow rev') + live}
                d={`M ${-as * 0.9} ${-as * 0.62} L ${as * 0.9} 0 L ${-as * 0.9} ${as * 0.62} Z`}
                fill={stroke} opacity={opacity} pointerEvents="none"
                style={{
                  transition: 'opacity 120ms, fill 120ms',
                  ['--ax' as string]: ar.x, ['--ay' as string]: ar.y, ['--aa' as string]: `${ar.angle}deg`,
                  offsetPath: `path("${d}")`,
                  ['--arw-dur' as string]: `${(2.8 - 1.8 * t).toFixed(2)}s`,
                  ['--arw-delay' as string]: `-${(((i * 37) % 100) / 100 * (2.8 - 1.8 * t)).toFixed(2)}s`,
                }} />
            ))}
            {/* v0.10.2491 — kenar vurgu alanı (görünmez, 12 px): hover vurgular,
                tık sabitler (düğüm pin'i bırakılır). Pan burada başlamaz. */}
            {tone && (
              <path className="topo-hit" d={d}
                // Hover yalnız GERÇEK imleç hareketiyle: yerleşim imlecin altında
                // değişince Chrome mousemove'suz mouseover yollar (2026-12-18 ölçüldü);
                // onMouseEnter onu kenar hover'ı sayar, pin kümesini gizlerdi.
                onMouseMove={() => { if (hoverEdge !== ekey) setHoverEdge(ekey); }}
                onMouseLeave={() => setHoverEdge(null)}
                onClick={() => { onClearPin?.(); setPinnedEdge(p => (p === ekey ? null : ekey)); }}>
                {/* toplanmada chip kısa ya da gizli: tam etiket hover'da (chip pointer-events: none) */}
                {chipFit && (chipFit.get(ekey)?.mode ?? 'full') !== 'full' && <title>{chipText(e).full}</title>}
              </path>
            )}
            </g>
          );
        })}
      </svg>

      {/* Namespace kutu başlıkları — tıkla: grubu tek karta katla
          (v0.8.447). Pan bu elemanda başlamaz (onPointerDown istisnası).
          Focus'lu servisin namespace'i katlanamaz (derivasyon geri
          açardı) — o başlık buton semantiği olmadan salt etiket kalır. */}
      {hulls.map(h => (
        <div key={`nshdr-${h.ns}`} className="topo-nshdr"
          style={{ left: h.x + 10, top: h.y + 6, color: h.color }}
          // eslint-disable-next-line ui/no-raw-element -- tuval üstü hull etiketi: .topo-nshdr boyar ve pan istisnası closest('.topo-nshdr') ile; DisclosureButton dolgu/hover'ı etiket çerçevesiyle çakışır
          role="button" tabIndex={0}
          title={tf('topo.ns.collapseTitle', lang, { ns: h.ns, c: h.n })}
          onClick={() => collapseNs(h.ns)}
          onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') collapseNs(h.ns); }}>
          ns: {h.ns} · {tf('topo.svcCount', lang, { c: h.n })} <span className="caret">▾</span>
        </div>
      ))}

      {/* v0.8.281 — kenar RED chip'i: hacim/dk · p99 (· err%). Veri yalnız
          MV yolunda var (adapter enrichment) — örneklenmiş global görünümde
          p99Ms undefined kalır ve chip hiç çizilmez. Yoğunluk kapısı:
          labelAlways (<8 kenar) veya hover. pointer-events yok — dekor. */}
      {renderedEdges.map((re, i) => {
        const e = re.forward;
        const g = edgeGeom[i];
        const shown = chipShown(re, g);
        if (!shown || !g || e.p99Ms == null) return null;
        // Uzun ad yalnız vurgulu kenarda yazar: hepsi açıkken komşu düğümlerin altına
        // girip sayıyı örtüyordu. Ad her kenarın üzerine gelme ipucunda da var.
        const { hot } = shown;
        const errPct = (e.errorRate ?? 0) * 100;
        // v0.9.1112 (Faz 5) — compare=prior'da kenar p99 Δ'sı. Göreli
        // (%) — /services ve /endpoints p99Delta ile aynı dil. ±%5
        // altı gürültü sayılır ve basılmaz (TrendDelta eşiğiyle aynı).
        const dPct = dPctOf(e);
        // v0.10.1269 — chip yolun ORTA noktasında (rotalı kenarda düz
        // a–b ortası düğüm üstüne düşebilirdi; iki noktada aynı yer).
        // pin toplanması: aynı şeridi paylaşan atlayan kenarların etiketi yerleşimden (g.label).
        const m = g.label ?? geomAt(g, 0.5);
        if (focusMode) {
          // v0.10.2491 — çağrı/dk · hata % · p99; renk yalnız sapan parçada.
          const ef = errFracOf(e);
          // pin toplanması: bitişik sütun chip'i oluğa sığan biçimde (tam / kısa / yok)
          const fit = chipFit?.get(`${e.caller}|${e.callee}`);
          if (fit?.mode === 'hidden') return null;
          if (fit?.mode === 'compact') {
            return (
              <div key={`chip-${i}`} className={'topo-chip v2' + (hot ? ' hot' : '')}
                style={{ left: fit.x, top: fit.y }} title={chipText(e).full}>
                {ratePerMinText(e.rate, lang)}{tn('topo.perMin')}
                {ef >= CHIP_ERR_FRAC && <>{' · '}<span className={errPartClass(ef, 'chip')}>{percent(ef, lang, { from: 'ratio' })}</span></>}
              </div>
            );
          }
          return (
            <div key={`chip-${i}`} className={'topo-chip v2' + (hot ? ' hot' : '')}
              style={{ left: fit?.x ?? m.x, top: fit?.y ?? m.y }}>
              {ratePerMinText(e.rate, lang)}{tn('topo.perMin')} · <span className={errPartClass(ef, 'chip')}>{percent(ef, lang, { from: 'ratio' })}</span>
              {' · '}<span className={(e.p99Ms ?? 0) > SLOW_EDGE_MS ? 'chip-slow' : undefined}>{hot && `${tn('p99.peak5m')} `}{duration(e.p99Ms, lang)}</span>
              {dPct != null && Math.abs(dPct) >= 5 && (
                <span style={{ color: dPct > 0 ? 'var(--err)' : 'var(--text2)' }}
                  title={tn(dPct > 0 ? 'topo.p99Worse' : 'topo.p99Better')}>
                  {' '}· Δ{dPct > 0 ? '+' : ''}{percent(dPct, lang, { from: 'pct', digits: 0 })}
                </span>
              )}
            </div>
          );
        }
        return (
          <div key={`chip-${i}`} className={'topo-chip' + (hot ? ' hot' : '')}
            style={{ left: m.x, top: m.y }}>
            {ratePerMinText(e.rate, lang)}{tn('topo.perMin')} · {hot && `${tn('p99.peak5m')} `}{fmtMs(e.p99Ms)}
            {errPct >= 1 && <span className={errPartClass(errPct / 100, 'chip')}> · {fmtPct(errPct, 1)} {tn('topo.err')}</span>}
            {dPct != null && Math.abs(dPct) >= 5 && (
              <span style={{ color: dPct > 0 ? 'var(--err)' : 'var(--text2)' /* v0.10.929 (K5) — iyileşme nötr */ }}
                title={tn(dPct > 0 ? 'topo.p99Worse' : 'topo.p99Better')}>
                {' '}· Δ{dPct > 0 ? '+' : ''}{fmtPct(dPct, 0)}
              </span>
            )}
          </div>
        );
      })}

      {/* v0.10.1294 — sütun başlıkları ("Çağıranlar · 2 adım" … "Bağımlılıklar")
          + ns ayraç etiketleri; dekor, pointer-events yok. */}
      {shownLayout?.columns.map(c => (
        <div key={`colhdr-${c.col}`} className="topo-colhdr" style={{ left: c.x, top: hdrTop }}>
          {focusColumnLabel(c.col, lang)}{c.col !== 0 ? ` · ${c.count}` : ''}
        </div>
      ))}
      {/* v0.10.1307 — çağıran tarafı hiç yer almıyor; boşluk "eksik" diye
          okunmasın diye odağın solunda tek soluk not. */}
      {noCallers && (
        <div className="topo-colhdr topo-colhdr-empty" style={{ left: noCallers.x, top: hdrTop, width: noCallers.w }}>
          {noCallersLabel(lang)}
        </div>
      )}
      {shownLayout?.brackets.map(b => (
        <div key={`brl-${b.col}-${b.ns}-${b.y0}`} className={'topo-nsbracket-label' + (b.side < 0 ? ' left' : '')}
          style={{ left: b.x + b.side * 3, top: (b.y0 + b.y1) / 2, color: nsColor.get(b.ns) ?? 'var(--text3)' }}>
          {b.ns}
        </div>
      ))}

      {data.nodes.map(n => {
        const p = positioned.get(n.service);
        if (!p) return null;
        // v0.10.1294 — sütun başına "+N more ▸" pili: tıkla → o sütunu aç
        // (?texp=, FocusedNeighborhood). Hover inspector'a girmez.
        if (isMoreNode(n.service)) {
          const c = moreNodeCol(n.service);
          const more = moreLabel(n.subkind, lang);
          // v0.10.1392 — kompakt (sohbet) kipte açılacak veri yok (sunucu
          // kesti): tıklanamaz etiket, tümü Topology sekmesinde.
          if (compact && !onExpandColumn) {
            return (
              <span key={n.service} className="topo-more badge b-gray" style={{ left: p.x, top: p.y }}
                title={tf('topo.moreCompactTitle', lang, { label: more })}>
                {more}
              </span>
            );
          }
          return (
            <Button key={n.service} variant="secondary" size="xs" className="topo-more"
              style={{ left: p.x, top: p.y }}
              title={tf('topo.moreTitle', lang, { label: more })}
              onClick={() => onExpandColumn?.(c)}>
              {more} ▸
            </Button>
          );
        }
        const dim = active && !active.has(n.service);
        const nodeTone = errToneOf(n.errorRate);
        const level = nodeTone === 'err' ? 'red' : nodeTone === 'warn' ? 'amber' : 'green';
        // v0.8.447 — katlı namespace süper-düğümü: tıkla → genişlet.
        // onSelectNode ÇAĞRILMAZ (drawer servis bekler); hover sönümü
        // ve sağlık noktası normal düğümle aynı dilde çalışır.
        if (isNsNode(n.service)) {
          const ns = nsOfNodeId(n.service);
          const g = groups.find(x => x.ns === ns);
          const nsHue = nsColor.get(ns) ?? 'var(--accent)';
          return (
            <div key={n.service}
              className={'topo-node topo-nsnode' + (dim ? ' dim' : '')}
              style={{
                left: p.x, top: p.y, cursor: 'pointer',
                borderColor: `color-mix(in srgb, ${nsHue} 55%, var(--border))`,
              }}
              // eslint-disable-next-line ui/no-raw-element -- graf düğüm kartı (katlı ns): konumlu .topo-node pill'i, blok içerik; pan istisnası closest('.topo-node') — düğme atomu değil
              role="button" tabIndex={0}
              aria-label={tf('topo.ns.expandAria', lang, { ns })}
              onMouseEnter={() => onHoverNode(n.service)}
              onMouseLeave={() => onHoverNode(null)}
              // Hover'ı genişletmeden ÖNCE temizle — pill unmount olunca
              // mouseleave hiç gelmez, bayat sentetik id kalırdı (dim-kilit).
              onClick={() => { onHoverNode(null); expandNs(ns); }}
              onKeyDown={e => {
                if (e.key === 'Enter' || e.key === ' ') { onHoverNode(null); expandNs(ns); }
              }}
              title={
                `${tf('topo.ns.expandTitle', lang, { ns, c: g?.members.length ?? 0 })}\n` +
                (g?.members.join('\n') ?? '')
              }>
              <span className={`topo-dot ${level}`} />
              <div style={{ minWidth: 0 }}>
                <div className="topo-name" style={{ color: nsHue }}>{ns} ▸</div>
                <div className="topo-sub">
                  {tf('topo.svcCount', lang, { c: g?.members.length ?? 0 })} · {fmtInt(n.spanCount)} span
                  {n.errorRate > 0.01 ? ` · ${fmtPct(n.errorRate * 100, 1)} ${tn('topo.err')}` : ''}
                </div>
              </div>
            </div>
          );
        }
        const isDep = !!n.kind;
        // v0.10.1294 — odak kipi: namespace rengi pilin sol şeridi (3px).
        const stripe = focusMode && !isDep ? nsColor.get(nsOf(n.service) ?? '') : undefined;
        // Eşlem `data.nodes`ten doğuyor ve burada gezilen liste de o —
        // yani isDep olan her düğümün kaydı vardır. `?? null` yalnızca
        // tipin zorunlu kıldığı savunma.
        const pill = isDep ? (depPills.get(n.service) ?? null) : null;
        const canOpen = !!onOpenNode && !isDep && n.service !== focus;
        // pin toplanması: aydınlık pil tam ada kadar genişler (odaktan uzağa; p.x kutu merkezi)
        const gw = shownLayout?.widths?.get(n.service);
        const grown = gw !== undefined && gw !== shownLayout?.metrics.pill ? { width: gw, maxWidth: gw } : null;
        return (
          <div key={n.service}
            className={
              'topo-node' +
              (focus === n.service ? ' focus' : '') +
              (dim ? ' dim' : '') +
              (isDep ? ' ext' : '') +
              (stripe ? ' ns-stripe' : '') +
              (pinNode === n.service ? ' pinned' : '')
            }
            style={{ left: p.x, top: p.y, cursor: 'pointer', ...grown, ...(stripe ? { ['--ns' as string]: stripe } : {}) }}
            // eslint-disable-next-line ui/no-raw-element -- graf düğüm kartı: konumlu .topo-node pill'i, blok içerik; pan istisnası closest('.topo-node') — düğme atomu değil
            role="button" tabIndex={0}
            aria-label={n.service}
            onMouseEnter={() => onHoverNode(n.service)}
            onMouseLeave={() => onHoverNode(null)}
            onClick={() => { setPinnedEdge(null); setHoverEdge(null); onSelectNode(n.service); }}
            // v0.10.2491 — çift tık: o servisin topology'si (odak, db/queue/dış hariç).
            onDoubleClick={canOpen ? () => onOpenNode!(n.service) : undefined}
            onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { setHoverEdge(null); onSelectNode(n.service); } }}
            title={
              `${n.service}${n.kind ? ` · ${n.kind}` : ''}\n` +
              tf('topo.node.counts', lang, { sp: fmtInt(n.spanCount), p: fmtPct(n.errorRate * 100, 2) }) +
              (n.dbName ? `\ndb.name: ${n.dbName}` : '') +
              (n.cluster ? `\ncluster: ${n.cluster}` : '') +
              (n.env ? `\nenv: ${n.env}` : '') +
              (canOpen ? `\n${tn('topo.dblclickHint')}` : '')
            }>
            <span className={`topo-dot ${level}`} />
            {focusMode && <NodeKindIcon kind={n.kind} />}
            <div style={{ minWidth: 0 }}>
              {/* v0.10.517 (operatör: "oracle altta, db name üstte") — bağımlılık
                  pilinde somut kimlik (db.name / @instance) BAŞLIK, sistem adı
                  alt satır. v0.10.837: o "somut kimlik" kümeye göre seçiliyor
                  (lib/topoLabels depPillLinesMap) — aynı db.name farklı
                  sunucularda tekrarlanıyorsa başlığa ana makine adı çıkar. */}
              <div className="topo-name">
                {pill ? pill.title : displayLabel(n)}
                {/* v0.8.383 — env chip: lights up on the MV path where the
                    adapter carries GraphNode.env (deploy_env-led derive,
                    v0.8.380). The sampled global map has no env → no chip. */}
                {n.env && <span className="topo-envchip">{n.env}</span>}
              </div>
              {(!focusMode || pill) && (
                <div className="topo-sub">
                  {pill ? pill.sub : `${fmtInt(n.spanCount)} span`}
                </div>
              )}
              {/* v0.10.2491 — tek satır özet: çağrı/dk · hata · p99 ("N span"
                  satırı buraya girdi; span sayısı ipucunda). Bağımlılıkta kimlik
                  satırı (db.name / makine) korunur, özet altına iner. */}
              {focusMode && (() => {
                const st = nodeStats.get(n.service);
                const rate = n.rate ?? (st ? (st.inRate || st.outRate) : 0);
                const p99 = st ? (st.inP99 || st.outP99) : 0;
                return (
                  <div className="topo-sum">
                    {ratePerMinText(rate, lang)}{tn('topo.perMin')} · <span className={errPartClass(n.errorRate, 'sum')}>{percent(n.errorRate, lang, { from: 'ratio' })}</span>
                    {' · '}<span className={p99 > SLOW_EDGE_MS ? 'sum-slow' : undefined} title={tn('p99.peak5m')}>{duration(p99 || null, lang)}</span>
                  </div>
                );
              })()}
            </div>
          </div>
        );
      })}
      </div>

      {/* v0.10.1294 — tek lejant satırı (transform DIŞINDA, sol alt): çağıranın
          sağlık + kenar türleri + bu bileşenin bildiği namespace renkleri. */}
      {!compact && (legend || nsLegend.length > 0) && (
        <div className="topo-legend">
          {legend}
          {nsLegend.map(l => (
            <span key={l.ns} className="topo-legend-item">
              <span className="topo-legend-ns" style={{ background: l.color }} />{l.ns}
            </span>
          ))}
        </div>
      )}

      {/* v0.10.1305 — katlı namespace sayısı + "Tümünü aç" (transform DIŞINDA,
          sol alt). >150 servisli haritada otomatik katlama her ≥3 üyeli
          namespace'i katlar; buradan tek tıkla ?nsfold=- (hiçbiri katlı değil). */}
      {!focusMode && groups.length > 0 && (
        <div className="topo-foldbar">
          <span>{tf('topo.foldCount', lang, { c: groups.length })}</span>
          <Button variant="ghost" size="xs" onClick={() => { onHoverNode(null); expandAll(); }}
            title={tn('topo.expandAllTitle')}>
            {tn('topo.expandAll')}
          </Button>
        </div>
      )}

      {!compact && !windowed && zoomCtl}
    </div>
    </>
  );
}

const NO_FOLD: ReadonlySet<string> = new Set();
// v0.10.2491 (Topology v2) — odak kipi kenar dili. Yeni renk belirteci yok:
// nötr --border-strong, vurgu --text2, yeni --accent2 (K5), sapma --err/--warn-solid.
type EdgeTone = 'err' | 'warn' | 'new' | 'hi' | 'neu';
const EDGE_TONE: Record<EdgeTone, string> = {
  err: 'var(--err)', warn: 'var(--warn-solid)', new: 'var(--accent2)', hi: 'var(--text2)', neu: 'var(--border-strong)',
};
// 2026-12-28 — tek eşik (lib/format/tone): hata ≥ %5 kırmızı, ≥ %1 sarı. Kenar
// %1'de kırmızı oluyordu; lejant ve kutunun noktası ise kırmızıyı %5'te yakıyor.
const errToneOf = (frac: number) => errorTone(frac * 100);
const errPartClass = (frac: number, part: 'chip' | 'sum') => {
  const tone = errToneOf(frac);
  return tone === 'err' ? `${part}-err` : tone === 'warn' ? `${part}-slow` : undefined;
};
const SLOW_EDGE_MS = 1000;    // p99 > 1 sn → --warn-solid
const DIM_OPACITY = 0.18;     // vurgu dışı kenar (düğüm: .topo.focus-cols .topo-node.dim)
/** Kenarın 0..1 hata oranı: MV yolunda errorRate, örneklenmiş yolda sayaçlardan. */
function errFracOf(e: ServiceMapEdge | undefined): number {
  if (!e) return 0;
  if (e.errorRate != null) return e.errorRate;
  return e.traceCount ? e.errorCount / e.traceCount : 0;
}
/** Düğüm tür ikonu (servis / veritabanı / kuyruk / dış) — mockup'ın 16 px çizgi ikonları. */
function NodeKindIcon({ kind }: { kind?: string }) {
  let body: ReactNode;
  switch (kind) {
    case 'db':
      body = <>
        <ellipse cx="8" cy="3.5" rx="6" ry="2.5" />
        <path d="M2 3.5v9c0 1.4 2.7 2.5 6 2.5s6-1.1 6-2.5v-9M2 8c0 1.4 2.7 2.5 6 2.5s6-1.1 6-2.5" />
      </>;
      break;
    case 'queue':
      body = <>
        <rect x="1" y="4" width="4" height="8" rx="1" /><rect x="6" y="4" width="4" height="8" rx="1" />
        <path d="M12 8h3M13.5 6.5 15 8l-1.5 1.5" />
      </>;
      break;
    case 'external':
      body = <>
        <circle cx="8" cy="8" r="6.25" />
        <path d="M1.75 8h12.5M8 1.75c1.8 1.7 2.7 3.8 2.7 6.25S9.8 12.55 8 14.25M8 1.75C6.2 3.45 5.3 5.55 5.3 8s.9 4.55 2.7 6.25" />
      </>;
      break;
    default:
      body = <>
        <rect x="1.5" y="1.5" width="13" height="13" rx="3" />
        <path d="M5 6h6M5 10h4" />
      </>;
  }
  return <svg className="topo-kind" width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">{body}</svg>;
}
const COMPACT_VIEW: Viewport = { x: 0, y: 0, k: 1 }; // v0.10.1392
// Pin toplanması — tam adın genişliği (globals.css: .topo-name 12px/600; env
// chip'i 8.5px/700, büyük harf + iç boşluk 8 + kenarlık 2 + sol boşluk 5 +
// harf aralığı payı). Tuval ölçümü; tuval yoksa (SSR, test) harf başına kestirim.
const NAME_FONT = { weight: 600, px: 12 };
const ENV_FONT = { weight: 700, px: 12 };
const ENV_CHIP_PAD = 19;
let measureCtx: CanvasRenderingContext2D | null | undefined;
function textWidth(text: string, font: { weight: number; px: number }): number {
  if (measureCtx === undefined) {
    measureCtx = null;
    if (typeof document !== 'undefined') {
      try { measureCtx = document.createElement('canvas').getContext('2d') ?? null; } catch { measureCtx = null; }
    }
  }
  if (!measureCtx) return Math.ceil(text.length * font.px * 0.6);
  measureCtx.font = `${font.weight} ${font.px}px ${getComputedStyle(document.body).fontFamily || 'sans-serif'}`;
  return Math.ceil(measureCtx.measureText(text).width);
}
const SECONDARY_LABEL_KEY: Record<Exclude<EdgeClass, 'flow'>, string> = {
  peer: 'topo.edge.peer', skip: 'topo.edge.skip', back: 'topo.edge.back',
};
// "+N more" düğümünün adı veride İngilizce gelir (capPerColumn ve sunucu); çizerken dile çevrilir.
function moreLabel(name: string | undefined, lang: Lang): string {
  if (!name) return t('topo.moreAny', lang);
  const m = /^\+(\d+) more$/.exec(name);
  return m ? tf('topo.more', lang, { c: m[1] }) : name;
}

function displayLabel(n: ServiceMapNode): string {
  return n.subkind || n.service.replace(/^(db|queue|ext):/, '');
}
// fmtMs — kompakt latency etiketi (ServiceGraph.fmtMs ile aynı biçim; chip
// ile canvas inspector aynı okunur).
function fmtMs(ms: number): string {
  if (!ms) return '—';
  return duration(ms, activeLang());
}
function depLabel(kind: string, lang: Lang): string {
  switch (kind) {
    case 'db': return t('pg.type.database', lang);
    case 'queue': return t('pg.type.queue', lang);
    case 'external': return t('topo.dep.external', lang);
    default: return kind;
  }
}
