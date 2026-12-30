import { useMemo } from 'react';
import { Link } from 'react-router';
import { Badge, Drawer } from '@/components/ui';
import { ClusterChips } from '@/components/ClusterChips';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { IconSparkles } from '@/components/icons';
import { useT, uiT } from '@/lib/i18n'; // v0.10.1338 — "Ask CoSRE" etiketi
import { uiRich } from '@/lib/i18nRich';
import { RootCauseRibbon } from '@/components/RootCauseRibbon';
import { fmtMs, tsLong } from '@/lib/utils';
import type { AnomalyEvent } from '@/lib/types';
import { anomalyDetailHref } from '@/lib/inboxHref';
import {
  ANOMALY_KIND_LABEL, anomalyChartWindow, anomalySignalHrefs, behaviorDetailsOf, isLogAnomalyKind,
} from './anomalyDetail';
import { AnomalyLogVolume, AnomalySample, BehaviorDetailsBox, SpikeFacts } from './anomalyDetailParts';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// AnomalyDetailDrawer — v0.8.267, operator-requested: "Anomalies
// sayfasında üzerine tıklayınca ne zaman spike oldu ve benzeri
// detay görmek iyi olurdu, problems gibi." Right-side slide-in
// mirroring the Problems TriageDrawer shell: spike timeline facts
// (started / last seen / duration / peak ×), the service's log
// volume around the spike, deploy chip, root-cause ribbon, AI
// explain, and the cross-signal deep links.
//
// ES-cost contract (operator: "log anomalies elastic backend
// kullanıldığında çok fazla sorgu yapmasın"): the ONLY backend
// fetch this drawer triggers is ONE bounded /api/logs/timeseries
// call, and only (a) when the drawer is actually open and (b) for
// log-shaped kinds. It rides the endpoint's existing 30s server
// cache; trace_op anomalies fetch nothing at all. Rows in the
// table never prefetch.
//
// v0.10.1032 (operatör: "Anomali ve alert rule'lara girdiğimde drawer
// çıkıyor. Exception gibi detay gözükmüyor.") — gövdenin parçaları (spike
// olguları, davranış kanıtı, ham örnek, log hacmi) ve saf kararları (tür
// etiketi, grafik penceresi, pivot linkleri) anomalyDetailParts.tsx /
// anomalyDetail.ts'e çıkarıldı: Problems kuyruğundaki TAM SAYFA anomali
// detayı (AnomalyEventDetail) aynı parçalardan çiziyor, iki ekran ayrışamaz.
// Çekmece yerinde kalıyor (/anomalies + servis Overview) ve bir bağlantı
// kazandı: "Tam detay →" (/inbox?anomaly=<id>).

