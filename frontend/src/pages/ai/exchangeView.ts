// exchangeView.ts — v0.10.1153 (operatör, prod: "/ai her CoSRE etkileşimini
// göstermiyor"). /ai "CoSRE etkileşimleri" panelinin SAF görünüm modeli:
// kademe etiketi, LLM yok işareti, model/token/geri bildirim metinleri.

import type { AIExchange, AIExchangeCall, AIExchangeFeedbackFilter } from '@/lib/types';
import { fixed, compact } from '@/lib/format/number';
import { activeLang } from '@/lib/format/lang';
import { feedbackReasonLabel } from '@/lib/aiFeedbackReasons';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

/** Sunucunun kademe adları (Go: aisurface.Tier*, kapalı küme) → etiketin katalog anahtarı. */
const TIER_KEYS: Record<string, string> = {
  scope: 'ui.ai.tier.scope',
  wiki: 'ui.ai.tier.wiki',
  guided: 'ui.ai.tier.guided',
  drawer: 'ui.ai.tier.drawer',
  rag: 'ui.ai.tier.rag',
  intent: 'ui.ai.tier.intent',
  'doc-rows': 'ui.ai.tier.doc-rows',
  operation: 'ui.ai.tier.operation',
  memory: 'ui.ai.tier.memory', // v0.10.1289 — "bunu hatırla" (chat_memory.go)
  explain: 'ui.ai.tier.explain', // v0.10.1400 — trace/exception ✨ sohbet içinde (chat_explain_turn.go)
  'step-redirect': 'ui.ai.tier.step-redirect', // v0.10.2368 — chat_step_redirect.go
  'turn-limit': 'ui.ai.tier.turn-limit', // chat_turn_limit.go
  'code-sticky': 'ui.ai.tier.code-sticky', // v0.10.1465 — kod okunmuş konuşma, LLM'siz kapalı cevap (chat_code_sticky.go)
  clarify: 'ui.ai.tier.clarify', // v0.10.1571 — düz metin "Coremetry mi, wiki mi?" (chat_clarify.go)
  loop: 'ui.ai.tier.loop',
  other: 'exploreP.others',
};

/** "LLM yok" — model çağrısı olmadan (deterministik) cevaplanan tur. */
export function noLlmLabel(lang: Lang = currentLang()): string {
  return t('ui.ai.x.noLlm', lang);
}

export function exchangeTierLabel(ex: Pick<AIExchange, 'tier' | 'route'>, lang: Lang = currentLang()): string {
  const base = TIER_KEYS[ex.tier] ? t(TIER_KEYS[ex.tier], lang) : ex.tier ?? '—';
  return ex.route ? `${base} · ${ex.route}` : base;
}

export function exchangeUsedLLM(ex: Pick<AIExchange, 'llmCalls'>): boolean {
  return ex.llmCalls > 0;
}

/** Model sütunu: LLM'siz turda işaret; aksi hâlde turun modelleri (+ profil). */
export function exchangeModelLabel(ex: Pick<AIExchange, 'llmCalls' | 'models' | 'profileId'>, lang: Lang = currentLang()): string {
  if (!exchangeUsedLLM(ex)) return noLlmLabel(lang);
  const models = (ex.models ?? []).filter(Boolean).join(', ') || '—';
  return ex.profileId ? `${models} (${ex.profileId})` : models;
}

/** Token sütunu: LLM'siz turda "—" (0/0 değil — ölçülecek çağrı yok). */
export function exchangeTokensLabel(ex: Pick<AIExchange, 'llmCalls' | 'inputTokens' | 'outputTokens'>): string {
  if (!exchangeUsedLLM(ex)) return '—';
  return `${ex.inputTokens} / ${ex.outputTokens}`;
}

