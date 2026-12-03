// traceRuntime.ts — v0.10.2516 — Trace › Metrics "Runtime" görünümünün SAF çekirdeği.
//
// Operatör (2026-11-30): JVM servislerinin pod'larında CPU / bellek yerine
// heap, GC ve datasource (bağlantı havuzu) önce. Sinyaller İKİ aileden,
// servis / iş yükü başına ÇÖZÜLEN aileye göre (ad önekiyle değil):
//   1. runtime profili (/runtime-signals, internal/runtimesig): VM'deki OTel
//      ya da Micrometer / client_java adları + HikariCP;
//   2. Thanos JMX (Remote Cluster): iş yükünün keşfedilen jboss_ datasource
//      havuzu metrikleri (/api/clusters/jmx-metrics + jmx-trend; Service ›
//      Infrastructure ve pod sayfasıyla aynı uç ve önbellek anahtarı).
// Sinyal başına İLK çözülen aile kazanır (profil → JMX); iki aile aynı
// sinyali çizmez. v0.10.2517 — JMX ailesinde heap / heap limiti / GC da:
// keşfedilen jvm_* adları sunucuda runtimesig'in RuntimeJVM eşlemesiyle
// çözülür (jmx-metrics yanıtının `resolved`ı; runtimesig.ResolveJMX). Bilinen
// bir kaynağın tanımlamadığı ad eşlenmez — o pod'da hücre "—". wildfly_
// datasource yazımı da tanınır.
//
// Trace anı kuralı CPU / Bellek hücreleriyle AYNI (traceMomentValue: trace'i
// ±1 adım kesen dolu kovaların en büyüğü).
import type { ClusterNamedSeries, RuntimeAlertConfig, RuntimeResolvedSignal, SpanMetricSeries } from '@/lib/types';
import { count } from '@/lib/format/number';
import { t, tf, type Lang } from '@/lib/i18n';
import { RUNTIME_SOURCE_LABEL, runtimeSourceKind, type RuntimeSourceKind } from '@/pages/service/runtimeSource';
import { traceMomentValue } from './traceMetrics';
import { fmtBytesTr, fmtPct } from './traceMetricsFmt';
import type { MetricLevel, TracePodInfo } from './traceMetricsModel';

export type TraceMetricsView = 'runtime' | 'res';
export type RtCell = 'heap' | 'gc' | 'db';
export const RT_CELLS: readonly RtCell[] = ['heap', 'gc', 'db'];

/** JMX datasource grafiğinde en çok çizilen datasource (kullanıma göre). */
export const JMX_DS_CHART_MAX = 5;

// ── Profil (VM) seçimi ───────────────────────────────────────────────────

export interface ProfilePick {
  heap?: { value: RuntimeResolvedSignal; ref?: RuntimeResolvedSignal };
  gc?: { value: RuntimeResolvedSignal };
  db?: { value: RuntimeResolvedSignal; ref?: RuntimeResolvedSignal; pending?: RuntimeResolvedSignal };
}

/** SAF — profilin hücre sinyalleri. Heap: heap_used, yoksa (.NET eski kuşak /
 *  CPython) working_set ya da memory_rss — runtime'ın kendi karşılığı. GC:
 *  gc_time (GC süresi / duvar süresi). DB: db_pool_active (+ max, pending). */
export function profilePick(signals: RuntimeResolvedSignal[] | undefined): ProfilePick {
  const by = new Map((signals ?? []).map(s => [s.signal, s]));
  const out: ProfilePick = {};
  const heap = by.get('heap_used') ?? by.get('working_set') ?? by.get('memory_rss');
  if (heap) out.heap = { value: heap, ref: heap.signal === 'heap_used' ? by.get('heap_limit') : undefined };
  const gc = by.get('gc_time');
  if (gc) out.gc = { value: gc };
  const db = by.get('db_pool_active');
  if (db) out.db = { value: db, ref: by.get('db_pool_max'), pending: by.get('db_pool_pending') };
  return out;
}

