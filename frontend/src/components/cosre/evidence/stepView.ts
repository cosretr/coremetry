// stepView — CoSRE v2 araç seti dilim 5 (docs/cosre/tools-audit.md G4/Q6/Q9;
// mockup onayı 2026-10-31). Asistan mesajının parçalarından adım kartlarının
// SAF görünüm modeli:
//   • dynamic-tool (s<i>) → kart sırası, argümanlar, ham çıktı (önizleme satırları);
//   • data-tool-result (aynı s<i>) → kind (text | evidence | error | skipped),
//     kaynak / satır / seri / env / kısaltma etiketleri, evidence.query, page_url;
//   • data-stop → listenin altındaki tek satır.
// v1 ChatBubble / toChatTurn'e dokunmaz; parçalar protocol.ts ayrıştırıcılarından.
// Önizleme satırları yalnız bilinen v2 araçlarının JSON gövdesinden (≤3);
// page_url yoksa satırın href'i YOK (tıklanmaz görünür).
import type { ChatTurn, CosreStepContract, CosreStepSignal, CosreStepState, CosreStop, CosreStopReason, CosreToolResult, CosreToolResultKind } from '@/lib/types';
import { isDeadlineError, summarizeSteps } from '@/components/ai/toolSteps';
import { parseDataStepState, parseDataStop, parseDataToolResult } from '@/lib/cosre/protocol';
import { stepIndex } from '@/lib/cosre/toChatTurn';
import type { CosreUIMessage } from '@/lib/cosre/resetReducer';
import { serviceHref } from '@/lib/serviceHref';
import { mlEventHref } from '@/lib/anomalyHref';
import { SIGNAL_KINDS, signalKindOf, type SignalKind } from '@/lib/signalKind';
import { tf } from '@/lib/i18n';
import { COSRE_LANG } from '@/components/ai/capabilityHints';
import { EVIDENCE_STRINGS as T, PAGE_LABEL_DEFAULT, PAGE_LABELS, SKIP_REASON_LABELS, STOP_LABELS, TOOL_TITLES } from './strings';

type Part = CosreUIMessage['parts'][number];
type Rec = Record<string, unknown>;
const rec = (v: unknown): Rec => (typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Rec) : {});
const str = (v: unknown): string | undefined => (typeof v === 'string' && v !== '' ? v : undefined);
const num = (v: unknown): number | undefined => (typeof v === 'number' && Number.isFinite(v) ? v : undefined);
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);

export type StepKind = CosreToolResultKind | 'running';

export interface StepTag { label: string; warn?: boolean }
export interface PreviewColumn { label: string; numeric?: boolean }
// v0.10.1875 — signal: hücre sinyal türü rozetiyle çizilir (ikon + metin; ML anomali kartı).
export interface PreviewCell { text: string; bad?: boolean; mono?: boolean; signal?: SignalKind }
export interface PreviewRow { key: string; cells: PreviewCell[]; href?: string }
export interface StepPreview { columns: PreviewColumn[]; rows: PreviewRow[]; more: number; moreUnknown?: boolean }

export interface StepView {
  id: string;
  i: number;
  tool: string;
  kind: StepKind;
  title: string;
  subtitle?: string;
  durationMs?: number;
  tags: StepTag[];
  query?: string;
  queryKind?: string;
  source?: string;
  reason?: string;
  errorText?: string;
  pageUrl?: string;
  pageLabel?: string;
  preview?: StepPreview;
  /** v0.10.1710 — araç argümanları tek satır ("Girdiler"); boş argüman → yok. */
  inputs?: string;
  /** v0.10.1710 — sunucunun ham önizlemesi ("Ham çıktı", kapalı, salt okunur). */
  raw?: string;
  /** v0.10.2363 (I1) — adım sözleşmesi: sıra, sinyal, tek satır sonuç, kanıt bloğu. */
  order?: number;
  signal?: CosreStepSignal;
  result?: string;
  evidenceRef?: string;
  /** v0.10.2368 (I2) — yönlendirme jetonu (Redis yoksa yok → menü çizilmez). */
  token?: string;
  /** Araçsız sözleşme adımı (S4 paketi): tek satır, açılmaz. */
  plain?: boolean;
  /** v0.10.2480 (D) — adım ama çağrı değil: kayıt tohumu / niyet sınıflandırma / plan. */
  nonCall?: boolean;
  /** v0.10.2480 (B) — bütçeden düşmeyen çağrı: kayıttan ya da aynı tur önbelleğinden. */
  served?: 'record' | 'cache';
  /** v0.10.2491 — inline akışın araç amaç satırı (lib/cosre/toolPurpose); block kipinde yok. */
  purpose?: string;
}

