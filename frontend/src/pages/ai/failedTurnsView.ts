// failedTurnsView — v0.10.2468: /ai "Başarısız turlar" panelinin SAF
// yardımcıları (gerekçe etiketleri, tur bağlantısı, terfi formu → istek).
import type { EvalReplayTurn, EvalRunSummary, FailedTurn, PromoteTurnRequest } from '@/lib/types';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';

export const FAIL_REASON_LABEL: Record<string, string> = {
  reask: 'Yeniden soruldu',
  complaint_followup: 'Şikâyet takibi',
  tool_error: 'Araç hatası',
  timeout: 'Zaman aşımı',
  round_cap: 'Tur tavanı',
  context_overflow: 'Bağlam taştı / kırpıldı',
  verify_mismatch: 'Doğrulayıcı uyuşmazlığı',
  provider_error: 'Sağlayıcı hatası',
  error: 'Hata',
  empty_answer: 'Boş cevap',
  clarify_only: 'Yalnız netleştirme',
  truncated: 'Kesik cevap',
  empty_turn: 'Metinsiz tur',
  deadline: 'Süre doldu',
};

export function reasonLabel(r: string): string {
  return FAIL_REASON_LABEL[r] ?? r;
}

export function reasonsText(rs: readonly string[]): string {
  return rs.map(reasonLabel).join(', ');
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
export function failedSummary(total: number, scanned: number, days: number, truncated: boolean): string {
  if (scanned === 0) return `Son ${days} günde CoSRE turu yok.`;
  const pct = Math.round((100 * total) / scanned);
  return `Son ${days} günde ${scanned.toLocaleString('tr-TR')} turun ${total.toLocaleString('tr-TR')} tanesi (%${pct}) işaretlendi`
    + (truncated ? ' — en yeni 300 tanesi listelenir.' : '.');
}

// ── replay dilim 1 — "Yeniden koş" (POST /api/ai/failed-turns/replay) ────

/** Sunucunun istek tavanı (replayTurnsMax). */
export const REPLAY_TURNS_MAX = 50;

/** Panel metinleri (yönetim ekranı: TR, katalog dışı — panelin kendi kuralı). */
export const REPLAY_TEXT = {
  rerun: 'Yeniden koş',
  rerunAll: 'Listeleneni yeniden koş',
  rerunTitle: 'Kayıtlı araç sonuçlarıyla, bugünkü yapı ve her yerel modelle 3 kez koşar',
  rerunAllTitle: `Listelenen ilk ${REPLAY_TURNS_MAX} turu yeniden koşar`,
  adminOnly: 'Yalnız admin yeniden koşturabilir',
  lossyTitle: 'Kayıtlı sonuç modelin o gün gördüğünden kısa (eski 4 KiB kayıt)',
  divergenceTitle: 'Kaydı olmayan araç çağrısı (yeniden koşuda yeni çağrı)',
  colHeader: 'Yeniden koşu',
  // replay dilim 2 (v0.10.2581)
  noise: 'Gürültülü kol da',
  noiseTitle: 'Her tur ayrıca başka turların gerçek kayıtlı araç sonuçları eklenerek, sabit tohumla aynı sayıda koşar',
  noiseChipTitle: 'Gürültülü kol: başka turların kayıtlı sonuçları eklenerek koşu',
} as const;

const VERDICT_WORD: Record<string, string> = { pass: 'geçti', fail: 'kaldı', not_gradable: 'derecelendirilemez' };

/** En yeni replay koşusu (liste en yeni önce; yüzey listesinde "replay"). */
export function latestReplayRun(runs: readonly EvalRunSummary[] | undefined): EvalRunSummary | undefined {
  return (runs ?? []).find(r => r.surfaces.includes('replay'));
}

/** Turun koşudaki satırları (profil başına bir). */
export function replayRowsFor(run: EvalRunSummary | undefined, exchangeId: string): EvalReplayTurn[] {
  return (run?.replay?.turns ?? []).filter(t => t.exchangeId === exchangeId);
}

/** Satır sonucu: "geçti 3/3" (çok profilde "pa: …"). */
export function replayRowLabel(t: EvalReplayTurn, multiProfile: boolean): string {
  const word = VERDICT_WORD[t.verdict] ?? t.verdict;
  const n = t.verdict === 'not_gradable' ? '' : ` ${t.pass}/${t.runs}`;
  return `${multiProfile ? `${t.profile}: ` : ''}${word}${n}`;
}

/** replay dilim 2 — geçme oranı: geçen / (geçen + kalan); derecelendirilebilir koşu yoksa ''. */
export function replayPassRate(pass: number, fail: number): string {
  const n = pass + fail;
  return n > 0 ? percent(pass / n, 'tr', { from: 'ratio' }) : '';
}

/** replay dilim 2 — satırın gürültülü kol etiketi ('' = gürültüsüz koşu): "gürültülü: kaldı 1/3". */
export function replayNoiseRowLabel(t: EvalReplayTurn): string {
  const a = t.noise;
  if (!a) return '';
  const word = VERDICT_WORD[a.verdict] ?? a.verdict;
  return `gürültülü: ${word}${a.verdict === 'not_gradable' ? '' : ` ${a.pass}/${a.runs}`}`;
}

/** Yeniden koşulacak kimlikler: listenin ilk REPLAY_TURNS_MAX turu. */
export function replayIds(turns: readonly { exchangeId: string }[]): string[] {
  return turns.slice(0, REPLAY_TURNS_MAX).map(t => t.exchangeId);
}

/** Özet satırı ('' = gösterilecek koşu yok). */
export function replaySummaryText(run: EvalRunSummary | undefined): string {
  if (!run) return '';
  if (run.status === 'running') return `Yeniden koşu sürüyor: ${count(run.done, 'tr')}/${count(run.total, 'tr')}`;
  const r = run.replay;
  if (!r) return run.error ? `Yeniden koşu: ${run.error}` : '';
  const parts = [`${count(r.pass, 'tr')} geçti`, `${count(r.fail, 'tr')} kaldı`, `${count(r.notGradable, 'tr')} derecelendirilemez`];
  if (r.lossy > 0) parts.push(`kayıplı tur ${count(r.lossy, 'tr')}`);
  parts.push(`ayrışma ${count(r.divergences, 'tr')}/${count(r.calls, 'tr')}${r.calls > 0 ? ` (${percent(r.divergenceRate, 'tr', { from: 'ratio' })})` : ''}`);
  const tail = run.status === 'done' ? '' : ` — ${run.status}${run.error ? `: ${run.error}` : ''}`;
  const n = r.noise;
  if (!n) return `Yeniden koşu: ${parts.join(' · ')}${tail}`;
  // replay dilim 2 — iki kol: geçme oranı ve ayrışma yan yana; tohum koşuya yazılı.
  const cleanRate = replayPassRate(r.pass, r.fail);
  const noisyRate = replayPassRate(n.pass, n.fail);
  const noisy = [`${count(n.pass, 'tr')} geçti`, `${count(n.fail, 'tr')} kaldı`, `${count(n.notGradable, 'tr')} derecelendirilemez`,
    `ayrışma ${count(n.divergences, 'tr')}/${count(n.calls, 'tr')}${n.calls > 0 ? ` (${percent(n.divergenceRate, 'tr', { from: 'ratio' })})` : ''}`,
    `gürültü parçası ${count(n.noise, 'tr')}`, `tohum ${n.seed}`];
  return `Yeniden koşu — temiz${cleanRate ? ` geçme ${cleanRate}` : ''}: ${parts.join(' · ')}`
    + ` | gürültülü${noisyRate ? ` geçme ${noisyRate}` : ''}: ${noisy.join(' · ')}${tail}`;
}
