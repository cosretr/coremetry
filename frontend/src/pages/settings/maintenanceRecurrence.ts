// maintenanceRecurrence.ts — tekrarlayan bakım penceresinin form taslağı ve
// metinleri (SAF). Açılış HESABI burada yok: sunucudaki önizleme ucundan gelir,
// iki ayrı hesap saat geçişlerinde ayrışırdı.
import type { MaintenanceOccurrence, MaintenanceRecurrence } from '@/lib/api';
import { browserTz } from '@/lib/browserTz';
import { tsMinute } from '@/lib/format/time';

export const WEEKDAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'] as const;

/** Formun düzenlenen hâli; sıklık değişince öbür alanlar korunur. */
export interface RepeatDraft {
  freq: MaintenanceRecurrence['freq'];
  days: number[];
  day: number | 'last';
  from: string;
  to: string;
  tz: string;
  since: string;
  until: string; // boş = süresiz
}

const p2 = (n: number) => String(n).padStart(2, '0');

export function newDraft(now: Date = new Date(), tz: string = browserTz().tz): RepeatDraft {
  return {
    freq: 'daily',
    days: [((now.getDay() + 6) % 7) + 1],
    day: now.getDate(),
    from: '02:00',
    to: '04:00',
    tz,
    since: `${now.getFullYear()}-${p2(now.getMonth() + 1)}-${p2(now.getDate())}`,
    until: '',
  };
}

const HHMM = /^([01]\d|2[0-3]):[0-5]\d$/;
export const isWallClock = (s: string) => HHMM.test(s.trim());

/** Taslak → gönderilecek kural; eksikse kullanıcıya gösterilecek cümle. */
export function ruleFromDraft(d: RepeatDraft): MaintenanceRecurrence | string {
  if (d.freq === 'weekly' && d.days.length === 0) return 'Pick at least one day of the week';
  if (!isWallClock(d.from) || !isWallClock(d.to)) return 'Invalid time — expected HH:MM (24-hour)';
  if (!d.tz.trim()) return 'Time zone is required, for example Europe/Istanbul';
  if (!d.since) return 'First day is required';
  if (d.until && d.until < d.since) return 'Last day must not be before the first day';
  return {
    freq: d.freq,
    ...(d.freq === 'weekly' && { days: [...d.days].sort((a, b) => a - b) }),
    ...(d.freq === 'monthly' && { day: d.day }),
    from: d.from.trim(),
    to: d.to.trim(),
    tz: d.tz.trim(),
    since: d.since,
    ...(d.until && { until: d.until }),
  };
}

/** Bitiş saatinin altındaki not: aynı günde biten pencerede yok. */
export function endNote(from: string, to: string): string | undefined {
  if (!isWallClock(from) || !isWallClock(to)) return undefined;
  if (from.trim() === to.trim()) return 'Full 24 hours, ends the next day';
  return to.trim() < from.trim() ? 'Ends the next day' : undefined;
}

function dayLabel(r: MaintenanceRecurrence): string {
  if (r.freq === 'weekly' && r.days && r.days.length < 7) {
    return `Every ${r.days.map(n => WEEKDAYS[n - 1]).join(', ')}`;
  }
  if (r.freq === 'monthly') return r.day === 'last' ? 'Monthly, last day' : `Monthly, day ${r.day}`;
  return 'Every day';
}

/** Tablo hücresi: "Every Sun 02:00-04:00"; dilim yalnız tarayıcınınkinden farklıysa. */
export function ruleLabel(r: MaintenanceRecurrence, viewerTz: string = browserTz().tz): string {
  return `${dayLabel(r)} ${r.from}-${r.to}${r.tz === viewerTz ? '' : ` ${r.tz}`}`;
}

/** Hücrenin ipucu: kuralın tamamı. */
export function ruleDetail(r: MaintenanceRecurrence): string {
  const note = endNote(r.from, r.to);
  return [
    `${dayLabel(r)} ${r.from}-${r.to} ${r.tz}`,
    note,
    `from ${r.since}`,
    r.until ? `until ${r.until}` : 'no end date',
  ].filter(Boolean).join(' · ');
}

/** RFC3339 metnindeki duvar saati, kuralın diliminde: "03.01.2027 02:00". */
const wall = (rfc: string) => `${rfc.slice(8, 10)}.${rfc.slice(5, 7)}.${rfc.slice(0, 4)} ${rfc.slice(11, 16)}`;

const span = (a: string, b: string) => `${a} - ${a.slice(0, 10) === b.slice(0, 10) ? b.slice(11) : b}`;

/** Önizleme satırı; `viewer` yalnız tarayıcının saati kuralınkinden farklıysa dolu. */
export function occurrenceText(o: MaintenanceOccurrence): { rule: string; viewer?: string } {
  const [y, m, d] = o.startLocal.slice(0, 10).split('-').map(Number);
  const wd = WEEKDAYS[(new Date(Date.UTC(y, m - 1, d)).getUTCDay() + 6) % 7];
  const rule = span(wall(o.startLocal), wall(o.endLocal));
  const viewer = span(tsMinute(o.startAt), tsMinute(o.endAt));
  return { rule: `${wd} ${rule}`, viewer: viewer === rule ? undefined : viewer };
}