export function exchangeFeedbackLabel(ex: Pick<AIExchange, 'feedback' | 'feedbackReason'>): string {
  if (ex.feedback === 1) return '👍';
  if (ex.feedback === -1) {
    // v0.10.1280 — hazır neden oyun yanında ("👎 eksik").
    const r = feedbackReasonLabel(ex.feedbackReason);
    return r ? `👎 ${r}` : '👎';
  }
  return '—';
}

// ── v0.10.1280 (CoSRE adım 8) — 👍/👎 süzgeci, sayımlar, arşiv bağı ──────

/** Panelin süzgeç değerleri (URL `?fb=`; '' = hepsi). */
const FEEDBACK_FILTER_VALUES: readonly AIExchangeFeedbackFilter[] = ['', 'down', 'up', 'rated'];

/** Süzgeç seçenekleri: değer + dile göre etiket ve ipucu. */
export function exchangeFeedbackFilters(lang: Lang = currentLang()): { value: AIExchangeFeedbackFilter; label: string; title: string }[] {
  return [
    { value: '', label: t('search.status.all', lang), title: t('ui.ai.x.fb.allTitle', lang) },
    { value: 'down', label: '👎', title: t('ui.ai.x.fb.downTitle', lang) },
    { value: 'up', label: '👍', title: t('ui.ai.x.fb.upTitle', lang) },
    { value: 'rated', label: t('ui.ai.x.fb.rated', lang), title: t('ui.ai.x.fb.ratedTitle', lang) },
  ];
}

/** URL değeri → süzgeç; kapalı küme dışı '' (sunucu da aynı kuralı uygular). */
export function parseExchangeFeedbackFilter(v: string | null | undefined): AIExchangeFeedbackFilter {
  return FEEDBACK_FILTER_VALUES.some(f => f === v) ? (v as AIExchangeFeedbackFilter) : '';
}

/** /api/ai/exchanges isteğinin TÜM girdileri — sorgu anahtarı da istek de
 *  bundan kurulur (anahtar bir girdiyi unutursa süzgeç değişince eski liste
 *  önbellekten gelir: CLAUDE.md "cache key hashes ALL inputs"). */
export interface AIExchangesQueryParams {
  from: number;
  to: number;
  limit: number;
  /** v0.10.1646 — sunucu sayfası (satır ofseti). */
  offset: number;
  feedback: AIExchangeFeedbackFilter;
  /** v0.10.1646 — soru metninde arama (sunucu, büyük/küçük harf duyarsız). */
  q: string;
  /** v0.10.1646 — kullanıcı (e-posta ya da kimlik, seçiciden). */
  user: string;
  /** v0.10.1646 — kademe (exchangeTierOptions). */
  tier: string;
}

/** Sabit sıra — yeni girdi buraya eklenmeden anahtar onu görmez; test
 *  AIExchangesQueryParams'ın her alanının burada olduğunu pinler. */
export const AI_EXCHANGES_QUERY_FIELDS = ['from', 'to', 'limit', 'offset', 'feedback', 'q', 'user', 'tier'] as const satisfies ReadonlyArray<keyof AIExchangesQueryParams>;

export function aiExchangesQueryKey(p: AIExchangesQueryParams): readonly unknown[] {
  return ['ai-exchanges', ...AI_EXCHANGES_QUERY_FIELDS.map(k => p[k])];
}

type ExchangeFilterReq = { feedback?: AIExchangeFeedbackFilter; q?: string; user?: string; tier?: string };

function filterReq(p: Pick<AIExchangesQueryParams, 'feedback' | 'q' | 'user' | 'tier'>): ExchangeFilterReq {
  const out: ExchangeFilterReq = {};
  if (p.feedback) out.feedback = p.feedback;
  if (p.q) out.q = p.q;
  if (p.user) out.user = p.user;
  if (p.tier) out.tier = p.tier;
  return out;
}

/** İsteğin sorgu parametreleri: boş süzgeç HİÇ gönderilmez. */
export function aiExchangesRequestParams(p: AIExchangesQueryParams): { from: number; to: number; limit: number; offset: number } & ExchangeFilterReq {
  return { from: p.from, to: p.to, limit: p.limit, offset: p.offset, ...filterReq(p) };
}

