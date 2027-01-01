// k8sEventsText — SAF: Kubernetes olayları kartının cümleleri.
import { count } from '@/lib/format/number';
import { tsMinute } from '@/lib/format/time';
import { currentLang, uiT } from '@/lib/i18n';
import type { K8sEventsStatus } from '@/lib/types';
import { kubeErrorText } from './kubeApiFields';

/** Kartın sorgu anahtarı; cluster kaydı kaydedilince ClustersTab da geçersizler. */
export const K8S_EVENTS_KEY = ['settings', 'k8s-events'] as const;

type Cluster = K8sEventsStatus['clusters'][number];

const n = (v: number) => count(v, currentLang());
const at = (iso?: string) => tsMinute(iso ? Date.parse(iso) * 1e6 : 0);

/** "14d" → "14 gün", "48h" → "48 saat". */
export function keepText(v: string): string {
  const m = /^(\d+)([hd])$/.exec(v);
  return m ? uiT(m[2] === 'd' ? 'ui.m.k8sEvDays' : 'ui.m.k8sEvHours', { n: m[1] }) : v;
}

const isDisabled = (c: Cluster) => c.errorCode === 'disabled' || c.state === 'disabled';
/** Okunması beklenen cluster'lar: eski kaydı olan ve kaydı kapalı olan sayılmaz. */
const activeOf = (s: K8sEventsStatus) => s.clusters.filter(c => c.state !== '' && !isDisabled(c));

/** Saklama süresi; okunamadıysa null (sunucunun varsayılanı gerçek değer gibi gösterilmez). */
export const k8sEventsKeep = (s: K8sEventsStatus): string | null => (s.retention.checked === false ? null : keepText(s.retention.value));

/** Yoklama aralığı: değişikliğin sonucu beklenirken 10 s, her şey yerindeyse 30 s. */
export function k8sEventsPollMs(s?: K8sEventsStatus): number {
  const settled = !!s && (!s.settings.enabled || (s.reader.known && !s.reader.stale && activeOf(s).every(c => c.state === 'listening')));
  return settled ? 30_000 : 10_000;
}

/** Şu an ne oluyor: tek cümle. "Bilinmiyor" ile "okunmuyor" ayrı söylenir. */
export function k8sEventsState(s: K8sEventsStatus): string {
  const active = activeOf(s);
  if (!s.settings.enabled) return uiT('ui.m.k8sEvStOff');
  if (s.table.checked && !s.table.ready) return uiT('ui.m.k8sEvStTable', { a: s.table.withTable, b: s.table.replicas });
  if (active.length === 0) {
    const off = s.clusters.filter(isDisabled).map(c => c.name);
    return off.length ? uiT('ui.m.k8sEvStDisabled', { a: off.join(', ') }) : uiT('ui.m.k8sEvStNone');
  }
  if (!s.reader.known) return uiT('ui.m.k8sEvStUnknown');
  if (s.reader.stale) return uiT('ui.m.k8sEvStStale', { t: at(s.reader.updatedAt) });
  const on = active.filter(c => c.state === 'listening').length;
  return on === active.length ? uiT('ui.m.k8sEvStAll', { n: n(on) }) : uiT('ui.m.k8sEvStSome', { a: n(on), b: n(active.length) });
}

/** Yalnız sapma varsa görünen cümleler. `lost` = olay yazılmadı. */
export function k8sEventsWarnings(s: K8sEventsStatus): { text: string; lost: boolean }[] {
  const out: { text: string; lost: boolean }[] = [];
  if (s.settings.enabled && !s.reader.stale && s.reader.writeFailing) out.push({ lost: false, text: uiT('ui.m.k8sEvWarnWrite') });
  if (s.reader.lost > 0) out.push({ lost: true, text: uiT('ui.m.k8sEvWarnLost', { n: n(s.reader.lost) }) });
  for (const c of s.clusters) {
    if (c.flooded > 0) out.push({ lost: true, text: uiT('ui.m.k8sEvWarnFlood', { c: c.name, n: n(c.flooded), m: n(s.perMinute) }) });
  }
  const range = s.clusters.reduce((a, c) => a + c.outOfRange, 0);
  if (range > 0) out.push({ lost: false, text: uiT('ui.m.k8sEvWarnRange', { n: n(range) }) });
  if (!s.statsChecked && !(s.table.checked && s.table.withTable === 0)) out.push({ lost: false, text: uiT('ui.m.k8sEvWarnStats') });
  return out;
}

/** Bir cluster satırı: okuma durumu + son 24 saat. `bad` = müdahale ister. */
export function k8sEventsCluster(s: K8sEventsStatus, c: Cluster): { state: string; bad: boolean; stats: string } {
  const live = s.settings.enabled && s.reader.known && !s.reader.stale;
  // Neden koddan okunur; kod yoksa durumdan, o da yoksa sunucunun cümlesinden.
  const why = c.state === 'waiting' && c.errorCode === 'waiting' ? ''
    : kubeErrorText(c.errorCode, c.status) || c.error || (c.state === 'waiting' ? '' : kubeErrorText(c.state) || c.state);
  const bad = live && c.state !== '' && c.state !== 'listening' && !isDisabled(c) && !!why;
  let state = isDisabled(c) ? uiT('ui.m.k8sEvClDisabled')
    : c.state === '' ? uiT('ui.m.k8sEvClOld')
    : !live ? uiT('ui.m.k8sEvClUnknown')
    : c.state === 'listening' ? uiT('ui.m.k8sEvClListening')
    : why ? uiT('ui.m.k8sEvClFail', { a: why }) : uiT('ui.m.k8sEvClWaiting');
  if (bad && c.lastContact) state += ` · ${uiT('ui.m.k8sEvClContact', { t: at(c.lastContact) })}`;
  const stats = !s.statsChecked ? ''
    : c.rows === 0 ? uiT('ui.m.k8sEvClNone')
    : uiT('ui.m.k8sEvClRows', { n: n(c.rows), w: n(c.warnings), t: at(c.lastAt) });
  return { state, bad, stats };
}
