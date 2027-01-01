import { MiddleEllipsis } from '@/components/coremetry/DataTable';
import { Suspense, useMemo, useState } from 'react';
import { SegmentedControl } from '@/components/ui/SegmentedControl';
import { TabStrip } from '@/components/ui/TabStrip'; // v0.10.456 (D5)
import { Link, useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { TraceWaterfall } from '@/components/TraceWaterfall';
import { computeCriticalPath } from '@/lib/criticalPath';
import { alignTraces, type AlignedPair } from '@/lib/spanAlign';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type CellTone, type DataTableStateProps,
} from '@/components/ui/DataTable';
import { PageShell } from '@/components/coremetry/PageShell';
import { api } from '@/lib/api';
import { fmtNs, fmtPct } from '@/lib/utils';
import type { SpanRow, TraceDetailResponse } from '@/lib/types';
import { useTraceSvcColors } from '@/components/traces/shared';
import { traceHref } from '@/lib/traceHref';
import { t, tf, useLang, useT, uiT } from '@/lib/i18n';
import { uiRich } from '@/lib/i18nRich';

type CompareTab = 'split' | 'diff';
type CompareScale = 'shared' | 'own';

/** SAF: ilk span'in başından sonuncunun bitişine; span yoksa 0. */
function spanWindowNs(spans: readonly SpanRow[]): number {
  if (spans.length === 0) return 0;
  return Math.max(...spans.map(s => s.endTime)) - Math.min(...spans.map(s => s.startTime));
}

// /trace/compare?a=<traceId>&b=<traceId>
//
// Side-by-side waterfall view for performance regression
// debugging. The two traces load in parallel via two useQuery
// calls; the page renders nothing until either both arrive or
// one errors. Each side gets its OWN computed critical path so
// the highlight reflects what was slow in THAT trace, not the
// other.
//
// Header summary: per-side total duration + the delta (B − A)
// in ms with a colour cue (red = slower; faster is neutral --text2
// since v0.10.929 K5 — iyileşme renk almaz). For
// the operator that's the headline number — "is the new build
// faster or slower, by how much".
//
// Span matching across traces (advanced — not in this round):
// future work could align spans by name+depth so the operator
// sees per-operation deltas. For now the side-by-side
// waterfalls are independent; the operator scans both at the
// same x-scale to spot the divergent operation.
//
// Performance: each useQuery caches per traceId; tabbing back
// to the same comparison is instant. TraceWaterfall already
// virtualises long traces internally; rendering two of them
// is ~2x the cost of one, not the (#A × #B) the naive merge
// would have.

export default function TraceComparePage() {
  return <Suspense fallback={<Spinner />}><Inner /></Suspense>;
}