/** v0.10.1646 — CSV isteği: AYNI süzgeçler, sayfa yok (sunucu tavanı). */
export function aiExchangesCSVParams(p: AIExchangesQueryParams): { from: number; to: number } & ExchangeFilterReq {
  return { from: p.from, to: p.to, ...filterReq(p) };
}

// ── v0.10.1646 — sayfa, arama, kullanıcı/kademe süzgeci: URL durumu ───────

/** Sunucu sayfa boyu (chstore aiExchangesMaxLimit 500 altında). */
export const EXCHANGES_PAGE_SIZE = 100;
/** CSV'nin sert satır tavanı (Go: api.aiExchangesCSVMaxRows). */
export const EXCHANGES_CSV_MAX_ROWS = 50_000;
/** Sunucu ofset tavanı (Go: chstore.aiExchangesMaxOffset). */
export const EXCHANGES_MAX_OFFSET = 100_000;

/** Panelin URL durumu. Parametreler /ai'ın diğer panelleriyle çakışmasın
 *  diye `x` önekli; `fb` v0.10.1280'den beri. */
export interface ExchangesUrlState {
  feedback: AIExchangeFeedbackFilter;
  q: string;
  user: string;
  tier: string;
  page: number;
}

const URL_KEYS = { feedback: 'fb', q: 'xq', user: 'xuser', tier: 'xtier', page: 'xpage' } as const satisfies Record<keyof ExchangesUrlState, string>;

/** Kademe süzgeci seçenekleri: Tümü + sunucunun kademe kümesi (kapalı). */
export function exchangeTierOptions(lang: Lang = currentLang()): { value: string; label: string }[] {
  return [
    { value: '', label: t('ui.ai.tier.all', lang) },
    ...Object.entries(TIER_KEYS).map(([value, key]) => ({ value, label: t(key, lang) })),
  ];
}

export function parseExchangeTier(v: string | null | undefined): string {
  return v && Object.prototype.hasOwnProperty.call(TIER_KEYS, v) ? v : '';
}

export function readExchangesUrlState(sp: URLSearchParams): ExchangesUrlState {
  const page = Math.floor(Number(sp.get(URL_KEYS.page)));
  return {
    feedback: parseExchangeFeedbackFilter(sp.get(URL_KEYS.feedback)),
    q: (sp.get(URL_KEYS.q) ?? '').trim(),
    user: (sp.get(URL_KEYS.user) ?? '').trim(),
    tier: parseExchangeTier(sp.get(URL_KEYS.tier)),
    page: Number.isFinite(page) && page > 0 ? page : 0,
  };
}

/** `setSearchParams(prev => writeExchangesUrlState(prev, patch), { replace: true })`.
 *  Yabancı parametreler korunur (kopya); süzgeç değişince sayfa başa döner
 *  (bayat sayfa boş liste gösterirdi). Boş değer parametreyi siler. */
export function writeExchangesUrlState(prev: URLSearchParams, patch: Partial<ExchangesUrlState>): URLSearchParams {
  const next = new URLSearchParams(prev);
  const filterChanged = (['feedback', 'q', 'user', 'tier'] as const).some(k => k in patch);
  for (const k of ['feedback', 'q', 'user', 'tier'] as const) {
    if (!(k in patch)) continue;
    const v = (patch[k] ?? '').trim();
    if (v) next.set(URL_KEYS[k], v);
    else next.delete(URL_KEYS[k]);
  }
  if ('page' in patch || filterChanged) {
    const p = filterChanged && !('page' in patch) ? 0 : Math.max(0, Math.floor(patch.page ?? 0));
    if (p > 0) next.set(URL_KEYS.page, String(p));
    else next.delete(URL_KEYS.page);
  }
  return next;
}

/** URL→durum içe alma imzası: YALNIZ panelin parametreleri (v0.8.253 —
 *  ilgisiz bir yazım, ör. aralık, yerel taslağı silmesin). */
