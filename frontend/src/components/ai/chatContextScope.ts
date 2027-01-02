import type { PageContext } from '@/lib/types';
import { PRESET_SECONDS } from '@/lib/utils';
import { QUICK_PRESETS } from '@/lib/rangePicker';
import { tCosre } from './capabilityHints';

// chatContextScope — v0.10.1274 (CoSRE adım 5): composer'ın üstündeki AKTİF
// BAĞLAM şeridi ("Servis: X · Env: prod · Son 1 saat · Trace: abcd…").
//
// Sunucu bu kapsamı artık araç argümanlarına KENDİSİ koyuyor
// (internal/api/chat_tool_scope.go); operatör hangi kapsamın gideceğini
// gönderimden ÖNCE görür ve bir öğeyi ✕ ile o konuşma için çıkarabilir.
// Çıkarılan öğe istekten TAMAMEN düşer: düz alan (service/env/rangeS/trace)
// VE sayfa bağlamındaki ikizi (page.service/env/timeRange/traceId) — yoksa
// sunucu page.service'ten servisi geri kurardı (freeLoopScreenService).
// Saf: vitest'li; durum bileşende (URL'ye yazılmaz).

// v0.10.1400 — 'explain': son açıklama turunun takip bağlamı (CopilotChat;
// explainTurn.ts). Düz alanı yok — çıkarma CopilotChat'te tura bağlı tutulur.
// v0.10.2480 (E) — 'problem': Problem sayfasında pencere Problem'in kendi
// penceresi (sunucu istek anında kurar); ✕ → sayfanın aralığı geri gelir.
// v0.10.2550 — 'conv': konuşmanın açık penceresi (✕ → sunucuya statePatch clear window);
// 'convScope': konuşmanın kapsamı (servis · ortam · kodlar; salt okunur, ✕ yok).
export type ContextKey = 'service' | 'env' | 'range' | 'trace' | 'explain' | 'problem' | 'conv' | 'convScope';

export interface ContextBarItem {
  key: ContextKey;
  label: string;
  title: string;
  /** v0.10.2550 — salt okunur öğe (✕ yok). */
  fixed?: boolean;
  /** v0.10.2550 — ekran aralığı geçmişte bitti (çipte belli edilir). */
  stale?: boolean;
}

export interface ChatRequestContext {
  service?: string;
  operation?: string;
  env?: string;
  rangeS?: number;
  toMs?: number;
  trace?: string;
  page?: PageContext;
  pinnedPage?: PageContext;
  /** v0.10.2480 (E) — Problem penceresi çipi açık (sunucuya `problemWindow:true`). */
  problemWindow?: boolean;
  /** v0.10.2543 — rangeS şeritteki aralık seçicisinden (sunucuya `rangePicked:true`: önceki turun penceresi ezmez). */
  rangePicked?: boolean;
}

/** STALE_MS — bitişi şimdiden bu kadar eski mutlak aralık "geçmişte bitti" sayılır (sunucunun pastWindowLabelTR eşiği). */
export const STALE_MS = 2 * 60 * 1000;

/** rangeIsStale — mutlak aralığın bitişi şimdiden eski mi. */
export function rangeIsStale(toMs: number | undefined, nowMs: number): boolean {
  return !!toMs && nowMs - toMs > STALE_MS;
}

/**
 * rangeLabel — "Son 1 saat" / "Son 30 dakika"; mutlak pencere "… · 14:00'te biter".
 * v0.10.2550 — nowMs verilirse ve bitiş geçmişteyse "… · 03.12 22:37'de bitti" (başka gün tarihli).
 */
export function rangeLabel(rangeS: number, toMs?: number, nowMs?: number): string {
  let base: string;
  // v0.10.2536 — tam 1 gün menüdeki ve genel seçicideki adla ("Son 24 saat") yazılır.
  if (rangeS === 86400) base = 'Son 24 saat';
  else if (rangeS >= 86400 && rangeS % 86400 === 0) base = `Son ${rangeS / 86400} gün`;
  else if (rangeS >= 3600 && rangeS % 3600 === 0) base = `Son ${rangeS / 3600} saat`;
  else if (rangeS >= 60) base = `Son ${Math.round(rangeS / 60)} dakika`;
  else base = `Son ${rangeS} saniye`;
  if (!toMs) return base;
  const d = new Date(toMs);
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  if (nowMs !== undefined && rangeIsStale(toMs, nowMs)) {
    const n = new Date(nowMs);
    const sameDay = n.getFullYear() === d.getFullYear() && n.getMonth() === d.getMonth() && n.getDate() === d.getDate();
    const day = sameDay ? '' : `${String(d.getDate()).padStart(2, '0')}.${String(d.getMonth() + 1).padStart(2, '0')} `;
    return `${base.replace(/^Son /, '')} · ${day}${hh}:${mm}'de bitti`;
  }
  return `${base.replace(/^Son /, '')} · ${hh}:${mm}'de biter`;
}

