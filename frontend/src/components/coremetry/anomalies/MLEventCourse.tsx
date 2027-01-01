// MLEventCourse — v0.10.2510 (operatör, prod: "Bu problemler grafiksiz ve çok
// karışık"). ML Problem'inin detayında TEK ölçüm grafiği: Problem'in öncü üye
// olayının (/anomalies/ml/<id> sayfasının) grafiği, AYNI veri yolundan — ikinci
// grafik ya da yeni sunucu sorgusu yok:
//   • olay kaydı varsa MLRecordChart: dedektörün yargıladığı seri, normal
//     aralık bandı, "normalin dışında" bölgeleri, başlangıç saati (başlıkta)
//     + çağıranın Problem penceresi (soluk bölge). Kayıt öne alınır: normal
//     çizgisi yalnız kayıtta var ve kutudaki cümle aynı sayıları söyler.
//   • kayıt yoksa MLSourceChart (olay sayfasının canlı kaynak paneli; okunamazsa
//     nedeni tek satır + kayıtlı 5 dk'lık görüntü ya da "kayıt yok" notu).
// Okuma GET /api/ml/{id}/replay, olay sayfasıyla AYNI sorgu anahtarı (önbellek
// paylaşılır). Yükleniyor / okunamadı / veri yok kartın İÇİNDE çizilir.
import { useEffect, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Empty, Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { fmtStdClock } from '@/lib/problemStandardView';
import { t, tf, useLang } from '@/lib/i18n';
import { duration } from '@/lib/format/duration';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { MLRecordChart } from './MLRecordChart';
import { MLSourceChart } from './MLSourceChart';
import { MLEventPlayer } from './MLEventPlayer';
import { recordUsable } from './mlRecord';
import { leadFromSnapshot, panelWindow, recordLead, snapNoneKey, sourcePanelFor } from './mlSourcePanel';

export function MLEventCourse({ id, open, window: win, stat, normalMs, deploy, onRange }: {
  id: string;
  /** Yeni kurulumun çizgisi (kayıt grafiğinde). */
  deploy?: ChartTimeRegion | null;
  /** v0.10.2512 — çizilen grafiğin zaman aralığı (ns; yan istek satırı aynı aralığı çizer); grafik yoksa null. */
  onRange?: (r: { fromNs: number; toNs: number } | null) => void;
  /** v0.10.2512 — cümlenin istatistiği; canlı panele düşülünce aynı istatistik çizilir ya da başlıkta söylenir. */
  stat?: 'p50' | 'p90' | 'p99';
  /** v0.10.2512 — saklı normal değer (ms): canlı panelde normal çizgisi. */
  normalMs?: number;
  /** Problem sürüyor mu (canlı panel penceresi "şimdi"ye kadar). */
  open: boolean;
  /** Problem penceresi (ns): başlangıç ve (bittiyse) bitiş. */
  window: { fromNs: number; toNs: number };
}) {
  const lang = useLang();
  const q = useQuery({ queryKey: [...keys.anomalies.ml, 'replay', id], queryFn: () => api.mlReplay(id), enabled: !!id, staleTime: 30_000, retry: false });
  const rec = recordUsable(q.data?.record) ? q.data!.record! : null;
  const snap = q.data?.snapshot ?? null;
  const regions = useMemo<ChartTimeRegion[]>(() => [{
    fromSec: Math.floor(win.fromNs / 1e9), toSec: Math.ceil(win.toNs / 1e9),
    color: 'var(--text3)', subtle: true,
  }, ...(deploy ? [deploy] : [])], [win.fromNs, win.toNs, deploy]);
  // v0.10.2512 — bölge etiketi çizimin üstünde değil, lejant / işaret satırında.
  const windowText = tf('pd.chart.window', lang, { t: fmtStdClock(win.fromNs) });
  // Canlı panelin işaretli bölgesi Problem penceresini de kapsar (öncü olay erken bitmiş olabilir).
  const lead = useMemo(() => {
    if (!snap) return null;
    const base = leadFromSnapshot(snap);
    const l = recordLead(base, q.data?.record?.onsetAt);
    return { ...l, startedAt: Math.min(l.startedAt, win.fromNs), lastSeen: Math.max(l.lastSeen, open ? l.lastSeen : win.toNs) };
  }, [snap, q.data?.record?.onsetAt, win.fromNs, win.toNs, open]);

  // v0.10.2512 — aralık: kayıt → anlık görüntünün kendisi; canlı panel → panelWindow (MLSourceChart'ın formülü).
  const range = useMemo(() => {
    if (q.isLoading) return undefined;
    if (rec) {
      const sn = rec.snapshot;
      return { fromNs: sn.t0 * 1e9, toNs: (sn.t0 + sn.v.length * sn.step) * 1e9 };
    }
    return lead ? panelWindow(lead.startedAt, lead.lastSeen, open, Date.now() * 1e6) : null;
  }, [q.isLoading, rec, lead, open]);
  useEffect(() => { if (range !== undefined) onRange?.(range); }, [range, onRange]);

  if (q.isLoading) {
    return <Spinner />;
  }
  if (q.error || !q.data) {
    return <Empty compact icon="⚠" title={tf('pd.chart.gap', lang, { r: t('mlx.gap.noSource', lang) })} />;
  }
  if (rec) return <MLRecordChart rec={rec} frameless extraRegions={regions} extraLegend={windowText} />;
  const none = <Empty compact icon="∅" title={t(snapNoneKey(snap?.evidence), lang)} />;
  const fallback = snap ? <MLEventPlayer snap={snap} play={q.data.card?.play} compact /> : none;
  // v0.10.2512 — canlı panel: cümlenin istatistiği (medyan → p50) ve saklı normal çizgisi;
  // panel istatistiği değiştiremiyorsa (en yavaş %10 → p99) işaret satırı hangisini çizdiğini söyler.
  const redAgg = stat === 'p50' ? { agg: 'p50' as const, label: t('pd.plain.M.med', lang) } : stat === 'p99' ? { agg: 'p99' as const, label: t('mlx.p99rt', lang) } : undefined;
  // v0.10.2564 — yanıt süresi olayı dedektörün kendi serisini (olayın ölçüsü) çiziyorsa "p99 çiziliyor" notu yok.
  const ownSeries = !!lead && sourcePanelFor(lead, 1, undefined, lang).kind === 'metric';
  const note = [windowText, stat === 'p90' && !ownSeries ? tf('pd.chart.stat', lang, { stat: 'p99' }) : ''].filter(Boolean).join(' · ');
  const normal = normalMs && normalMs > 0 ? { value: normalMs, label: tf('pd.chart.normal', lang, { v: duration(normalMs, lang) }) } : undefined;
  return lead ? <MLSourceChart lead={lead} open={open} eventId={id} fallback={fallback} direction={q.data.card?.value?.direction} redAgg={redAgg} normalMs={normal} note={note} /> : none;
}
