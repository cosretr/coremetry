// oracleFunctionOps — v0.10.1003 (kuyruk: "operasyon adını trace sayfasında
// göster"). Span'lerin taşıdığı FUNCTION_CODE değerini Oracle hata tablosundaki
// OPERASYON ADINA çevirir (TRANSFER_CONFIRM_SERVICE gibi) — ad
// trace'lerde yok, köprü fonksiyon kodu (GET /api/oracle/function-codes).
//
// SAF çekirdek: span'lerden kod toplama + sözlükten ad çözme. Anahtar YAZIMI
// span'de görülen hâliyle saklanır: Traces süzgeci harf duyarlı, "bu
// operasyonun diğer trace'leri" linki span'in gerçekten taşıdığı anahtarla
// kurulmalı.

import type { BusinessCodeKind, LogRow, OracleFunctionCodesResponse, SpanRow, TraceHeaderCode } from '@/lib/types';
import { ENTRY_SPAN_KINDS } from '@/lib/entrySpans';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

// v0.10.2525 — fonksiyon / kanal kodlarının span'lerden seçimi (kod biçimi
// denetimi, kök → giriş → kalan sıra) SUNUCUDA: GET /api/traces/{id}
// headerCodes (Go trace_header_codes.go, traceBizCode). Önyüzde kopya kural yok.

/** Span attribute'unda fonksiyon kodunu taşıyan anahtar yazımları (terfi kolonuyla aynı ikili). */
export const FUNCTION_CODE_KEYS = ['FUNCTION_CODE', 'function_code'] as const;

/** v0.10.1497 — kanal kodu anahtar yazımları (span'de görüldüğü gibi). */
export const CHANNEL_CODE_KEYS = ['CHANNEL_CODE', 'channel_code', 'channel.code'] as const;

/** v0.10.2525 — attribute anahtarı bir iş kodu (fonksiyon / kanal) yazımı mı; değilse null. */
export function businessCodeKindOfKey(key: string): BusinessCodeKind | null {
  if ((FUNCTION_CODE_KEYS as readonly string[]).includes(key)) return 'function';
  if ((CHANNEL_CODE_KEYS as readonly string[]).includes(key)) return 'channel';
  return null;
}

/**
 * v0.10.2525 — Traces listesi: görünen SAYFADAKİ iş kodu kolonlarının tekil
 * değerleri (tür başına, ilk görülme sırasıyla). Sözlük adları bu listeyle
 * tek toplu çözümde istenir; satır başına istek yok.
 */
export function pageBusinessCodes(
  rows: readonly { extras?: Record<string, string> | null }[],
  cols: readonly string[],
): Record<BusinessCodeKind, string[]> {
  const out: Record<BusinessCodeKind, string[]> = { function: [], channel: [] };
  const seen = new Set<string>();
  const biz = cols.map(c => [c, businessCodeKindOfKey(c)] as const).filter(([, k]) => k !== null);
  if (biz.length === 0) return out;
  for (const r of rows) {
    for (const [col, kind] of biz) {
      const v = (r.extras?.[col] ?? '').trim();
      if (!v || seen.has(`${kind}\u0000${v}`)) continue;
      seen.add(`${kind}\u0000${v}`);
      out[kind!].push(v);
    }
  }
  return out;
}

export interface TraceOracleOperation {
  key: string;
  code: string;
  /** En çok satırlı operasyon adı. */
  operation: string;
  /** Aynı koda bağlı DİĞER operasyon adları (ops[1..]). */
  others: string[];
  /** Koda bağlı toplam operasyon adı sayısı (ops kesilmiş olabilir). */
  total: number;
}

/** Kodları sözlükten ada çevirir; sözlükte olmayan kod sonuç ÜRETMEZ (uydurma ad yok). */
export function traceOracleOperations(codes: readonly TraceHeaderCode[], dict: OracleFunctionCodesResponse | null | undefined): TraceOracleOperation[] {
  if (!dict?.enabled) return [];
  const out: TraceOracleOperation[] = [];
  for (const c of codes) {
    const e = dict.codes?.[c.code];
    if (!e || !e.ops?.length) continue;
    out.push({ key: c.key, code: c.code, operation: e.ops[0], others: e.ops.slice(1), total: Math.max(e.total, e.ops.length) });
  }
  return out;
}

/** Çipin ipucu metni: adın nereden geldiğini ve tek olmadığını dürüstçe söyler.
 *  v0.10.1329 — yalnız SÖZLÜK yedeğinde çizilir: metin bunun bir tahmin olduğunu
 *  (trace'in kendi Oracle satırı yok) ve aday listesini açıkça söyler. */
export function oracleOperationTitle(o: TraceOracleOperation, lang: Lang = currentLang()): string {
  const base = tf('ui.g.sourceTheFunctionCodeDictionary', lang, { a: o.key, b: o.code });
  if (o.total <= 1) return `${base}${t('ui.g.clickOtherTracesWithThis', lang)}`;
  const names = [o.operation, ...o.others].join(', ');
  const more = o.total > 1 + o.others.length ? tf('ui.g.more', lang, { n: o.total - 1 - o.others.length }) : '';
  return `${base}${tf('ui.g.thisCodeIsSeenIn', lang, { n: o.total, l: names, m: more })}${t('ui.g.clickOtherTracesWithThis', lang)}`;
}