export interface StepsView {
  steps: StepView[];
  stop?: CosreStop;
  totalMs: number;
  /** v0.10.2363 (I1) — çalışan sözleşme adımının başlığı (katlı başlıkta canlı). */
  running?: string;
}

export const PREVIEW_MAX_ROWS = 3;

/** v0.10.2480 (D) — adım olarak görünen ama araç çağrısı olmayan sunucu adımları. */
const NON_CALL_TOOLS: ReadonlySet<string> = new Set(['intent_classify']);

// ── biçim (tr-TR) ──
const nf = (d: number) => new Intl.NumberFormat('tr-TR', { maximumFractionDigits: d, minimumFractionDigits: 0 });
export function fmtNumTR(v: number, digits = 1): string { return nf(digits).format(v); }
export function fmtPctTR(v: number): string { return `%${fmtNumTR(v, 1)}`; }
export function fmtMsTR(ms: number): string {
  if (ms < 1000) return `${fmtNumTR(Math.round(ms), 0)} ms`;
  return `${fmtNumTR(ms / 1000, 1)} sn`;
}

/** data-stop → listenin altındaki tek satır (neden · çağrı · tur · süre).
 *  v0.10.2480 — çağrı = harcanan hak; bütçe dışı (kayıttan / önbellek) ayrı. */
export function stopLine(s: CosreStop): string {
  const free = s.free ? ` (${tf('cosre.steps.free', COSRE_LANG, { n: s.free })})` : '';
  return `${STOP_LABELS[s.reason]} · ${T.calls(s.calls)}${free} · ${T.rounds(s.rounds)} · ${fmtMsTR(s.elapsed_ms)}`;
}

/** v0.10.2480 (D) — başlık sayaçları: çağrı = gerçek araç çağrısı (bitince
 *  data-stop'unkiyle AYNI sayı); kayıt tohumu, niyet sınıflandırma, plan ve
 *  atlanan adım çağrı değildir. */
export function stepCounts(v: StepsView): { calls: number; record: number; cache: number; skipped: number } {
  let calls = 0, record = 0, cache = 0, skipped = 0;
  for (const s of v.steps) {
    if (s.nonCall || s.plain || !s.tool) continue;
    if (s.served === 'record') record++;
    else if (s.served === 'cache') cache++;
    else if (s.kind === 'skipped') skipped++;
    else calls++;
  }
  return { calls: v.stop ? v.stop.calls : calls, record, cache, skipped };
}

/** "6 çağrı · 2 kayıttan · 1 atlandı" (sıfır olan parça yazılmaz; çağrı hep). */
export function stepsHeaderLabel(v: StepsView): string {
  const c = stepCounts(v);
  const parts = [tf('cosre.steps.calls', COSRE_LANG, { n: c.calls })];
  if (c.record) parts.push(tf('cosre.steps.fromRecord', COSRE_LANG, { n: c.record }));
  if (c.cache) parts.push(tf('cosre.steps.fromCache', COSRE_LANG, { n: c.cache }));
  if (c.skipped) parts.push(tf('cosre.steps.skipped', COSRE_LANG, { n: c.skipped }));
  return parts.join(' · ');
}

