// failedTurnsView — v0.10.2468: /ai "Başarısız turlar" panelinin SAF
// yardımcıları (gerekçe etiketleri, tur bağlantısı, terfi formu → istek).
import type { EvalReplayTurn, EvalRunSummary, FailedTurn, PromoteTurnRequest } from '@/lib/types';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

/** İşaret gerekçesi → katalog anahtarı. */
export const FAIL_REASON_KEY: Record<string, string> = {
  reask: 'ui.ai.fr.reask',
  complaint_followup: 'ui.ai.fr.complaint_followup',
  tool_error: 'ui.ai.fr.tool_error',
  round_cap: 'ui.ai.fr.round_cap',
  context_overflow: 'ui.ai.fr.context_overflow',
  verify_mismatch: 'ui.ai.fr.verify_mismatch',
  provider_error: 'ui.ai.fr.provider_error',
  empty_answer: 'ui.ai.fr.empty_answer',
  clarify_only: 'ui.ai.fr.clarify_only',
  truncated: 'ui.ai.fr.truncated',
  empty_turn: 'ui.ai.fr.empty_turn',
  deadline: 'ui.ai.fr.deadline',
  timeout: 'ai.tn.label.timeout',
  error: 'aiObs.drawer.error',
};

export function reasonLabel(r: string, lang: Lang = currentLang()): string {
  const key = FAIL_REASON_KEY[r];
  return key ? t(key, lang) : r;
}

export function reasonsText(rs: readonly string[], lang: Lang = currentLang()): string {
  return rs.map(r => reasonLabel(r, lang)).join(', ');
}

const RANGE_FOR_DAYS: Record<number, string> = { 1: '24h', 7: '7d', 30: '30d' };

/** Turun ayrıntısı: Sorular panelinin çekmecesi (?exchange=), soru metniyle
 *  süzülü (xq) — tur sayfada görünsün. */
export function turnHref(t: Pick<FailedTurn, 'exchangeId' | 'question'>, days: number): string {
  const p = new URLSearchParams();
  p.set('range', RANGE_FOR_DAYS[days] ?? '7d');
  const q = t.question.trim().slice(0, 60);
  if (q) p.set('xq', q);
  p.set('exchange', t.exchangeId);
  return `/ai?${p.toString()}`;
}

/** Virgül ya da satır sonuyla ayrılmış liste (boşlar düşer, tekil, sıra korunur). */
export function parseList(text: string): string[] {
  const out: string[] = [];
  for (const raw of text.split(/[\n,]/)) {
    const v = raw.trim();
    if (v && !out.includes(v)) out.push(v);
  }
  return out;
}

/** "gerçek-ad => yer-tutucu" satırları (=> ya da =). Eksik çift düşer. */
export function parseAnon(text: string): { from: string; to: string }[] {
  const out: { from: string; to: string }[] = [];
  for (const line of text.split('\n')) {
    const m = /^(.+?)\s*=>?\s*(.+)$/.exec(line.trim());
    if (m && m[1].trim() && m[2].trim()) out.push({ from: m[1].trim(), to: m[2].trim() });
  }
  return out;
}

export interface PromoteForm {
  question: string;
  expectTier: string;
  expectRoute: string;
  tools: string;
  mustContain: string;
  mustNotContain: string;
  anonymize: boolean;
  anonPairs: string;
  note: string;
}

export function emptyPromoteForm(t: Pick<FailedTurn, 'question' | 'tier'>): PromoteForm {
  return { question: t.question, expectTier: t.tier && t.tier !== 'clarify' ? t.tier : '', expectRoute: '', tools: '',
    mustContain: '', mustNotContain: '', anonymize: false, anonPairs: '', note: '' };
}

/** Form → istek gövdesi. Anonimleştirme yalnız operatör işaretlediyse. */
export function promoteBody(t: Pick<FailedTurn, 'exchangeId' | 'question' | 'reasons'>, f: PromoteForm): PromoteTurnRequest {
  const body: PromoteTurnRequest = { exchangeId: t.exchangeId, reasons: t.reasons };
  if (f.question.trim() && f.question.trim() !== t.question.trim()) body.question = f.question.trim();
  if (f.expectTier.trim()) body.expectTier = f.expectTier.trim();
  if (f.expectRoute.trim()) body.expectRoute = f.expectRoute.trim();
  const tools = parseList(f.tools);
  if (tools.length) body.anyOfTools = tools;
  const must = parseList(f.mustContain);
  if (must.length) body.mustContain = must;
  const mustNot = parseList(f.mustNotContain);
  if (mustNot.length) body.mustNotContain = mustNot;
  if (f.anonymize) {
    const pairs = parseAnon(f.anonPairs);
    if (pairs.length) body.anonymize = pairs;
  }
  if (f.note.trim()) body.note = f.note.trim();
  return body;
}

/** Panelin özet cümlesi. */
export function failedSummary(total: number, scanned: number, days: number, truncated: boolean, lang: Lang = currentLang()): string {
  if (scanned === 0) return tf('ui.ai.f.none', lang, { n: days });
  return tf(truncated ? 'ui.ai.f.summaryCut' : 'ui.ai.f.summary', lang, {
    n: days, a: count(scanned, lang), b: count(total, lang), p: percent(Math.round((100 * total) / scanned), lang, { from: 'pct' }),
  });
}

// ── replay dilim 1 — "Yeniden koş" (POST /api/ai/failed-turns/replay) ────

