// nodePage — node sayfasının SAF yardımcıları: kök diskin eğilimi, ilk cümle,
// pod satırlarının servis eşlemesi (operatör onayı 2026-12-25; plan dilim 5).
import type { ClusterNodeRow, EntitySeenAgg, NodeDisk } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { bytes } from '@/lib/format/bytes';
import { durationSec } from '@/lib/format/duration';
import { attentionNotes, DISK_ATTENTION_PCT, isCalm, isHigh, ROOT_DISK } from './hostAttention';
import { pressureWord } from './hostAttentionText';
import { joinAnd, type PageSentence } from './serverPage';

type Point = { bucket: number; value: number };

export interface DiskTrend {
  /** Eşiği (%85) geçeli geçen süre (sn); eşiğin altındaysa yok. */
  overSec?: number;
  /** Pencerenin başından beri eşiğin üstünde: süre "en az". */
  overAtLeast?: boolean;
  /** Bu hızla dolmasına kalan süre (sn); artış tutarlı değilse yok. */
  fillSec?: number;
}

/** Tahminin dayandığı en kısa kapsama: 6 saatlik pencerenin 5 saati. */
const MIN_COVER_SEC = 5 * 3600;
const MIN_POINTS = 12;
/** Pencerede en az bu kadar puan artmayan disk için süre söylenmez (gürültü). */
const MIN_GROWTH = 1;
/** Bundan uzağı tahmin sayılmaz. */
const MAX_FILL_SEC = 7 * 86_400;

const slope = (pts: readonly Point[]): number => {
  const n = pts.length;
  const mx = pts.reduce((a, p) => a + p.bucket, 0) / n;
  const my = pts.reduce((a, p) => a + p.value, 0) / n;
  let num = 0;
  let den = 0;
  for (const p of pts) { num += (p.bucket - mx) * (p.value - my); den += (p.bucket - mx) ** 2; }
  return den > 0 ? num / den : 0;
};

/**
 * Son 6 saatten kaba tahmin. Süre YALNIZ artış bütün pencereye yayılıyorsa
 * söylenir: iki yarı da artıyor ve arada kayda değer düşüş yok. Log döndüren
 * diskin testere dişi bu yüzden "dolacak" demez.
 */
export function diskTrend(recent: readonly Point[], nowSec: number): DiskTrend {
  const out: DiskTrend = {};
  const n = recent.length;
  if (n < 2) return out;
  const last = recent[n - 1];
  if (last.value >= DISK_ATTENTION_PCT) {
    let i = n - 1;
    while (i > 0 && recent[i - 1].value >= DISK_ATTENTION_PCT) i--;
    out.overSec = Math.max(0, nowSec - recent[i].bucket);
    out.overAtLeast = i === 0;
  }
  if (n < MIN_POINTS || last.bucket - recent[0].bucket < MIN_COVER_SEC || last.value >= 100) return out;
  const growth = last.value - recent[0].value;
  let peak = recent[0].value;
  let drop = 0;
  for (const p of recent) { peak = Math.max(peak, p.value); drop = Math.max(drop, peak - p.value); }
  const mid = Math.floor(n / 2);
  const s = slope(recent);
  if (growth < MIN_GROWTH || drop > growth / 4 || s <= 0 || slope(recent.slice(0, mid)) <= 0 || slope(recent.slice(mid)) <= 0) return out;
  const fill = (100 - last.value) / s;
  if (fill <= MAX_FILL_SEC) out.fillSec = fill;
  return out;
}

/** Kök diskin doluluğu: listenin kullandığı değer; yoksa boyuttan. */
export function rootDiskPct(row: Pick<ClusterNodeRow, 'diskUsedPct'> | undefined, disk: NodeDisk | undefined): number | undefined {
  if (row?.diskUsedPct != null) return row.diskUsedPct;
  if (disk?.sizeBytes && disk.freeBytes != null) return 100 * (1 - disk.freeBytes / disk.sizeBytes);
  return undefined;
}

export interface NodeSentenceInput {
  /** undefined = node satırı yok ya da okunamadı. */
  row?: ClusterNodeRow;
  rowFailed: boolean;
  disk?: NodeDisk;
  diskFailed: boolean;
  nowSec: number;
}