/** Konuşmanın şeride giden hâli (v0.10.2550; convState.ts kurar). */
export interface ConvStripInput {
  /** Açık pencerenin etiketi (sunucu yazar, kullanıcının diliminde); yoksa ''. */
  windowLabel: string;
  /** Servis · ortam · kodlar · problem · istemci (pencere hariç); yoksa ''. */
  scopeLine: string;
}

/**
 * withConversationItems — v0.10.2550 (tek pencere göstergesi): konuşmanın
 * açık penceresi ŞERİTTE ilk çip ("Konuşma: son 1 saat", ✕ ile düşer), kapsam
 * satırı salt okunur çip, ekran aralığı ikincil ve etiketli ("Ekran: 4 saat ·
 * 22:37'de biter"); geçmişte biten ekran aralığı "… 'de bitti" yazar. Kural
 * (soru > tur penceresi > seçici > devralma > ekran) değişmez; ipucu tek
 * cümle. Konuşma yoksa (karşılama) önek yok; geçmişte biten aralık yine "bitti" yazar.
 */
export function withConversationItems(base: readonly ContextBarItem[], c: ChatRequestContext, conv: ConvStripInput | null, nowMs: number): ContextBarItem[] {
  const rule = tCosre('cosre.ctx.rule');
  const out: ContextBarItem[] = [];
  if (conv?.windowLabel) {
    out.push({ key: 'conv', label: tCosre('cosre.ctx.conv').replace('{w}', conv.windowLabel), title: `${rule} ${tCosre('cosre.ctx.convDrop')}` });
  }
  if (conv?.scopeLine) {
    out.push({ key: 'convScope', label: `${tCosre('cosre.ctx.scope')}: ${conv.scopeLine}`, title: tCosre('cosre.ctx.scopeTitle'), fixed: true });
  }
  for (const it of base) {
    if (it.key === 'range' && c.rangeS) {
      const stale = rangeIsStale(c.toMs, nowMs);
      const lbl = rangeLabel(c.rangeS, c.toMs, nowMs);
      out.push({
        ...it,
        // Konuşma başlamadan (karşılama) yalnız bir pencere var: "Ekran:" öneki yok.
        label: conv ? tCosre('cosre.ctx.screen').replace('{w}', lbl) : lbl,
        title: stale ? `${tCosre('cosre.ctx.screenStale')} ${rule}` : `${it.title}. ${rule}`,
        stale: stale || undefined,
      });
    } else {
      out.push(it);
    }
  }
  return out;
}

/** contextBarItems — gönderilecek bağlamın öğeleri (boş alan öğe üretmez). */
export function contextBarItems(c: ChatRequestContext): ContextBarItem[] {
  const out: ContextBarItem[] = [];
  if (c.service) {
    out.push({
      key: 'service',
      label: `Servis: ${c.service}${c.operation ? ` · ${c.operation}` : ''}`,
      title: 'Servis gerektiren araçlar bu servisle çağrılır',
    });
  }
  if (c.env) out.push({ key: 'env', label: `Env: ${c.env}`, title: 'Ortam argümanı verilmeyen araçlara bu ortam uygulanır' });
  if (c.problemWindow) {
    // Sayfada kalmış aralık yerine Problem'in penceresi (başlangıç − 15 dk → bitiş / şimdi);
    // saatleri sunucu adım satırında yazar ("Problem penceresi: 12:35 → şimdi").
    out.push({ key: 'problem', label: tCosre('cosre.ctx.problemWindow'), title: tCosre('cosre.ctx.problemWindowTitle') });
  } else if (c.rangeS && c.rangeS > 0) {
    out.push({ key: 'range', label: rangeLabel(c.rangeS, c.toMs), title: 'Pencere verilmeyen araçlar bu aralığı okur' });
  }
  if (c.trace) {
    out.push({ key: 'trace', label: `Trace: ${c.trace.slice(0, 8)}…`, title: `Seçili trace ${c.trace} — "bu trace" soruları buna bağlanır` });
  }
  return out;
}