/** v0.10.2529 — inline akışın TEK özet satırı (neden hariç):
 *  "7 araç · bütçeden 1 çağrı (+1 bütçe dışı) · 1 kayıttan · 3 tur · 11,3 sn".
 *  Eskiden başlık sayaçları + stopLine yan yana yazılıyordu; çağrı ve süre iki
 *  kez çıkıyordu. Üstelik "N çağrı" = data-stop `calls` = modelin araç
 *  BÜTÇESİNDEN düşen hak (copilot_chat.go maxCalls-callsLeft): sunucunun ön
 *  topladığı adımlar, öneri / yapıştırılan kimlik turu (birden çok araç, tek
 *  hak) ve kayıttan / önbellekten karşılananlar düşmez → araç satırındaki
 *  toplamla tutmuyordu (7 araç / "1 çağrı"). Artık ilk sayı araç satırıyla
 *  AYNI toplam (görünen adım), bütçe kullanımı adıyla ayrı. */
export function summaryLine(v: StepsView): string {
  const c = stepCounts(v);
  const s = v.stop;
  const free = s?.free ? ` (${tf('cosre.steps.free', COSRE_LANG, { n: s.free })})` : '';
  const parts = [tf('cosre.steps.tools', COSRE_LANG, { n: v.steps.length })];
  if (s) parts.push(`${tf('cosre.steps.budgetCalls', COSRE_LANG, { n: s.calls })}${free}`);
  if (c.record) parts.push(tf('cosre.steps.fromRecord', COSRE_LANG, { n: c.record }));
  if (c.cache) parts.push(tf('cosre.steps.fromCache', COSRE_LANG, { n: c.cache }));
  if (c.skipped) parts.push(tf('cosre.steps.skipped', COSRE_LANG, { n: c.skipped }));
  if (s) parts.push(T.rounds(s.rounds));
  const elapsed = s?.elapsed_ms ?? v.totalMs;
  if (elapsed > 0) parts.push(fmtMsTR(elapsed));
  return parts.join(' · ');
}

/** v0.10.2553 — tavan nedenleri: bütçe ayrıntısı görünür satırda yalnız bunlarda ("sınıra yaklaşıldı"). */
const CAP_REASONS: ReadonlySet<CosreStopReason> = new Set<CosreStopReason>(['call_cap', 'round_cap', 'token_budget']);

/**
 * summaryShort — v0.10.2553 (operatör onayı 2026-12-04): özet satırının
 * GÖRÜNEN hâli "4 araç · 7 sn". Bütçe, tur, kayıttan / önbellekten / atlanan
 * sayıları ve durma nedeni ipucunda (summaryDetail) ve açılır listenin
 * altında; künye (data-stop) ve /ai Döngü sağlığı aynen.
 */
export function summaryShort(v: StepsView): string {
  const parts = [tf('cosre.steps.tools', COSRE_LANG, { n: v.steps.length })];
  const elapsed = v.stop?.elapsed_ms ?? v.totalMs;
  if (elapsed > 0) parts.push(fmtMsTR(elapsed));
  return parts.join(' · ');
}

/** summaryDetail — eski satırın TAMAMI + durma nedeni (ipucu ve liste altı; bilgi kaybı yok). */
export function summaryDetail(v: StepsView): string {
  const line = summaryLine(v);
  return v.stop ? `${line} · ${T.stopPrefix} ${STOP_LABELS[v.stop.reason]}` : line;
}

/**
 * stopNotice — görünen satırın durma eki: olağan bitişte ("cevap tamamlandı")
 * YOK; tavanda "sınıra yaklaşıldı (araç bütçesi doldu)"; süre / iptal / hata /
 * onay "Durdu: …".
 */
export function stopNotice(s: CosreStop | undefined): string {
  if (!s || s.reason === 'stop') return '';
  if (CAP_REASONS.has(s.reason)) return `${T.capNear} (${STOP_LABELS[s.reason]})`;
  return `${T.stopPrefix} ${STOP_LABELS[s.reason]}`;
}

