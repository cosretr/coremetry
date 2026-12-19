// logsExplainScope — 2026-12-19 (AI girişleri denetimi S16, D9 a; onaylı mockup
// docs/frontend/mockups/logs-ai-explain.html). Dört log AI girişi tek
// "✨ Logları açıkla" denetimine indi: kapsam seçimi + CoSRE sohbet turu.
// Saf modül (vitest node): kapsam uygunluğu, varsayılan kural, giden bağlam
// (çipler + yük) ve görünen kullanıcı turu. Sunucu ikizi
// internal/api/chat_explain_logs.go (kapsam → eski girişin kanıt katmanı).
import { tf, t, type Lang } from './i18n';
import { durationSec } from './format/duration';
import { sevName } from './utils';
import { mergePatternQuery } from './logFilters';
import type { ChatExplainAsk, ExplainLogsRow, LogsExplainAsk, LogsExplainScope } from './types';

export const LOGS_EXPLAIN_SCOPES: readonly LogsExplainScope[] = ['rows', 'pattern', 'query', 'service'];

/** Desenler sekmesinde seçilen satır (şablon + arama dizesi). */
export interface LogsPatternPick { label: string; query: string }

/** Ekranın bağlamı: süzgeç + pencere + seçimler. */
export interface LogsExplainContext {
  service?: string;
  cluster?: string;
  env?: string;
  search?: string;
  lang?: string;
  team?: string;
  mine?: boolean;
  traceId?: string;
  spanId?: string;
  /** dedektör deseni adı (`?pattern=`, Sinyaller) */
  pattern?: string;
  severity?: number;
  fromNs?: number;
  toNs?: number;
  /** açılan / seçili satırlar (≤12, explainRowsOf) */
  rows?: readonly ExplainLogsRow[];
  /** Desenler sekmesinde seçili desen */
  patternPick?: LogsPatternPick | null;
}

/** Hangi ekran: varsayılan kapsam kuralını sürer. */
export type LogsExplainSurface = 'logs' | 'patterns' | 'service-tab';

/** Seçili desen var mı (dedektör adı ya da Desenler görünümündeki seçim). */
export function hasPatternFocus(c: LogsExplainContext): boolean {
  return !!c.pattern || !!c.patternPick?.query;
}

/**
 * Kapsam uygun mu (uygun olmayan soluk ve seçilemez çizilir). Desen kapsamı:
 * seçili desen varsa her yüzeyde ("Bu desen"); Desenler görünümünde seçimsiz
 * de uygun ("Bu kapsamdaki desenler" — eski "Desenleri anlat", A11 aynen).
 */
export function logsScopeAvailable(scope: LogsExplainScope, c: LogsExplainContext, surface?: LogsExplainSurface): boolean {
  switch (scope) {
    case 'rows': return (c.rows?.length ?? 0) > 0;
    case 'pattern': return hasPatternFocus(c) || surface === 'patterns';
    case 'service': return !!c.service;
    default: return true;
  }
}

/** Ekranda arama ya da seviye süzgeci var mı (servis sekmesinin kuralı). */
export function hasScreenFilter(c: LogsExplainContext): boolean {
  return !!(c.search ?? '').trim() || (c.severity ?? 0) > 0;
}

/**
 * defaultLogsScope — onaylı kural: seçili satır → "Seçili satırlar"; Desenler
 * görünümü → desen kapsamı (seçili desen varsa "Bu desen", yoksa "Bu
 * kapsamdaki desenler"); servis sekmesi → süzgeç varsa
 * "Bu sorgunun sonucu", yoksa "Servis logları"; aksi "Bu sorgunun sonucu".
 * Yalnız `offered` içindeki ve uygun kapsam seçilir.
 */
export function defaultLogsScope(c: LogsExplainContext, surface: LogsExplainSurface, offered: readonly LogsExplainScope[] = LOGS_EXPLAIN_SCOPES): LogsExplainScope {
  const ok = (s: LogsExplainScope) => offered.includes(s) && logsScopeAvailable(s, c, surface);
  if (ok('rows')) return 'rows';
  if (surface === 'patterns' && ok('pattern')) return 'pattern';
  if (surface === 'service-tab' && !hasScreenFilter(c) && ok('service')) return 'service';
  return 'query';
}

/** Kapsamın yükü (sunucu logsExplainAsk). Servis kapsamı arama / seviye taşımaz. */
export function logsExplainPayload(scope: LogsExplainScope, c: LogsExplainContext): LogsExplainAsk {
  const win = c.fromNs && c.toNs && c.toNs > c.fromNs ? { fromNs: c.fromNs, toNs: c.toNs } : {};
  const base = {
    ...(c.service ? { service: c.service } : {}),
    ...(c.cluster ? { cluster: c.cluster } : {}),
    ...(c.env ? { env: c.env } : {}),
    ...win,
  };
  if (scope === 'service') return { scope, ...base };
  const sev = c.severity && c.severity > 0 ? { severity: c.severity } : {};
  if (scope === 'pattern') {
    const search = c.patternPick?.query ? mergePatternQuery(c.search ?? '', c.patternPick.query, false) : (c.search ?? '');
    return {
      scope, ...base, ...sev,
      ...(search ? { search } : {}),
      ...(c.pattern ? { pattern: c.pattern } : {}),
      ...(c.patternPick?.label ? { patternLabel: c.patternPick.label } : {}),
    };
  }
  const out: LogsExplainAsk = {
    scope, ...base, ...sev,
    ...(c.search ? { search: c.search } : {}),
    ...(c.lang ? { lang: c.lang } : {}),
    ...(c.team ? { team: c.team } : {}),
    ...(c.mine ? { mine: true } : {}),
    ...(c.traceId ? { traceId: c.traceId } : {}),
    ...(c.spanId ? { spanId: c.spanId } : {}),
    ...(c.pattern ? { pattern: c.pattern } : {}),
  };
  if (scope === 'rows') out.rows = [...(c.rows ?? [])];
  return out;
}