// functionCodeLabel / functionCodeTitle — endpoint "Break down by function_code"
// tablosunda kodun yanında Oracle operasyon adı ("CLM0001 · CUSTOMER_…").
// Sözlük yoksa (başka boyut, kaynak yok) ya da kod sözlükte değilse değer
// AYNEN döner — ad uydurulmaz.
export function functionCodeLabel(value: string, dict: OracleFunctionCodesResponse | null | undefined): string {
  return value + functionCodeOpSuffix(value, dict);
}
/** v0.10.2525 — functionCodeLabel'ın kod SONRASI kısmı (" · OP (+N)"; yoksa ''):
 *  kod iş kodları sözlüğü adıyla (BusinessCode) çizilirken Oracle adı ardına eklenir. */
export function functionCodeOpSuffix(value: string, dict: OracleFunctionCodesResponse | null | undefined): string {
  const e = dict?.enabled ? dict.codes?.[value] : undefined;
  if (!e?.ops?.length) return '';
  return ` · ${e.ops[0]}${e.total > 1 ? ` (+${e.total - 1})` : ''}`;
}
export function functionCodeTitle(value: string, dict: OracleFunctionCodesResponse | null | undefined, lang: Lang = currentLang()): string {
  const e = dict?.enabled ? dict.codes?.[value] : undefined;
  if (!e?.ops?.length) return value;
  const more = e.total > e.ops.length ? tf('ui.g.more', lang, { n: e.total - e.ops.length }) : '';
  return tf('ui.g.oracleOperation', lang, { a: value, b: e.ops.join(', '), c: more });
}

// ── v0.10.1329 (operatör-bildirimli) — KESİN kaynak önce ───────────────────
// Trace 6008dded… kökü POST …/directCreditPreApproval, kendi Oracle satırı
// LOAN_…_APPLICATIONTRX_DIRECT_CREDIT_PRE_APPROVAL_REST diyor; çip ise
// "Operasyon: LOAN_…_APPLICATIONINQ_CREDIT_PRODUCT_INFORMATION_REST (+15)"
// gösteriyordu. Kök neden: çip YALNIZ fonksiyon kodu sözlüğünü okuyordu —
// kodun bankanın tamamında son 7 günde EN ÇOK satırlı operasyonu (1:n
// ilişkinin tahmini) "bu trace'in operasyonu" gibi sunuluyordu; trace'in
// kendi Oracle satırları (/api/oracle/errors?trace_id=) hiç sorulmuyordu.
//
// Öncelik (backend ikizi: internal/api/explain_trace_operation.go
// pickMainOperation — sözlük HARİÇ aynı sıra):
//   (a) oracle — bu trace'in Oracle hata satırlarındaki tekil operation.code.
//       Ana operasyon: satırı kök servisin span'ine bağlı olan → en çok satırlı
//       → en erken satır. "+N" = BU trace'teki diğer gerçek operasyonlar.
//   (b) span — kök span'in, sonra giriş (server/consumer) span'lerinin, sonra
//       herhangi bir span'in operasyon attribute'u.
//   (c) dictionary — bugünkü sözlük yolu, ama ETİKETİYLE: kesin değil, aday
//       sayısı görünür ("Operasyon (fonksiyon kodundan, N aday): X").

/** Span attribute'unda operasyon kodunu taşıyan anahtar yazımları (öncelik sırasıyla). */
export const OPERATION_CODE_KEYS = ['operation.code', 'OPERATION_CODE', 'operation_code'] as const;

/** Oracle satırının (LogRow ikizi, origin 'oracle') seçicinin okuduğu alanları. */
export type OracleOpRow = Pick<LogRow, 'attributes' | 'spanId' | 'timestamp'>;
type OpSpan = Pick<SpanRow, 'spanId' | 'parentSpanId' | 'serviceName' | 'kind' | 'startTime' | 'attributes'>;

export type TraceOperationPick =
  | { source: 'oracle'; main: string; others: string[]; rows: number }
  | { source: 'span'; main: string; others: string[]; key: string; where: 'root' | 'entry' | 'span' }
  | { source: 'dictionary'; candidates: TraceOracleOperation[] };

/** Kök span: parent'ı olmayan; yoksa en erken başlayan (backend traceRootSpan ile aynı kural). */
function rootSpanOf<T extends Pick<SpanRow, 'parentSpanId' | 'startTime'>>(spans: T[]): T | undefined {
  let root: T | undefined;
  for (const s of spans) {
    if (!s.parentSpanId) return s;
    if (!root || s.startTime < root.startTime) root = s;
  }
  return root;
}