/** v0.10.1710 — args nesnesi → `k=v · k=v` (string olduğu gibi, gerisi JSON); yoksa argsText. */
export function inputsLine(args: Rec, argsText: string | undefined): string | undefined {
  const keys = Object.keys(args);
  if (keys.length > 0) return keys.map(k => `${k}=${typeof args[k] === 'string' ? args[k] : JSON.stringify(args[k])}`).join(' · ');
  return argsText && argsText !== '{}' ? argsText : undefined;
}

export interface StopBadge { label: string; title: string; warn?: boolean }

/**
 * v0.10.1710 — v1 şeffaflık panelinin özet rozetleri (ön-yükleme / niyet /
 * bütçe aşıldı) data-stop satırına: aynı kural (toolSteps.summarizeSteps
 * yalnız ARAÇ adımlarında, isDeadlineError).
 */
export function stopBadges(turn: Pick<ChatTurn, 'stepDetails' | 'error' | 'pending'>, stop?: CosreStop): StopBadge[] {
  const tools = (turn.stepDetails ?? []).filter(d => !!d.tool);
  const sum = summarizeSteps(tools, !turn.pending);
  const out: StopBadge[] = [];
  if (sum.guided) out.push({ label: T.badgeGuided, title: T.badgeGuidedTitle });
  if (sum.intent) out.push({ label: T.badgeIntent, title: T.badgeIntentTitle });
  // v0.10.2480 (D) — "bütçe doldu" rozeti kalktı: durma satırı aynı şeyi nötr
  // ifadeyle zaten söylüyor ("araç bütçesi doldu"); ikinci uyarı rozeti yok.
  if (isDeadlineError(turn.error)) out.push({ label: T.badgeDeadline, title: turn.error ?? '', warn: true });
  return out;
}

/** Kaynak etiketi: tool-result source (kanıt zarfı) olduğu gibi; "vm" kısaltması açılır. */
function sourceLabel(s: string | undefined): string | undefined {
  if (!s) return undefined;
  return s === 'vm' ? 'VictoriaMetrics' : s;
}

/** query_kind → sorgu açılırının etiketi. */
export function queryKindLabel(k: string | undefined): string {
  switch (k) {
    case 'promql': return 'PromQL';
    case 'sql': return 'SQL';
    case 'lucene': case 'es': return 'ES';
    case 'summary': return 'özet';
    default: return 'sorgu';
  }
}

/** Hata metni: mcp.ToolErrorJSON {error, hint, detail} ya da düz metin. */
export function errorMessage(raw: string | undefined): string | undefined {
  if (!raw) return undefined;
  try {
    const e = rec(JSON.parse(raw));
    const msg = str(e.detail) ?? str(e.hint) ?? str(e.error);
    if (msg) return msg;
  } catch { /* düz metin */ }
  return raw;
}

export function skipReasonText(r: string | undefined): string | undefined {
  if (!r) return undefined;
  return SKIP_REASON_LABELS[r] ?? r;
}

function parseJSON(s: string | undefined): Rec | undefined {
  if (!s) return undefined;
  try {
    const v = JSON.parse(s);
    return typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Rec) : undefined;
  } catch {
    return undefined;
  }
}

/** Argümanlardan kısa alt başlık (bilinen araçlar; gerisi servis). */
export function subtitleFor(tool: string, args: Rec, body: Rec | undefined): string | undefined {
  const svc = str(args.service) ?? str(body?.service);
  const nSvcs = arr(args.services).length;
  const scope = svc ?? (nSvcs > 0 ? `${nSvcs} servis` : undefined);
  const parts: (string | undefined)[] = [];
  switch (tool) {
    case 'endpoint_metrics':
      parts.push(svc, str(args.route) ?? str(body?.route) ?? 'en yoğun 10 rota');
      break;
    case 'find_traces':
      parts.push(scope, str(args.operation), args.status === 'error' ? 'hatalı' : undefined, args.sort_by === 'slowest' ? 'en yavaş' : undefined);
      break;
    case 'list_my_services':
      parts.push(str(args.team) ?? str(body?.team), num(body?.matched_services) !== undefined ? `${num(body?.matched_services)} servis` : undefined);
      break;
    case 'search_logs':
      parts.push(scope, str(args.words) ? `“${str(args.words)}”` : undefined, str(args.severity));
      break;
    default:
      parts.push(scope);
  }
  const out = parts.filter(Boolean).join(', ');
  return out || undefined;
}

