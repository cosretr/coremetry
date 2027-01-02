// nextStepChip — v0.10.2501: FollowupChips'in saf yardımcısı (vitest node).
// Sunucunun "sonraki adım" çipleri (tür `next_*`; kural ve TR metin
// internal/api/chat_next_steps.go) arayüz diline göre çizilir: etiket ve
// gönderilen soru katalogdan (`cosre.next.<kural>` / `.ask`), "{subject}" yer
// tutucusu çipin öznesinden (servis adı ya da trace kimliği). Çipi SUNUCU
// seçer; burada yalnız metnin dili değişir. Tanınmayan tür, yüklenmemiş
// katalog ya da öznesi eksik çip null döner → çağıran sunucunun metnini
// aynen kullanır.
import { t, type Lang } from '@/lib/i18n';
import type { ChatFollowup } from '@/lib/types';

const KIND_PREFIX = 'next_';
const KEY_PREFIX = 'cosre.next.';
const SUBJECT = '{subject}';

/** Sunucudaki nextStepRules ile aynı kimlikler. */
export const NEXT_STEP_KINDS: readonly string[] = [
  'next_compare_yesterday', 'next_failing_traces', 'next_dependencies', 'next_error_logs',
  'next_deploys', 'next_problems', 'next_top_errors', 'next_team_top_errors', 'next_trace_logs',
  'next_queue_errors', 'next_db_queries', 'next_external_traces', 'next_exception_where',
];

export interface NextStepText { label: string; text: string }

/** nextStepText — SAF: çipin o dildeki etiketi ve sorusu (çip bu aileden değilse null). */
export function nextStepText(f: ChatFollowup, lang: Lang): NextStepText | null {
  if (!NEXT_STEP_KINDS.includes(f.kind)) return null;
  const key = KEY_PREFIX + f.kind.slice(KIND_PREFIX.length);
  const askKey = `${key}.ask`;
  const label = t(key, lang);
  const ask = t(askKey, lang);
  if (label === key || ask === askKey) return null; // katalogda yok
  const subject = (f.subject ?? '').trim();
  if (ask.includes(SUBJECT) && !subject) return null; // özne eksik
  return { label, text: ask.split(SUBJECT).join(subject) };
}