const isEntryKind = (k: string) => (ENTRY_SPAN_KINDS as readonly string[]).includes((k ?? '').toLowerCase());

function spanOperationCode(s: Pick<SpanRow, 'attributes'>): { key: string; code: string } | null {
  for (const key of OPERATION_CODE_KEYS) {
    const code = (s.attributes?.[key] ?? '').trim();
    if (code) return { key, code };
  }
  return null;
}

/** (a) + (b): kesin kaynaklar. Sözlüğe dokunmaz; ikisi de yoksa null. */
export function exactTraceOperation(
  oracleRows: OracleOpRow[] | null | undefined,
  spans: OpSpan[] | null | undefined,
): Exclude<TraceOperationPick, { source: 'dictionary' }> | null {
  const sp = spans ?? [];
  const root = rootSpanOf(sp);
  // (a) Oracle satırları.
  const rootSvcSpans = new Set(sp.filter(s => root && s.serviceName === root.serviceName && s.spanId).map(s => s.spanId));
  const groups = new Map<string, { op: string; rows: number; first: number; rootLinked: boolean }>();
  let total = 0;
  for (const r of oracleRows ?? []) {
    const op = (r.attributes?.['operation.code'] ?? '').trim();
    if (!op) continue;
    total++;
    const g = groups.get(op) ?? { op, rows: 0, first: Number.POSITIVE_INFINITY, rootLinked: false };
    g.rows++;
    if (r.timestamp < g.first) g.first = r.timestamp;
    if (r.spanId && rootSvcSpans.has(r.spanId)) g.rootLinked = true;
    groups.set(op, g);
  }
  if (groups.size > 0) {
    const ranked = [...groups.values()].sort((a, b) =>
      Number(b.rootLinked) - Number(a.rootLinked) || b.rows - a.rows || a.first - b.first || (a.op < b.op ? -1 : a.op > b.op ? 1 : 0));
    return { source: 'oracle', main: ranked[0].op, others: ranked.slice(1).map(g => g.op), rows: total };
  }
  // (b) Span attribute'u: kök → giriş span'leri → herhangi bir span (zaman sırasıyla).
  const ordered = [...sp].sort((a, b) => a.startTime - b.startTime);
  const tiers: { where: 'root' | 'entry' | 'span'; list: OpSpan[] }[] = [
    { where: 'root', list: root ? [root] : [] },
    { where: 'entry', list: ordered.filter(s => isEntryKind(s.kind)) },
    { where: 'span', list: ordered },
  ];
  for (const t of tiers) {
    for (const s of t.list) {
      const hit = spanOperationCode(s);
      if (!hit) continue;
      const others: string[] = [];
      for (const o of ordered) {
        const c = spanOperationCode(o)?.code;
        if (c && c !== hit.code && !others.includes(c)) others.push(c);
      }
      return { source: 'span', main: hit.code, others, key: hit.key, where: t.where };
    }
  }
  return null;
}

/** Tam öncelik zinciri: kesin kaynak yoksa etiketli sözlük adayları; hiçbiri yoksa null. */
export function pickTraceOperation(
  oracleRows: OracleOpRow[] | null | undefined,
  spans: OpSpan[] | null | undefined,
  functionCodes: readonly TraceHeaderCode[] | null | undefined, // v0.10.2525 — sunucu headerCodes.functionCodes
  dict: OracleFunctionCodesResponse | null | undefined,
): TraceOperationPick | null {
  const exact = exactTraceOperation(oracleRows, spans);
  if (exact) return exact;
  const candidates = traceOracleOperations(functionCodes ?? [], dict);
  return candidates.length > 0 ? { source: 'dictionary', candidates } : null;
}

/** Kesin kaynağın ipucu/aria metni: adın NEREDEN geldiğini söyler. */
export function exactOperationTitle(p: Exclude<TraceOperationPick, { source: 'dictionary' }>, lang: Lang = currentLang()): string {
  const others = p.others.length > 0 ? tf('ui.g.otherOperationsInThisTrace', lang, { l: p.others.join(', ') }) : '';
  if (p.source === 'oracle') {
    return tf('ui.g.sourceThisTracesOwnOracle', lang, { a: p.rows, b: others });
  }
  const where = p.where === 'root' ? t('ui.g.rootSpan', lang) : p.where === 'entry' ? t('ui.g.entrySpan', lang) : 'span';
  return tf('ui.g.sourceAttributeCertain', lang, { a: where, b: p.key, c: others });
}

/** Sözlük adayının ipucu hücresi — tahmin olduğu ve kaç aday olduğu yazının içinde.
 *  v0.10.1514: uzun "Operasyon (fonksiyon kodundan, N aday):" etiketinin yerine
 *  kimlik çipinin amber hücresi; kaynağın uzun hâli oracleOperationTitle ipucunda. */
export function dictionaryOperationHint(o: TraceOracleOperation, lang: Lang): string {
  return tf(o.total === 1 ? 'ui.g.estimateOneCandidate' : 'ui.g.estimateCandidates', lang, { n: o.total });
}