function stripPage(p: PageContext | undefined, ex: ReadonlySet<ContextKey>): PageContext | undefined {
  if (!p || ex.size === 0) return p;
  const q: PageContext = { ...p };
  if (ex.has('service')) { delete q.service; delete q.operation; }
  if (ex.has('env')) delete q.env;
  if (ex.has('range')) delete q.timeRange;
  if (ex.has('trace')) { delete q.traceId; delete q.spanId; }
  return q;
}

/** applyContextExclusions — çıkarılan öğeleri istekten düşürür (düz alan + sayfa ikizi). */
export function applyContextExclusions(c: ChatRequestContext, ex: ReadonlySet<ContextKey>): ChatRequestContext {
  if (ex.size === 0) return c;
  return {
    ...c,
    service: ex.has('service') ? '' : c.service,
    operation: ex.has('service') ? '' : c.operation,
    env: ex.has('env') ? '' : c.env,
    rangeS: ex.has('range') ? undefined : c.rangeS,
    rangePicked: ex.has('range') ? undefined : c.rangePicked,
    toMs: ex.has('range') ? undefined : c.toMs,
    trace: ex.has('trace') ? '' : c.trace,
    problemWindow: ex.has('problem') ? false : c.problemWindow,
    page: stripPage(c.page, ex),
    pinnedPage: stripPage(c.pinnedPage, ex),
  };
}

/**
 * shouldResetExclusions — çıkarmalar KONUŞMAYA bağlı: başka bir konuşmaya
 * geçince / temizleyince sıfırlanır; ilk gönderimde kimliğin oluşması
 * ('' → id) aynı konuşmadır, sıfırlamaz.
 */
export function shouldResetExclusions(prev: string | null | undefined, next: string | null | undefined): boolean {
  return !!prev && prev !== next;
}

// ── v0.10.2536 — şeritte aralık / ortam seçicisi (chat audit §5) ──────────
// Seçim konuşmaya bağlı bir GEÇERSİZ KILMA: çıkarmalarla aynı yaşam döngüsü
// (shouldResetExclusions), URL'ye yazılmaz. Öncelik (düşükten yükseğe):
// ekran < seçici < turun kendi penceresi (so.window, requestContext) <
// sorudan çıkarılan pencere (sunucu, chat_state_resolve / chat_slots_context).
// Sunucu araç penceresini düz `rangeS` / `toMs`, ortamı düz `env` alanından
// okur (copilot_chat.go ChatScreenContext); sayfa ikizi (`page.timeRange` /
// `page.env`) yalnız önsöz metnidir — ikisi aynı değere çekilir, çelişmez.

/** Konuşmaya bağlı seçim: `range` = PRESET_SECONDS önayarı; `env` = somut ortam. */
export interface ChatContextOverride {
  range?: string;
  env?: string;
}

/** Şeritteki aralık menüsünün önayarları — genel zaman seçicisinin (QUICK_PRESETS) alt kümesi, onun sırasıyla. */
export const CHAT_RANGE_PRESETS: readonly string[] = QUICK_PRESETS.filter(p => ['15m', '1h', '3h', '6h', '24h', '7d'].includes(p));

/** Menü satırı etiketi: genel seçicinin katalog anahtarı (range.*), sohbetin diliyle. */
export function rangePresetLabel(preset: string): string {
  return tCosre(`range.${preset}`);
}

function overridePage(p: PageContext | undefined, ov: ChatContextOverride): PageContext | undefined {
  if (!p) return p;
  const q: PageContext = { ...p };
  if (ov.range) q.timeRange = { preset: ov.range } as PageContext['timeRange'];
  if (ov.env !== undefined) q.env = ov.env;
  return q;
}

/**
 * applyContextOverride — seçilen aralık / ortamı ekran kapsamının üstüne
 * koyar: göreli pencere (`toMs` temizlenir), Problem penceresi gitmez
 * (turun kendi penceresiyle aynı kural), sayfa ikizleri aynı değere çekilir.
 * Seçim yoksa aynı nesne döner. Çıkarmalardan ÖNCE uygulanır.
 */
export function applyContextOverride(c: ChatRequestContext, ov: ChatContextOverride): ChatRequestContext {
  const rs = ov.range ? PRESET_SECONDS[ov.range] : undefined;
  const hasRange = !!rs;
  const hasEnv = ov.env !== undefined;
  if (!hasRange && !hasEnv) return c;
  const clean: ChatContextOverride = { range: hasRange ? ov.range : undefined, env: ov.env };
  return {
    ...c,
    ...(hasRange ? { rangeS: rs, toMs: undefined, problemWindow: false, rangePicked: true } : {}),
    ...(hasEnv ? { env: ov.env } : {}),
    page: overridePage(c.page, clean),
    pinnedPage: overridePage(c.pinnedPage, clean),
  };
}

