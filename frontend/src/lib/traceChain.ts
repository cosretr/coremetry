// traceChain — v0.10.2511 (operatör onaylı düzen, 2026-11-30: "Öneri 1 güzel,
// sadece karar kısmını öneri 2'deki gibi biraz daha uzun tutup arkasını da eski
// yapıdaki gibi mavi background yapabiliriz").
//
// Trace açıklamasının ZİNCİR biçimi (varsayılan): İSTEK KİMLİĞİ, NE OLDU
// satırları ve belirleyici log satırlarının metni sunucunun `trace_evidence`
// bloğundan KODLA çizilir (Go api/explain_trace_identity.go,
// api/explain_trace_flow.go); model yalnız TÜR, KARAR (iki paragraf), LOGLAR
// özeti, belirleyici satır KİMLİKLERİ ve Sonraki adım yazar (Go
// copilot.SystemPromptTraceChain / ParseTraceChain aynası). Saf modül.
import type { TraceEvidenceFlow, TraceEvidenceLogRef, TraceEvidenceView } from './types';
import { matchTraceLabel, type TraceNarrativeLabel } from './traceNarrative';
import { FIX_HEAD, liftFences, splitFences, unliftFlat, type CodeBlockText } from './codeAnswer';

export interface TraceChain {
  label: TraceNarrativeLabel | null;
  /** KARAR paragrafları (0–2; fazlası ikinciye katılır). */
  paras: string[];
  logs: string;
  /** belirleyici satır kimlikleri ("L2"), tekil, ≤2 */
  logRefs: string[];
  /** "Kod bulgusu" düzyazısı, kaynak bloğu; "Önerilen düzeltme" cümlesi, önerilen kod. */
  code: string;
  codeBlock: CodeBlockText | null;
  fix: string;
  fixBlock: CodeBlockText | null;
  /** Sonraki adım maddeleri, ≤2 */
  next: string[];
}

const WAIT_LINE = /^\s*[*_#>\s]*dış bağımlılık bekleme:/i;
const HEAD = String.raw`(?:^|\n)[*_#> \t-]*`;
const TAIL = String.raw`[ \t]*(?:\*\*|__)?[ \t]*:[ \t]*(?:\*\*|__)?`;
const SECTIONS: { key: 'karar' | 'logs' | 'refs' | 'code' | 'fix' | 'next'; re: RegExp }[] = [
  { key: 'karar', re: new RegExp(`${HEAD}karar${TAIL}`, 'i') },
  { key: 'logs', re: new RegExp(`${HEAD}loglar(?:[ \\t]+ne[ \\t]+diyor)?${TAIL}`, 'i') },
  { key: 'refs', re: new RegExp(`${HEAD}belirleyici[ \\t]+satır(?:lar)?(?:ı)?${TAIL}`, 'i') },
  { key: 'code', re: new RegExp(`${HEAD}kod[ \\t]+bulgusu${TAIL}`, 'i') },
  { key: 'fix', re: new RegExp(`${HEAD}${FIX_HEAD}${TAIL}`, 'i') },
  { key: 'next', re: new RegExp(`${HEAD}(?:önerilen[ \\t]+)?sonraki[ \\t]+adım${TAIL}`, 'i') },
];
const BULLET = /^\s*(?:[-*•]|\d+[.)])\s+/;
const REF_ID = /\b[Ll](\d{1,3})\b/g;

