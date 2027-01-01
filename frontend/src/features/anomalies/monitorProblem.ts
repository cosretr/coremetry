// monitorProblem — sentetik kontrol Problem'i (ruleId "monitor:<id>"): kontrolün
// kendi hata nedeni ve monitörün adresi, SAF. Neden açıklamada kayıtlıdır
// (internal/monitor/runner.go: "… is DOWN. Reason: <hata>\nURL|Target: <hedef>"),
// yani Problem'in AÇILDIĞI andaki nedendir; ek sorgu yok.
import type { Problem } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';

const PREFIX = 'monitor:';

export interface MonitorCheck {
  /** Monitörler sayfası, bu monitörün geçmişi açık. */
  href: string;
  /** '' = neden kaydedilmemiş. */
  reason: string;
  /** Denetlenen adres; nedenin içinde geçiyorsa ya da yoksa ''. */
  target: string;
}

const KNOWN: [RegExp, string][] = [
  [/^expected (\d+) got (\d+)$/, 'status'],
  [/^certificate expired (\d+) day/, 'certExpired'],
  [/^certificate expires in (\d+) day/, 'certSoon'],
  [/^no heartbeat/, 'heartbeat'],
  [/^keyword (".*") not found/, 'keywordMissing'],
  [/^keyword (".*") present/, 'keywordPresent'],
];
const NETWORK: [RegExp, string][] = [
  [/connection refused/i, 'refused'],
  [/deadline exceeded|timeout|timed out/i, 'timeout'],
  [/no such host/i, 'dns'],
];

/** Bilinen hatalar arayüz dilinde; tanınmayan hata olduğu gibi. */
function plainReason(raw: string, lang: Lang): string {
  for (const [re, key] of KNOWN) {
    const m = re.exec(raw);
    if (m) return tf(`pp.d.check.${key}`, lang, { a: m[1] ?? '', b: m[2] ?? '' });
  }
  // Hata metni adresi de taşır (Get "http://a/timeout": EOF): tırnak içindeki söz neden değildir.
  const net = NETWORK.find(([re]) => re.test(raw.replace(/"[^"]*"/g, '')));
  return net ? t(`pp.d.check.${net[1]}`, lang) : raw.replace(/\.$/, '');
}

/** SAF: monitör Problem'i değilse null. */
export function monitorCheck(p: Pick<Problem, 'ruleId' | 'description'>, lang: Lang): MonitorCheck | null {
  const id = (p.ruleId ?? '').startsWith(PREFIX) ? p.ruleId.slice(PREFIX.length) : '';
  if (!id) return null;
  const m = /is DOWN\.(?: Reason: ([\s\S]*?))?(?:\n(?:URL|Target): (.*))?$/.exec((p.description ?? '').trim());
  const reason = m?.[1]?.trim() ? plainReason(m[1].trim(), lang) : '';
  const target = m?.[2]?.trim() ?? '';
  return { href: `/monitors?monitor=${encodeURIComponent(id)}`, reason, target: reason.includes(target) ? '' : target };
}