/** Sunucunun istek tavanı (replayTurnsMax). */
export const REPLAY_TURNS_MAX = 50;


const VERDICT_KEY: Record<string, string> = { pass: 'ui.ai.f.v.pass', fail: 'ui.ai.f.v.fail', not_gradable: 'ui.ai.f.v.not_gradable' };
const verdictWord = (v: string, lang: Lang): string => (VERDICT_KEY[v] ? t(VERDICT_KEY[v], lang) : v);

/** En yeni replay koşusu (liste en yeni önce; yüzey listesinde "replay"). */
export function latestReplayRun(runs: readonly EvalRunSummary[] | undefined): EvalRunSummary | undefined {
  return (runs ?? []).find(r => r.surfaces.includes('replay'));
}

/** Turun koşudaki satırları (profil başına bir). */
export function replayRowsFor(run: EvalRunSummary | undefined, exchangeId: string): EvalReplayTurn[] {
  return (run?.replay?.turns ?? []).filter(t => t.exchangeId === exchangeId);
}

/** Satır sonucu: "geçti 3/3" (çok profilde "pa: …"). */
export function replayRowLabel(row: EvalReplayTurn, multiProfile: boolean, lang: Lang = currentLang()): string {
  const word = verdictWord(row.verdict, lang);
  const n = row.verdict === 'not_gradable' ? '' : ` ${row.pass}/${row.runs}`;
  return `${multiProfile ? `${row.profile}: ` : ''}${word}${n}`;
}

/** replay dilim 2 — geçme oranı: geçen / (geçen + kalan); derecelendirilebilir koşu yoksa ''. */
export function replayPassRate(pass: number, fail: number, lang: Lang = currentLang()): string {
  const n = pass + fail;
  return n > 0 ? percent(pass / n, lang, { from: 'ratio' }) : '';
}

/** replay dilim 2 — satırın gürültülü kol etiketi ('' = gürültüsüz koşu): "gürültülü: kaldı 1/3". */
export function replayNoiseRowLabel(row: EvalReplayTurn, lang: Lang = currentLang()): string {
  const a = row.noise;
  if (!a) return '';
  const word = verdictWord(a.verdict, lang);
  return tf('ui.ai.f.noisy', lang, { x: `${word}${a.verdict === 'not_gradable' ? '' : ` ${a.pass}/${a.runs}`}` });
}

/** Yeniden koşulacak kimlikler: listenin ilk REPLAY_TURNS_MAX turu. */
export function replayIds(turns: readonly { exchangeId: string }[]): string[] {
  return turns.slice(0, REPLAY_TURNS_MAX).map(t => t.exchangeId);
}

/** Bir kolun sayıları: geçti · kaldı · derecelendirilemez. */
function armCounts(a: { pass: number; fail: number; notGradable: number }, lang: Lang): string[] {
  return [
    tf('ui.ai.f.passed', lang, { c: count(a.pass, lang) }),
    tf('ui.ai.f.failed', lang, { c: count(a.fail, lang) }),
    tf('ui.ai.f.notGradable', lang, { c: count(a.notGradable, lang) }),
  ];
}

/** Ayrışma: kaydı olmayan çağrı / tüm çağrılar (oran). */
function divergenceText(a: { divergences: number; calls: number; divergenceRate: number }, lang: Lang): string {
  const rate = a.calls > 0 ? ` (${percent(a.divergenceRate, lang, { from: 'ratio' })})` : '';
  return tf('ui.ai.f.divergence', lang, { x: `${count(a.divergences, lang)}/${count(a.calls, lang)}${rate}` });
}

/** Özet satırı ('' = gösterilecek koşu yok). */
export function replaySummaryText(run: EvalRunSummary | undefined, lang: Lang = currentLang()): string {
  if (!run) return '';
  if (run.status === 'running') return tf('ui.ai.f.running', lang, { a: count(run.done, lang), b: count(run.total, lang) });
  const r = run.replay;
  if (!r) return run.error ? tf('ui.ai.f.result', lang, { x: run.error }) : '';
  const parts = armCounts(r, lang);
  if (r.lossy > 0) parts.push(tf('ui.ai.f.lossyTurns', lang, { c: count(r.lossy, lang) }));
  parts.push(divergenceText(r, lang));
  const tail = run.status === 'done' ? '' : ` — ${run.status}${run.error ? `: ${run.error}` : ''}`;
  const n = r.noise;
  if (!n) return `${tf('ui.ai.f.result', lang, { x: parts.join(' · ') })}${tail}`;
  // replay dilim 2 — iki kol: geçme oranı ve ayrışma yan yana; tohum koşuya yazılı.
  const cleanRate = replayPassRate(r.pass, r.fail, lang);
  const noisyRate = replayPassRate(n.pass, n.fail, lang);
  const noisy = [...armCounts(n, lang), divergenceText(n, lang),
    tf('ui.ai.f.noiseItems', lang, { c: count(n.noise, lang) }), tf('ui.ai.f.seed', lang, { c: n.seed })];
  const clean = tf(cleanRate ? 'ui.ai.f.cleanRate' : 'ui.ai.f.clean', lang, { p: cleanRate, x: parts.join(' · ') });
  return `${clean} | ${tf(noisyRate ? 'ui.ai.f.noisyRate' : 'ui.ai.f.noisy', lang, { p: noisyRate, x: noisy.join(' · ') })}${tail}`;
}