const plain = (line: string) => line.replace(/\*\*|__/g, '').replace(/^\s*(?:#{1,6}\s+|[-*•>]\s+)/, '').trim();
const flat = (s: string) => s.split('\n').map(plain).filter(Boolean).join(' ').replace(/\s+/g, ' ').trim();

function paragraphs(s: string): string[] {
  const ps = s.split(/\n[ \t]*\n/).map(flat).filter(Boolean);
  return ps.length > 2 ? [ps[0], ps.slice(1).join(' ')] : ps;
}

/** "L2, L5" → ["L2","L5"] (tekil, ≤2); "yok" → []. */
export function parseTraceChainRefs(s: string): string[] {
  const out: string[] = [];
  for (const m of s.matchAll(REF_ID)) {
    const id = `L${m[1].replace(/^0+/, '')}`;
    if (id === 'L' || out.includes(id)) continue;
    out.push(id);
    if (out.length >= 2) break;
  }
  return out;
}

function bullets(s: string): string[] {
  const out: string[] = [];
  for (const ln of s.split('\n')) {
    const t = ln.trim();
    if (!t) continue;
    if (BULLET.test(t) || !out.length) {
      const p = plain(t.replace(BULLET, ''));
      if (p) out.push(p);
    } else out[out.length - 1] += ` ${plain(t)}`;
  }
  return out.slice(0, 2);
}

/**
 * parseTraceChain — model çıktısı → parçalar (Go copilot.ParseTraceChain).
 * `streaming`: ilk satır henüz bitmediyse boş (yarım etiket metin gibi titremesin).
 */
export function parseTraceChain(text: string, streaming = false): TraceChain {
  const empty: TraceChain = { label: null, paras: [], logs: '', logRefs: [], code: '', codeBlock: null, fix: '', fixBlock: null, next: [] };
  const lines = (text ?? '').replace(/\r/g, '').split('\n').filter(l => !WAIT_LINE.test(l));
  let i = 0;
  while (i < lines.length && !lines[i].trim()) i++;
  if (streaming && i === lines.length - 1 && !SECTIONS[0].re.test(lines[i])) return empty;
  const out = { ...empty };
  if (i < lines.length) {
    out.label = matchTraceLabel(lines[i]);
    if (out.label) i++;
  }
  const { text: rest, blocks } = liftFences(lines.slice(i).join('\n'));
  const cuts = SECTIONS.map(s => {
    const m = s.re.exec(rest);
    return m ? { key: s.key, at: m.index, body: m.index + m[0].length } : null;
  }).filter((c): c is NonNullable<typeof c> => !!c).sort((a, b) => a.at - b.at);
  const part = (key: string) => {
    const j = cuts.findIndex(c => c.key === key);
    if (j < 0) return null;
    return rest.slice(cuts[j].body, j + 1 < cuts.length ? cuts[j + 1].at : rest.length);
  };
  const karar = part('karar');
  out.paras = paragraphs(karar ?? (cuts.length ? rest.slice(0, cuts[0].at) : rest));
  out.logs = flat(part('logs') ?? '');
  out.logRefs = parseTraceChainRefs(part('refs') ?? '');
  const code = splitFences(part('code') ?? '', blocks);
  const fix = splitFences(part('fix') ?? '', blocks);
  out.code = flat(code.prose); out.codeBlock = code.block;
  out.fix = flat(fix.prose); out.fixBlock = fix.block;
  out.paras = out.paras.map(p => unliftFlat(p, blocks));
  out.logs = unliftFlat(out.logs, blocks);
  out.next = bullets(part('next') ?? '').map(n => unliftFlat(n, blocks));
  return out;
}

/** Kimlikleri sunucunun künyesinden çözer; bilinmeyen kimlik atılır (asla çökmez). */
export function resolveTraceLogRefs(v: TraceEvidenceView | null | undefined, ids: string[]): TraceEvidenceLogRef[] {
  const idx = v?.logIndex ?? [];
  const out: TraceEvidenceLogRef[] = [];
  for (const id of ids) {
    const r = idx.find(l => l.id === id);
    if (r && !out.includes(r)) out.push(r);
  }
  return out;
}

/** Model log yorumu yazmadıysa gösterilecek en çok iki satır: hata düzeyi önce, sonra sunucunun sırası. */
export function firstTraceLogs(v: TraceEvidenceView | null | undefined): TraceEvidenceLogRef[] {
  const idx = v?.logIndex ?? [];
  const bad = (l: TraceEvidenceLogRef) => /^(error|fatal|crit)/i.test(l.level);
  return [...idx.filter(bad), ...idx.filter(l => !bad(l))].slice(0, 2);
}

/** v0.10.2514 — "MOB · Mobil, WEB": sözlük adı (sunucu identity.*Names, kodla aynı sıra) varsa kodun yanında. */
export function codesWithNames(codes: string[], names?: string[]): string {
  return codes.map((c, i) => (names?.[i] ? `${c} · ${names[i]}` : c)).join(', ');
}

/** İSTEK KİMLİĞİ satırları (yalnız değeri olanlar), çizim sırasıyla. */
export type TraceIdentityRowKey = 'operation' | 'function' | 'channel' | 'error' | 'result';
export interface TraceIdentityRow { key: TraceIdentityRowKey; value: string; extra?: string; mono?: boolean; bad?: boolean }

export function traceIdentityRows(v: TraceEvidenceView | null | undefined, fmtMs: (ms: number) => string): TraceIdentityRow[] {
  const id = v?.identity;
  if (!id) return [];
  const rows: TraceIdentityRow[] = [];
  if (id.operation) rows.push({ key: 'operation', value: id.operation, extra: id.otherOps ? `(+${id.otherOps})` : undefined });
  if (id.functionCodes?.length) rows.push({ key: 'function', value: codesWithNames(id.functionCodes, id.functionNames), mono: true });
  if (id.channelCodes?.length) rows.push({ key: 'channel', value: codesWithNames(id.channelCodes, id.channelNames), mono: true });
  if (id.errorCode || id.errorMsg) rows.push({ key: 'error', value: id.errorCode ?? '', extra: id.errorMsg, mono: true, bad: true });
  const res = [
    id.http ? `HTTP ${id.http}` : '',
    id.durMs ? fmtMs(id.durMs) : '',
    id.env ?? '',
  ].filter(Boolean);
  // Yalnız durum kodu kırmızı; süre ve ortam nötr kalır (tüm satır kırmızı okunmasın).
  if (res.length) {
    const code = id.http ? res[0] : '';
    const rest = (id.http ? res.slice(1) : res).join(' · ');
    rows.push({ key: 'result', value: code, extra: rest || undefined, bad: !!code && (id.failed || (id.http ?? 0) >= 400) });
  }
  return rows;
}

/** İstek başarılı mı: sunucunun ölçtüğü sonuç belirler; cevabın tür etiketine yalnız istek kimliği yokken bakılır. */
export function traceRequestOk(v: TraceEvidenceView | null | undefined, label: TraceNarrativeLabel | null): boolean {
  const id = v?.identity;
  return id ? !id.failed && (id.http ?? 0) < 400 : label === 'Başarılı';
}

/** Yeni panel görünümünün ölçülen satırları. `k` = değerin önündeki sözcüğün anahtarı (fonksiyon / kanal). */
export interface TraceFactPart { v: string; k?: 'function' | 'channel'; mono?: boolean; strong?: boolean; bad?: boolean }
export interface TraceFactRow { key: 'request' | 'result' | 'error' | 'sideError'; parts: TraceFactPart[] }

/** İstek / Sonuç / Hata satırları; hepsi sunucu verisi. Başarılı istekte hata satırı "Yan hata" olur. */
export function traceFactRows(v: TraceEvidenceView | null | undefined, fmtMs: (ms: number) => string, ok: boolean): TraceFactRow[] {
  const id = v?.identity;
  if (!id) return [];
  const by = new Map(traceIdentityRows(v, fmtMs).map(r => [r.key, r]));
  const rows: TraceFactRow[] = [];
  const add = (key: TraceFactRow['key'], parts: (TraceFactPart | false | undefined)[]) => {
    const p = parts.filter((x): x is TraceFactPart => !!x && !!x.v);
    if (p.length) rows.push({ key, parts: p });
  };
  const op = by.get('operation'), fn = by.get('function'), ch = by.get('channel'), res = by.get('result'), err = by.get('error');
  add('request', [
    op && { v: [op.value, op.extra].filter(Boolean).join(' ') },
    fn && { k: 'function', v: fn.value, mono: true }, ch && { k: 'channel', v: ch.value, mono: true },
  ]);
  if (res) add('result', [{ v: res.value, strong: true, bad: res.bad }, { v: res.extra ?? '' }]);
  const origin = v.flow?.find(f => f.errOrigin);
  // "Ne oldu" çizgisiyle aynı servis: kaynak çağıranın istemci span'iyse hatayı veren, çağrılandır.
  const svc = origin?.to || v.origin?.service || '';
  if (err || svc) {
    const said = (m?: string) => (m && !(id.http && /^\d{3}$/.test(m)) ? m : ''); // çıplak "503" Sonuç satırında zaten var
    const msg = said(err?.extra) || (err?.value ? '' : said(v.chain?.find(h => h.spanId === origin?.spanId)?.error));
    // Kutu başında tek kırmızı öğe: HTTP kodu kırmızı değilse başarısız isteğin hata kodu (yoksa mesajı).
    const red = !ok && !!id.failed && !res?.bad;
    add(ok ? 'sideError' : 'error', [{ v: svc, strong: true }, { v: err?.value ?? '', mono: true, bad: red }, { v: msg, bad: red && !err?.value }]);
  }
  return rows;
}

/**
 * En büyük paylı adım yalnız yavaşlık / zaman aşımında ya da pay ≥%50 iken. v0.10.2523: adım zincirde bir
 * satırsa (sunucu kimliği o satırınkine eşitler) o satır etiketlenir — `row` onun indeksi; değilse ek satır.
 */
export function traceShowSlowest(v: TraceEvidenceView | null | undefined, label: TraceNarrativeLabel | null): { step: TraceEvidenceFlow; row: number } | null {
  const s = v?.slowest;
  if (!s) return null;
  if (label !== 'Yavaşlık' && label !== 'Zaman aşımı' && (s.sharePct ?? 0) < 50) return null;
  return { step: s, row: (v?.flow ?? []).findIndex(r => r.spanId === s.spanId) };
}

const LEAK_ID = /\[?\bL(\d{1,3})\b\]?/g;

/**
 * v0.10.2523 (operatör-bildirimli: "L2 ve L8 satırları …") — model metnine (KARAR / LOGLAR / Sonraki adım)
 * sızmış satır kimliği: çözülürse "<saat> <servis>", çözülmezse silinir (Go copilot.TidyTraceChainLogIDs ikizi;
 * "Belirleyici satır" buraya gelmez). `clock` ns → saat metni.
 */
export function replaceTraceLogIds(s: string, idx: TraceEvidenceLogRef[] | undefined, clock: (ns: number) => string): string {
  if (!s || !/\bL\d/.test(s)) return s;
  const out = s.replace(LEAK_ID, (_m, n: string) => {
    const r = (idx ?? []).find(l => l.id === `L${n.replace(/^0+/, '')}`);
    return r ? `${clock(r.tsNs)} ${r.service}`.trim() : '';
  });
  return out.replace(/\(\s*\)/g, '').replace(/[ \t]{2,}/g, ' ').replace(/[ \t]+([,.;:)])/g, '$1').trim();
}

/**
 * v1.0.12 (operatör-bildirimli: "Cosre cevapları göz yoruyor … karışık") — satır kimliği "<saat> <servis>" olarak
 * açılınca (sunucu ya da replaceTraceLogIds) model aynı adı bir kez daha yazıyordu: "20:53 a-svc satırında a-svc, …".
 * Paragraftaki saatlerin hepsi TEK servise aitse ad bir kez kalır; farklı servisler varsa yalnız hemen ardından
 * yinelenen ad düşer (hangi saatin kime ait olduğu kaybolmaz). Ek almış ad ("a-svc'deki") dokunulmaz.
 */
export function dropRepeatedLogService(s: string, idx: TraceEvidenceLogRef[] | undefined): string {
  const names = [...new Set((idx ?? []).map(l => l.service).filter(Boolean))].sort((a, b) => b.length - a.length);
  if (!s || !names.length) return s;
  const alt = names.map(n => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|');
  // Saatin ardındaki ad: ardından boşluk + satır / kayıt / log / ve / ile geliyorsa düşürülebilir.
  const re = new RegExp(`(\\d{2}:\\d{2}:\\d{2}[.,]\\d{3}) \\x60?(${alt})\\x60?(?=\\s+(?:satır|kayıt|kayd|log|ve\\s|ile\\s))`, 'g');
  const all = [...s.matchAll(new RegExp(`\\d{2}:\\d{2}:\\d{2}[.,]\\d{3} \\x60?(${alt})(?![\\w-])`, 'g'))].map(m => m[1]);
  if (!all.length) return s;
  const single = new Set(all).size === 1;
  const again = (rest: string, svc: string) => new RegExp(`^\\s+(?:satır|kayıt|kayd|log)\\S*\\s+\\x60?${svc.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(?![\\w-])`).test(rest);
  const cut = (keepFirst: boolean) => {
    let n = 0;
    return s.replace(re, (m, clock: string, svc: string, at: number) => {
      const first = n++ === 0;
      if (again(s.slice(at + m.length), svc)) return clock;
      return single && !(keepFirst && first) ? clock : m;
    });
  };
  const out = cut(false);
  return !single || new RegExp(`(?<![\\w-])(?:${alt})(?![\\w-])`).test(out) ? out : cut(true);
}

/** v0.10.2523 — model metninde eşli ters tırnak = satır içi kod; eşsiz ters tırnak atılır. */
export interface InlinePart { code: boolean; v: string }
export function inlineCodeParts(s: string): InlinePart[] {
  const out: InlinePart[] = [];
  const re = /`([^`\n]+)`/g;
  let last = 0;
  const plain = (t: string) => { const v = t.replace(/ ?`( ?)/g, '$1'); if (v) out.push({ code: false, v }); };
  for (const m of s.matchAll(re)) {
    plain(s.slice(last, m.index));
    const v = m[1].trim();
    if (v) out.push({ code: true, v });
    last = (m.index ?? 0) + m[0].length;
  }
  plain(s.slice(last));
  return out;
}