/** Çip metnini kısaltır (görünen bağlam tek satır kalsın). */
const clip = (s: string, n = 48) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

/** Giden bağlamın çipleri: `on` = kapsamla giden, `off` = ekranda olup GİTMEYEN. */
export function logsExplainChips(scope: LogsExplainScope, c: LogsExplainContext, lang: Lang): { on: string[]; off: string[] } {
  const p = logsExplainPayload(scope, c);
  const on: string[] = [];
  if (scope === 'rows') on.push(tf('logs.ai.ctx.rows', lang, { n: p.rows?.length ?? 0 }));
  if (scope === 'pattern' && hasPatternFocus(c)) on.push(tf('logs.ai.ctx.pattern', lang, { v: clip(c.patternPick?.label || c.pattern || '') }));
  if (p.service) on.push(tf('logs.ai.ctx.service', lang, { v: p.service }));
  if (p.cluster) on.push(tf('logs.ai.ctx.cluster', lang, { v: p.cluster }));
  if (p.env) on.push(tf('logs.ai.ctx.env', lang, { v: p.env }));
  if (scope !== 'pattern' && p.search) on.push(tf('logs.ai.ctx.search', lang, { v: clip(p.search) }));
  if (scope === 'pattern' && c.search) on.push(tf('logs.ai.ctx.search', lang, { v: clip(c.search) }));
  if (p.severity) on.push(tf('logs.ai.ctx.level', lang, { v: sevName(p.severity) }));
  if (p.team) on.push(tf('logs.ai.ctx.team', lang, { v: p.team }));
  if (p.mine) on.push(t('logs.ai.ctx.mine', lang));
  if (p.traceId) on.push(tf('logs.ai.ctx.trace', lang, { v: p.traceId.slice(0, 8) }));
  if (p.fromNs && p.toNs) on.push(tf('logs.ai.ctx.window', lang, { v: durationSec(Math.round((p.toNs - p.fromNs) / 1e9), lang) }));
  const off: string[] = [];
  if (scope === 'service') {
    if (c.search) off.push(tf('logs.ai.ctx.search', lang, { v: clip(c.search) }));
    if (c.severity && c.severity > 0) off.push(tf('logs.ai.ctx.level', lang, { v: sevName(c.severity) }));
  }
  if (scope === 'service' || scope === 'pattern') {
    if (c.team) off.push(tf('logs.ai.ctx.team', lang, { v: c.team }));
    if (c.mine) off.push(t('logs.ai.ctx.mine', lang));
    if (c.traceId) off.push(tf('logs.ai.ctx.trace', lang, { v: c.traceId.slice(0, 8) }));
  }
  if (scope === 'service' && c.pattern) off.push(tf('logs.ai.ctx.pattern', lang, { v: clip(c.pattern) }));
  return { on, off };
}

/** Kapsamın görünen adı (kullanıcı turu + seçenek). Desen kapsamı seçimsizse
 *  "Bu kapsamdaki desenler" (bağlam verilmezse "Bu desen"). */
export function logsScopeLabel(scope: LogsExplainScope, lang: Lang, c?: LogsExplainContext): string {
  if (scope === 'pattern' && c && !hasPatternFocus(c)) return t('logs.ai.scope.patternScope', lang);
  return t(`logs.ai.scope.${scope}`, lang);
}

/**
 * logsExplainIntent — sohbet turu: görünen kullanıcı metni ("Logları açıkla ·
 * Bu sorgunun sonucu · servis checkout · …" — kapsam + giden bağlam) + niyet.
 */
export function logsExplainIntent(scope: LogsExplainScope, c: LogsExplainContext, lang: Lang): { userText: string; explainAsk: ChatExplainAsk } {
  const { on } = logsExplainChips(scope, c, lang);
  const userText = [t('logs.ai.explain', lang), logsScopeLabel(scope, lang, c), ...on].join(' · ');
  return { userText, explainAsk: { kind: 'logs', id: scope, src: 'logs', logs: logsExplainPayload(scope, c) } };
}

/**
 * LOGS_EXPLAIN_PARITY — eski dört girişin işlev eşlemesi (calisma.md "İşlev
 * kaybı yok"); logsExplainScope.test pinler.
 */
// `route` = eski HTTP ucu (2026-12-19 operatör kararıyla kaldırıldı; kanıt
// kurucuları ve istemler sohbet turunda, Go chat_explain_logs.go).
export const LOGS_EXPLAIN_PARITY: ReadonlyArray<{ old: string; sent: string; now: LogsExplainScope[]; route: string }> = [
  { old: 'Logs · Bu logları açıkla (A10)', sent: 'süzgeç + pencere + açılan satırlar (≤12)', now: ['rows', 'query'], route: 'POST /api/copilot/explain-logs' },
  // A11 seçimsiz = "Bu kapsamdaki desenler" (odaksız, paket bayt aynı); seçimle "Bu desen" (+ odak satırı).
  { old: 'Logs › Desenler · Desenleri anlat (A11)', sent: 'servis, cluster, env, arama, seviye, pencere', now: ['pattern'], route: 'POST /api/copilot/explain-log-patterns' },
  { old: 'Servis › Logs · Log özeti (A12)', sent: 'servis + env + pencere (arama / seviye gitmez)', now: ['service'], route: 'POST /api/copilot/explain-service-logs' },
  { old: 'Sinyaller içgörü kartı · Sohbette sor (A13)', sent: 'desen adı', now: ['pattern'], route: 'GET /api/insight/log-pattern/<id> (kart kalır)' },
];
