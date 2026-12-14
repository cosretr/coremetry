import type { ClusterPodRow } from '@/lib/types';
import { t, tf, fmtPctLang, type Lang } from '@/lib/i18n';
import { fmtBytes } from '@/lib/utils';
import { podStatusWord } from './nsDetailModel';

// v0.10.2194 (operatör, prod ekran görüntüsü) — pod tablolarında kullanım
// OpenShift Console pod listesi gibi MUTLAK: bellek ikili birimle ("248.3
// MiB"), CPU çekirdekle ("0.004 cores", 3 ondalık). Limit yüzdesi yalnız
// limit varken küçük ikincil ipucu; limitsiz pod'da hücre "—" değil.

/** "0.004 cores" / "0,004 çekirdek"; değer yoksa ''. */
export function podCpuText(cores: number | undefined, lang: Lang): string {
  if (cores == null || !Number.isFinite(cores)) return '';
  const n = new Intl.NumberFormat(lang === 'tr' ? 'tr-TR' : 'en-US', { minimumFractionDigits: 3, maximumFractionDigits: 3 }).format(cores);
  return `${n} ${t('clusters.cores', lang)}`;
}

/** "248.3 MiB", "1.2 GiB"; değer yoksa ''. */
export function podMemText(bytes: number | undefined): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes <= 0) return bytes === 0 ? '0 B' : '';
  return fmtBytes(bytes, 1);
}

/** "· 45% of limit" — limit yoksa ''. */
export function podLimitHint(pctOfLimit: number | undefined, lang: Lang): string {
  if (!pctOfLimit) return '';
  return tf('clusters.pod.ofLimit', lang, { pct: fmtPctLang(Math.round(pctOfLimit), lang) });
}

/** Pods sekmesinin durum hücresi: faz sözlüğü i18n'den (EN "Running", TR "Çalışıyor"). */
export function podStatusText(r: Pick<ClusterPodRow, 'phase' | 'unschedulable'>, lang: Lang): string {
  return podStatusWord(r, undefined, lang).word;
}

// v0.10.2245 — OpenShift Console "Ready" kolonu: hazır / toplam container.
// Sunucu yalnız namespace kapsamında doldurur; containers yoksa ''.
type ReadyRow = Pick<ClusterPodRow, 'readyContainers' | 'containers'>;

/** "2/2"; bilinmiyorsa ''. */
export function podReadyText(r: ReadyRow): string {
  if (!r.containers) return '';
  return `${r.readyContainers ?? 0}/${r.containers}`;
}

/** Hazır < toplam → tablonun uyarı tonu; aksi hâlde undefined. */
export function podReadyTone(r: ReadyRow): 'warn' | undefined {
  return r.containers && (r.readyContainers ?? 0) < r.containers ? 'warn' : undefined;
}

/** Sıralama değeri: hazır oranı; bilinmiyorsa -1 (en sona). */
export function podReadySortValue(r: ReadyRow): number {
  return r.containers ? (r.readyContainers ?? 0) / r.containers : -1;
}

// v0.10.2622 — hazır olma süresi (kube_pod_status_ready_time − kube_pod_start_time,
// sunucu süzgeçli: restart etmiş pod'da ve > 24 sa'te alan yok). İki birimli
// "açık süre" metni katalogdan (podAgeText emsali; lib/format tek birimlidir).

/** "42 sn", "2 dk 10 sn", "1 sa 5 dk" (EN "42 s", "2 min 10 s", "1 h 5 min"); bilinmiyorsa ''.
 *  Saniye yalnız 10 dakikanın altında yazılır. */
export function podReadyTimeText(sec: number | undefined, lang: Lang): string {
  if (sec == null || !Number.isFinite(sec) || sec <= 0) return '';
  const s = Math.max(1, Math.round(sec));
  if (s < 60) return tf('clusters.pod.dur.s', lang, { s });
  const m = Math.floor(s / 60);
  if (m < 10 && s % 60) return tf('clusters.pod.dur.ms', lang, { m, s: s % 60 });
  if (m < 60) return tf('clusters.pod.dur.m', lang, { m });
  const h = Math.floor(m / 60);
  return m % 60 ? tf('clusters.pod.dur.hm', lang, { h, m: m % 60 }) : tf('clusters.pod.dur.h', lang, { h });
}

/** Sıralama değeri: saniye; bilinmiyorsa -1 (en sona). */
export function podReadyTimeSortValue(r: { readySeconds?: number }): number {
  return r.readySeconds && r.readySeconds > 0 ? r.readySeconds : -1;
}

/** Servis pod listesinin üst satırı: "Hazır olma süresi: medyan X · en uzun Y (N pod)";
 *  değeri olan satır yoksa ''. Çift sayıda medyan iki ortanın ortalaması. */
export function podReadySummaryText(values: Array<number | undefined>, lang: Lang): string {
  const v = values.filter((x): x is number => x != null && Number.isFinite(x) && x > 0).sort((a, b) => a - b);
  if (v.length === 0) return '';
  const mid = v.length >> 1;
  const median = v.length % 2 ? v[mid] : (v[mid - 1] + v[mid]) / 2;
  return tf('clusters.pod.readySummary', lang, {
    median: podReadyTimeText(median, lang), max: podReadyTimeText(v[v.length - 1], lang), n: v.length,
  });
}
