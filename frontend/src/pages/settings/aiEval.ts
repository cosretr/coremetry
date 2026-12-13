// aiEval.ts — v0.10.940 (Settings › CoSRE › Değerlendirme). AiEvalPanel'in
// SAF yarısı: yüzey seçimi, koşu başı geçme farkı, süre / ilerleme metni,
// varsayılan profil seçimi, karşılaştırma gruplaması, beklentinin okunur
// hâli ve URL yardımcıları.
//
// Neden bileşenin içinde değil: bu kararların her biri SESSİZ yanlışa
// açık — yanlış kıyaslanan bir "Fark" hücresi sahte bir gerileme alarmı
// (kırmızı), yanlış seçilen bir "Profil" satırı operatöre koşunun başka
// bir modelle yapıldığını söyler; ikisinde de ekranda hata görünmez.
// Tablo testli (aiEval.test.ts) ve react-refresh yalnız bileşen dışa
// aktaran dosya istediği için ayrı modülde (aiTuning.ts / aiBudget.ts
// emsali).
import type {
  AIToolset, EvalAgentTrail, EvalCaseResult, EvalCompare, EvalExpect, EvalPathScore, EvalRunStatus, EvalRunSummary, EvalsetCatalog, EvalsetCatalogSurface,
} from '@/lib/types';
import { percent } from '@/lib/format/percent';
import { fmtDateTime } from '@/lib/utils';

/** Değerlendirme sekmesinin URL'de sahip olduğu parametreler. v0.10.940 —
 *  sekmeden çıkınca AiTab bunları siler: dönüşte bayat bir `?case=` çekmeceyi
 *  kendiliğinden yeniden açmasın. `tab` AiTab'ındır, burada değil. */
export const EVAL_URL_PARAMS = ['run', 'case', 'cmp'] as const;

// ── URL ──────────────────────────────────────────────────────────────────

/** v0.10.940 — `prev`in KOPYASINA yamayı uygular (null = sil). Yabancı
 *  parametreler (tablo sıralaması `s_*`, `tab`) korunur — ev kuralı "prev'i
 *  kopyala, sorgu dizgesini sıfırdan kurma" (frontend-design-system §4 (eski frontend-conventions)). */
export function withEvalParams(prev: URLSearchParams, patch: Record<string, string | null>): URLSearchParams {
  const p = new URLSearchParams(prev);
  for (const [k, v] of Object.entries(patch)) {
    if (v) p.set(k, v);
    else p.delete(k);
  }
  return p;
}

/** v0.10.940 — satırın GERÇEK href'i (getRowHref / karşılaştırma linkleri):
 *  orta tık / ⌘-tık yeni sekmede aynı çekmeceyi açar (tablo standardı T7). */
export function evalHref(pathname: string, prev: URLSearchParams, patch: Record<string, string | null>): string {
  const qs = withEvalParams(prev, patch).toString();
  return qs ? `${pathname}?${qs}` : pathname;
}

// ── Yüzey seçimi ────────────────────────────────────────────────────────

/** v0.10.940 — çip tıkı. Boş seçim = TÜMÜ (sunucu sözleşmesi: surfaces []
 *  = hepsi). Tümü seçiliyken bir yüzeye basmak DARALTIR (yalnız o yüzey);
 *  seçim her yüzeyi kapsar hâle gelirse [] 'e döner — "hepsi seçili" ile
 *  "Tümü" iki ayrı hâl olmasın (aynı koşuyu iki farklı `surfaces` ile
 *  kaydetmek Fark sütununun kıyasını bozardı, bkz. passDeltas). Sıra
 *  kataloğun sırasıdır, tıklama sırası değil. */
export function toggleSurface(selected: readonly string[], surface: string, order: readonly string[]): string[] {
  const set = new Set(selected);
  if (set.has(surface)) set.delete(surface);
  else set.add(surface);
  const next = order.filter(s => set.has(s));
  return next.length === order.length ? [] : next;
}

/** Seçimin vaka sayısı (boş seçim = katalog toplamı). */
export function selectionCaseCount(surfaces: readonly EvalsetCatalogSurface[], selected: readonly string[]): number {
  const pick = selected.length ? surfaces.filter(s => selected.includes(s.surface)) : surfaces;
  return pick.reduce((a, s) => a + s.cases, 0);
}

// ── Profil başlığı ──────────────────────────────────────────────────────

export interface ProfileView {
  profileId: string;
  profileLabel: string;
  provider: string;
  model: string;
  baseUrl: string;
}

const viewOf = (s: EvalsetCatalogSurface): ProfileView =>
  ({ profileId: s.profileId, profileLabel: s.profileLabel, provider: s.provider, model: s.model, baseUrl: s.baseUrl });