/** endpoint_metrics satırının sayfa bağlantısı: page_url'nin `search`'ü o rota. */
function withSearch(pageUrl: string, route: string): string {
  const [path, qs = ''] = pageUrl.split('?');
  const q = new URLSearchParams(qs);
  q.set('search', route);
  return `${path}?${q.toString()}`;
}

/** Bilinen v2 aracının gövdesinden ≤3 önizleme satırı (SAF). page_url yoksa href yok. */
export function previewFor(tool: string, body: Rec | undefined, pageUrl: string | undefined): StepPreview | undefined {
  if (!body) return undefined;
  const hasMore = body.has_more === true || body.truncated === true;
  const make = (columns: PreviewColumn[], list: unknown[], row: (r: Rec, i: number) => PreviewRow | null): StepPreview | undefined => {
    const all = list.map(rec).map(row).filter((r): r is PreviewRow => r !== null);
    if (all.length === 0) return undefined;
    const rows = all.slice(0, PREVIEW_MAX_ROWS);
    return { columns, rows, more: all.length - rows.length, ...(hasMore ? { moreUnknown: true } : {}) };
  };
  switch (tool) {
    case 'endpoint_metrics': {
      const top = body.mode === 'top';
      const cols: PreviewColumn[] = [{ label: 'Rota' }, { label: 'istek/sn', numeric: true }, { label: '5xx', numeric: true }];
      if (!top) cols.push({ label: 'p95', numeric: true });
      return make(cols, arr(body.endpoints), r => {
        const route = str(r.route);
        if (!route) return null;
        const e = num(r.err5xx_pct), p95 = num(r.p95_ms);
        const cells: PreviewCell[] = [
          { text: str(r.method) ? `${str(r.method)} ${route}` : route, mono: true },
          { text: num(r.rps) !== undefined ? fmtNumTR(num(r.rps)!, 1) : '—' },
          { text: e !== undefined ? fmtPctTR(e) : '—', bad: e !== undefined && e >= 1 },
        ];
        if (!top) cells.push({ text: p95 !== undefined ? fmtMsTR(p95) : '—' });
        return { key: route, cells, ...(pageUrl ? { href: withSearch(pageUrl, route) } : {}) };
      });
    }
    case 'find_traces':
      return make([{ label: 'Kök operasyon' }, { label: 'süre', numeric: true }, { label: 'durum' }], arr(body.traces), r => {
        const id = str(r.id);
        if (!id) return null;
        const bad = r.error === true;
        return {
          key: id,
          cells: [
            { text: str(r.root_op) ?? id, mono: true },
            { text: num(r.ms) !== undefined ? fmtMsTR(num(r.ms)!) : '—' },
            { text: bad ? 'hata' : 'ok', bad },
          ],
          ...(pageUrl ? { href: `/trace/${encodeURIComponent(id)}` } : {}),
        };
      });
    case 'list_my_services':
      return make([{ label: 'Servis' }, { label: 'hata', numeric: true }, { label: 'p99', numeric: true }], arr(body.services), r => {
        const name = str(r.service);
        if (!name) return null;
        const e = num(r.error_rate_pct), p99 = num(r.p99_ms);
        return {
          key: name,
          cells: [
            { text: name, mono: true },
            { text: e !== undefined ? fmtPctTR(e) : '—', bad: e !== undefined && e >= 1 },
            { text: p99 !== undefined ? fmtMsTR(p99) : '—' },
          ],
          ...(pageUrl ? { href: serviceHref(name) } : {}),
        };
      });
    // v0.10.1875 (öğrenme döngüsü Faz 2 parti B, audit §7.3) — ML anomali
    // kartı: sinyal rozeti + SUNUCUNUN tek satır özeti (ml.ExplainSummary;
    // liste/detay/bildirimle aynı cümle; FE cümle kurmaz). Satır olayın
    // sayfasına gider. Özet yoksa (eski sunucu) servis · dedektör.
    case 'get_log_anomalies':
      return make([{ label: 'Sinyal' }, { label: 'Ne oluyor' }], arr(body.events), r => {
        const id = str(r.id);
        if (!id) return null;
        const kind = signalKindOf(str(r.detector) ?? '', str(r.signal));
        return {
          key: id,
          cells: [{ text: SIGNAL_KINDS[kind].label, signal: kind }, { text: str(r.summary) ?? `${str(r.service) ?? ''} · ${str(r.detector) ?? ''}` }],
          href: mlEventHref(id),
        };
      });
    case 'explain_ml_event': {
      const id = str(body.id);
      const summary = str(body.summary);
      if (!id || !summary) return undefined;
      const kind = signalKindOf(str(body.detector) ?? '', str(body.signal));
      return make([{ label: 'Sinyal' }, { label: 'Ne oluyor' }], [body], () => ({
        key: id, cells: [{ text: SIGNAL_KINDS[kind].label, signal: kind }, { text: summary }], href: mlEventHref(id),
      }));
    }
    default:
      return undefined;
  }
}

