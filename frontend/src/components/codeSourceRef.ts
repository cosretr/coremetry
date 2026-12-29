import type { AICodeContext } from '@/lib/types';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

// codeSourceRef.ts — v0.10.1044 (operatör: "Kod, dalın ucundan değil çalışan
// sürümden okunsun"). "Kaynak:" satırının ref parçası — kodun HANGİ ref'ten
// okunduğu dürüstçe: çalışan sürümün commit'i mi, dalın ucu mu. İki çizim
// yeri (CopilotExplain) aynı metni bu tek fonksiyondan alır.
export function codeSourceRef(code: Pick<AICodeContext, 'version' | 'branch'>, lang: Lang = currentLang()): string {
  if (code.version) return tf('ui.g.runningVersion', lang, { a: code.version });
  if (code.branch) return tf('ui.g.branch', lang, { a: code.branch });
  return '';
}

// codeStatusLine — v0.10.1330 (operatör: stacktrace'siz trace'te "Kod
// incelemesi" kodsuz kalıyordu). Cevabın başındaki kod DURUM satırı, iki çizim
// yeri (CopilotExplain ilk kart + kod kartı) için TEK yerden:
//   - dosya yok → "⚠ Kod okunamadı — kodsuz analiz. (detay)"; operasyon yolu
//     koştuysa detay operasyonu ve neden okunamadığını söyler;
//   - kod ana operasyondan okunduysa → "stacktrace yok → operasyon kodu
//     üzerinden incelendi: <Dosya.java#L123 ↗> (operasyon: X, +N …)";
//   - stack penceresi geldiyse null (Kaynak satırı yeter).
//
// v0.10.1349 (operatör-bildirimli: HATASIZ trace'te Code Search açıkken de "Kod
// okunamadı … (bu kayıtta stacktrace yok)") — kesin operasyon yokken kod
// FUNCTION_CODE sözlüğünün ADAY operasyonundan okunabilir: satır "kesin değil"
// der (candidate); hiç ad yoksa / adaylar depoda yoksa bunu açıkça söyler.
export type CodeStatusLine =
  | { kind: 'missing'; detail: string }
  | { kind: 'pattern'; more: number; path: string; line: number; label: string; url?: string }
  | { kind: 'operation'; operation: string; others: number; candidate?: boolean; file?: { label: string; url?: string; title: string } };

const NO_STACK = 'bu kayıtta stacktrace yok';

export function codeStatusLine(code: AICodeContext | null | undefined, lang: Lang = currentLang()): CodeStatusLine | null {
  if (!code) return null;
  const files = code.files ?? [];
  const op = code.operation ?? '';
  const candidate = code.operationSource === 'function-code';
  if (!files.length) {
    if (code.source === 'operation' && code.operationLookup === 'none') {
      return { kind: 'missing', detail: t('ui.g.noStacktraceInThisRecord', lang) };
    }
    const cands = code.operationCandidates ?? [];
    if (candidate && cands.length && code.operationLookup === 'failed') {
      // Sunucu gerekçesi zaten "bu kayıtta stacktrace yok; …adayları…" ise tekrar edilmez.
      const why = code.reason && !code.reason.startsWith(NO_STACK) ? `: ${code.reason}` : '';
      return { kind: 'missing', detail: tf('ui.g.noStacktraceInThisRecord2', lang, { c: cands.join(', '), w: why }) };
    }
    if (op && code.operationLookup === 'off') {
      return { kind: 'missing', detail: t('ui.g.noStacktraceInThisRecord3', lang) };
    }
    if (op && code.operationLookup === 'failed') {
      const why = code.reason ? `: ${code.reason}` : '';
      return { kind: 'missing', detail: tf('ui.g.noStacktraceInThisRecord4', lang, { a: op, b: why }) };
    }
    return { kind: 'missing', detail: code.reason ?? '' };
  }
  // v0.10.2683 — desen araması: yer yığından gelmedi, satır bunu açıkça söyler.
  const pat = files.find(f => f.kind === 'pattern');
  if (pat) {
    const ln = pat.line || pat.fromLine;
    return { kind: 'pattern', more: files.length - 1, path: pat.path, line: ln, label: `${pat.path.split('/').pop() ?? pat.path}#L${ln}`, url: pat.url };
  }
  if (!op || code.source !== 'operation') return null;
  const entry = files.find(f => f.kind === 'operation') ?? files[0];
  const base = entry.path.split('/').pop() ?? entry.path;
  return {
    kind: 'operation',
    operation: op,
    others: code.otherOperations?.length ?? 0,
    ...(candidate ? { candidate: true } : {}),
    file: { label: `${base}#L${entry.fromLine}`, url: entry.url, title: tf('ui.g.openInDevOpsLine', lang, { a: entry.path, b: entry.fromLine }) },
  };
}

/** codeStatusLead — satırın başı: kesin operasyon ya da (v0.10.1349) fonksiyon kodu ADAYI. */
export function codeStatusLead(s: { candidate?: boolean }, lang: Lang = currentLang()): string {
  return s.candidate
    ? t('ui.g.noStacktraceReviewedTheCode', lang)
    : t('ui.g.noStacktraceReviewedTheOperations', lang);
}

/** codeStatusOperationTail — "(operasyon: X, +N diğer operasyon okunmadı)"; aday: "(operasyon adayı: X, +N aday okunmadı)". */
export function codeStatusOperationTail(s: { operation: string; others: number; candidate?: boolean }, lang: Lang = currentLang()): string {
  const key = s.candidate
    ? (s.others > 0 ? 'ui.g.candidateOperationCandidatesNotRead' : 'ui.g.candidateOperation')
    : (s.others > 0 ? 'ui.g.operationOtherOperationsNotRead' : 'ui.g.operation');
  return tf(key, lang, { o: s.operation, n: s.others });
}