export function nodeSentence(i: NodeSentenceInput, lang: Lang): PageSentence {
  const { row, disk } = i;
  const pct = rootDiskPct(row, disk);
  const p0 = (v: number) => percent(v, lang, { from: 'pct', digits: 0 });
  const notes = attentionNotes({ node: row, disks: pct == null ? undefined : [{ name: ROOT_DISK, usedPct: pct }], nowMs: 0 });
  const trend = diskTrend(disk?.recent ?? [], i.nowSec);
  const fill = trend.fillSec != null ? durationSec(Math.round(trend.fillSec / 3600) * 3600 || 1800, lang) : '';
  const said: string[] = [];
  const rest: string[] = [];
  for (const n of notes) {
    if (n.kind === 'node_not_ready') said.push(t(n.tone === 'err' ? 'nodepg.notReady' : 'nodepg.readyUnknown', lang));
    if (n.kind === 'node_pressure') said.push(tf('nodepg.pressure', lang, { name: pressureWord(n.name ?? '', lang) }));
    if (n.kind === 'node_cordon') said.push(t('nodepg.cordon', lang));
    if (n.kind === 'disk_full') {
      said.push(disk?.freeBytes != null && disk.sizeBytes
        ? tf('nodepg.disk', lang, { pct: p0(n.pct ?? 0), free: bytes(disk.freeBytes, lang) })
        : tf('nodepg.diskNoSize', lang, { pct: p0(n.pct ?? 0) }));
      if (trend.overSec != null) {
        rest.push(tf(trend.overAtLeast ? 'nodepg.overAtLeast' : 'nodepg.over', lang, { limit: p0(DISK_ATTENTION_PCT), since: durationSec(Math.max(60, Math.round(trend.overSec / 60) * 60), lang) }));
      }
      if (fill) rest.push(tf('nodepg.fill', lang, { fill }));
    }
  }
  if (fill && pct != null && pct < DISK_ATTENTION_PCT) rest.push(tf('nodepg.fillEarly', lang, { pct: p0(pct), fill }));
  if (row?.cpuPct != null && isHigh(row.cpuPct)) said.push(tf('hostsrv.cpuHigh', lang, { pct: p0(row.cpuPct) }));
  if (row?.memPct != null && isHigh(row.memPct)) said.push(tf('hostsrv.memHigh', lang, { pct: p0(row.memPct) }));

  const calm: string[] = [];
  if (row?.memPct != null && isCalm(row.memPct)) calm.push(t('nodepg.calm.mem', lang));
  if (row?.cpuPct != null && isCalm(row.cpuPct)) calm.push(t('nodepg.calm.cpu', lang));
  if (pct != null && pct < DISK_ATTENTION_PCT && !fill) calm.push(t('nodepg.calm.disk', lang));
  const ready = row?.ready === 'true';
  if (ready) rest.push(calm.length ? tf('nodepg.readyCalm', lang, { parts: joinAnd(calm, lang) }) : t('nodepg.ready', lang));
  else if (calm.length) rest.push(tf('nodepg.calm', lang, { parts: joinAnd(calm, lang) }));

  const unread: string[] = [];
  if (i.rowFailed) unread.push(t('nodepg.part.row', lang));
  if (i.diskFailed && pct == null) unread.push(t('nodepg.part.disk', lang));
  if (unread.length) rest.push(tf('hostsrv.unread', lang, { names: joinAnd(unread, lang) }));

  if (said.length) return { lead: said[0], rest: [...said.slice(1), ...rest], tone: notes[0]?.tone ?? 'warn' };
  if (!row && pct == null) return { lead: t(unread.length ? 'hostsrv.notChecked' : 'nodepg.noMetrics', lang), rest };
  // Gelmeyen ölçüm denetlenmemiştir: "sorun yok" kapsamına girmez.
  const absent = [
    ...(row && row.ready == null ? [t('nodepg.part.ready', lang)] : []),
    ...(!row && !i.rowFailed ? [t('nodepg.part.row', lang)] : []),
    ...(pct == null && !i.diskFailed ? [t('nodepg.part.disk', lang)] : []),
  ];
  if (absent.length) rest.push(tf('hostsrv.absent', lang, { names: joinAnd(absent, lang) }));
  return { lead: t(unread.length + absent.length ? 'hostsrv.fineRead' : 'hostsrv.fine', lang), rest };
}

/** "namespace/pod" → o pod'un servisleri (trace'ten); çok span'li önce. */
export function podServices(rows: readonly EntitySeenAgg[]): Map<string, string[]> {
  const spans = new Map<string, Map<string, number>>();
  for (const r of rows) {
    const key = `${r.namespace}/${r.pod}`;
    const m = spans.get(key) ?? new Map<string, number>();
    m.set(r.service, (m.get(r.service) ?? 0) + r.spans);
    spans.set(key, m);
  }
  return new Map([...spans].map(([k, m]) => [k, [...m].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([s]) => s)]));
}

/** Verisi gelmeyen parçalar + hiç toplanmayanlar. */
export function nodeMissing(row: ClusterNodeRow | undefined, disk: NodeDisk | undefined, lang: Lang): string[] {
  const out: string[] = [];
  if (row && row.cpuCapacityCores == null) out.push(t('nodepg.part.capacity', lang));
  if (row && row.ready == null) out.push(t('nodepg.part.ready', lang));
  if (row && row.netInBps == null && row.netOutBps == null) out.push(t('nodepg.part.net', lang));
  if (disk && !disk.trendFailed && !disk.recentFailed && !disk.sizeFailed && !disk.sizeBytes && disk.trend.length === 0) out.push(t('nodepg.part.disk', lang));
  // Bölge etiketi node kaydında taşınmıyor (entity/labels.go izin listesi).
  out.push(t('nodepg.part.zone', lang), t('nodepg.part.load', lang), t('nodepg.part.diskIO', lang), t('nodepg.part.events', lang));
  return out;
}
