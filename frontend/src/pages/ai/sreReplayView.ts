// sreReplayView — CoSRE doğruluk ölçümü A2: replay notlama
// panelinin SAF yardımcıları (bileşen dosyası yalnız bileşen dışa aktarsın).
// Ölçüler Go'da (sre.SummarizeReplay / ItemStats); burada yalnız biçim.
import { localize } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';
import type { SREReplayGrade, SREReplayListItem, SREReplayPath, SREReplayRun, SREReplayVerdict } from '@/lib/types';

export const GRADE_ORDER: SREReplayGrade[] = ['bullseye', 'on_target', 'miss', 'nowhere'];

/** Not adı (ölçek incident.io: 100 / 65 / 35 / 0). */
const GRADE_KEY: Record<SREReplayGrade, string> = {
  bullseye: 'ui.ai.gr.bullseye', on_target: 'ui.ai.gr.on_target', miss: 'ui.ai.gr.miss', nowhere: 'ui.ai.gr.nowhere',
};

export function gradeLabel(g: SREReplayGrade, lang: Lang = currentLang()): string {
  return GRADE_KEY[g] ? t(GRADE_KEY[g], lang) : g;
}

export const GRADE_TONE: Record<SREReplayGrade, 'success' | 'info' | 'warning' | 'danger'> = {
  bullseye: 'success', on_target: 'info', miss: 'warning', nowhere: 'danger',
};

const RUN_STATE_KEY: Record<string, string> = {
  queued: 'inv.state.queued', running: 'ui.ai.st.replaying', done: 'ui.ai.y.awaiting', partial: 'ui.ai.y.awaiting',
  error: 'ui.ai.st.incomplete', skipped: 'inv.state.skipped',
};

/** Puan (0–100) → TR "67,5" / EN "67.5"; yoksa "—". */
export function scoreText(v: number | null | undefined, lang: Lang = currentLang()): string {
  if (v == null || !Number.isFinite(v)) return '—';
  return localize((Math.round(v * 10) / 10).toString(), lang);
}

/** Oran (0..1) → TR "%75" / EN "75%". */
export function pctText(v: number | null | undefined, lang: Lang = currentLang()): string {
  return v == null || !Number.isFinite(v) ? '—' : percent(Math.round(v * 100), lang, { from: 'pct' });
}

/** Koşu hücresinin metni: not adı ya da durum / not hatası. */
export function runLabel(r: SREReplayRun, lang: Lang = currentLang()): string {
  if (r.grade) return gradeLabel(r.grade, lang);
  if (r.gradeErr) return t('ui.ai.y.ungraded', lang);
  return RUN_STATE_KEY[r.state] ? t(RUN_STATE_KEY[r.state], lang) : r.state;
}

/** Koşu ipucu: hakem gerekçesi + erişim + sonuç özeti. */
export function runTitle(r: SREReplayRun, lang: Lang = currentLang()): string {
  const parts: string[] = [tf('ui.ai.y.run', lang, { x: r.rep })];
  if (r.why) parts.push(r.why);
  if (r.gradeErr) parts.push(r.gradeErr);
  if (r.reason) parts.push(r.reason);
  if (r.reach != null) {
    const by = t(r.reachBy === 'judge' ? 'ui.ai.y.byJudge' : 'ui.ai.y.byEvidence', lang);
    parts.push(tf(r.reach ? 'ui.ai.y.reachYes' : 'ui.ai.y.reachNo', lang, { x: by }));
  }
  if (r.conclusion) parts.push(tf('ui.ai.y.outcome', lang, { x: r.conclusion }));
  return parts.join(' · ');
}

/** Problem satırının erişim özeti: "2/2" (bilinen koşularda suçluya varış). */
export function reachCell(runs: SREReplayRun[]): string | null {
  const known = runs.filter(r => r.reach != null);
  if (known.length === 0) return null;
  return `${known.filter(r => r.reach).length}/${known.length}`;
}

/** Eğilim: en eski → en yeni biten raporların puanı (≤8). */
export function scoreTrend(reports: SREReplayListItem[], lang: Lang = currentLang()): string {
  const pts = reports
    .filter(r => r.summary.score != null)
    .sort((a, b) => a.createdAt - b.createdAt)
    .slice(-8)
    .map(r => scoreText(r.summary.score, lang));
  return pts.length ? pts.join(' → ') : '—';
}

/** Rapor kipi: varyant + tetik. */
export function reportMode(r: Pick<SREReplayListItem, 'variant' | 'trigger'>, lang: Lang = currentLang()): string {
  const parts = [r.variant?.contextPack ? t('ui.ai.y.m.pack', lang) : '', r.variant?.plain ? t('ui.ai.y.m.plain', lang) : '',
    r.variant?.noMemory ? t('ui.ai.y.m.noMemory', lang) : '', r.variant?.noKnown ? t('ui.ai.y.m.noKnown', lang) : ''].filter(Boolean);
  const v = parts.length ? parts.join(' + ') : t('hm.env.src.default', lang);
  return r.trigger === 'schedule' ? tf('ui.ai.y.weekly', lang, { x: v }) : v;
}

