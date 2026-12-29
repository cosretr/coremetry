// tracePodSignals.ts — 2026-12-30 (onaylı mockup legacy-grafik-trace): Metrikler sekmesinin
// sade görünümü için pod başına "dikkat çeken" metrikler. SAF: yeni istek yok; tablonun
// okuduğu durumlar (Thanos dilimi + runtime hücreleri) ve aynı eşikler (rtLevel, metricLevel).
import { fmtPct } from './traceMetricsFmt';
import { rtCellText, RT_CELLS, type RtCell, type RtCellState } from './traceRuntime';
import { t, tf, type Lang } from '@/lib/i18n';
import type { MetricLevel, PodMetricState, TracePodInfo } from './traceMetricsModel';

export type PodSignalId = RtCell | 'cpu' | 'mem';
export interface PodSignal { id: PodSignalId; label: string; text: string; tip: string; level: Exclude<MetricLevel, 'none'>; score: number }
/** `pending`: okunuyor · `unread`: sırada / okunamadı / örnek yok · `read`: en az bir metrik okundu. */
export type PodReadState = 'read' | 'pending' | 'unread';
export interface PodSignals { over: PodSignal[]; read: PodReadState }

const LABEL: Record<PodSignalId, string> = { heap: 'trm.col.heap', gc: 'trm.col.gc', db: 'trm.col.db', cpu: 'trm.sig.cpu', mem: 'trm.col.mem' };

/** Eşiği aşan metrikler, ağırdan hafife (kritik önce, sonra limite oran). */
export function podSignals(st: PodMetricState, cell: (which: RtCell) => RtCellState, lang: Lang): PodSignals {
  const over: PodSignal[] = [];
  let ok = st.kind === 'ok';
  let pending = st.kind === 'loading';
  for (const id of RT_CELLS) {
    const c = cell(id);
    if (c.kind === 'loading') pending = true;
    if (c.kind !== 'ok') continue;
    ok = true;
    if (c.level === 'none') continue;
    const { text, tip } = rtCellText(id, c, lang);
    over.push({ id, label: t(LABEL[id], lang), text, tip, level: c.level, score: c.ref && c.ref > 0 ? c.value / c.ref : c.value });
  }
  if (st.kind === 'ok') {
    for (const id of ['cpu', 'mem'] as const) {
      const level = id === 'cpu' ? st.data.cpuLevel : st.data.memLevel;
      const v = id === 'cpu' ? st.data.cpuAt : st.data.memAt;
      const lim = id === 'cpu' ? st.data.cpuLimit : st.data.memLimit;
      if (level === 'none' || v == null || !lim) continue;
      const text = fmtPct(v / lim, lang);
      over.push({ id, label: t(LABEL[id], lang), text, tip: tf('trm.sig.ofLimit', lang, { v: text }), level, score: v / lim });
    }
  }
  over.sort((a, b) => Number(b.level === 'err') - Number(a.level === 'err') || b.score - a.score);
  return { over, read: ok ? 'read' : pending ? 'pending' : 'unread' };
}

export interface SimplePodRow { pod: TracePodInfo; sig: PodSignals }

/** Listede görünen pod'lar: hatası ya da eşik aşan metriği olan + açık olan; kalanı "diğer". */
export function splitSimpleRows(rows: SimplePodRow[], selected: string): { main: SimplePodRow[]; rest: SimplePodRow[] } {
  const main: SimplePodRow[] = [];
  const rest: SimplePodRow[] = [];
  for (const r of rows) (r.pod.errors > 0 || r.sig.over.length > 0 || r.pod.pod === selected ? main : rest).push(r);
  return { main, rest };
}

const sigText = (s: PodSignal) => `${s.label} ${s.text}`;

/** Sekmenin tek cümlesi: neden söylemez, yalnız okunanı yazar. */
export function simpleSentence(rows: SimplePodRow[], lang: Lang): { head: string; pod?: string; tail?: string } {
  const over = rows.filter(r => r.sig.over.length > 0);
  if (over.length === 1) return { head: t('trm.simple.one', lang), pod: over[0].pod.pod, tail: over[0].sig.over.slice(0, 2).map(sigText).join(' · ') };
  if (over.length > 1) return { head: tf('trm.simple.many', lang, { n: over.length }) };
  if (rows.some(r => r.sig.read === 'pending')) return { head: t('trm.simple.reading', lang) };
  return { head: t(rows.some(r => r.sig.read === 'read') ? 'trm.simple.none' : 'trm.simple.unread', lang) };
}

/** "x pod normal, y pod'un metriği okunmadı". */
export function restText(rest: SimplePodRow[], lang: Lang): string {
  const normal = rest.filter(r => r.sig.read === 'read').length;
  const unread = rest.length - normal;
  const parts = [normal > 0 ? tf('trm.simple.restNormal', lang, { n: normal }) : '', unread > 0 ? tf('trm.simple.restUnread', lang, { n: unread }) : ''];
  return `${tf('trm.simple.rest', lang, { n: rest.length })}: ${parts.filter(Boolean).join(', ')}`;
}