/** Menüde işaretli aralık: göreli, Problem penceresi kapalı ve süre eşit. */
export function rangePresetChecked(c: ChatRequestContext, preset: string): boolean {
  return !c.problemWindow && !c.toMs && !!c.rangeS && c.rangeS === PRESET_SECONDS[preset];
}

/** Ekleme çipleri: bağlamda pencere (aralık ya da Problem) / ortam yoksa; ortam için en az bir seçenek gerekir. */
export function contextAddKeys(items: readonly ContextBarItem[], envOptionCount: number): Array<'range' | 'env'> {
  const has = (k: ContextKey) => items.some(i => i.key === k);
  const out: Array<'range' | 'env'> = [];
  if (!has('range') && !has('problem')) out.push('range');
  if (!has('env') && envOptionCount > 0) out.push('env');
  return out;
}

function without(ex: ReadonlySet<ContextKey>, keys: readonly ContextKey[]): ReadonlySet<ContextKey> {
  if (!keys.some(k => ex.has(k))) return ex;
  const n = new Set(ex);
  for (const k of keys) n.delete(k);
  return n;
}

export interface ContextEdit {
  excluded: ReadonlySet<ContextKey>;
  override: ChatContextOverride;
}

/** pickContextRange — aralık seçimi: çıkarılmış aralık geri gelir, seçim geçersiz kılmaya yazılır. */
export function pickContextRange(e: ContextEdit, preset: string): ContextEdit {
  return { excluded: without(e.excluded, ['range']), override: { ...e.override, range: preset } };
}

/** pickContextEnv — ortam seçimi: çıkarılmış ortam geri gelir. */
export function pickContextEnv(e: ContextEdit, env: string): ContextEdit {
  return { excluded: without(e.excluded, ['env']), override: { ...e.override, env } };
}

/**
 * removeContextKey — ✕: öğe bu konuşmadan çıkar (bugünkü davranış) ve o
 * öğenin seçimi de düşer. Seçilmiş bir aralık ✕ ile kalkınca Problem
 * penceresi de geri gelmez (pencere tümüyle çıkar; "+ Zaman aralığı" görünür).
 */
export function removeContextKey(e: ContextEdit, k: ContextKey): ContextEdit {
  const ex = new Set(e.excluded).add(k);
  const ov = { ...e.override };
  if (k === 'range' && ov.range) { delete ov.range; ex.add('problem'); }
  if (k === 'env') delete ov.env;
  return { excluded: ex, override: ov };
}

/**
 * scopeSummary — yazma kutusundaki "Soru kapsamı" düğmesinin yazısı: seçili kapsamın kendisi, sayı değil
 * ("bu trace · son 3 saat · int"). Açıklanan trace ile seçili trace aynıysa tek parça. `pending`: cevabı
 * henüz yazılan açıklamanın etiketi; listede öğesi yoktur ama seçili trace oysa yazı baştan "bu trace" olur.
 */
export function scopeSummary(items: readonly ContextBarItem[], pending?: string): string {
  const bare = (s?: string) => s?.replace(/^[^\p{L}\p{N}]+/u, '') ?? '';
  const at = (k: ContextKey) => bare(items.find(it => it.key === k)?.label);
  const low = (s: string) => s.charAt(0).toLocaleLowerCase('tr') + s.slice(1);
  const val = (s: string) => s.slice(s.indexOf(': ') + 1).trim(); // "Env: int" → "int"; önek yoksa aynen
  const explain = at('explain');
  const trace = at('trace') && `trace ${val(at('trace'))}`;
  const conv = at('conv');
  const range = low(val(at('range')));
  const parts = [
    ...(trace && trace === (explain || bare(pending)) ? [tCosre('cosre.scope.thisTrace')] : [explain && tCosre('cosre.scope.explainOf').replace('{x}', explain), trace]),
    val(at('service')), low(conv), conv && range ? tCosre('cosre.scope.screen').replace('{x}', range) : range, low(at('problem')), val(at('env')),
  ].filter(Boolean);
  const scope = val(at('convScope'));
  if (scope && !scope.split(' · ').every(s => parts.includes(s))) parts.push(scope);
  return parts.join(' · ');
}