/** v0.10.940 — başlıktaki "Profil / Model / Uç" satırlarının profili: koşunun
 *  VARSAYILAN yönlenen profili. Öncelik: (1) kataloğun `defaultProfileId`si
 *  (sunucunun ŞU AN varsayılan dediği) bir yüzeye yönleniyorsa o; (2) yoksa
 *  (eski sunucu alanı göndermiyor ya da her yüzey eşlemeyle başka profile
 *  gidiyor) en ÇOK yüzeyin yönlendiği profil (eşitlikte vaka toplamı, sonra
 *  katalog sırası).
 *  Son koşunun `profileId`si BİLEREK girdi değil: o, koşunun BAŞLADIĞI
 *  anın varsayılanı — operatör kardeş sekmede varsayılanı değiştirdikten
 *  sonra başlık eski profili "bir sonraki koşu bununla" diye gösterirdi.
 *  Parametre bu yüzden katalog biçiminde: koşu alanı yanlışlıkla verilemez.
 *  Neden çoğunlukta "ilk / en çok vakalı yüzey" DEĞİL: katalog vaka
 *  sayısına göre sıralı ve en kalabalık yüzey IntentClassify (20 vaka) —
 *  tam da chat-intent eşlemesiyle KÜÇÜK modele yönlenebilen yüzey. Onu
 *  başlığa koymak diğer on bir yüzeyin varsayılan modelini "istisna" gibi
 *  gösterirdi. */
export function pickDefaultProfile(
  catalog: Pick<EvalsetCatalog, 'surfaces' | 'defaultProfileId'> | null | undefined,
): ProfileView | null {
  const surfaces = catalog?.surfaces ?? [];
  if (!surfaces.length) return null;
  const want = catalog?.defaultProfileId;
  if (want) {
    const hit = surfaces.find(s => s.profileId === want);
    if (hit) return viewOf(hit);
  }
  const tally = new Map<string, { n: number; cases: number; first: number; s: EvalsetCatalogSurface }>();
  surfaces.forEach((s, i) => {
    const t = tally.get(s.profileId);
    if (t) { t.n++; t.cases += s.cases; } else tally.set(s.profileId, { n: 1, cases: s.cases, first: i, s });
  });
  const best = [...tally.values()].sort((a, b) => b.n - a.n || b.cases - a.cases || a.first - b.first)[0];
  return viewOf(best.s);
}

/** v0.10.940 — varsayılandan AYRILAN yüzeyler tek satırda:
 *  "IntentClassify → Küçük (qwen3.5-2b)". Hiçbiri yoksa ''. */
export function routingHint(surfaces: readonly EvalsetCatalogSurface[], defaultProfileId: string): string {
  return surfaces
    .filter(s => s.profileId !== defaultProfileId)
    .map(s => `${s.surface} → ${s.profileLabel || s.profileId} (${s.model || '—'})`)
    .join(' · ');
}

// ── Koşular ─────────────────────────────────────────────────────────────

/** Karşılaştırılabilir (bitmiş) koşu: sunucunun compare ucu da yalnız
 *  done / cancelled kabul eder. */
export const isFinished = (s: EvalRunStatus): boolean => s === 'done' || s === 'cancelled';

/** Listede sürmekte olan koşu (liste en yeni önce; sunucu en çok birini
 *  `running` bırakır — çapraz pod kapısı). */
export function activeRun(runs: readonly EvalRunSummary[]): EvalRunSummary | null {
  return runs.find(r => r.status === 'running') ?? null;
}

/** v0.10.940 — `?run=` yokken seçili koşu: en yeni sürmekte / bitmiş koşu.
 *  failed / abandoned atlanır — vakası olmayan ya da yarım bir kaydı
 *  "son koşu" diye açmak, bir önceki sağlam koşunun özetini saklardı.
 *  Hepsi öyleyse en yenisi (boş ekran yerine dürüst bir "Başarısız"). */
export function pickDefaultRunId(runs: readonly EvalRunSummary[]): string | null {
  return (runs.find(r => r.status === 'running' || isFinished(r.status)) ?? runs[0])?.id ?? null;
}

const sameSurfaceSet = (a: readonly string[], b: readonly string[]): boolean => {
  if (a.length !== b.length) return false;
  const s = new Set(a);
  return b.every(x => s.has(x));
};

/** v0.10.940 — "Fark" sütunu: koşunun geçen vaka sayısı eksi, kendisinden
 *  ESKİ ilk karşılaştırılabilir koşununki. Karşılaştırılabilir = ikisi de
 *  `done`, AYNI model, AYNI yüzey seçimi, AYNI vaka sayısı. null = kıyas
 *  yok (soluk "—"). Spec yalnız "aynı model" diyor; üç daraltma bilinçli:
 *   • `cancelled` ve `running` satırı kıyaslanmaz: yarıda kalan koşunun
 *     geçme sayısı kısmi — 10 vakada durdurulmuş bir koşu, önceki tam
 *     koşuya karşı −37 gibi SAHTE bir kırmızı gerileme basardı.
 *   • yüzey seçimi farklıysa kıyaslanmaz: yalnız IntentClassify'ı (20)
 *     koşturmak tam koşuya (51) karşı yine sahte bir düşüş olurdu.
 *   • v0.10.940 — vaka sayısı (`total`) farklıysa kıyaslanmaz: aynı seçimde
 *     fikstür seti değişmiş (sürümler arası vaka eklendi / silindi); 48'de
 *     45 ile 51'de 46 arasındaki "−1" başka vakaları sayar. Soluk "—";
 *     daha eskiye bakılmaz — en yakın kıyaslanabilir koşu tabandır.
 *  Vaka düzeyinde dürüst kıyas zaten aşağıdaki karşılaştırma aracında. */