/** SAF — seçimin sorgulanacak sinyalleri (tekil). */
export function pickSignals(p: ProfilePick): RuntimeResolvedSignal[] {
  return [p.heap?.value, p.heap?.ref, p.gc?.value, p.db?.value, p.db?.ref, p.db?.pending]
    .filter((s): s is RuntimeResolvedSignal => !!s);
}

export const pickResolved = (p: ProfilePick) => !!(p.heap || p.gc || p.db);

// ── JMX (Thanos) datasource seçimi ───────────────────────────────────────

/** SAF — internal/thanos/jboss_ds.go JBossDSRole'ün aynası (yalnız jmx-trend
 *  ucunun kabul ettiği jboss_ / wildfly_ yazımı, v0.10.2517). in_use yoksa active yedek. */
export function jmxDsPick(names: string[] | null | undefined): { use?: string; avail?: string } {
  const role = (n: string) => {
    if (!/^(jboss|wildfly)_datasources_(pool|jdbc)_[a-z0-9_]+$/.test(n)) return '';
    const s = n.replace(/_total$/, '');
    const i = s.indexOf('_datasources_pool_');
    return i < 0 ? '' : s.slice(i + '_datasources_pool_'.length);
  };
  const find = (r: string) => (names ?? []).find(n => role(n) === r);
  return { use: find('in_use_count') ?? find('active_count'), avail: find('available_count') };
}

/** JMX datasource satırı: kullanımdaki (in_use, yoksa active) seri + trace anı değeri + tavan (kullanımdaki + available). */
export interface JmxDsRow { name: string; series: RtSeries; v: number | null; max: number | null; peak: number }

/** SAF — v0.10.2529: datasource'lar en meşgulden: kullanım oranı
 *  in_use / (in_use + available) — mcptools DatasourcePoolsFrom (servis
 *  sağlık kontrolü) ile AYNI tanım; oran yoksa (available serisi yok) adet,
 *  sonra pencere tepesi. Havuzlar TOPLANMAZ (her havuzun tavanı ayrı). */
export function jmxDsRank(rows: JmxDsRow[]): JmxDsRow[] {
  const ratio = (r: JmxDsRow) => (r.v != null && r.max != null && r.max > 0 ? r.v / r.max : -1);
  return [...rows].sort((a, b) => ratio(b) - ratio(a) || (b.v ?? -1) - (a.v ?? -1) || b.peak - a.peak);
}

/** SAF — YEDEK: pod'un JMX iş yükü (Deployment = ReplicaSet adı − son hash
 *  parçası; ReplicaSet k8s.replicaset.name'den ya da pod adının hash
 *  biçiminden). v0.10.2517 — önce varlık katmanının iş yükü (`wl:` ebeveyni,
 *  /api/entity/paths); bu yalnız varlık iş yükü vermezse. */
export function podWorkload(p: Pick<TracePodInfo, 'nameParts'>): string {
  return p.nameParts.rs ? p.nameParts.head : '';
}

// ── Seri ─────────────────────────────────────────────────────────────────

export interface RtSeries { times: number[]; values: (number | null)[] } // times: unix ns

/** SAF — byPod sorgusunun (groupBy host.name[, genLabel]) pod serisi: aynı
 *  zamandaki nesil / havuz serileri TOPLANIR (pod başına toplam). */
export function podSeriesFrom(data: SpanMetricSeries[] | null | undefined, pod: string, scale = 1): RtSeries | null {
  const acc = new Map<number, number>();
  let any = false;
  for (const s of data ?? []) {
    if ((s.groupKey[0] ?? '') !== pod) continue;
    for (const p of s.points) {
      if (p.value == null || !Number.isFinite(p.value)) continue;
      any = true;
      acc.set(p.time, (acc.get(p.time) ?? 0) + p.value * scale);
    }
  }
  if (!any) return null;
  const times = [...acc.keys()].sort((a, b) => a - b);
  return { times, values: times.map(x => acc.get(x) ?? null) };
}