export function exchangesUrlSig(sp: URLSearchParams): string {
  return Object.values(URL_KEYS).map(k => `${k}=${sp.get(k) ?? ''}`).join('&');
}

/** URL durumu + pencere → istek girdileri (sorgu anahtarı da bundan). */
export function exchangesQueryParams(win: { from: number; to: number }, st: ExchangesUrlState): AIExchangesQueryParams {
  return {
    from: win.from, to: win.to, limit: EXCHANGES_PAGE_SIZE, offset: st.page * EXCHANGES_PAGE_SIZE,
    feedback: st.feedback, q: st.q, user: st.user, tier: st.tier,
  };
}

/** Görünen satırların 👍/👎 sayımı. */
export function exchangeFeedbackCounts(rows: ReadonlyArray<Pick<AIExchange, 'feedback'>>): { up: number; down: number } {
  let up = 0, down = 0;
  for (const r of rows) {
    if (r.feedback === 1) up++;
    else if (r.feedback === -1) down++;
  }
  return { up, down };
}

/** Sonuç rozeti: ok / hata / iptal (istemci cevap gelmeden gitti) / bulunamadı. */
export function exchangeStatusBadge(ex: Pick<AIExchange, 'status'>, lang: Lang = currentLang()): { label: string; cls: string } {
  if (ex.status === 'ok') return { label: 'ok', cls: 'b-gray' };
  if (ex.status === 'aborted') return { label: t('ui.ai.x.st.aborted', lang), cls: 'b-warn' };
  if (ex.status === 'not_found') return { label: t('ui.ai.x.st.notFound', lang), cls: 'b-gray' }; // v0.10.2201
  return { label: t('entityD.err', lang), cls: 'b-err' };
}

/** Konuşma arşivi bağı (/cosre?chat=<id>); kimlik yoksa null. */
export function exchangeConversationHref(ex: Pick<AIExchange, 'conversationId'>): string | null {
  return ex.conversationId ? `/cosre?chat=${encodeURIComponent(ex.conversationId)}` : null;
}

/** v0.10.2295 — serbest döngü alışverişi TEK ai_calls satırı yazar ve token'ı
 *  döngü turlarının TOPLAMIDIR (copilot_chat.go totalIn): satır sayısı model
 *  çağrısı sayısı değil, değer de tek prompt boyutu değil. */
export function exchangeIsLoopSum(ex: Pick<AIExchange, 'tier'>): boolean {
  return ex.tier === 'loop';
}

/** Token satırının anahtarı — döngüde "turların toplamı" olduğunu söyler. */
export function exchangeTokensKey(ex: Pick<AIExchange, 'tier'>, lang: Lang = currentLang()): string {
  return t(exchangeIsLoopSum(ex) ? 'ui.ai.x.tokensSum' : 'ui.ai.x.tokens', lang);
}

/** v0.10.2297 — döngü satır(lar)ının kaydettiği tur sayısı + en büyük tek
 *  prompt. Yalnız kademe loop ve HER model satırı turu bildiriyorsa; eski
 *  satır (alan yok / 0) "bilinmiyor" → null (asla "1 tur" sayılmaz). */
export function exchangeLoopRounds(ex: Pick<AIExchange, 'calls'> & Partial<Pick<AIExchange, 'tier'>>): { rounds: number; peakInputTokens: number; compactedResults?: number } | null {
  if (ex.tier !== 'loop') return null;
  const llm = (ex.calls ?? []).filter(c => c.llm);
  if (!llm.length || llm.some(c => !c.modelRounds)) return null;
  const out: { rounds: number; peakInputTokens: number; compactedResults?: number } = {
    rounds: llm.reduce((n, c) => n + (c.modelRounds ?? 0), 0),
    peakInputTokens: Math.max(...llm.map(c => c.peakInputTokens ?? 0)),
  };
  // v0.10.2340 — bağlam daraltması yalnız olduysa (0/yok = alan yazılmaz).
  const compacted = Math.max(...llm.map(c => c.loopCompactedResults ?? 0));
  if (compacted > 0) out.compactedResults = compacted;
  return out;
}

