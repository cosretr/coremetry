// chatFailure — v0.10.2533 (chat-improvement dilim 7). v2 sohbet hatasının
// gösterilecek hâli. v1'in chatErrorText'i bilinmeyen hatayı HAM basar; v2'de:
//   • çevrimdışı / bağlantı kopması → anlaşılır cümle (yeniden dene çağıranda;
//     otomatik sessiz yeniden gönderim YOK: tur sunucuda koşmuş olabilir);
//   • sunucunun kendi Türkçe cümlesi (deadline / overflow / cancelled sınıfı ya
//     da sınıfsız Türkçe metin) → olduğu gibi;
//   • aiErrorHint'in tanıdığı sağlayıcı hatası → ipucu, ham metin ayrıntıda;
//   • tanınmayan → genel cümle, ham metin ayrıntıda (HelpTip arkasında).
// SAF: tablo testli (chatFailure.test.ts).
import { apiErrorText } from '@/lib/apiErrorText';
import { chatErrorText } from '@/components/ai/chatErrorText';
import { tCosre } from '@/components/ai/capabilityHints';

export type CosreFailureKind = 'offline' | 'disconnect' | 'server' | 'hint' | 'unknown';

export interface CosreFailureView {
  kind: CosreFailureKind;
  text: string;
  /** Ayrıntı ipucundaki ham metin; null = metin zaten kendisi. */
  raw: string | null;
}

/** Sunucunun data-error `class`ı (internal/cosre/uistream/errors.go) — metni zaten okunur cümle olanlar. */
const SERVER_SENTENCE = new Set(['deadline', 'overflow', 'cancelled']);

/** Tarayıcı / AI SDK'nın ağ hatası metinleri (Chrome, Firefox, Safari, undici) + sunucunun "closed" metni. */
const NETWORK_RE = /failed to fetch|networkerror|network error|load failed|network connection was lost|terminated|err_network|err_internet_disconnected|econnreset|socket hang up|stream closed before completion|body stream|premature close/i;

const TURKISH_RE = /[çğıöşüÇĞİÖŞÜ]/;

export function isNetworkFailure(raw: string, cls?: string): boolean {
  return cls === 'closed' || NETWORK_RE.test(raw);
}

export function cosreFailure(err: string, opts: { online: boolean; cls?: string }): CosreFailureView {
  const raw = (err ?? '').trim();
  if (isNetworkFailure(raw, opts.cls)) {
    return { kind: opts.online ? 'disconnect' : 'offline', text: tCosre(opts.online ? 'cosre.fail.disconnect' : 'cosre.fail.offline'), raw: raw || null };
  }
  const modelKey = opts.cls === 'model_cut' ? 'cosre.fail.modelCut' : opts.cls === 'model_timeout' ? 'cosre.fail.modelTimeout' : null;
  if (modelKey && opts.online) return { kind: 'hint', text: tCosre(modelKey), raw: raw || null };
  if (!opts.online) return { kind: 'offline', text: tCosre('cosre.fail.offline'), raw: raw || null };
  if (raw && ((opts.cls && SERVER_SENTENCE.has(opts.cls)) || TURKISH_RE.test(raw))) {
    return { kind: 'server', text: apiErrorText(raw), raw: null };
  }
  const v = chatErrorText(raw);
  if (v.raw !== null) return { kind: 'hint', text: v.text, raw: v.raw };
  return { kind: 'unknown', text: tCosre('cosre.fail.generic'), raw: raw || null };
}

/** Mesajın data-error parçasının sınıfı (yoksa undefined). */
export function failureClassOf(parts: readonly { type: string; data?: unknown }[]): string | undefined {
  const p = parts.findLast(x => x.type === 'data-error');
  const c = (p?.data as { class?: unknown } | undefined)?.class;
  return typeof c === 'string' ? c : undefined;
}
