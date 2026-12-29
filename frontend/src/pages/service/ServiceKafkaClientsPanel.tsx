// ServiceKafkaClientsPanel.tsx — v0.10.552 (Messaging Kafka Faz 3; operatör
// yer kararı 2026-09-08: "önerin" = Infra sekmesi). Servisin Kafka İSTEMCİ
// sağlığı (topic'e değil istemciye ait metrikler): StatTile şeridi + üç
// MetricArea (sekmenin CPU/Mem panelleriyle aynı bileşen, aynı imleç senkronu
// `infra:<service>`). Thanos'tan BAĞIMSIZ: sekme Thanos yokken Empty çizse de
// bu panel kendi verisiyle çizilir. Metrik yoksa tek satır soluk not.
import { useMemo, useState } from 'react';
import { Button } from '@/components/ui/Button';
import { LinkButton } from '@/components/ui/LinkButton'; // v0.10.719
import { SectionHead } from '@/components/coremetry/SectionHead'; // v0.10.718
import { KafkaAlertModal } from '@/pages/alerts/KafkaAlertModal'; // v0.10.554
import { StatTile } from '@/components/ui/StatTile';
import { Spinner } from '@/components/Spinner';
import { MetricArea } from '@/pages/clusters/MetricArea';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { fmtNum, timeRangeToNs } from '@/lib/utils';
import { useServiceKafkaClients } from '@/lib/queries/messaging';
import { kafkaDegrade, kafkaPanelLine } from '@/features/dependencies/kafkaClients';
import { t, tf, useLang } from '@/lib/i18n';
import { kafkaStrip, kafkaStripEmpty, kafkaToNamedSeries } from './serviceKafkaClients';
import type { TimeRange } from '@/lib/types';
import { serverText } from '@/lib/serverText';

const fmtOr = (v: number | null, f: (n: number) => string = n => fmtNum(n)) => (v === null ? '—' : f(v));
const fmtMs = (n: number) => `${fmtNum(Math.round(n * 10) / 10)} ms`;
const KAFKA_PRIMARY_TILES = 4; // v0.10.719