function Inner() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [sp] = useSearchParams();
  const a = sp.get('a') ?? '';
  const b = sp.get('b') ?? '';

  const aQ = useQuery<TraceDetailResponse>({
    queryKey: ['trace', a],
    queryFn: () => api.trace(a),
    enabled: !!a,
    staleTime: 5 * 60_000, // traces are immutable; cache aggressively
  });
  const bQ = useQuery<TraceDetailResponse>({
    queryKey: ['trace', b],
    queryFn: () => api.trace(b),
    enabled: !!b,
    staleTime: 5 * 60_000,
  });

  // Aynı servis iki şelalede aynı renk: harita iki trace'in birleşiminden.
  const bothSpans = useMemo(() => [...(aQ.data?.spans ?? []), ...(bQ.data?.spans ?? [])], [aQ.data, bQ.data]);
  const svcColors = useTraceSvcColors(bothSpans);

  // Local input state for the second-trace picker. Operators
  // typically open compare from a single trace ("Compare ↔"
  // button) and then paste the other ID into this field.
  const [bDraft, setBDraft] = useState(b);
  const [tab, setTab] = useState<CompareTab>('split');
  // İki şelale aynı zaman ölçeğinde (uzun olanınki); süreler çok farklıysa kendi ölçeğine dönülür.
  const [scale, setScale] = useState<CompareScale>('shared');
  const sharedNs = useMemo(() => Math.max(spanWindowNs(aQ.data?.spans ?? []), spanWindowNs(bQ.data?.spans ?? [])), [aQ.data, bQ.data]);
  const scaleNs = scale === 'shared' ? sharedNs : 0;

  if (!a) {
    return (
      <>
        <Topbar title={tn('page.traceCompare')} />
        <PageShell>
          <Empty icon="↔" title={uiT('ui.m.noTraceSelected')}>
            {uiRich('ui.m.compareStart', { a: <b>{uiT('ui.m.compare2')}</b> })}
          </Empty>
        </PageShell>
      </>
    );
  }

  // v0.9.1000 (denetim DALGA 9, kapanış) — kap `<PageShell>`e geçti ve
  // şelale kutusunun `height: calc(100vh - 220px)` sihirli sayısı SİLİNDİ.
  //
  // VARYANT SEÇİMİ — `default`, `full` DEĞİL. İkisi de ölçüldü:
  //   · `full` `#content`e `padding: 0; overflow: hidden` basıyor. İki
  //     sonucu var ve ikisi de bu sayfada yanlış: (1) `overflow: hidden`
  //     "Aligned diff" sekmesini KESERDİ — o tablo normal akışta kalıyor
  //     ve sayfa kaydırmasına muhtaç (brief kararı), (2) dolgu sıfırlanınca
  //     `[data-density]`nin dört değeri (6/10/20/22px) ve ≤640px'in 12px'i
  //     sayfa İÇİNDE yeniden kurulmak zorunda kalırdı — yani D9'un
  //     kaldırdığı sihirli sayı sınıfının aynısı, sadece yeri değişmiş.
  //   · `default` hiçbirini gerektirmiyor: `#content` zaten
  //     `flex: 1; overflow: auto` ve yüksekliği KESİN. Kabın içine tek bir
  //     `min-height: 100%` flex kolonu (`.tc-fill`) koymak yetiyor; split
  //     ızgarası `flex: 1; min-height: 0` ile kalan yüksekliği alıyor,
  //     şelale kutusu da onun içinde. Yükseklik artık gerçek yerleşimden
  //     geliyor: yoğunluk değişince dolgu değişiyor, kutu kendiliğinden
  //     uyuyor. AdminSql'in v0.9.981'de aldığı kararın (`height: 100%;
  //     minHeight: 0`) aynısı.
  return (
    <>
      <Topbar title={tn('page.traceCompare')} />
      <PageShell>
        <div className="tc-fill">
        <div className="controls" style={{ marginBottom: 12, alignItems: 'center' }}>
          <span style={{ fontSize: 12, color: 'var(--text2)' }}>
            Trace A:{' '}
            {/* v0.10.973 — tablo standardı T5: tek monospace yığını `.mono`
                (--font-mono); üst span zaten 12px, boyut aynı. */}
            <Link to={traceHref(a)} className="mono">
              {a.slice(0, 12)}…
            </Link>
          </span>
          <span style={{ fontSize: 12, color: 'var(--text2)', marginLeft: 12 }}>
            Trace B:
          </span>
          <input value={bDraft}
                 onChange={e => setBDraft(e.target.value.trim())}
                 placeholder={uiT('ui.m.pasteTraceId')}
                 style={{ width: 260, fontFamily: 'var(--font-mono)', fontSize: 12 }} />
          <Link to={`/trace/compare?a=${encodeURIComponent(a)}&b=${encodeURIComponent(bDraft)}`}
                aria-disabled={!bDraft}
                className="sec"
                style={{
                  fontSize: 12, padding: '3px 10px',
                  textDecoration: 'none', color: 'var(--text)',
                  border: '1px solid var(--border)', borderRadius: 6,
                  opacity: bDraft ? 1 : 0.5,
                  pointerEvents: bDraft ? 'auto' : 'none',
                }}>
            {uiT('ui.m.load')}
          </Link>
          <span style={{ marginLeft: 'auto' }} />
        </div>

        {!b && (
          <Empty icon="↔" title={uiT('ui.m.pickASecondTrace')}>
            {uiRich('ui.m.comparePick', { a: <code>{a.slice(0, 12)}…</code> })}
          </Empty>
        )}

        {b && (
          <>
            <TabStrip ariaLabel={uiT('ui.m.compareView')} value={tab} onChange={setTab} style={{ marginBottom: 10 }}
              tabs={[{ key: 'split', label: uiT('ui.m.splitWaterfall') }, { key: 'diff', label: uiT('ui.m.alignedDiff') }]} />

            {/* Split ızgarası: `.grid-2` (D8'in paylaşılan sınıfı) ≤640px'te
                tek kolona düşüyor — iki 50% kolon 390px'lik bir telefonda
                şelale için kullanılamaz. `.tc-split` de kalan yüksekliği
                alan flex satırı. "Aligned diff" sekmesi BİLEREK normal
                akışta kalıyor: tablo uzadıkça sayfa kaydırır. */}
            {tab === 'split' && (
              <div style={{ marginBottom: 10 }}>
                <SegmentedControl<CompareScale> size="sm" aria-label={uiT('ui.m.compareScale')} value={scale} onChange={setScale}
                  options={[{ value: 'shared', label: uiT('ui.m.scaleShared') }, { value: 'own', label: uiT('ui.m.scaleOwn') }]} />
              </div>
            )}
            {tab === 'split' && (
              <div className="grid-2 tc-split" style={{ gap: 12 }}>
                <TraceSide label="A" id={a} q={aQ} otherQ={bQ} svcColors={svcColors} scaleNs={scaleNs} />
                <TraceSide label="B" id={b} q={bQ} otherQ={aQ} svcColors={svcColors} scaleNs={scaleNs} />
              </div>
            )}

            {tab === 'diff' && (
              <AlignedDiff aQ={aQ} bQ={bQ} />
            )}
          </>
        )}
        </div>
      </PageShell>
    </>
  );
}