/** Etiketler: araç adı, kaynak, satır/seri, env, kısaltma. */
function tagsFor(tool: string, tr: CosreToolResult | undefined): StepTag[] {
  const tags: StepTag[] = [{ label: tool }];
  const src = sourceLabel(tr?.source);
  if (src) tags.push({ label: src });
  if (tr?.series !== undefined) tags.push({ label: T.seriesTag(tr.series) });
  else if (tr?.rows !== undefined) tags.push({ label: T.rowsTag(tr.rows) });
  if (tr?.env) tags.push({ label: T.envTag(tr.env) });
  if (tr?.truncated) tags.push({ label: T.truncated, warn: true });
  return tags;
}

interface ToolPartLike { toolCallId: string; toolName: string; state: string; input?: unknown; output?: unknown; errorText?: string }

/** Parçalar → adım kartları + durdurma satırı (SAF; bilinmeyen parça yok sayılır). */
export function stepsView(parts: readonly Part[]): StepsView {
  const results = new Map<string, CosreToolResult>();
  let stop: CosreStop | undefined;
  const tools: ToolPartLike[] = [];
  const contract = new Map<string, CosreStepContract>();
  for (const p of parts) {
    if (p.type === 'data-step') {
      const c = parseDataStepState(p as { type: string; id?: unknown; data?: unknown });
      if (c) contract.set(c.id, c);
    } else if (p.type === 'data-tool-result') {
      const tr = parseDataToolResult(p as { type: string; id?: unknown; data?: unknown });
      if (tr) results.set(tr.id, tr);
    } else if (p.type === 'data-stop') {
      stop = parseDataStop(p as { type: string; data?: unknown }) ?? stop;
    } else if (p.type === 'dynamic-tool') {
      tools.push(p as unknown as ToolPartLike);
    }
  }
  const steps: StepView[] = [];
  let totalMs = 0;
  for (const t of tools) {
    const i = stepIndex(t.toolCallId);
    if (i === undefined) continue;
    const tr = results.get(t.toolCallId);
    const out = rec(t.output);
    const input = rec(t.input);
    const args = rec(input.args);
    const body = parseJSON(str(out.preview));
    let kind: StepKind = tr?.kind ?? 'running';
    if (!tr) {
      if (t.state === 'output-error') kind = 'error';
      else if (t.state === 'output-available') kind = out.skipped === true ? 'skipped' : out.ok === false ? 'error' : 'text';
    }
    const durationMs = tr?.duration_ms ?? num(out.durationMs);
    if (durationMs !== undefined) totalMs += durationMs;
    const pageUrl = tr?.page_url;
    const view: StepView = {
      id: t.toolCallId, i, tool: t.toolName, kind,
      title: TOOL_TITLES[t.toolName] ?? t.toolName.replace(/_/g, ' '),
      tags: tagsFor(t.toolName, tr),
      ...(durationMs !== undefined ? { durationMs } : {}),
      ...(pageUrl ? { pageUrl, pageLabel: PAGE_LABELS[t.toolName] ?? PAGE_LABEL_DEFAULT } : {}),
    };
    const inputs = inputsLine(args, str(input.argsText));
    if (inputs) view.inputs = inputs;
    const raw = str(out.preview);
    if (raw) view.raw = raw;
    const served = out.served === 'record' || out.served === 'cache' ? out.served : undefined;
    if (served) view.served = served;
    if (out.context === true || NON_CALL_TOOLS.has(t.toolName)) view.nonCall = true;
    if (kind === 'skipped') view.reason = skipReasonText(tr?.reason ?? str(out.reason));
    // v0.10.2480 (D) — atlanan adım nedenini başlıkta söyler; ücretsiz çağrı kaynağını.
    const sub = kind === 'skipped' ? (view.reason ? `${T.skippedTitle} — ${view.reason}` : T.skippedTitle)
      : served ? tf(`cosre.steps.served.${served}`, COSRE_LANG)
        : subtitleFor(t.toolName, args, body);
    if (sub) view.subtitle = sub;
    if (kind === 'error') view.errorText = errorMessage(tr?.text ?? t.errorText ?? str(out.preview));
    if (tr?.query) { view.query = tr.query; view.queryKind = tr.query_kind; }
    if (tr?.source) view.source = sourceLabel(tr.source);
    if (kind === 'evidence' || kind === 'text') {
      const pv = previewFor(t.toolName, body, pageUrl);
      if (pv) view.preview = pv;
    }
    const c = contract.get(t.toolCallId);
    if (c) Object.assign(view, contractFields(c));
    steps.push(view);
  }
  if (contract.size === 0) return { steps, ...(stop ? { stop } : {}), totalMs };
  // v0.10.2363 (I1) — araçsız sözleşme adımları (S4 paketi) + sözleşme sırası.
  const seen = new Set(steps.map(s => s.id));
  for (const c of contract.values()) {
    if (seen.has(c.id)) continue;
    steps.push({ id: c.id, i: stepIndex(c.id) ?? 0, tool: '', kind: CONTRACT_KIND[c.state], title: c.title, tags: [], plain: true, ...contractFields(c) });
  }
  steps.sort((a, b) => (a.order ?? Number.MAX_SAFE_INTEGER) - (b.order ?? Number.MAX_SAFE_INTEGER));
  const running = [...contract.values()].filter(c => c.state === 'running').pop();
  return { steps, ...(stop ? { stop } : {}), totalMs, ...(running ? { running: running.title } : {}) };
}

const CONTRACT_KIND: Record<CosreStepState, StepKind> = { running: 'running', done: 'text', failed: 'error', skipped: 'skipped' };

function contractFields(c: CosreStepContract): Pick<StepView, 'order' | 'signal' | 'result' | 'evidenceRef' | 'token'> {
  return {
    order: c.order,
    ...(c.signal ? { signal: c.signal } : {}),
    ...(c.result ? { result: c.result } : {}),
    ...(c.evidenceRef ? { evidenceRef: c.evidenceRef } : {}),
    ...(c.token ? { token: c.token } : {}),
  };
}

/** v0.10.2368 (I2) — durdur-özetle jetonu: en son biten jetonlu adımınki (yoksa undefined → kontrol çizilmez). */
export function summarizeToken(v: StepsView): string | undefined {
  let best: StepView | undefined;
  for (const s of v.steps) {
    if (s.token && s.kind !== 'running' && (!best || (s.order ?? 0) >= (best.order ?? 0))) best = s;
  }
  return best?.token;
}
