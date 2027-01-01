// problemTraces — Problem detayının grafiğinin altındaki "ilgili bütün trace'ler"
// bağlantısı, SAF. Tür → soru: hata → hatalı trace'ler, yavaşlık → yavaş
// trace'ler, DB → o veritabanının trace'leri, diğer servis Problem'i → aralıktaki
// trace'ler. Trace'i olmayan özne (sunucu, disk, dış kaynak, izleyici, Coremetry'nin
// kendisi) → null: boş açılan bir liste "trace yok" diye okunurdu.
// Adres üreticileri lib/pivotHref ve dbHealthPivots; burada yalnız süzgeç seçilir.
import type { Problem, ProblemStandard, PromotedSourceEvent } from '@/lib/types';
import { encodeFilters } from '@/lib/urlState';
import { allEnvsHref, dbTracesHref, operationTracesHref, stmtIdentityTracesHref, tracesPivotHref } from '@/lib/pivotHref';
import { endpointIdentityFilter } from '@/pages/endpoints/links';
import { parseDbSubject, subjectKind } from '@/lib/problemSubject';
import { duration } from '@/lib/format/duration';
import type { Lang } from '@/lib/i18n';
import type { PlainWhat } from './alertDetailBoxes';
import { isProblemLive, SVC_SLOWDOWN_COLLAPSE_RULE_NAME } from './alertMetricSeries';
import { isTraceAnomalyKind } from './anomalyDetail';
import { dbHealthPivots } from './dbHealthPivots';
import { mainRedSignal, problemEndpoint } from './problemRedScope';
import { latencyThresholdMs } from './slowTracesHref';
import { SVC_SLOWDOWN_DEFAULT_MIN_P99_MS, isSvcSlowdownRule } from './svcSlowdownPivots';

type Win = { fromNs: number; toNs: number };

export interface ProblemTraces {
  /** Etiket: pd.traces.<kind>. */
  kind: 'errors' | 'slow' | 'db' | 'window';
  href: string;
  /** Süzgecin daralttığı operasyon. */
  op?: string;
  /** Yavaş trace alt sınırı (ms). */
  minMs?: number;
}

// Öznesi trace göndermeyen kurallar (Go bubbleNonePrefixes'in özne kısmı).
// db-capacity: receiver örneği hiçbir span'de geçmez. iis-pool: havuz bir servise
// eşlenemezse satır sunucunun servisini taşır, ayırt edilemez.
const NO_TRACES = ['host-disk', 'host-service', 'iis-pool', 'db-capacity:', 'monitor:', 'self-'];
// Tek servise ait olmayan hata Problem'leri: özne bilerek boş, soru bütün servisler.
const FLEET_ERRORS = ['exception-storm', 'exception:shared-dependency'];

const hasPrefix = (id: string, xs: readonly string[]) => xs.some(x => id.startsWith(x));

// Dedektör, ML ve yeni motor satırı: threshold olağan (medyan) değerdir, sınır değil.
// Alt sınır yapılırsa normal istekler de "yavaş" diye listelenir (mailSlow ikizi, problem_mail.go).
const BASELINE_THRESHOLD = ['anomaly', 'pm:', 'svc-slowdown'];

/** SAF: gerçek kural eşiği (ms); olağan değer taşıyan satırda undefined. */
function ruleLimitMs(p: Pick<Problem, 'ruleId' | 'metric' | 'threshold'>): number | undefined {
  return hasPrefix(p.ruleId ?? '', BASELINE_THRESHOLD) ? undefined : latencyThresholdMs(p) ?? undefined;
}

/** SAF: Problem penceresi; gelecek taşmaz (açık Problem şu ana kadar). */
export function problemTracesWindow(p: Pick<Problem, 'status' | 'resolvedAt'>, win: Win, nowNs: number = Date.now() * 1e6): Win {
  return { fromNs: win.fromNs, toNs: isProblemLive(p) ? nowNs : Math.min(win.toNs, nowNs) };
}

