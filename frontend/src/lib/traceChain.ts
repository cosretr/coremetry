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

export interface TraceChain {
  label: TraceNarrativeLabel | null;
  /** KARAR paragrafları (0–2; fazlası ikinciye katılır). */
  paras: string[];
  logs: string;
  /** belirleyici satır kimlikleri ("L2"), tekil, ≤2 */
  logRefs: string[];
  code: string;
  /** Sonraki adım maddeleri, ≤2 */
  next: string[];
}

const WAIT_LINE = /^\s*[*_#>\s]*dış bağımlılık bekleme:/i;
const HEAD = String.raw`(?:^|\n)[ \t]*(?:[*_#>-]+[ \t]*)*`;
const TAIL = String.raw`[ \t]*(?:\*\*|__)?[ \t]*:[ \t]*(?:\*\*|__)?`;
const SECTIONS: { key: 'karar' | 'logs' | 'refs' | 'code' | 'next'; re: RegExp }[] = [
  { key: 'karar', re: new RegExp(`${HEAD}karar${TAIL}`, 'i') },
  { key: 'logs', re: new RegExp(`${HEAD}loglar(?:[ \\t]+ne[ \\t]+diyor)?${TAIL}`, 'i') },
  { key: 'refs', re: new RegExp(`${HEAD}belirleyici[ \\t]+satır(?:lar)?(?:ı)?${TAIL}`, 'i') },
  { key: 'code', re: new RegExp(`${HEAD}kod[ \\t]+bulgusu${TAIL}`, 'i') },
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
  const empty: TraceChain = { label: null, paras: [], logs: '', logRefs: [], code: '', next: [] };
  const lines = (text ?? '').replace(/\r/g, '').split('\n').filter(l => !WAIT_LINE.test(l));
  let i = 0;
  while (i < lines.length && !lines[i].trim()) i++;
  if (streaming && i === lines.length - 1 && !SECTIONS[0].re.test(lines[i])) return empty;
  const out = { ...empty };
  if (i < lines.length) {
    out.label = matchTraceLabel(lines[i]);
    if (out.label) i++;
  }
  const rest = lines.slice(i).join('\n');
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
  out.code = flat(part('code') ?? '');
  out.next = bullets(part('next') ?? '');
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

/** En büyük paylı adım satırı yalnız yavaşlık / zaman aşımında ya da pay ≥%50 iken. */
export function traceShowSlowest(v: TraceEvidenceView | null | undefined, label: TraceNarrativeLabel | null): TraceEvidenceFlow | null {
  const s = v?.slowest;
  if (!s) return null;
  if (label !== 'Yavaşlık' && label !== 'Zaman aşımı' && s.sharePct < 50) return null;
  if ((v?.flow ?? []).some(r => r.spanId === s.spanId)) return null;
  return s;
}