function TraceSide({ label, id, q, otherQ, svcColors, scaleNs }: {
  scaleNs: number;
  svcColors: ReadonlyMap<string, string>;
  label: 'A' | 'B';
  id: string;
  q: ReturnType<typeof useQuery<TraceDetailResponse>>;
  otherQ: ReturnType<typeof useQuery<TraceDetailResponse>>;
}) {
  const lang = useLang();
  const [selected, setSelected] = useState<string | null>(null);
  const spans: SpanRow[] = q.data?.spans ?? [];
  const totalNs = useMemo(() => spanWindowNs(spans), [spans]);

  const critical = useMemo(() => {
    if (spans.length === 0) return null;
    return computeCriticalPath(spans.map(s => ({
      spanId: s.spanId,
      parentId: s.parentSpanId ?? '',
      startTime: s.startTime,
      duration: s.endTime - s.startTime,
    })));
  }, [spans]);

  // Delta vs the other side — only meaningful once both
  // queries have data. Positive (B − A) > 0 → B is slower (red);
  // < 0 → B faster (nötr --text2, v0.10.929 K5); 0 → identical.
  const otherSpans: SpanRow[] = otherQ.data?.spans ?? [];
  const otherTotalNs = useMemo(() => spanWindowNs(otherSpans), [otherSpans]);
  const deltaNs = label === 'B' && otherTotalNs > 0 ? totalNs - otherTotalNs : 0;
  const deltaColor = deltaNs > 0 ? 'var(--err)' : deltaNs < 0 ? 'var(--text2)' : 'var(--text3)';

  return (
    <div className="tc-side">
      <div style={{
        background: 'var(--bg1)', border: '1px solid var(--border)',
        borderRadius: 6, padding: 10,
        display: 'flex', alignItems: 'baseline', gap: 10, flexWrap: 'wrap',
      }}>
        <span style={{ fontSize: 14, fontWeight: 700 }}>Trace {label}</span>
        <Link to={traceHref(id)}
              style={{ fontFamily: 'var(--font-mono)', fontSize: 11 }}>
          {id.slice(0, 12)}…
        </Link>
        {q.isLoading && <span style={{ color: 'var(--text3)', fontSize: 12 }}>{uiT('ui.m.loading2')}</span>}
        {q.isError && <span style={{ color: 'var(--err)', fontSize: 12 }}>{uiT('ui.m.loadFailed')}</span>}
        {q.data && (
          <>
            <span style={{ color: 'var(--text2)', fontSize: 12 }}>
              {spans.length} {uiT('ui.m.spans3')} {fmtNs(totalNs)}
            </span>
            {/* v0.10.944 — iç içe sürelerin TOPLAMI yerine zincir uzunluğu +
                kök duvar süresi (lib/criticalPath.ts gerekçesi). */}
            {critical && critical.spanCount > 0 && (
              <span style={{ color: 'var(--text3)', fontSize: 11 }}
                title={t('ui.t.criticalPathNumberSpans', lang)}>
                {uiT('ui.m.criticalPathN', { n: critical.spanCount, a: fmtNs(critical.rootWallNs) })}
              </span>
            )}
            {label === 'B' && otherQ.data && (
              <span style={{ marginLeft: 'auto', color: deltaColor, fontSize: 12, fontWeight: 600 }}>
                {deltaNs >= 0 ? '+' : '−'}{fmtNs(Math.abs(deltaNs))}
                <span style={{ color: 'var(--text3)', fontWeight: 400, marginLeft: 4 }}>
                  {uiT('ui.m.vsA')}
                </span>
              </span>
            )}
          </>
        )}
      </div>
      {/* v0.9.1000 — `height: calc(100vh - 220px)` SİLİNDİ. O sayı tam
          genişlikte topbar + kontroller + sekme şeridine göre ELLE
          kalibre edilmişti ve `[data-density]` dolgusuna (6/10/20/22px)
          da ≤640px bloğuna da KÖRDÜ: yoğunluk değiştiren operatörde kutu
          ya taşıyor ya boşluk bırakıyordu. Yükseklik artık `.tc-wf`
          (`flex: 1; min-height: 0`) ile GERÇEK yerleşimden geliyor. */}
      {q.data && spans.length > 0 && (
        <div className="tc-wf">
          <TraceWaterfall spans={spans} selectedId={selected} onSelect={setSelected} svcColors={svcColors} scaleNs={scaleNs}
                          criticalPathIds={critical?.ids} />
        </div>
      )}
      {q.isLoading && <Spinner />}
    </div>
  );
}