/** SAF: Problem → ilgili bütün trace'ler; trace'i olmayan öznede null. */
export function problemTraces(
  p: Pick<Problem, 'ruleId' | 'service' | 'kind' | 'metric' | 'threshold'> & Partial<Pick<Problem, 'ruleName' | 'description'>>,
  window: Win,
  ctx: {
    std?: ProblemStandard | null;
    plain?: Pick<PlainWhat, 'signal'> | null;
    /** Terfi Problem'inin kaynak olayı (desen = span adı). */
    source?: PromotedSourceEvent | null;
    /** Yaygın yavaşlamanın ayardaki operasyon tabanı (ms). */
    slowMinMs?: number | null;
  } = {},
): ProblemTraces | null {
  const made = build(p, window, ctx);
  // Problem ortam taşımaz ve grafiği bütün ortamları çizer: /traces'in hatırladığı
  // ortam seçimi bu listeyi sessizce daraltmamalı.
  return made && { ...made, href: allEnvsHref(made.href) };
}

function build(p: Parameters<typeof problemTraces>[0], window: Win, ctx: NonNullable<Parameters<typeof problemTraces>[2]>): ProblemTraces | null {
  const id = p.ruleId ?? '';
  const metric = p.metric ?? '';
  if (hasPrefix(id, NO_TRACES)) return null;
  const db = dbHealthPivots(id, window);
  if (db) return { kind: 'db', href: db.tracesHref };

  const thr = ruleLimitMs(p);
  const subject = subjectKind(p.service, p.kind);
  if (subject === 'db') {
    // Yavaş ifade ve DB ifadesi kuralı: özne db.name taşır (örnek adı değil).
    const ref = id === 'db-slow-stmt' || metric.startsWith('db_stmt_') ? parseDbSubject(p.service) : null;
    if (!ref) return null;
    const href = dbTracesHref({ window, system: ref.system, instance: 'unknown', dbName: ref.instance, minMs: thr });
    return { kind: thr ? 'slow' : 'db', href, minMs: thr };
  }
  if (subject !== 'service') return null;
  if (!p.service) {
    return hasPrefix(id, FLEET_ERRORS) ? { kind: 'errors', href: tracesPivotHref({ window, hasError: true }) } : null;
  }
  const stmt = /^db-statement:(.+)$/.exec(p.service);
  if (stmt) return { kind: 'window', href: stmtIdentityTracesHref({ window, hash: stmt[1] }) };

  const service = p.service;
  const src = ctx.source;
  if (src && isTraceAnomalyKind(src.kind) && src.pattern) {
    const errors = src.kind === 'trace_op';
    return { kind: errors ? 'errors' : 'slow', op: src.pattern,
      href: operationTracesHref({ window, service, operation: src.pattern, hasError: errors || undefined }) };
  }

  // Operatörün VictoriaMetrics kuralı: sinyal serbest metrik adından tahmin edilmez.
  const signal = metric.startsWith('vm:') || p.ruleName === SVC_SLOWDOWN_COLLAPSE_RULE_NAME ? null
    : id.startsWith('exception') ? 'errors'
      : mainRedSignal(p, ctx.std, ctx.plain ?? null);
  // Yöntem + yol span'de http.method + http.route; RPC etiketi span adı değil, süzülmez.
  const ep = problemEndpoint(p, ctx.std);
  const route = ep && !ep.entry ? ep : null;
  const filters = route ? encodeFilters([
    endpointIdentityFilter({ service, path: route.path }),
    ...(route.method ? [{ k: 'http.method', op: '=' as const, v: [route.method] }] : []),
  ]) : undefined;
  const op = route ? [route.method, route.path].filter(Boolean).join(' ') : undefined;
  const base = { window, service, filters, rootOnly: false };
  if (signal === 'errors') return { kind: 'errors', op, href: tracesPivotHref({ ...base, hasError: true }) };
  if (signal === 'latency') {
    const min = isSvcSlowdownRule(id) ? (ctx.slowMinMs && ctx.slowMinMs > 0 ? ctx.slowMinMs : SVC_SLOWDOWN_DEFAULT_MIN_P99_MS) : thr;
    const minMs = min === undefined ? undefined : Math.round(min);
    // Alt sınır yoksa en yavaş önce.
    return { kind: 'slow', op, minMs, href: tracesPivotHref({ ...base, minMs, sort: minMs === undefined ? 'duration' : undefined }) };
  }
  return { kind: 'window', op, href: tracesPivotHref(base) };
}

/** SAF: bağlantının yanındaki kapsam ("POST /pay · ≥ 3 sn"); yoksa ''. */
export function problemTracesScope(l: Pick<ProblemTraces, 'op' | 'minMs'>, lang: Lang): string {
  return [l.op, l.minMs ? `≥ ${duration(l.minMs, lang)}` : ''].filter(Boolean).join(' · ');
}