export function passDeltas(runs: readonly EvalRunSummary[]): Record<string, number | null> {
  const out: Record<string, number | null> = {};
  runs.forEach((r, i) => {
    out[r.id] = null;
    if (r.status !== 'done') return;
    const prev = runs.slice(i + 1).find(o => o.status === 'done' && o.model === r.model
      && sameSurfaceSet(o.surfaces ?? [], r.surfaces ?? []));
    if (prev && prev.total === r.total) out[r.id] = r.pass - prev.pass;
  });
  return out;
}

/** Konuşma kipi yüzeyi (çok turlu üslup ölçümü; ai_evalset_conversation.go). */
export const CONVERSATION_SURFACE = 'ChatConversation';

/** Koşunun "geçen / toplam" metni. Konuşma kipi vakaları AYRI yazılır
 *  (operatör 2026-12-13): gece koşusunda bu tek yüzey onlarca vaka düşürüp
 *  diğer yüzeylerdeki gerilemeyi toplamda görünmez kılıyordu (169 / 231'in 36
 *  düşeni konuşma). Koşuda konuşma vakası yoksa ya da koşu yalnız konuşma
 *  ise tek sayı — eski metin aynen. Sıralama ve "Fark" toplam üzerinden kalır. */
export function runPassText(r: Pick<EvalRunSummary, 'pass' | 'total' | 'bySurface'>): string {
  const conv = (r.bySurface ?? []).find(s => s.surface === CONVERSATION_SURFACE);
  if (!conv || conv.cases <= 0 || conv.cases >= r.total) return `${r.pass} / ${r.total}`;
  return `${r.pass - conv.pass} / ${r.total - conv.cases} · konuşma ${conv.pass} / ${conv.cases}`;
}

/** v0.10.940 — koşu durumunun görünümü (tablo standardı T9: nokta + metin,
 *  renk yalnız SAPMADA). done / running / cancelled nötr — biri beklenen
 *  son, biri işleyen iş, biri operatörün kendi eylemi. failed kırmızı,
 *  abandoned amber (sahibi düşmüş koşu: dikkat ister ama hata değil).
 *  Sınıflar globals.css `.status-dot*` (Monitors / StatusSection ailesi);
 *  satır içi hiza utility (Faz 2 dilim 1 R11: eski `evs-dot`). */
const DOT = 'status-dot mr-1.5 inline-block align-middle';
export const RUN_STATUS_VIEW: Record<EvalRunStatus, { label: string; dot: string; tone?: 'err' | 'warn' }> = {
  running:   { label: 'Koşuyor',     dot: `${DOT} status-dot-operational pulse-dot` },
  done:      { label: 'Bitti',       dot: `${DOT} status-dot-operational` },
  cancelled: { label: 'Durduruldu',  dot: `${DOT} status-dot-operational` },
  failed:    { label: 'Başarısız',   dot: `${DOT} status-dot-outage`, tone: 'err' },
  abandoned: { label: 'Yarım kaldı', dot: `${DOT} status-dot-degraded`, tone: 'warn' },
};

const isRunStatus = (s: string): s is EvalRunStatus => Object.prototype.hasOwnProperty.call(RUN_STATUS_VIEW, s);

/** Bilinmeyen bir durum (yeni sunucu, eski istemci) çökertmesin: nötr, ham ad. */
export function runStatusView(s: string): { label: string; dot: string; tone?: 'err' | 'warn' } {
  return isRunStatus(s) ? RUN_STATUS_VIEW[s] : { label: s || '—', dot: `${DOT} status-dot-operational` };
}

/** Karşılaştırma seçicisinin adayları: bitmiş, seçiliden farklı koşular. */
export function compareCandidates(runs: readonly EvalRunSummary[], headId: string | null): EvalRunSummary[] {
  return runs.filter(r => r.id !== headId && isFinished(r.status));
}

// ── Araç seti (v0.10.1311) ──────────────────────────────────────────────

/** v0.10.1311 — araç setinin okunur adı (Ayarlar › AI model profilleri ile
 *  aynı sözcükler): simple → "basit", full → "tam"; ''/yok → null (hücre
 *  soluk "—": döngü yüzeyi yok ya da v0.10.1311 öncesi koşu). */
export function toolsetLabel(ts: AIToolset | string | undefined | null): string | null {
  if (ts === 'simple') return 'basit';
  if (ts === 'full') return 'tam';
  return null;
}

/** v0.10.1311 — koşu satırının araç seti metni + ipucu: açık seçim
 *  "(açık)" ekiyle; otomatik çözüm eksiz. */
export function runToolsetView(r: Pick<EvalRunSummary, 'toolset' | 'toolsetPinned'>): { text: string | null; title: string } {
  const label = toolsetLabel(r.toolset);
  if (!label) return { text: null, title: 'Araç seti uygulanmadı — koşuda serbest döngü yüzeyi yok' };
  return r.toolsetPinned
    ? { text: `${label} (açık)`, title: 'Koşu başlatılırken açıkça seçildi' }
    : { text: label, title: 'Otomatik — üretim profilinin araç seti (açık ayar ya da model adı ≤12B → basit)' };
}