/** Token sayısı kısa biçim: 34100 → "34.1K", 950 → "950". */
export function fmtTokenK(n: number): string {
  return n >= 1000 ? compact(n, activeLang()) : String(n);
}

/** v0.10.2318 — ms → TR "2.1 sn" / EN "2.1 s". */
function fmtSec(ms: number, lang: Lang): string {
  return tf('ui.ai.u.sec', lang, { x: fixed(ms / 1000, 1, lang) });
}

/** v0.10.2318 — döngü satırının süre/araç kırılımı tek satır:
 *  "ilk token 2.1 sn · model 9.4 sn · araç 1.8 sn · 4 araç çağrısı (bir turda en çok 2)".
 *  Yalnız kademe loop; bilinmeyen (alan yok / 0) parça yazılmaz, hiçbiri
 *  bilinmiyorsa null (satır gösterilmez). */
export function exchangeLoopTiming(ex: Pick<AIExchange, 'calls'> & Partial<Pick<AIExchange, 'tier'>>, lang: Lang = currentLang()): string | null {
  if (ex.tier !== 'loop') return null;
  const rows = (ex.calls ?? []).filter(c => c.llm && c.modelRounds);
  if (!rows.length) return null;
  const sum = (f: (c: AIExchangeCall) => number | undefined) => rows.reduce((n, c) => n + (f(c) ?? 0), 0);
  const ttft = rows[rows.length - 1].ttftMs ?? 0;
  const model = sum(c => c.loopModelMs);
  const tool = sum(c => c.loopToolMs);
  const calls = sum(c => c.loopToolCalls);
  const maxRound = Math.max(...rows.map(c => c.loopMaxRoundToolCalls ?? 0));
  const parts: string[] = [];
  if (ttft > 0) parts.push(tf('ui.ai.x.ttft', lang, { x: fmtSec(ttft, lang) }));
  if (model > 0) parts.push(`model ${fmtSec(model, lang)}`);
  if (tool > 0) parts.push(tf('ui.ai.x.toolTime', lang, { x: fmtSec(tool, lang) }));
  if (calls > 0) parts.push(tf(maxRound > 0 ? 'ui.ai.x.toolCallsMax' : 'ui.ai.x.toolCalls', lang, { n: calls, m: maxRound }));
  return parts.length ? parts.join(' · ') : null;
}

/** Model çağrısı sayısı metni (alt çağrı tablosunun başlığı). */
export function exchangeCallsSummary(ex: Pick<AIExchange, 'llmCalls' | 'calls'> & Partial<Pick<AIExchange, 'tier'>>, lang: Lang = currentLang()): string {
  const markers = (ex.calls ?? []).filter(c => !c.llm).length;
  const markerText = markers ? ` · ${tf('ui.ai.x.markers', lang, { n: markers })}` : '';
  if (!exchangeUsedLLM(ex)) return `${noLlmLabel(lang)}${markerText}`;
  const lr = exchangeLoopRounds(ex);
  const calls = lr
    ? tf('ui.ai.x.rounds', lang, { n: lr.rounds, k: fmtTokenK(lr.peakInputTokens) }) +
      (lr.compactedResults ? ` · ${tf('ui.ai.x.compacted', lang, { n: lr.compactedResults })}` : '')
    : ex.tier === 'loop'
      ? tf('ui.ai.x.records', lang, { n: ex.llmCalls })
      : tf('ui.ai.x.modelCalls', lang, { n: ex.llmCalls });
  return `${calls}${markerText}`;
}

