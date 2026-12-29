// windowsEvents — Windows sunucusundaki servisin olayları: SAF yardımcılar
// (docs/frontend/mockups/windows-servis-metrikleri.html "Windows olayları"; Go: internal/api/windows_events.go).
import { t, tf, type Lang } from '@/lib/i18n';
import { clock, tsCompact } from '@/lib/format/time';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { WindowsEvent } from '@/lib/types';

export type EventTone = 'err' | 'warn' | undefined;

/** Olayın düz cümlesi, açıklaması ve rengi. Bilinmeyen tür (yeni backend) kaynağıyla yazılır. */
export function eventText(e: WindowsEvent, lang: Lang): { title: string; detail: string; tone: EventTone } {
  const pool = e.pool || t('svcwin.ev.somePool', lang);
  const say = (tone: EventTone, title: string, ...detail: (string | false | undefined)[]) => ({ tone, title, detail: detail.filter(Boolean).join(' ') });
  const reason = e.reason ? t(`svcwin.ev.reason.${e.reason}`, lang) : '';
  switch (e.kind) {
    case 'pool_stopped': return say('err', tf('svcwin.ev.stopped', lang, { pool }), reason);
    case 'pool_crash': return say('err', tf('svcwin.ev.crash', lang, { pool }), t('svcwin.ev.crashMore', lang));
    case 'pool_unresponsive': return say('err', tf('svcwin.ev.hung', lang, { pool }), reason);
    case 'pool_recycle': return say(e.reason === 'unhealthy' ? 'warn' : undefined, tf('svcwin.ev.recycle', lang, { pool }), reason);
    case 'app_crash': {
      const orphan = !e.pool && e.app?.toLowerCase() === 'w3wp.exe';
      return say('err', e.pool ? tf('svcwin.ev.crash', lang, { pool }) : tf('svcwin.ev.app', lang, { app: e.app || t('svcwin.ev.someApp', lang) }),
        e.module && tf('svcwin.ev.module', lang, { module: e.module }), orphan && t('svcwin.ev.orphan', lang));
    }
    case 'dotnet_exception': return say('err', t('svcwin.ev.dotnet', lang),
      e.exceptionType && tf('svcwin.ev.dotnetMore', lang, { type: e.exceptionType }), !e.pool && e.app?.toLowerCase() === 'w3wp.exe' && t('svcwin.ev.orphan', lang));
    case 'service_crash': return say('warn', tf('svcwin.ev.service', lang, { name: e.winService || t('svcwin.ev.someService', lang) }));
    case 'unclean_restart': return say('err', t('svcwin.ev.restart', lang), t('svcwin.ev.restartMore', lang));
    default: return say(undefined, `${e.provider} ${e.eventId}`);
  }
}

/** Siteyi kesen olay: grafikte işaret, üstte cümle. Sunucunun kapanması bütün siteleri keser. */
const hitsSite = (e: WindowsEvent) => e.kind === 'unclean_restart'
  || (e.belongs && ['pool_stopped', 'pool_crash', 'pool_unresponsive', 'app_crash', 'dotnet_exception'].includes(e.kind));

/** Bir çöküş birkaç olay yazar (1000 + 1026 + 5011): bu kadar yakın olaylar tek işaret. */
const SAME_NS = 60e9;

/** Grafik işaretleri; yan yana düşen olaylar tek çizgi. */
export function eventMarks(events: readonly WindowsEvent[]): ChartTimeRegion[] {
  const out: ChartTimeRegion[] = [];
  let last = -Infinity;
  for (const e of events.filter(hitsSite).sort((a, b) => a.time - b.time)) {
    if (e.time - last < SAME_NS) { last = e.time; continue; }
    last = e.time;
    const sec = e.time / 1e9;
    // Sıfır genişlikli bölge çizilmez (clampRegion): bir saniye.
    out.push({ fromSec: sec, toSec: sec + 1, color: 'var(--err)', label: clock(e.time / 1e6).slice(0, 5), id: `winev-${e.host}-${e.time}`, subtle: true, noChronicLabel: true });
  }
  return out;
}

const RANK = ['pool_stopped', 'unclean_restart', 'pool_crash', 'pool_unresponsive', 'app_crash', 'dotnet_exception'];

/** Sayfanın üstündeki cümle: son kesintinin en açıklayıcı olayı. Yoksa null. */
export function incidentLine(events: readonly WindowsEvent[], lang: Lang): string | null {
  const hits = events.filter(hitsSite);
  if (!hits.length) return null;
  const newest = Math.max(...hits.map(e => e.time));
  const top = hits.filter(e => newest - e.time < SAME_NS).sort((a, b) => RANK.indexOf(a.kind) - RANK.indexOf(b.kind))[0];
  return tf('svcwin.ev.line', lang, { at: tsCompact(top.time), what: eventText(top, lang).title, host: top.host });
}