// ── Süre / sayı biçimi ──────────────────────────────────────────────────

/** "4 dk 10 sn" / "45 sn" / "1 sa 2 dk" — ilerleme satırının süresi. */
export function fmtDurationMs(ms: number): string {
  const s = Math.max(0, Math.floor((Number.isFinite(ms) ? ms : 0) / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (h > 0) return `${h} sa ${m} dk`;
  if (m > 0) return `${m} dk ${s % 60} sn`;
  return `${s} sn`;
}

/** v0.10.940 — saniye, tek ondalık, tr-TR ("1,4"). Tablo standardı T4:
 *  sayı arayüz fontunda; birim başlıkta ("Ort. süre sn"). */
export function fmtSec1(ms: number): string {
  return ((Number.isFinite(ms) ? ms : 0) / 1000).toLocaleString('tr-TR', { minimumFractionDigits: 1, maximumFractionDigits: 1 });
}

/** İki ondalık tr-TR (rubrik, atıf oranı). */
export function fmtDec2(x: number): string {
  return (Number.isFinite(x) ? x : 0).toLocaleString('tr-TR', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

/** İşaretli tam sayı: +2 / −3 / 0 (gerçek eksi işareti, tire değil). */
export function fmtSignedInt(n: number): string {
  if (n > 0) return `+${n}`;
  if (n < 0) return `−${Math.abs(n)}`;
  return '0';
}

/** İşaretli iki ondalık: +0,02 / −0,10 / 0,00. */
export function fmtSigned2(x: number): string {
  const v = Number.isFinite(x) ? x : 0;
  const abs = fmtDec2(Math.abs(v));
  if (abs === fmtDec2(0)) return abs;
  return v > 0 ? `+${abs}` : `−${abs}`;
}

/** Koşu zamanı "dd.mm.yyyy HH:mm" (fmtDateTime ailesi, yerelden bağımsız). */
export function fmtRunTime(iso: string): string {
  const ms = Date.parse(iso);
  if (!iso || !Number.isFinite(ms)) return '—';
  return fmtDateTime(ms).slice(0, -3);
}

/** Koşunun süresi: bitmişse finishedAt − startedAt, sürüyorsa now − startedAt. */
export function runElapsedMs(run: Pick<EvalRunSummary, 'startedAt' | 'finishedAt'>, nowMs: number): number {
  const start = Date.parse(run.startedAt);
  const end = run.finishedAt ? Date.parse(run.finishedAt) : nowMs;
  if (!Number.isFinite(start) || !Number.isFinite(end)) return 0;
  return Math.max(0, end - start);
}

/** İlerleme çubuğunun yüzdesi (0..100). */
export function progressPct(run: Pick<EvalRunSummary, 'done' | 'total'>): number {
  if (!run.total || run.total <= 0) return 0;
  return Math.min(100, Math.max(0, Math.round((run.done / run.total) * 100)));
}

/** v0.10.940 — koşu sürerken tek satır. Son cümle bilinçli: koşu sunucuda
 *  (context.Background'a bağlı iş) sürer, sekmeyi kapatmak onu durdurmaz —
 *  operatörün sayfada beklemesi için bir sebep yok. */
export function progressText(run: Pick<EvalRunSummary, 'done' | 'total' | 'startedAt' | 'finishedAt'>, nowMs: number): string {
  return `Koşuyor · ${run.done} / ${run.total} vaka · ${fmtDurationMs(runElapsedMs(run, nowMs))} · sayfadan ayrılabilirsin, koşu sunucuda sürer`;
}

// ── Vakalar ─────────────────────────────────────────────────────────────

/** Kalan (başarısız) vakalar: atlanan vaka kalmış sayılmaz. */
export function failingCases(cases: readonly EvalCaseResult[]): EvalCaseResult[] {
  return cases.filter(c => !c.ok && !c.skipped);
}

/** "Neden" hücresi: ilk kalma gerekçesi, yoksa taşıma hatası. */
export function caseReason(c: Pick<EvalCaseResult, 'fails' | 'error'>): string {
  return (c.fails ?? [])[0] || c.error || '';
}

const quoteList = (xs: readonly string[]) => xs.map(x => `«${x}»`).join(', ');
const KNOWN_ENTITY_PREVIEW = 8;

/** v0.10.940 — fikstür beklentisinin okunur satırları (çekmecenin
 *  "Beklenti" bölümü; ham JSON ayrıca <pre>'de). Sıra puanlamanın sırası:
 *  önce kaldıran koşullar, sonra bağlam (bilinen varlıklar), en sonda ölçü
 *  (süre hedefi — kaldırmaz, sunucu onu yalnız ölçer). */
export function expectLines(e: EvalExpect | null | undefined): string[] {
  if (!e) return [];
  const out: string[] = [];
  if (e.mustContain?.length) out.push(`İçermeli: ${quoteList(e.mustContain)}`);
  if (e.mustNotContain?.length) out.push(`İçermemeli: ${quoteList(e.mustNotContain)}`);
  if (e.keyFacts?.length) out.push(`Anahtar olgular: ${quoteList(e.keyFacts)}`); // v0.10.1316
  // v0.10.1316 — ajan kipi araç yolu (kaldıran koşullar; tek çağrılı vakada
  // expectedTools yalnız bilgi — sunucu onu ajan kipinde sınar).
  if (e.expectedTools?.length) out.push(`Koşması gereken araçlar: ${e.expectedTools.join(', ')}`);
  if (e.anyOfTools?.length) out.push(`Araçlardan en az biri: ${e.anyOfTools.join(' / ')}`);
  // v0.10.2533 — beklenen argümanlar (anahtar sıralı).
  for (const a of e.expectArgs ?? []) {
    const kv = Object.keys(a.args).sort().map(k => `${k}=${a.args[k]}`).join(' ');
    out.push(`Beklenen argüman: ${a.tools.join(' / ')} ${kv}`);
  }
  if (e.forbiddenTools?.length) out.push(`Denenmemesi gereken araçlar: ${e.forbiddenTools.join(', ')}`);
  if (e.maxToolCalls !== undefined && e.maxToolCalls !== null) out.push(`Araç çağrısı üst sınırı: ${e.maxToolCalls}`);
  if (e.expectTier) out.push(`Beklenen kademe: ${tierLabel(e.expectTier)} (${e.expectTier})`);
  if (e.intent) {
    const intents = [e.intent, ...(e.intentAnyOf ?? [])].join(' / '); // v0.10.1476 — kabul kümesi
    out.push(`Niyet: ${intents}${e.intentService ? ` · servis: ${e.intentService}` : ''}`);
  }
  if (e.maxAnswerRunes) out.push(`Cevap uzunluğu üst sınırı: ${e.maxAnswerRunes.toLocaleString('tr-TR')} karakter`); // v0.10.1476
  if (e.verdicts?.length) out.push(`Kabul edilen hüküm: ${e.verdicts.join(' / ')}`);
  if (e.minEvidenceCitationRate !== undefined && e.minEvidenceCitationRate !== null) {
    out.push(`Asgari kanıt atıf oranı: ${fmtDec2(e.minEvidenceCitationRate)}`);
  }
  if (e.maxUnknownEntities !== undefined && e.maxUnknownEntities !== null) {
    out.push(`Uydurma ad üst sınırı: ${e.maxUnknownEntities}`);
  }
  if (e.knownEntities?.length) {
    const head = e.knownEntities.slice(0, KNOWN_ENTITY_PREVIEW).join(', ');
    const more = e.knownEntities.length > KNOWN_ENTITY_PREVIEW ? ` … (+${e.knownEntities.length - KNOWN_ENTITY_PREVIEW})` : '';
    out.push(`Bilinen varlıklar (${e.knownEntities.length}): ${head}${more}`);
  }
  if (e.knownTeams?.length) out.push(`Bilinen takımlar: ${e.knownTeams.join(', ')}`);
  if (e.maxLatencyMs) out.push(`Süre hedefi: ${fmtSec1(e.maxLatencyMs)} sn (ölçü — aşılması vakayı kaldırmaz)`);
  if (e.maxTokens) out.push(`Token hedefi: ${e.maxTokens.toLocaleString('tr-TR')} (ölçü — aşılması vakayı kaldırmaz)`); // v0.10.1316
  return out;
}

// ── Ajan kipi (v0.10.1316) ──────────────────────────────────────────────

/** v0.10.1316 — aisurface kademesinin okunur adı (çekmece künyesi ve
 *  beklenti satırı). Bilinmeyen kademe ham adıyla. */
const TIER_LABEL: Record<string, string> = {
  loop: 'döngü', guided: 'kılavuz', intent: 'niyet', wiki: 'wiki', rag: 'doküman', drawer: 'çekmece',
  scope: 'kapsam', 'doc-rows': 'doküman satırı', operation: 'operasyon', memory: 'hafıza', explain: 'açıklama', 'code-sticky': 'kod kilidi', clarify: 'netleştirme', 'step-redirect': 'adım yönlendirme', 'turn-limit': 'tur sınırı', other: 'diğer', // v0.10.1400 — explain; v0.10.1465 — code-sticky; v0.10.1571 — clarify
};
export function tierLabel(tier: string | undefined | null): string {
  if (!tier) return '—';
  return TIER_LABEL[tier] ?? tier;
}

/** v0.10.1316 — token sayısı: ≥1000 ise tek ondalık "k" (tr-TR: "6,1k"),
 *  altı tam sayı. null / sonlu değil → null (hücre soluk "—"). */
export function fmtTokensK(n: number | null | undefined): string | null {
  if (n === null || n === undefined || !Number.isFinite(n)) return null;
  if (Math.abs(n) < 1000) return Math.round(n).toLocaleString('tr-TR');
  return `${(n / 1000).toLocaleString('tr-TR', { minimumFractionDigits: 1, maximumFractionDigits: 1 })}k`;
}

/** v0.10.1316 — yüzey özetinin "Araç çağrısı" hücresi: ortalama, tek
 *  ondalık; null (ajan vakası yok / eski koşu) → null. */
export function fmtAvg1(n: number | null | undefined): string | null {
  if (n === null || n === undefined || !Number.isFinite(n)) return null;
  return n.toLocaleString('tr-TR', { minimumFractionDigits: 1, maximumFractionDigits: 1 });
}

/** Vaka rozeti (T9: kalan kırmızı, geçen/atlanan nötr). v0.10.1476 —
 *  altyapı hatası (sağlayıcı 5xx / zaman aşımı / kota) ayrı ad: puanlanmadı. */
export function caseBadgeLabel(c: Pick<EvalCaseResult, 'ok' | 'skipped' | 'error' | 'infraError'>): string {
  if (c.skipped) return c.infraError ? 'altyapı hatası' : 'atlandı';
  return c.ok ? 'geçti' : c.error ? 'hata' : 'kaldı';
}

/** v0.10.1316 — çekmecenin "Araç izi" künyesi:
 *  "döngü · 3 tur · 4 çağrı (1 atlandı) · 6,1k token" (+ bütçe doldu / derin). */
export function agentMetaLine(tr: EvalAgentTrail): string {
  const parts = [tierLabel(tr.tier), `${tr.rounds} tur`, `${tr.calls} çağrı${tr.skipped ? ` (${tr.skipped} atlandı)` : ''}`,
    `${fmtTokensK(tr.inputTokens + tr.outputTokens) ?? '0'} token`];
  if (tr.capped) parts.push('bütçe doldu');
  if (tr.deep) parts.push('derin');
  if (tr.bound) parts.push(`servis ${tr.bound}`); // v0.10.1476
  // v0.10.2468 — gölge doğrulayıcı ve alıntı denetimi (yalnız ölçüldüyse).
  if (tr.verify && tr.verify.checked > 0) parts.push(tr.verify.mismatch ? `doğrulayıcı ${tr.verify.mismatch} uyuşmazlık` : 'doğrulayıcı geçti');
  if (tr.quoteChecked) parts.push(tr.quoteMismatch ? `alıntı ${tr.quoteMismatch}/${tr.quoteChecked} uyuşmadı` : `alıntı ${tr.quoteChecked} birebir`);
  return parts.join(' · ');
}

/** Vakayı cevaplayan kademe · rota (rapordaki "Kademe · rota" sütunu):
 *  ajan izi tek değer, konuşma vakası tur başına tekil değerler sırayla
 *  "→" ile. Alan yoksa (tek çağrı / eski koşu) ''. */
export function caseTierRoute(c: Pick<EvalCaseResult, 'agent' | 'turns'>): string {
  const one = (tier?: string, route?: string) => [tier, route].filter(Boolean).join(' · ');
  if (c.agent) return one(c.agent.tier, c.agent.route);
  const out: string[] = [];
  for (const t of c.turns ?? []) {
    const v = one(t.tier, t.route);
    if (v && !out.includes(v)) out.push(v);
  }
  return out.join(' → ');
}

export interface TrailRow {
  key: string;
  n: number;
  tool: string;
  /** "ön-yükleme" (guided) ya da '' (modelin çağrısı). */
  origin: string;
  status: 'ok' | 'err' | 'skipped';
  statusLabel: string;
  /** "120 ms · 2.048 B"; atlanan adımda ''. */
  meta: string;
  args: string;
  preview: string;
}

/** v0.10.1316 — izin adımları, sıralı liste satırları (tablo değil: ≤12
 *  sabit sıralı adım, sıralama/yeniden boyut anlamsız). Durum metni rengi
 *  yalnız sapmada (hata) taşır. */
export function trailRows(tr: EvalAgentTrail | null | undefined): TrailRow[] {
  return (tr?.steps ?? []).map(st => {
    const status: TrailRow['status'] = st.skipped ? 'skipped' : st.ok ? 'ok' : 'err';
    return {
      key: `${st.i}-${st.tool}`, n: st.i, tool: st.tool,
      origin: st.origin === 'guided' ? 'ön-yükleme' : '',
      status, statusLabel: status === 'skipped' ? 'atlandı' : status === 'ok' ? 'tamam' : 'hata',
      meta: st.skipped ? '' : `${Math.max(0, st.ms).toLocaleString('tr-TR')} ms · ${Math.max(0, st.bytes).toLocaleString('tr-TR')} B`,
      args: st.args, preview: st.preview,
    };
  });
}

// ── Karşılaştırma ───────────────────────────────────────────────────────

export interface CompareGroup {
  key: 'stillFailing' | 'newlyFailing' | 'regressed' | 'newlyPassing' | 'improved';
  title: string;
  /** Başlık tonu — yalnız kötüleşme gruplarında (T9). */
  tone?: 'err';
  items: Array<{ id: string; surface: string; detail?: string }>;
}

/** v0.10.940 — EvalCompare → boş olmayan gruplar. Sıra operatörün
 *  sorusunun sırası: önce ne BOZULDU (yeni kalanlar, rubriği düşenler),
 *  sonra ne düzeldi. Listeler null gelse de (eski sunucu) çökmez.
 *  v0.10.2628 — başa "İki koşuda da kalanlar": aynı sürümün iki koşusu
 *  arasında bile vakalar yer değiştirir (model değişkenliği); iki koşuda da
 *  kalan vaka gürültü değil, iş listesidir. */
export function compareGroups(cmp: EvalCompare): CompareGroup[] {
  const delta = (d: { before: number; after: number }) => `${fmtDec2(d.before)} → ${fmtDec2(d.after)}`;
  const groups: CompareGroup[] = [
    { key: 'stillFailing', title: 'İki koşuda da kalanlar', tone: 'err', items: (cmp.stillFailing ?? []).map(c => ({ id: c.id, surface: c.surface })) },
    { key: 'newlyFailing', title: 'Yeni kalanlar', tone: 'err', items: (cmp.newlyFailing ?? []).map(c => ({ id: c.id, surface: c.surface })) },
    { key: 'regressed', title: 'Rubriği düşenler', tone: 'err', items: (cmp.regressed ?? []).map(c => ({ id: c.id, surface: c.surface, detail: delta(c) })) },
    { key: 'newlyPassing', title: 'Yeni geçenler', items: (cmp.newlyPassing ?? []).map(c => ({ id: c.id, surface: c.surface })) },
    { key: 'improved', title: 'Rubriği yükselenler', items: (cmp.improved ?? []).map(c => ({ id: c.id, surface: c.surface, detail: delta(c) })) },
  ];
  return groups.filter(g => g.items.length > 0);
}

/** v0.10.940 — karşılaştırmanın tek satırlık özeti:
 *  "26.09.2026 18:40 · v0.10.939 · 46 / 51 → 26.09.2026 19:10 · v0.10.940 ·
 *  48 / 51 · rubrik ortalaması +0,02" (+ yalnız bir tarafta olan vakalar). */
export function compareSummary(cmp: EvalCompare): string {
  // v0.10.1311 — araç seti biliniyorsa tarafın künyesinde (full ↔ simple kıyası).
  const side = (s: EvalCompare['base']) => {
    const ts = toolsetLabel(s.toolset);
    return `${fmtRunTime(s.startedAt)} · ${s.appVersion || '—'}${ts ? ` · ${ts}` : ''} · ${s.pass} / ${s.total}`;
  };
  const parts = [`${side(cmp.base)} → ${side(cmp.head)}`, `rubrik ortalaması ${fmtSigned2(cmp.rubricMeanDelta)}`];
  // v0.10.1316 — iki tarafta da ajan vakası varsa araç çağrısı ortalaması.
  const bt = fmtAvg1(cmp.base.toolCallsMean), ht = fmtAvg1(cmp.head.toolCallsMean);
  if (bt && ht) parts.push(`araç çağrısı ort. ${bt} → ${ht}`);
  const onlyBase = (cmp.onlyInBase ?? []).length;
  const onlyHead = (cmp.onlyInHead ?? []).length;
  if (onlyBase) parts.push(`yalnız tabanda ${onlyBase} vaka`);
  if (onlyHead) parts.push(`yalnız seçilide ${onlyHead} vaka`);
  return parts.join(' · ');
}

/** v0.10.2110 (kalite döngüsü D5) — günlük koşu özeti. Kaynak koşu listesi
 *  (son 20; elle koşular da orada) — yeni uç yok. */
export interface DailyEvalView {
  /** Listede günlük koşu yok. */
  none: boolean;
  /** En yeni günlük koşu (durumu ne olursa olsun). */
  last: EvalRunSummary | null;
  /** Bitmiş ve en az bir vakası puanlanmış günlük koşuların rubrik
   *  ortalaması, eskiden yeniye (sparkline). */
  trend: number[];
  /** En yeni günlük koşu bitmiş, puanlanmış ve rubrik ortalaması eşiğin altında. */
  below: boolean;
  /** Önce düz cümle (detay sayfaları sade). */
  sentence: string;
}

/** Puanlanan vaka var mı: rubrik ortalaması hiç puanlanmamışken 0 (tip
 *  sözleşmesi) — o 0 "eşik altı" sayılmaz, trende girmez. */
const scored = (r: EvalRunSummary): boolean => r.pass + r.fail > 0;

/** v0.10.2110 — SAF: günlük koşuların görünümü. threshold yoksa (eski
 *  sunucu) rozet hiç yanmaz. */
export function dailyEvalView(runs: readonly EvalRunSummary[], threshold?: number): DailyEvalView {
  const daily = runs.filter(r => r.daily).slice().sort((a, b) => Date.parse(a.startedAt) - Date.parse(b.startedAt));
  const last = daily.length ? daily[daily.length - 1] : null;
  const trend = daily.filter(r => r.status === 'done' && scored(r)).map(r => r.rubricMean);
  if (!last) {
    return {
      none: true, last: null, trend, below: false,
      sentence: 'Henüz günlük koşu yok. Worker her gün 02:00 UTC’den sonra gömülü vakaları bir kez koşar; '
        + 'model profilleri yerel (self-hosted) işaretli değilse koşmaz.',
    };
  }
  const when = fmtRunTime(last.startedAt);
  const thr = typeof threshold === 'number' && Number.isFinite(threshold) ? threshold : null;
  let below = false;
  let sentence: string;
  switch (last.status) {
    case 'running':
      sentence = `Günlük koşu sürüyor (başlangıç ${when}, ${last.done} / ${last.total} vaka).`;
      break;
    case 'done':
      if (!scored(last)) {
        sentence = `Son günlük koşu ${when}: puanlanan vaka yok (${last.skipped} vaka atlandı).`;
        break;
      }
      below = thr !== null && last.rubricMean < thr;
      sentence = `Son günlük koşu ${when}: ${last.pass} / ${last.total} vaka geçti, rubrik ortalaması ${fmtDec2(last.rubricMean)}`
        + (thr === null ? '.' : below ? `, eşik ${fmtDec2(thr)} altında.` : ` (eşik ${fmtDec2(thr)}).`);
      break;
    case 'failed':
      sentence = `Son günlük koşu ${when} tamamlanmadı${last.error ? `: ${last.error}` : '.'}`;
      break;
    case 'cancelled':
      sentence = `Son günlük koşu ${when} durduruldu (${last.done} / ${last.total} vaka).`;
      break;
    default:
      sentence = `Son günlük koşu ${when} yarım kaldı (${last.done} / ${last.total} vaka).`;
  }
  return { none: false, last, trend, below, sentence };
}

/** v0.10.2111 (kalite döngüsü D6) — SAF: aday vakalar bölümünün düz cümlesi. */
export function candidateSentence(rows: readonly { accepted: boolean }[], ttlDays: number): string {
  const accepted = rows.filter(r => r.accepted).length;
  const pending = rows.length - accepted;
  const base = `Gece kalite işi her gün en kötü 5 cevabı aday olarak önerir. Kabul edilen aday günlük koşuya `
    + `(canlı CoSRE döngüsünden) ve «evalset indir» dosyasına girer; kabul edilmeyen ${ttlDays} gün sonra listeden düşer. `
    + `Adaylar CI kapısına girmez.`;
  if (rows.length === 0) return base;
  return `${base} Şu an ${pending} aday bekliyor, ${accepted} kabul edilmiş.`;
}

/** v0.10.2533 (chat-improvement dilim 2) — SAF: pay / payda → oran; payda 0 = null. */
export function pathRatio(ok: number, n: number): number | null {
  return n > 0 ? ok / n : null;
}

/** v0.10.2533 — koşunun döngü-önce geçme, doğru araç ve argüman oranları (yok = null). */
export interface PathScoreView {
  loopFirst: number | null;
  tool: number | null;
  args: number | null;
  /** v0.10.2553 — çekimserlik seti geçme oranı. */
  abstain: number | null;
}

export function pathScoreView(ps: EvalPathScore | undefined): PathScoreView {
  if (!ps) return { loopFirst: null, tool: null, args: null, abstain: null };
  return {
    loopFirst: pathRatio(ps.loopFirstPass, ps.loopFirstN),
    tool: pathRatio(ps.toolOk, ps.toolN),
    args: pathRatio(ps.argsOk, ps.argsN),
    abstain: pathRatio(ps.abstainOk ?? 0, ps.abstainN ?? 0),
  };
}

/** v0.10.2533 — yüzde hücresi ("%83"); null → null (soluk "—"). Yönetim ekranı: TR. */
export function pathPct(v: number | null): string | null {
  return v === null ? null : percent(v, 'tr', { from: 'ratio', digits: 0 });
}

/** v0.10.2533 — koşu geçmişinin "Doğru araç" hücresi: "%80 · arg %60". */
export function toolCellText(ps: EvalPathScore | undefined): string | null {
  const v = pathScoreView(ps);
  const tool = pathPct(v.tool);
  const args = pathPct(v.args);
  if (!tool && !args) return null;
  return [tool, args ? `arg ${args}` : null].filter(Boolean).join(' · ');
}

/** v0.10.2533 — günlük koşuların döngü-önce ve doğru araç çizgisi (bitmiş,
 *  ölçülmüş koşular; eskiden yeniye) ve son değerler. */
export interface DailyPathView {
  loopFirst: number[];
  tool: number[];
  abstain: number[];
  last: PathScoreView;
}

export function dailyPathView(runs: readonly EvalRunSummary[]): DailyPathView {
  const done = runs.filter(r => r.daily && r.status === 'done' && r.pathScore)
    .slice().sort((a, b) => Date.parse(a.startedAt) - Date.parse(b.startedAt))
    .map(r => pathScoreView(r.pathScore));
  return {
    loopFirst: done.flatMap(v => (v.loopFirst === null ? [] : [v.loopFirst])),
    tool: done.flatMap(v => (v.tool === null ? [] : [v.tool])),
    abstain: done.flatMap(v => (v.abstain === null ? [] : [v.abstain])),
    last: done.length ? done[done.length - 1] : { loopFirst: null, tool: null, args: null, abstain: null },
  };
}