/** Yol hücresi: "4 okuma · 2 dalga · 1 boşa" (+ tavan); yolu olan koşu yoksa null.
 *  Koşular ayrı ayrı (koşu 1 / koşu 2) " | " ile. */
export function pathCell(runs: SREReplayRun[], lang: Lang = currentLang()): string | null {
  const parts = runs.filter(r => r.path).map(r => pathText(r.path as SREReplayPath, lang));
  return parts.length ? parts.join(' | ') : null;
}

export function pathText(p: SREReplayPath, lang: Lang = currentLang()): string {
  const cap = p.capHit ? ` · ${t(p.cap === 'step' ? 'ui.ai.y.capStep' : 'ui.ai.y.capBudget', lang)}` : '';
  return `${tf('ui.ai.y.path', lang, { a: p.toolCalls, b: p.rounds, c: p.wasted })}${cap}`;
}

/** Yol ipucu: boşa sayılan adımlar. */
export function pathTitle(runs: SREReplayRun[], lang: Lang = currentLang()): string {
  return runs.filter(r => r.path).map(r => {
    const w = r.path?.wastedSteps?.length ? tf('ui.ai.y.wasted', lang, { x: r.path.wastedSteps.join(', ') }) : t('ui.ai.y.noWasted', lang);
    return tf('ui.ai.y.pathRun', lang, { r: r.rep, s: r.path?.steps ?? 0, x: w });
  }).join(' · ');
}

/** Medyan → "4" / "2,5" / "—". */
export function medText(v: number | null | undefined, lang: Lang = currentLang()): string {
  return scoreText(v, lang);
}

/** İşaretli fark: +12,5 / −3 / 0 / —. pct=true → oran (0..1) puan olarak (%). */
export function deltaText(v: number | null | undefined, pct = false, lang: Lang = currentLang()): string {
  if (v == null || !Number.isFinite(v)) return '—';
  const n = pct ? Math.round(v * 1000) / 10 : Math.round(v * 10) / 10;
  const body = localize(Math.abs(n).toString(), lang);
  const sign = n > 0 ? '+' : n < 0 ? '−' : '';
  return pct ? tf('ui.ai.u.pts', lang, { x: `${sign}${body}` }) : `${sign}${body}`;
}

const VERDICT_KEY: Record<SREReplayVerdict, string> = {
  improved: 'ui.ai.y.v.improved', regressed: 'ui.ai.y.v.regressed', same: 'ui.ai.y.v.same',
  ungraded: 'ui.ai.y.ungraded', only_base: 'ui.ai.y.v.only_base', only_cand: 'ui.ai.y.v.only_cand',
};

export function verdictLabel(v: SREReplayVerdict, lang: Lang = currentLang()): string {
  return VERDICT_KEY[v] ? t(VERDICT_KEY[v], lang) : v;
}

export const VERDICT_TONE: Record<SREReplayVerdict, 'success' | 'danger' | 'neutral'> = {
  improved: 'success', regressed: 'danger', same: 'neutral', ungraded: 'neutral', only_base: 'neutral', only_cand: 'neutral',
};

/** Rapor sürümü: başlatan sürüm (+ notlayan farklıysa "→ notlayan"). */
export function buildText(r: { build?: string; gradeBuild?: string }): string {
  if (!r.build) return r.gradeBuild ? `? → ${r.gradeBuild}` : '—';
  return r.gradeBuild && r.gradeBuild !== r.build ? `${r.build} → ${r.gradeBuild}` : r.build;
}

export interface VersionPoint { build: string; score: number; reports: number; at: number }

/** Sürüm eğilimi: puanı olan raporlar başlatan sürüme göre gruplanır (sürümsüz
 *  rapor girmez); sürüm başına ortalama puan, sürümün İLK raporunun zamanına
 *  göre eskiden yeniye; son 12 sürüm. */
export function versionTrend(reports: SREReplayListItem[]): VersionPoint[] {
  const by = new Map<string, { sum: number; n: number; at: number }>();
  for (const r of reports) {
    if (!r.build || r.summary.score == null) continue;
    const cur = by.get(r.build) ?? { sum: 0, n: 0, at: r.createdAt };
    cur.sum += r.summary.score;
    cur.n += 1;
    cur.at = Math.min(cur.at, r.createdAt);
    by.set(r.build, cur);
  }
  return [...by.entries()]
    .map(([build, v]) => ({ build, score: Math.round((v.sum / v.n) * 10) / 10, reports: v.n, at: v.at }))
    .sort((a, b) => a.at - b.at)
    .slice(-12);
}

/** Karşılaştırmanın varsayılan tabanı: seçili rapordan ÖNCEKİ en yeni rapor. */
export function defaultBase(reports: Pick<SREReplayListItem, 'reportId' | 'createdAt'>[], candId: string): string {
  const cand = reports.find(r => r.reportId === candId);
  if (!cand) return '';
  const older = reports.filter(r => r.createdAt < cand.createdAt).sort((a, b) => b.createdAt - a.createdAt);
  return older[0]?.reportId ?? '';
}