export function AnomalyDetailDrawer({ event, onClose }: {
  event: AnomalyEvent;
  onClose: () => void;
}) {
  const tr = useT(); // v0.10.1338
  const isLogKind = isLogAnomalyKind(event.kind);

  // v0.9.936 — davranış olayının yapılandırılmış kanıtı. Memo: her
  // render'da JSON.parse etmek gereksiz, ve yeni bir nesne kimliği
  // aşağıdaki koşulu her seferinde yeniden değerlendirtirdi.
  const behaviorDetails = useMemo(
    () => behaviorDetailsOf({ kind: event.kind, sample: event.sample }),
    [event.kind, event.sample],
  );

  // Chart window: 3× the spike duration of lead-in (min 30 min) so
  // the baseline is visible left of the spike, plus a 10-minute
  // tail. Memoised — a fresh object each render would refire the
  // histogram fetch (v0.5.184 class). v0.10.1032 — formül
  // anomalyDetail.anomalyChartWindow'da (tam sayfa ile ortak).
  const win = useMemo(
    () => anomalyChartWindow({ startedAt: event.startedAt, lastSeen: event.lastSeen }),
    [event.startedAt, event.lastSeen],
  );

  // /logs + hatalı-trace pivotları spike penceresiyle (v0.9.213 / v0.9.1348
  // / v0.9.1381 dersleri üreticilerde: logsHref service= + floor/ceil
  // pencere, tracesPivotHref hasError → rootOnly kapalı). v0.10.1032 —
  // üreticiler anomalyDetail.anomalySignalHrefs'te, tam sayfa ile ortak.
  const hrefs = useMemo(
    () => anomalySignalHrefs({ kind: event.kind, service: event.service, pattern: event.pattern, logQuery: event.logQuery }, win),
    [event.kind, event.service, event.pattern, event.logQuery, win],
  );

  // v0.8.499 (sadeleştirme #2, 5/5) — kabuk ui/Drawer'a taşındı:
  // overlay/Esc/✕ tek evden; başlık ve gövde (ES-cost sözleşmesi
  // dahil — histogram yalnız açıkken, tek 30s-cache'li çağrı) birebir.
  return (
    <Drawer onClose={onClose} width={560} header={
      <>
        {/* v0.10.929 (K5) — ACTIVE normal durum → nötr; CLEARED geçiş, yeşil kalır. */}
        <Badge tone={event.status === 'active' ? 'neutral' : 'success'} style={{ fontSize: 10 }}>
          {event.status === 'active' ? uiT('ui.m.active') : uiT('ui.m.cleared')}
        </Badge>
        <span className="badge b-gray" style={{ fontSize: 10 }}>{ANOMALY_KIND_LABEL[event.kind]}</span>
        {event.service && (
          /* v0.9.860 (UX denetimi K1) — kardeş logs/traces linkleri (yukarıda)
             spike penceresini v0.9.213'ten beri taşırken servis linki
             taşımıyordu: aynı bileşende iki standart. */
          <EntityLink to={{ kind: 'service', name: event.service, opts: { range: win } }}
            style={{ fontWeight: 700, fontSize: 14 }}>
            {event.service}
          </EntityLink>
        )}
        <ClusterChips clusters={event.clusters} />
      </>
    }>
        <div style={{ paddingTop: 10 }}>
          <div style={{
            fontWeight: 700, fontSize: 14, marginBottom: 10,
            overflowWrap: 'anywhere',
          }} title={event.pattern}>{event.pattern}</div>

          {/* Spike timeline — the "ne zaman spike oldu" answer. */}
          <SpikeFacts event={event} />

          {event.recentDeploy && (
            <div style={{
              fontSize: 12, padding: '8px 12px', marginBottom: 12,
              borderRadius: 6,
              background: 'color-mix(in srgb, var(--warn) 10%, transparent)',
              border: '1px solid color-mix(in srgb, var(--warn) 35%, transparent)',
            }}>
              {uiRich('ui.m.deployBeforeSpike', {
                a: event.recentDeploy.version && <b className="mono">{event.recentDeploy.version}</b>,
                b: <b>{fmtMs(Math.max(1, Math.round(event.recentDeploy.ageSeconds / 60)) * 60_000)}</b>,
                c: tsLong(event.recentDeploy.timeUnixNs),
              })}
            </div>
          )}

          {/* v0.9.936 — davranış olayının kanıtı yapılandırılmış; ham
              JSON yerine okunur kutu. Ayrıştırılamazsa aşağıdaki <pre>
              devreye girer (şekil değişse bile kanıt kaybolmaz). */}
          {behaviorDetails && <BehaviorDetailsBox d={behaviorDetails} />}

          {event.sample && !behaviorDetails && <AnomalySample sample={event.sample} />}

          {/* Service log volume around the spike — mounted only while
              the drawer is open, one 30s-cached timeseries call, log
              kinds only (ES-cost contract in the header comment). */}
          {isLogKind && event.service && <AnomalyLogVolume service={event.service} win={win} />}

          {/* Root cause + AI — same affordances the row had, in situ. */}
          <div style={{ marginBottom: 12 }}>
            <RootCauseRibbon anchor="anomaly" id={event.id} summary={event.rootCause}
          window={win} />
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            {/* v0.10.1032 — tam sayfa detay (Problems kuyruğunda yerinde açılır):
                kök neden açık, ilgili sinyaller, Seyir grafiği, Mute… ve
                "Gerçek problem / Problem değil" orada. */}
            <Link to={anomalyDetailHref(event.id)} className="sec"
              style={{ fontSize: 12, padding: '4px 10px', textDecoration: 'none' }}
              title={tr('aed.drawer.full.title')}>
              {tr('aed.drawer.full')}
            </Link>
            {/* v0.10.1407 (Tek CoSRE adım 4) — v0.9.477'nin satır-içi istisnası
                (CopilotExplain) kalktı: açıklama CoSRE sohbetinin bir turu
                (?ai=anomaly:<id> tek seferlik niyet). İstisnanın gerekçesi (tek
                ESC iki çekmeceyi kapatırdı) v0.9.950'den beri geçersiz — Esc
                katmanlı (escLayer, LIFO): önce CoSRE çekmecesi kapanır.
                v0.10.1338 (operatör) — görünen ad "Ask CoSRE" / "CoSRE’ye sor". */}
            <AIExplainButton subject={{ kind: 'anomaly', id: event.id }}
              label={<><IconSparkles /> <span>{tr('ai.askCosre')}</span></>} />
            {/* v0.10.6 — v0.9.1372'nin İKİZİ. O sürüm detay sayfalarının
                pivotlarını `.accent`e taşımıştı; bu çekmecedeki aynı türden
                pivot gözden kaçmıştı. */}
            {isLogKind && hrefs && (
              <Link to={hrefs.logs} className="accent"
                style={{ fontSize: 12, padding: '4px 10px', textDecoration: 'none' }}
                title={uiT('ui.m.openLogsScopedToTheService')}>
                {uiT('ui.m.logsInSpikeWindow')}
              </Link>
            )}
            {/* v0.8.585 — Operator-reported: rootOnly default'u TRUE
                olduğundan hata izleri (çoğu non-root span) boş
                listeleniyordu; hasError linki root filtresini kapatır. */}
            {event.kind === 'trace_op' && hrefs && (
              <Link to={hrefs.errorTraces}
                className="sec"
                style={{ fontSize: 12, padding: '4px 10px', textDecoration: 'none' }}
                title={uiT('ui.m.openErrorTracesForThisService')}>
                {uiT('ui.m.errorTraces')}
              </Link>
            )}
          </div>
        </div>
    </Drawer>
  );
}