/** SAF — Thanos adlı serisi → RtSeries (bucket unix sn). */
export function namedSeries(s: ClusterNamedSeries): RtSeries {
  return { times: s.points.map(p => p.bucket * 1e9), values: s.points.map(p => (Number.isFinite(p.value) ? p.value : null)) };
}

/** SAF — profil kaynağının ölçeği (ns → s gibi) seriye uygulanır. */
export function scaleSeries(s: RtSeries, scale: number): RtSeries {
  return scale === 1 ? s : { times: s.times, values: s.values.map(v => (v == null ? null : v * scale)) };
}

/** SAF — trace anı değeri, CPU / Bellek hücresiyle AYNI kural. Adım = ardışık
 *  noktaların en küçük aralığı (tek nokta: kural kova genişliksiz uygular). */
export function rtMoment(s: RtSeries | null | undefined, startNs: number, endNs: number): number | null {
  if (!s || s.times.length === 0) return null;
  let step = Infinity;
  for (let i = 1; i < s.times.length; i++) step = Math.min(step, s.times[i] - s.times[i - 1]);
  const stepSec = Number.isFinite(step) && step > 0 ? step / 1e9 : 60;
  const startSec = s.times[0] / 1e9;
  // Kovalar düzenli değilse (boşluk) indeks yerine gerçek zamandan yeniden diz.
  const vals: (number | null)[] = [];
  s.times.forEach((tm, i) => { vals[Math.round((tm / 1e9 - startSec) / stepSec)] = s.values[i]; });
  for (let i = 0; i < vals.length; i++) if (vals[i] === undefined) vals[i] = null;
  return traceMomentValue(vals, startSec, stepSec, startNs, endNs);
}

/** SAF — `midNs`in `times` üzerindeki kesirli indeksi (aralık dışı: undefined). */
export function markIndex(times: number[], midNs: number): number | undefined {
  if (times.length < 2 || midNs < times[0] || midNs > times[times.length - 1]) return undefined;
  for (let i = 1; i < times.length; i++) {
    if (midNs <= times[i]) return i - 1 + (midNs - times[i - 1]) / (times[i] - times[i - 1] || 1);
  }
  return undefined;
}

// ── Hücre durumu ─────────────────────────────────────────────────────────

export type RtCellState =
  | { kind: 'loading' }
  /** Bu runtime'ın bu sinyal için çözülen karşılığı yok → "—". */
  | { kind: 'none' }
  /** Sinyal çözüldü ama trace anında örnek yok / Remote Cluster yok → ev "—" işareti + neden. */
  | { kind: 'nodata'; reason?: string }
  | {
    kind: 'ok';
    value: number;
    ref?: number | null;
    extra?: number | null;
    series: (number | null)[];
    /** Trace anının (orta) kesirli indeksi `series` üzerinde. */
    markAt?: number;
    level: MetricLevel;
    source: RuntimeSourceKind;
    metrics: string[];
    label?: string;
  };

/** SAF — seviye: oran (0..1) ya da yüzde eşiğine göre. */
function levelPct(pct: number | null, warn?: number, crit?: number): MetricLevel {
  if (pct == null || !Number.isFinite(pct)) return 'none';
  if (crit && crit > 0 && pct >= crit) return 'err';
  if (warn && warn > 0 && pct >= warn) return 'warn';
  return 'none';
}

/** SAF — hücrenin seviyesi (renk YALNIZ sapmada). Heap: limite oran
 *  (runtime_alerts heapRaw eşikleri, yoksa %70 / %90). GC: gcShare eşikleri
 *  (yoksa renksiz). DB: havuz dolu (aktif ≥ max) kritik, bekleyen > 0 uyarı. */
export function rtLevel(which: RtCell, v: number, ref: number | null | undefined, extra: number | null | undefined, alerts?: RuntimeAlertConfig): MetricLevel {
  if (which === 'heap') {
    if (!ref || !(ref > 0)) return 'none';
    return levelPct((v / ref) * 100, alerts?.heapRawWarnPct || 70, alerts?.heapRawCritPct || 90);
  }
  if (which === 'gc') return levelPct(v * 100, alerts?.gcShareWarnPct, alerts?.gcShareCritPct);
  if (ref && ref > 0 && v >= ref) return 'err';
  if (extra && extra > 0) return 'warn';
  return 'none';
}