// AlignedDiff renders the per-operation delta table — the
// payoff of trace alignment. Pairs are pre-sorted by abs
// delta so the biggest regressions are at the top.
//
// Each row has a colour-coded delta cell (red = slower in B,
// faster = neutral --text2 since v0.10.929 K5), the matched path label, and the absolute
// duration on each side. "Only in A" / "Only in B" rows fall
// to the bottom of the list because they're informational —
// most useful when refactoring (operations renamed) rather
// than performance regression.
//
// The list is virtual-scroll-ready in shape (fixed height
// rows, sortable) but at the typical trace size (<1k spans
// per side) we render straight to DOM. Future: switch to
// VirtualList if traces routinely exceed 1k spans/side.
// v0.9.877 (tutarlılık denetimi BT7) — elle yazılmış <thead> paylaşılan
// primitife taşındı. Kolon kümesi, sıra, etiketler ve hücre içerikleri AYNEN
// korundu; kazanılan sıralama + yeniden boyutlandırma + kalıcı genişlik.
// Δ / % / A / B artık numeric: başlıklar da hücreler gibi sağa hizalı
// (eskiden Δ ve % başlıkları solda, sayıları sağdaydı).
//
// v0.10.973 — tablo standardı dilim 6 (T4/T5/T9): hücre görünümü kolon
// bayraklarında, satır içi stil yok. Δ ve % aynı tonu taşır: B yavaşsa hata
// rengi, iyileşme nötr --text2 (v0.10.929 K5), eşit / eşleşmemiş soluk.
// Path kimlik kolonu `mono` (11px → tablo boyu, S3); A / B süreleri ikincil
// `muted`. Kolon kimliği ve genişlikleri AYNI: kayıtlı düzen sıfırlanmaz.
const deltaTone = (p: AlignedPair): CellTone =>
  p.deltaNs == null ? 'faint' : p.deltaNs > 0 ? 'err' : p.deltaNs < 0 ? 'muted' : 'faint';