// ── v0.10.1645 — açıklanan öznenin TAM kimliği ─────────────────────────────
// Operator-reported: "Açıklama turu" çekmecesinin SORU kutusu
// `Bu trace'i açıkla · eea6c7b0…` gösteriyordu — sohbet balonunun kısa kimliği
// (explainTurn.ts shortExplainId) sorunun KENDİSİ olarak kaydediliyordu.
// v0.10.1645'ten sonra sunucu tam kimliği kaydeder (chat_explain_question.go);
// eski satırlarda kısa belirteç turun bağlam kimliğinden (traceId /
// exceptionId / problemId) önek eşleşmesiyle geri kurulur. Eşleşme yoksa
// belirteç olduğu gibi kalır (tam kimlik saklanmamış — uydurulmaz).

export type ExchangeSubjectKind = 'trace' | 'exception' | 'span' | 'problem' | 'incident' | 'anomaly' | 'runbook';

export interface ExchangeSubjectRef {
  kind: ExchangeSubjectKind;
  /** Kimlik — `full` false iken kısa belirteç ("eea6c7b0…"). */
  id: string;
  full: boolean;
  /** Tam kimlikle yeniden yazılmış soru metni. */
  question: string;
}

/** explainTurnText'in (components/ai/explainTurn.ts) kimlikli kalıpları. */
const SUBJECT_PATTERNS: ReadonlyArray<{ kind: ExchangeSubjectKind; re: RegExp }> = [
  { kind: 'trace', re: /^Bu trace'i (?:kodla birlikte )?açıkla · (\S+)$/ },
  { kind: 'exception', re: /grubunu (?:kodla birlikte )?açıkla · (\S+)$/ },
  { kind: 'span', re: /^Bu span'i açıkla · (\S+)$/ },
  { kind: 'problem', re: /^Bu problemi açıkla · (\S+)$/ },
  { kind: 'incident', re: /^Bu olayı açıkla · (\S+)$/ },
  { kind: 'anomaly', re: /^Bu anomaliyi açıkla · (\S+)$/ },
  { kind: 'runbook', re: /^Bu problem için runbook çıkar · (\S+)$/ },
];

/** Türün eski satırda geri düşebileceği bağlam kimliği (span / incident / anomaly: yok). */
function fallbackId(kind: ExchangeSubjectKind, ex: Pick<AIExchange, 'traceId' | 'exceptionId' | 'problemId'>): string {
  switch (kind) {
    case 'trace': return ex.traceId ?? '';
    case 'exception': return ex.exceptionId ?? '';
    case 'problem':
    case 'runbook': return ex.problemId ?? '';
    default: return '';
  }
}

/** exchangeSubjectRef — açıklama turunun öznesi (tür + tam kimlik); kimlikli kalıp değilse null. */
export function exchangeSubjectRef(ex: Pick<AIExchange, 'question' | 'traceId' | 'exceptionId' | 'problemId'>): ExchangeSubjectRef | null {
  const q = (ex.question ?? '').trim();
  for (const { kind, re } of SUBJECT_PATTERNS) {
    const m = re.exec(q);
    if (!m) continue;
    const token = m[1];
    if (!token.endsWith('…')) return { kind, id: token, full: true, question: q };
    const prefix = token.slice(0, -1);
    const cand = fallbackId(kind, ex);
    if (prefix && cand.length > prefix.length && cand.startsWith(prefix)) {
      return { kind, id: cand, full: true, question: q.slice(0, q.length - token.length) + cand };
    }
    return { kind, id: token, full: false, question: q };
  }
  return null;
}

/** Çekmecedeki kimlik satırının etiketi. */
export function exchangeSubjectLabel(kind: ExchangeSubjectKind, lang: Lang = currentLang()): string {
  switch (kind) {
    case 'trace': return 'Trace';
    case 'exception': return t('ui.ai.x.subj.exception', lang);
    case 'span': return 'Span';
    case 'problem': return 'Problem';
    case 'incident': return t('ui.ai.x.subj.incident', lang);
    case 'anomaly': return t('anomalyWindow.anomaly', lang);
    default: return 'Problem (runbook)';
  }
}