export function ServiceKafkaClientsPanel({ service, range, onZoom, onZoomReset, hostOnly = false }: {
  service: string; range: TimeRange;
  /** K8s dışı servis: "metrik yok / Java agent" satırı çizilmez (kafkaPanelLine). */
  hostOnly?: boolean;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const [env] = useUrlEnv();
  const win = useMemo(() => timeRangeToNs(range), [range]); // v0.5.184: memo içinde
  const q = useServiceKafkaClients({ service, fromNs: win.from, toNs: win.to, env: env || undefined });
  const [alertOpen, setAlertOpen] = useState(false); // v0.10.554
  const [showAll, setShowAll] = useState(false); // v0.10.719 — 4 + "tümü ▸"
  const lang = useLang(); // 2026-12-14 — sekme arayüz dilini izler
  if (q.isPending) {
    return <div className="kc-line" role="status" aria-busy="true"><Spinner /> {t('svcinfra.kafka.loading', lang)}</div>;
  }
  const data = q.isError ? null : (q.data ?? null);
  const degrade = kafkaDegrade(data, lang);
  if (degrade || !data) {
    if (!kafkaPanelLine(data, hostOnly)) return null;
    return <div className="kc-line" title={serverText(data?.note, data?.noteMsg, lang)}>◌ {degrade}</div>;
  }
  const strip = kafkaStrip(data.blocks);
  const err = kafkaToNamedSeries(data.blocks.producer_error_rate);
  const lag = kafkaToNamedSeries(data.blocks.consumer_lag_max);
  const lat = kafkaToNamedSeries(data.blocks.producer_request_latency_avg);
  const sync = `infra:${service}`;
  return (
    <section className="kc-sec" aria-label={t('svcinfra.kafka.aria', lang)} style={{ marginTop: 14 }}>
      {/* v0.10.718 — ortak bölüm başlığı atomu (Infra'nın diğer bölümleriyle
          aynı anatomi: ad · kaynak rozeti · rozetler · sağda eylem). */}
      <SectionHead id="infra-kafka" title="Kafka client" source={`${data.source} · OTel Java agent`}
        badges={<>
          <span className="badge b-gray mono">{service}</span>
          {data.envAmbiguous && (
            <span className="badge b-warn"
              title={t('svcinfra.kafka.envTitle', lang)}>
              {t('svcinfra.kafka.env', lang)}
            </span>
          )}
        </>}
        actions={<Button variant="secondary" size="sm" onClick={() => setAlertOpen(true)}
          title={t('svcinfra.kafka.alertTitle', lang)}>
          {t('svcinfra.kafka.alert', lang)}
        </Button>} />
      {alertOpen && (
        <KafkaAlertModal open onClose={() => setAlertOpen(false)} target={{ service }} />
      )}
      <div className="kc-note">{serverText(data.note, data.noteMsg, lang)}</div>
      {/* v0.10.719 (mockup 3b03fe22 Infra şerh 5) — 9 tile → 4 birincil + "tümü ▸".
          Gizlenen bir ölçü uyarı/hata tonu taşıyorsa şerit AÇIK başlar ve
          toggle çizilmez: uyarı katlanıp saklanmaz (dürüstlük). */}
      {!kafkaStripEmpty(strip) && (() => {
        const tiles: { key: string; label: string; tone?: 'warn' | 'err'; value: string }[] = [
          { key: 'pc', label: t('svcinfra.kafka.pc', lang), value: fmtOr(strip.producerConnections) },
          { key: 'cc', label: t('svcinfra.kafka.cc', lang), value: fmtOr(strip.consumerConnections) },
          { key: 'lmax', label: t('svcinfra.kafka.lmax', lang), tone: strip.latencyMaxMs !== null && strip.latencyMaxMs > 1000 ? 'warn' : undefined, value: fmtOr(strip.latencyMaxMs, fmtMs) },
          { key: 'reb', label: t('svcinfra.kafka.reb', lang), tone: strip.rebalancePerHour !== null && strip.rebalancePerHour > 0 ? 'warn' : undefined, value: fmtOr(strip.rebalancePerHour) },
          // ── ikincil (tümü ▸) ──
          { key: 'lavg', label: t('svcinfra.kafka.lavg', lang), value: fmtOr(strip.latencyAvgMs, fmtMs) },
          { key: 'poll', label: t('svcinfra.kafka.poll', lang), tone: strip.lastPollSecMax !== null && strip.lastPollSecMax > 300 ? 'err' : undefined, value: fmtOr(strip.lastPollSecMax, n => `${fmtNum(Math.round(n))} s`) },
          // v0.10.583 — 582'nin üç "neden" metriği. Eşikler son değere:
          // poll aralığı Kafka'nın varsayılan max.poll.interval.ms'inin
          // (300 s) %80'ine yaklaşınca err — tüketici gruptan atılmak
          // üzere; her türlü kota kısıtı warn — yavaşlığın sebebi
          // uygulama değil broker.
          { key: 'gap', label: t('svcinfra.kafka.gap', lang), tone: strip.pollGapMaxMs !== null && strip.pollGapMaxMs > 240_000 ? 'err' : strip.pollGapMaxMs !== null && strip.pollGapMaxMs > 60_000 ? 'warn' : undefined, value: fmtOr(strip.pollGapMaxMs, n => `${fmtNum(Math.round(n / 1000))} s`) },
          { key: 'thr', label: t('svcinfra.kafka.thr', lang), tone: strip.fetchThrottleAvgMs !== null && strip.fetchThrottleAvgMs > 0 ? 'warn' : undefined, value: fmtOr(strip.fetchThrottleAvgMs, fmtMs) },
          { key: 'rebl', label: t('svcinfra.kafka.rebl', lang), tone: strip.rebalanceLatencyAvgMs !== null && strip.rebalanceLatencyAvgMs > 10_000 ? 'warn' : undefined, value: fmtOr(strip.rebalanceLatencyAvgMs, fmtMs) },
        ];
        const primary = tiles.slice(0, KAFKA_PRIMARY_TILES);
        const rest = tiles.slice(KAFKA_PRIMARY_TILES);
        const restFlagged = rest.some(t => t.tone);
        const expanded = showAll || restFlagged;
        return (
          <>
            <div className="kc-grid" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))' }}>
              {(expanded ? tiles : primary).map(t => (
                <StatTile key={t.key} label={t.label} tone={t.tone}>{t.value}</StatTile>
              ))}
            </div>
            <div className="kc-note">
              {restFlagged
                ? <span className="badge b-warn" title={t('svcinfra.kafka.restWarnTitle', lang)}>{t('svcinfra.kafka.restWarn', lang)}</span>
                : <LinkButton onClick={() => setShowAll(v => !v)} title={expanded ? t('svcinfra.kafka.lessTitle', lang) : tf('svcinfra.kafka.moreTitle', lang, { n: rest.length })}>
                    {expanded ? t('svcinfra.kafka.less', lang) : tf('svcinfra.kafka.more', lang, { n: rest.length })}
                  </LinkButton>}
            </div>
          </>
        );
      })()}
      <div className="grid-2" style={{ display: 'grid', gap: 14 }}>
        <MetricArea title={t('svcinfra.kafka.errTitle', lang)} subtitle="kafka.producer.record_error_rate · by topic"
          series={err.series} seriesName={t('svcinfra.kafka.errSeries', lang)} totalSeries={err.total} maxSeries={12}
          onZoom={onZoom} onZoomReset={onZoomReset} syncKey={sync} lang={lang} />
        <MetricArea title={t('svcinfra.kafka.lagTitle', lang)} subtitle={t('svcinfra.kafka.lagSub', lang)}
          series={lag.series} seriesName="lag" totalSeries={lag.total} maxSeries={12}
          onZoom={onZoom} onZoomReset={onZoomReset} syncKey={sync} lang={lang} />
        <MetricArea title={t('svcinfra.kafka.latTitle', lang)} subtitle="kafka.producer.request_latency_avg · by client_id"
          series={lat.series} seriesName={t('svcinfra.kafka.latSeries', lang)} unit="ms" totalSeries={lat.total} maxSeries={12}
          onZoom={onZoom} onZoomReset={onZoomReset} syncKey={sync} lang={lang} />
      </div>
    </section>
  );
}