const DIFF_COLS: ColumnDef<AlignedPair>[] = [
  { id: 'delta', label: 'Δ duration', sortValue: p => p.deltaNs,   numeric: true, width: 130, tone: deltaTone },
  { id: 'pct',   label: '%',          sortValue: p => p.pctChange, numeric: true, width: 85, tone: deltaTone },
  { id: 'path',  label: 'Path',       sortValue: p => p.pathLabel, naturalDir: 'asc', flex: true, mono: true },
  // Tek yanı olan satırlarda süre null → sortRows onları direction'dan
  // bağımsız DİBE atıyor; hücrede basılan "—" ile aynı anlam.
  { id: 'a',     label: 'A',          sortValue: p => p.a?.duration ?? null, numeric: true, width: 110, tone: () => 'muted' },
  { id: 'b',     label: 'B',          sortValue: p => p.b?.duration ?? null, numeric: true, width: 110, tone: () => 'muted' },
];

// Sabit boş dizi — `?? []` her render'da yeni referans üretip sortedRows
// memosunu boşuna geçersiz kılardı.
const NO_PAIRS: AlignedPair[] = [];

function AlignedDiff({ aQ, bQ }: {
  aQ: ReturnType<typeof useQuery<TraceDetailResponse>>;
  bQ: ReturnType<typeof useQuery<TraceDetailResponse>>;
}) {
  const a: SpanRow[] = aQ.data?.spans ?? [];
  const b: SpanRow[] = bQ.data?.spans ?? [];

  const aligned = useMemo(() => {
    if (a.length === 0 && b.length === 0) return null;
    return alignTraces(
      a.map(s => ({
        spanId: s.spanId, parentId: s.parentSpanId ?? '',
        service: s.serviceName, name: s.name,
        startTime: s.startTime, duration: s.endTime - s.startTime,
        statusCode: s.statusCode,
      })),
      b.map(s => ({
        spanId: s.spanId, parentId: s.parentSpanId ?? '',
        service: s.serviceName, name: s.name,
        startTime: s.startTime, duration: s.endTime - s.startTime,
        statusCode: s.statusCode,
      })),
    );
  }, [a, b]);

  // Koşulsuz hook — erken dönüşlerin ÜSTÜNDE (rules-of-hooks).
  // initialSort YOK: alignTraces çiftleri MUTLAK Δ'ya göre azalan sıralı
  // döndürüyor ve bu, görünür hiçbir kolonun tek başına üretebileceği bir
  // düzen değil (işaretli Δ değil, |Δ|). id:null → satırlar geldiği gibi.
  const dt = useDataTable<AlignedPair>({
    storageKey: 'trace-compare-diff', columns: DIFF_COLS,
    rows: aligned?.pairs ?? NO_PAIRS,
  });

  // v0.10.967 — tablo standardı T12 (dilim 5): yükleniyor / hata / boş
  // tablonun İÇİNDE, başlık kalır. Eski tek Empty ("No spans to align —
  // both traces returned without spans, or one of them failed to load")
  // hatayı boşla aynı kutuda söylüyordu; artık iki ayrı tür. Bir yan
  // patladıysa diğer yanın satırları ÇİZİLMEZ: hizalama iki trace ister,
  // tek yanlı liste her satırı "only in B" diye yanlış etiketlerdi.
  // Yeniden deneme eskiden yoktu, eklenmedi (recipe §6).
  const lang = useLang();
  const failedSides = [aQ.isError && 'A', bQ.isError && 'B'].filter(Boolean).join(t('pg.origin.and', lang));
  const loading = aQ.isLoading || bQ.isLoading;
  const showRows = !loading && !failedSides && !!aligned && aligned.pairs.length > 0;
  const state: Omit<DataTableStateProps<AlignedPair>, 'dt'> =
    loading ? { kind: 'loading' }
    : failedSides ? { kind: 'error', message: tf('ui.g.traceCouldNotBeRead', lang, { a: failedSides }) }
    : { kind: 'empty', message: t('ui.g.noSpansToAlignBoth', lang) };

  return (
    <div>
      {showRows && aligned && (
        <div style={{
          display: 'flex', gap: 16, fontSize: 12, color: 'var(--text2)',
          marginBottom: 10, flexWrap: 'wrap',
        }}>
          <span>{aligned.matched} {uiT('ui.m.matched')}</span>
          <span style={{ color: 'var(--warn)' }}>{aligned.onlyInA} {uiT('ui.m.onlyInA')}</span>
          <span style={{ color: 'var(--warn)' }}>{aligned.onlyInB} {uiT('ui.m.onlyInB')}</span>
          {/* v0.9.869 (tutarlılık denetimi MT3) — "click a row to focus the
              path in either waterfall" cümlesi SİLİNDİ. Satırlarda onClick
              yoktu, cursor:pointer bile yoktu: var olmayan bir etkileşim vaat
              ediliyordu. Operatör tıklar, hiçbir şey olmaz, UI'ın bozuk
              olduğunu sanar. Tıkı BAĞLAMIYORUZ (kapsam kararı) — yanlış olan
              vaatti, eksik olan özellik değil. */}
          {/* v0.9.877 (tutarlılık denetimi BT7) — bu ipucu artık yalnız
              VARSAYILAN düzende basılıyor. Tablo sıralanabilir olduğu an,
              operatör bir başlığa tıkladıktan sonra sabit duran "Sorted by
              absolute Δ desc" cümlesi yalan söylerdi. */}
          {dt.sort.id === null && (
            <span style={{ marginLeft: 'auto', color: 'var(--text3)' }}>
              {uiT('ui.m.sortedByAbsoluteDesc')}
            </span>
          )}
        </div>
      )}
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {!showRows ? <DataTableState dt={dt} {...state} /> : dt.sortedRows.map(p => {
              const isOnlyA = p.a && !p.b;
              const isOnlyB = !p.a && p.b;
              const delta = p.deltaNs;
              // v0.9.236 — one row per aligned span pair across two FULL
              // traces, uncapped on either side; a 2000-span pair blocked
              // first paint. The file's own note proposed VirtualList, but
              // these rows are variable-height so content-visibility is the
              // right tool — same as TraceWaterfall on this data.
              // v0.10.973 — `cv-row` (T6): tahmin tek ritim `--row-h`.
              // Eksik değer (tek yanlı satır, A süresi 0 iken %) boş geçer →
              // DataTableCell soluk "—" (T4).
              return (
                <tr key={p.pathKey} className="cv-row">
                  <DataTableCell dt={dt} col="delta" row={p}
                    value={delta == null ? null : `${delta >= 0 ? '+' : '−'}${fmtNs(Math.abs(delta))}`} />
                  <DataTableCell dt={dt} col="pct" row={p}
                    value={p.pctChange == null ? null : `${p.pctChange >= 0 ? '+' : ''}${fmtPct(p.pctChange * 100, 0)}`} />
                  <DataTableCell dt={dt} col="path" row={p} value={p.pathLabel}>
                    <span className="svc-name">
                    <MiddleEllipsis className="svc-name__text" text={p.pathLabel} tail={24} />
                    {isOnlyA && (
                      <span className="badge b-warn" style={{ marginLeft: 6, fontSize: 9 }}>
                        {uiT('ui.m.onlyInA')}
                      </span>
                    )}
                    {isOnlyB && (
                      <span className="badge b-warn" style={{ marginLeft: 6, fontSize: 9 }}>
                        {uiT('ui.m.onlyInB')}
                      </span>
                    )}
                    </span>
                  </DataTableCell>
                  <DataTableCell dt={dt} col="a" row={p} value={p.a ? fmtNs(p.a.duration) : null} />
                  <DataTableCell dt={dt} col="b" row={p} value={p.b ? fmtNs(p.b.duration) : null} />
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}