/** SAF — ok hücresinin metni + ipucu. Kaynak yalnız ipucunda (ev etiketi). */
export function rtCellText(which: RtCell, st: Extract<RtCellState, { kind: 'ok' }>, lang: Lang): { text: string; tip: string } {
  const src = RUNTIME_SOURCE_LABEL[st.source];
  const v = st.value;
  if (which === 'heap') {
    const used = fmtBytesTr(v, lang);
    if (st.ref && st.ref > 0) return { text: fmtPct(v / st.ref, lang), tip: tf('trm.tip.heapLim', lang, { v: used, l: fmtBytesTr(st.ref, lang), s: src }) };
    // Hücre dar (116 px + sparkline): ≥100 birimde ondalık atılır ("852 MiB"); tam değer ipucunda.
    return { text: used.replace(/^(\d{3,})[.,]\d+/, '$1'), tip: tf('trm.tip.heap', lang, { v: used, s: src }) };
  }
  if (which === 'gc') {
    const text = v > 0 && v < 0.005 ? t('trm.lt1', lang) : fmtPct(v, lang);
    return { text, tip: tf('trm.tip.gc', lang, { v: text, s: src }) };
  }
  const n = count(Math.round(v), lang);
  const base = st.ref && st.ref > 0 ? `${n}/${count(Math.round(st.ref), lang)}` : n;
  // Bekleyen sayısı hücreye sığmaz (116 px + sparkline): ipucunda; renk (uyarı) zaten söyler.
  const pend = st.extra && st.extra > 0 ? Math.round(st.extra) : 0;
  const tip = tf('trm.tip.db', lang, { v: base, p: count(pend, lang), s: src }) + (st.label ? ` · ${st.label}` : '');
  return { text: base, tip };
}

/** SAF — ok dışı hücre ipucu. */
export function rtStateTip(st: Exclude<RtCellState, { kind: 'ok' }>, lang: Lang): string {
  switch (st.kind) {
    case 'loading': return t('dataTable.state.loading', lang);
    case 'none': return t('trm.tip.none', lang);
    case 'nodata': return st.reason || t('trm.tip.nodata', lang);
  }
}

/** SAF — kaynak sınıfı (ev etiketleri: "Micrometer · VM", "Thanos JMX" …). */
export function rtSource(metrics: string[], family: 'profile' | 'jmx'): RuntimeSourceKind {
  return family === 'jmx' ? 'jmx' : runtimeSourceKind(metrics);
}

/** SAF — varsayılan görünüm: URL açıkça Kaynak demediyse ve en az bir pod'un
 *  servisinde / iş yükünde runtime sinyali çözüldüyse Runtime. Hiçbiri
 *  çözülmediyse URL ne derse desin Kaynak (denetim gizli). */
export function effectiveView(urlView: TraceMetricsView, resolvedAny: boolean): TraceMetricsView {
  return resolvedAny && urlView === 'runtime' ? 'runtime' : 'res';
}

// ── Uçuş sınırı ──────────────────────────────────────────────────────────

export type QueryPhase = 'idle' | 'pending' | 'settled';

/** SAF — sekmenin uçuş sınırı (chunksToEnable emsali): bitmiş / uçuştaki
 *  sorgular açık kalır, yeni sorgu yalnız uçuştaki sayısı `max`ın altındayken
 *  sırayla açılır. `want` false olan hiç açılmaz. */
export function boundedEnable(want: boolean[], phases: QueryPhase[], max: number): boolean[] {
  let inflight = phases.filter((p, i) => want[i] && p === 'pending').length;
  return want.map((w, i) => {
    if (!w) return false;
    if (phases[i] !== 'idle') return true;
    if (inflight >= max) return false;
    inflight++;
    return true;
  });
}
