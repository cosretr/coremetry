import { useMemo, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft } from 'lucide-react';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { Badge } from '@/components/ui';
import { Button } from '@/components/ui/Button';
import { PageShell } from '@/components/coremetry/PageShell';
import { ShareButton } from '@/components/ShareButton';
import { RootCauseRibbon } from '@/components/RootCauseRibbon';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { IconSparkles } from '@/components/icons';
import { t, useLang, useT, uiT } from '@/lib/i18n'; // v0.10.1338 — "Ask CoSRE" etiketi; v0.10.2290 — sayfa metni arayüz dilinde
import { CosreChart } from '@/components/CosreChart';
import { ProblemVerdictActions } from '@/components/ProblemVerdictActions';
import { ProblemStandardHeader } from './ProblemStandardHeader'; // v0.10.1529
import { api } from '@/lib/api';
import { keys, useAnomalyEventByID, useLogPatternSeries, useServicesMetadata, useUnifiedAnomalyRow } from '@/lib/queries';
import { Link } from 'react-router';
import { useEscLayer } from '@/lib/escLayer';
import { DEFAULT_DURATIONS } from '@/lib/actions';
import { anomalyEventSilenceBody } from '@/lib/inboxDrawer';
import { anomalyVerdictSubject } from '@/lib/problemVerdict';
import { tsLong } from '@/lib/utils';
import type { AnomalyEvent } from '@/lib/types';
import { Sect, SignalLink, DeployBox, DetailSummary, DetailMeta, type DetailMetaItem } from './detailSections';
import { anomalySummary, anomalyWhenLine } from './detailSummary';
import {
  anomalyChartEmpty, anomalyKindPlain, anomalyChart, anomalyChartWindow, anomalySignalHrefs,
  anomalyDirectionBaselineLine, anomalyPromotionBadge, behaviorDetailsOf, findAnomalyEventInCache, isLogAnomalyKind, isTraceAnomalyKind,
  sampleTraceHref, showRootCauseInSummary,
} from './anomalyDetail';
import { SignalKindBadge } from '@/components/coremetry/SignalKindBadge';
import { signalKindOf, type SignalKind } from '@/lib/signalKind';
import { legacyEvidenceGroups, legacySignal, legacyStatusText } from '@/components/coremetry/anomalies/unifiedRows';
import { CopyButton } from '@/components/CopyButton';
import { evidenceSource } from '@/components/coremetry/anomalies/mlGroupDetail';
import { AnomalyLogVolume, AnomalySample, BehaviorDetailsBox, SpikeFacts } from './anomalyDetailParts';
import { hasLogPatternSeries, logPatternSeriesArgs, patternLogsPivot } from './logPatternSeries';
import { LogPatternCountSection } from './LogPatternCountSection';
import { LegacyLogChart, ServiceRedChart, detectedRegion } from '@/components/coremetry/anomalies/MLSourceChart';
import { serviceRedAggFor } from '@/components/coremetry/anomalies/mlSourcePanel';
import { OrigLang } from './OrigLang'; // v0.10.2302
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

// AnomalyEventDetail — anomali olayının TAM SAYFA detayı (v0.10.1032).
//
// Operatör (prod): "Anomali ve alert rule'lara girdiğimde drawer çıkıyor.
// Exception gibi detay gözükmüyor." Problems kuyruğunda (/inbox) exception
// satırı v0.9.341'den beri tam sayfa açıyordu; anomali satırı ise 560px'lik
// triyaj çekmecesini (başlık + kök-neden şeridi + birkaç düğme). Anomali
// olayının çekmeceden zengin bir sayfası HİÇ yoktu — yalnız /anomalies
// üstündeki AnomalyDetailDrawer. Bu sayfa o boşluğu kapatıyor ve kuyruğun
// içinde, ?anomaly=<id> ile YERİNDE açılıyor (AlertProblemHost'un ?problem=
// deseninin aynısı: kuyruk display:none ile MOUNT'lu kalır, "← Problems"
// süzgeç / seçim / kaydırma hâline geri döner).
//
// İKİNCİ operatör kararı, aynı sürüm: "Anlaşılır olsun. Çok detay verince
// daha anlaşılır olmuyor — alert ve anomaliler de." Sayfa YALIN: varsayılan
// görünümde sırayla
//   1. tek cümlelik özet + "ne zaman" satırı (./detailSummary, tablo testli),
//      hemen altında TEK satırlık triyaj (Mute… + "Gerçek problem mi?"),
//   2. türün TEK grafiği (log deseni: desen sayısı barları — v0.10.1060;
//      diğer log türleri: log hacmi; trace / gecikme / davranış: Seyir) ve
//      kapalı kök-neden şeridi (açılınca çeker),
//   3. "Ne yapabilirim" (log / trace / servis sayfası pivotları; servissiz
//      log deseni olayında desene uyan loglar — v0.10.1062).
// Geri kalan her şey — olgu ızgarası, robust z, kıyas saati, ham örnek,
// cluster'lar, deploy — TEK kapalı "Teknik ayrıntı" bölümünde (kalıcı değil).
// Özetteki sayı görünür bloklarda tekrar basılmaz.
//
// Görsel dil AlertProblemDetail'inki: rb-bar şeridi + pd-cols iki kolon Sect
// blokları (./detailSections). Anlatım parçaları /anomalies çekmecesiyle ORTAK
// (./anomalyDetailParts, ./anomalyDetail) — aynı olay iki ekranda ayrışamaz.
//
// ES-maliyet disiplini korunur: log türlerinde tek sınırlı log hacmi / desen
// sayısı çağrısı, diğerlerinde tek Seyir grafiği (CosreChart, span rollup —
// ES değil) — hepsi YALNIZ sayfa açıkken, yoklama yok (tek istisna: aktif log
// deseni olayında desen sayısı 60 s, gizli sekmede durur); kök neden ve Teknik ayrıntı
// açılmadan hiçbir şey çekmez. Tekil okuma (useAnomalyEventByID)
// placeholderData: undefined: başka bir olayın gövdesi bu adresin altında
// görünemez.

// ── Host: ?anomaly=<id> → olay ────────────────────────────────────────────
//
// Tekil okuma (GET /api/anomalies/event?id=) HER ZAMAN koşar ve gerçeğin
// kaynağıdır. v0.10.1032 (inceleme) iki düzeltme:
//   • uç artık liste ucunun zenginleştirme zincirinden geçiyor (cluster,
//     son deploy, kök-neden özeti, karar — internal/api/anomaly_event_get.go):
//     /inbox liste önbelleğini hiç doldurmadığı için ana yol BU okuma ve kök-
//     neden çipi hipotez varken "no clear cause yet" diyordu;
//   • önbellek yalnız ANINDA İLK BOYAMA: /anomalies ya da servis Overview'u
//     açılmışsa olay listesindeki satır hemen çizilir, tekil okuma gelince
//     onun yerini alır. Eskiden önbellek bulunursa okuma hiç koşmuyordu ve
//     dakikalar önce bitmiş bir olay "ACTIVE · sürüyor" diye donuk kalıyordu.
// Liste ucu BİLEREK çağrılmıyor (60 s yoklamalı sorgu = yeni yoklama döngüsü).
//
// "Kayıt yok" YALNIZ sunucu 404 dediğinde (data === null) — önbellekte satır
// olsa bile sunucunun cevabı kazanır; ağ / sunucu hatası, önbellekte satır
// yoksa, ayrı ekran ve yeniden dene düğmesi taşır.
export function AnomalyEventHost({ id, isAdmin, onBack, backLabel = uiT('ui.m.problems') }: {
  id: string;
  isAdmin: boolean;
  onBack: () => void;
  backLabel?: string;
}) {
  const qc = useQueryClient();
  const cached = useMemo(
    () => findAnomalyEventInCache(
      qc.getQueryData<{ items?: AnomalyEvent[] | null }>(keys.anomalies.events), id),
    [qc, id]);
  const byID = useAnomalyEventByID(id);
  const lang = useLang();
  // Kimlik denetimi kemer + askı: placeholderData kapalı olsa da dönen kayıt
  // bu adresin olayı değilse ÇİZİLMEZ.
  const fromRead = byID.data && byID.data.id === id ? byID.data : undefined;
  const gone = byID.isSuccess && byID.data === null;
  const ev = gone ? undefined : (fromRead ?? cached);

  if (ev) {
    return (
      <>
        <Topbar title={t('page.signal', lang)} />
        <AnomalyEventDetail event={ev} isAdmin={isAdmin} onBack={onBack} backLabel={backLabel} />
      </>
    );
  }
  if (gone) {
    return (
      <>
        <Topbar title={t('page.signal', lang)} />
        <PageShell>
          <Empty icon="❓" title={t('aed.host.missing', lang)}>
            {t('aed.host.missingBody', lang)}{' '}
            <Button variant="secondary" size="sm" onClick={onBack} leftIcon={<ArrowLeft size={14} strokeWidth={1.75} />}>{backLabel}</Button>
          </Empty>
        </PageShell>
      </>
    );
  }
  if (byID.isError) {
    return (
      <>
        <Topbar title={t('page.signal', lang)} />
        <PageShell>
          <Empty icon="⚠" title={t('aed.host.failed', lang)}>
            <Button variant="secondary" size="sm" onClick={() => { void byID.refetch(); }}>{t('pd.host.retry', lang)}</Button>{' '}
            <Button variant="secondary" size="sm" onClick={onBack} leftIcon={<ArrowLeft size={14} strokeWidth={1.75} />}>{backLabel}</Button>
          </Empty>
        </PageShell>
      </>
    );
  }
  return (
    <>
      <Topbar title={t('page.signal', lang)} />
      <PageShell><Spinner /></PageShell>
    </>
  );
}

// ── Detay ─────────────────────────────────────────────────────────────────

export function AnomalyEventDetail({ event, isAdmin, onBack, backLabel = uiT('ui.m.problems') }: {
  event: AnomalyEvent;
  isAdmin: boolean;
  onBack: () => void;
  backLabel?: string;
}) {
  const tr = useT(); // v0.10.1338
  const lang = useLang(); // v0.10.2290
  // Esc = geri (AlertProblemDetail / ProblemDetail ile aynı kas hafızası);
  // üstte açılan bir modal Esc'i önce alır (katman yığını, v0.9.950).
  useEscLayer(true, onBack);

  // Pencere + kanıt + pivotlar memo'lu: her render'da yeni nesne, histogram /
  // grafik sorgularının anahtarını değiştirip yeniden çekerdi (v0.5.184).
  const win = useMemo(
    () => anomalyChartWindow({ startedAt: event.startedAt, lastSeen: event.lastSeen }),
    [event.startedAt, event.lastSeen]);
  const details = useMemo(
    () => behaviorDetailsOf({ kind: event.kind, sample: event.sample }),
    [event.kind, event.sample]);
  const hrefs = useMemo(
    () => anomalySignalHrefs({ kind: event.kind, service: event.service, pattern: event.pattern, logQuery: event.logQuery }, win),
    [event.kind, event.service, event.pattern, event.logQuery, win]);
  const chart = useMemo(
    () => anomalyChart({ kind: event.kind, service: event.service, pattern: event.pattern }, win, details, lang),
    [event.kind, event.service, event.pattern, win, details, lang]);
  const chartPresentation = useMemo(
    () => (chart ? { title: chart.title, seriesName: chart.seriesName, emptyNote: anomalyChartEmpty(lang), noData: t('ui.m.noData', lang), errorNote: t('svcinfra.chart.err', lang), regions: detectedRegion(event.startedAt, event.lastSeen, lang), wide: true } : undefined),
    [chart, event.startedAt, event.lastSeen, lang]);
  const sampleTrace = sampleTraceHref({ kind: event.kind, sample: event.sample });
  const isLog = isLogAnomalyKind(event.kind);
  const patternSeries = hasLogPatternSeries(event);
  const liveLog = !!event.service && (patternSeries || (event.kind === 'log_template_new' && !!event.logQuery));
  // v0.10.2038 — yeni kalıp olayında servisin TÜM log hacmi kalıbı anlatmaz
  // (operatör: "Log hacmi" grafiği kalıbı değil servisi gösteriyordu): canlı
  // histogram boşsa dürüst not, servis hacmi çizilmez.
  const oldLogChart = patternSeries ? <LogPatternCountSection event={event} />
    : event.kind === 'log_template_new' ? (
      <Sect title={t('aed.sect.trend', lang)} sub={t('aed.sub.tplWin', lang)}>
        <p data-testid="template-chart-empty" style={{ margin: 0, fontSize: 13, color: 'var(--text3)' }}>
          {t('aed.tpl.empty', lang)}
        </p>
      </Sect>
    )
    : isLog && event.service ? (
      <Sect title={t('aed.sect.logVol', lang)} sub={t('aed.sub.svcWin', lang)}>
        <AnomalyLogVolume service={event.service} win={win} bare />
      </Sect>
    ) : null;
  const svcRed = serviceRedAggFor(event.kind, details?.metric, lang);
  const seyir = chart ? (
    <Sect title={t('aed.sect.trend', lang)} sub={t(chart.spec.operation ? 'aed.sub.opWin' : 'aed.sub.svcWin', lang)}>
      <CosreChart spec={chart.spec} presentation={chartPresentation} />
    </Sect>
  ) : null;
  const sentence = anomalySummary(event, details, lang);
  // Bitmiş (cleared) olayda bitiş = son gözlem (durum last_seen tazeliğinden
  // türer: chstore GetAnomalyEvent). v0.10.1049 — yinelenen olayda satırın
  // sonunda tek ek: "yinelenen · bu N. kez · ilk kez <tarih>" (yeni bölüm yok).
  const when = anomalyWhenLine(event, undefined, undefined, lang);
  const promotionBadge = anomalyPromotionBadge(event, lang); // v0.10.1799

  const rcInSummary = showRootCauseInSummary(event.rootCause?.confidence);
  const rootCause = (
    <RootCauseRibbon anchor="anomaly" id={event.id} summary={event.rootCause}
      window={win} />
  );

  // v0.10.2027 — TEK düzen (ML grup sayfasıyla aynı; mockup anomaly-unified.html):
  // başlık (servis · operasyon + durum) → tek cümle → tek grafik → kanıt
  // satırları → eylemler → KAPALI "Teknik ayrıntı". Tür rozeti, yön/taban
  // satırı, standart başlık, olgu ızgarası ve güveni düşük kök neden teknik
  // ayrıntıda. Anlamsız alanlar (0 sn süre, "taban yok") gösterilmez.
  return (
    <PageShell>
      <div className="rb-bar">
        <Button variant="secondary" onClick={onBack} leftIcon={<ArrowLeft size={14} strokeWidth={1.75} />}>
          {backLabel}
        </Button>
        <span className="spacer" />
        <ShareButton copiedLabel="Copied" />
      </div>

      <div data-testid="anomaly-header" style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center', margin: '8px 0 2px', fontSize: 13 }}>
        <span className="mono">{event.service || '—'}</span>
        {isTraceAnomalyKind(event.kind) && event.pattern && <span className="mono" style={{ color: 'var(--text3)' }}>· {event.pattern}</span>}
        <Badge tone={event.status === 'active' ? 'neutral' : 'success'}>{legacyStatusText(event, Date.now() * 1e6, lang)}</Badge>
      </div>
      {/* v0.10.2128 (Problems sadeleştirme S8) — alarm detayıyla aynı tek
          satır üst veri: Servis · Ekip · SRE (farklıysa) · Tür. Ne zaman
          aşağıdaki özetin ikinci satırında (iki kez basılmaz). */}
      <AnomalyMeta service={event.service} win={win} />
      {/* Tek düz cümle: standart başlık (sunucu); yüklenene ya da bulunamayana
          dek olayın özeti + ne zaman satırı. Log türünde desen kimliği altında. */}
      {/* v0.10.2038 — mockup düzeni: başlık + rozet + TEK cümle. Standart
          kartları (etki / güven / kaynak) teknik ayrıntıda; "Neden böyle
          değerlendiriyoruz" / "Sonraki adım" burada döngüsel, çizilmez. Ham
          kalıp metni başlıkta değil, kanıt satırında (tam, kopyalanabilir). */}
      <DetailSummary sentence={sentence} when={when}
        detail={event.kind === 'log_pattern' && event.pattern ? event.pattern : undefined} />
      {/* Triyaj TEK satır, özetin hemen altında (alarm sayfasıyla aynı yer). */}
      <AnomalyTriage event={event} isAdmin={isAdmin} onBack={onBack} />

      <div className="pd-cols pd-cols-15">
        <div style={{ minWidth: 0 }}>
          {/* TEK grafik: türün kendi sinyali (desen sayısı | log hacmi | seyir). */}
          {/* v0.10.2036 — servisli log_pattern / log_template_new: ML log olayıyla
              AYNI canlı Logs histogramı (/api/anomalies/log-chart); veri yoksa eski grafik. */}
          {liveLog ? (
            <div style={{ marginBottom: 12 }}>
              <LegacyLogChart service={event.service} search={event.kind === 'log_template_new' ? event.logQuery : undefined}
                pattern={patternSeries ? event.pattern : undefined} startedAt={event.startedAt} lastSeen={event.lastSeen}
                open={event.status === 'active'} fallback={oldLogChart} />
            </div>
          ) : svcRed && event.service ? (
            // v0.10.2062 — servis düzeyi RED olayı: servis Overview panelinin serisi; boşsa eski Seyir.
            <div style={{ marginBottom: 12 }}>
              <ServiceRedChart service={event.service} agg={svcRed.agg} label={svcRed.label} startedAt={event.startedAt}
                lastSeen={event.lastSeen} open={event.status === 'active'} fallback={seyir} />
            </div>
          ) : oldLogChart ?? seyir}

          <Sect title={t('mlRecord.card.evidence', lang)}>
            <AnomalyEvidenceRows event={event} />
          </Sect>

          {/* Güveni yeterli kök neden özette; düşükse yalnız teknik ayrıntıda. */}
          {rcInSummary && <Sect title={t('case.f.cause', lang)}>{rootCause}</Sect>}

          {/* Geri kalan her şey TEK kapalı bölümde; kapalıyken mount edilmez. */}
          <Sect title={t('mlRecord.card.technical', lang)} collapsible>
            <p style={{ margin: '0 0 8px', fontSize: 12, color: 'var(--text3)' }}>
              {t('aed.tech.kind', lang)} <span className="badge b-gray">{anomalyKindPlain(event.kind, lang)}</span>
            </p>
            <p style={{ margin: '0 0 8px', fontSize: 12, color: 'var(--text3)' }} data-testid="anomaly-direction-baseline">
              {t('aed.tech.dirBase', lang)} {anomalyDirectionBaselineLine(event, lang)}
            </p>
            {promotionBadge && (
              <p style={{ margin: '0 0 8px' }} data-testid="anomaly-promotion">
                <Badge tone={event.promotion === 'live' ? 'warning' : 'info'}>{promotionBadge}</Badge>
              </p>
            )}
            <ProblemStandardHeader stdRef={`anomaly:${event.id}`} factsOnly />
            {!rcInSummary && <div style={{ margin: '8px 0' }}>{rootCause}</div>}
            <AnomalyTechnical event={event} win={win} hasDetails={!!details} sampleIsTrace={!!sampleTrace} />
            {details && <BehaviorDetailsBox d={details} />}
          </Sect>
        </div>

        <div style={{ minWidth: 0 }}>
          <Sect title={t('aed.sect.do', lang)}>
            {hrefs ? (
              <>
                <SignalLink to={hrefs.logs} label={t('pnt.open', lang)}
                  sub={t(patternSeries ? 'aed.do.logs.pat'
                    : event.kind === 'log_template_new' && event.logQuery ? 'aed.do.logs.tpl' : 'aed.do.svcWin', lang)} />
                {hrefs.operationTraces
                  ? <SignalLink to={hrefs.operationTraces}
                      label={t(event.kind === 'trace_op' ? 'aed.do.opErrTraces' : 'aed.do.opTraces', lang)}
                      sub={t('aed.do.win', lang)} />
                  : <SignalLink to={hrefs.errorTraces} label={t('pd.box.errTraces', lang)} sub={t('aed.do.svcWin', lang)} />}
                {sampleTrace && (
                  <SignalLink to={sampleTrace} label={t('aed.do.sample', lang)} sub={t('aed.do.sample.sub', lang)} />
                )}
                <SignalLink to={hrefs.servicePage} label={t('pd.box.svcPage', lang)} sub={t('aed.do.svcPage.sub', lang)} />
              </>
            ) : patternSeries ? (
              <PatternLogsAction event={event} win={win} />
            ) : (
              <NoServiceNote />
            )}
          </Sect>
        </div>
      </div>
    </PageShell>
  );
}

// AnomalyMeta — v0.10.2128 (S8). Ekip katalogdan (service_metadata; alarm
// detayının yedek kaynağıyla AYNI sorgu anahtarı, 60 sn önbellek). Değer
// yoksa öğe çizilmez; servissiz olayda yalnız Tür.
function AnomalyMeta({ service, win }: { service: string; win: { fromNs: number; toNs: number } }) {
  const meta = useServicesMetadata().data?.[service];
  const owner = meta?.ownerTeam || '';
  const sre = meta?.sreTeam || '';
  const lang = useLang(); // v0.10.2290 — alarm detayıyla aynı pd.meta.* anahtarları
  const team = (tm: string) => <Link to={`/inbox?team=${encodeURIComponent(tm)}`} className="mono">{tm}</Link>;
  const items: DetailMetaItem[] = [];
  if (service) items.push({ k: t('pd.meta.service', lang), v: <EntityLink to={{ kind: 'service', name: service, opts: { range: win } }} className="mono">{service}</EntityLink> });
  if (owner) items.push({ k: t('pd.meta.team', lang), v: team(owner) });
  if (sre && sre !== owner) items.push({ k: t(owner ? 'pd.meta.sre' : 'pd.meta.team', lang), v: team(sre) });
  items.push({ k: t('pd.meta.kind', lang), v: t('pd.meta.anomaly', lang) });
  return <DetailMeta items={items} />;
}

// AnomalyEvidenceRows — v0.10.2027: kanıt satırları (sinyal çipi + bir cümle +
// kaynak notu). Olayın birleşik listedeki satırı (aynı servis, aynı zaman:
// ML grubu + eski dedektör olayları); satır bulunamazsa yalnız bu olay.
// v0.10.2051 — satır sunucunun birleştirmesinden (/api/anomalies/unified?event=,
// liste ile AYNI kural; istemci birleştirmesi kaldırıldı).
function AnomalyEvidenceRows({ event }: { event: AnomalyEvent }) {
  const rowQ = useUnifiedAnomalyRow(event.id);
  const row = rowQ.data?.row ?? null;
  const lang = useLang();
  const unread = unreadParts([[t('unread.evidence', lang), rowQ]], lang);
  const others = (row?.legacy ?? []).filter(e => e.id !== event.id);
  // v0.10.2038 — aynı tür + aynı kalıp TEK satır (örnekler alt alta, en çok 2);
  // log türünde kanıt cümleyi tekrar etmez, kalıp tam ve kopyalanabilir.
  const groups = legacyEvidenceGroups([event, ...others], lang);
  const items: { key: string; kind: SignalKind; text: string; source: string; pattern?: string; samples?: string[]; server?: boolean }[] = [
    ...groups.map(g => ({ key: g.key, kind: legacySignal({ kind: g.kind } as Pick<AnomalyEvent, 'kind'>), text: g.text, source: g.source, pattern: g.pattern, samples: g.samples })),
    ...(row?.ml ?? []).map(m => ({
      key: `ml:${m.id}`, kind: signalKindOf(m.detector, m.signal), text: m.summary || m.detector, server: !!m.summary, // v0.10.2302 — sunucu cümlesi
      source: evidenceSource(m.detector, m.signal, m.evidence, lang),
    })),
  ];
  return (<>
    {unread && <QueryErrorInline {...unread} />}
    <ul data-testid="anomaly-evidence-rows" style={{ listStyle: 'none', margin: 0, padding: 0, display: 'grid', gap: 6 }}>
      {items.map(it => (
        <li key={it.key} style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'baseline', fontSize: 13 }}>
          <SignalKindBadge kind={it.kind} />
          <span style={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
            {it.pattern && (
              <span data-testid="anomaly-evidence-pattern" style={{ display: 'flex', gap: 6, alignItems: 'flex-start', marginBottom: 4 }}>
                <code className="mono" style={{ fontSize: 12, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{it.pattern}</code>
                <CopyButton value={it.pattern} title={t('aed.copyPattern', lang)} />
              </span>
            )}
            {it.server ? <OrigLang>{it.text}</OrigLang> : it.text}
            {(it.samples ?? []).map(x => (
              <code key={x} className="mono" style={{ display: 'block', fontSize: 12, color: 'var(--text2)', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{x}</code>
            ))}
          </span>
          <span style={{ fontSize: 12, color: 'var(--text3)' }}>{it.source}</span>
        </li>
      ))}
    </ul>
  </>);
}

function NoServiceNote() {
  const lang = useLang();
  return (
    <div className="pd-pivot-note">
      {t('aed.noService', lang)}
    </div>
  );
}

// PatternLogsAction — v0.10.1062 (operatör, prod ES: servissiz log deseni
// anomalisinde bu kart yalnız "servis adı yok" diyordu, operatör Kibana'ya elle
// gidiyordu). Servissiz log_pattern olayının tek eylemi: olay penceresinde
// desene uyan satırlarla "Logları aç" + biliniyorsa tek satır "En çok: …".
// v0.10.1071 — bağlantı `pattern=<desen adı>` (arama metni değil): /logs
// sunucusu dedektörün yüklemini uygular, grafikle aynı sayım. Ad olayın
// kendisinden, yani bağlantı okumayı BEKLEMEZ; "En çok" servisleri desen
// sayısı okumasından (grafik bölümüyle AYNI anahtar, ikinci istek yok;
// yoklamayı bölüm yapar, burada live: false). Okuma 404 (desenin tanımı
// artık yok) → sunucu /logs?pattern= isteğini de reddeder: sahte bağlantı
// yok, eski dürüst cümle.
function PatternLogsAction({ event, win }: {
  event: AnomalyEvent;
  win: { fromNs: number; toNs: number };
}) {
  const args = useMemo(
    () => logPatternSeriesArgs({ pattern: event.pattern, startedAt: event.startedAt, lastSeen: event.lastSeen, status: event.status }),
    [event.pattern, event.startedAt, event.lastSeen, event.status]);
  const q = useLogPatternSeries(args, { live: false });
  const lang = useLang();
  const pivot = useMemo(
    () => (q.data === null ? null : patternLogsPivot(event.pattern, q.data, win)),
    [event.pattern, q.data, win]);
  if (pivot) {
    return (
      <>
        <SignalLink to={pivot.href} label={t('pnt.open', lang)} sub={t('pd.sig.patternLogs.sub', lang)} />
        {pivot.topServices.length > 0 && (
          <div className="pd-pivot-note">{t('pd.sig.top', lang)}{pivot.topServices.join(', ')}</div>
        )}
      </>
    );
  }
  return <NoServiceNote />;
}

// AnomalyTechnical — "Teknik ayrıntı" gövdesi (yalnız bölüm açıkken mount):
// çekmecenin olgu ızgarası, ham örnek (yapılandırılmış kanıt ya da trace
// kimliği değilse), tam desen, cluster'lar, pencere, deploy, olay kimliği.
function AnomalyTechnical({ event, win, hasDetails, sampleIsTrace }: {
  event: AnomalyEvent;
  win: { fromNs: number; toNs: number };
  hasDetails: boolean;
  sampleIsTrace: boolean;
}) {
  const lang = useLang();
  return (
    <>
      <SpikeFacts event={event} />
      {event.sample && !hasDetails && !sampleIsTrace && <AnomalySample sample={event.sample} />}
      <div style={{ display: 'grid', gap: 4, fontSize: 12, color: 'var(--text2)', marginBottom: 12, minWidth: 0 }}>
        <div style={{ overflowWrap: 'anywhere' }}>{t('aed.tech.pattern', lang)} <span className="mono">{event.pattern || '—'}</span></div>
        {(event.clusters ?? []).length > 0 && (
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
            cluster
            {(event.clusters ?? []).map(c => (
              <span key={c} className="pb-pill"><span className="dot" /> <span className="mono">{c}</span></span>
            ))}
          </div>
        )}
        <div>{t('aed.tech.window', lang)} <span className="mono">{tsLong(win.fromNs)} → {tsLong(win.toNs)}</span></div>
        <div>{t('aed.tech.id', lang)} <span className="mono">{event.id}</span></div>
      </div>
      {event.recentDeploy && (
        <DeployBox version={event.recentDeploy.version} ageSeconds={event.recentDeploy.ageSeconds}
          before={uiT('ui.m.beforeSpike')} />
      )}
    </>
  );
}

// AnomalyTriage — çekmecenin anomali eylemleri tam sayfada (v0.10.1032):
// Mute… (süre + api.createAnomalySilence; gövde lib/inboxDrawer'ın ORTAK
// kurucusundan, çekmeceyle aynı parmak izi) ve öğretme düğmeleri ("Gerçek
// problem / Problem değil", imza a:<tür>|<servis>|<desen>). Başarılı susturma
// ya da "Problem değil" satırı varsayılan kuyruktan çıkarır → kuyruk ve
// anomali sorguları tazelenir, sayfa kuyruğa döner (çekmecenin kendini
// kapatmasının ikizi). Mute editor/admin'e; viewer kararı salt okunur görür.
// v0.10.1032 (inceleme: "Triyaj bloğu çok büyük") — kutu ve paragraf YOK:
// özetin altında TEK satır, "[1h ▾] [Mute…] · Gerçek problem mi? …".
function AnomalyTriage({ event, isAdmin, onBack }: {
  event: AnomalyEvent;
  isAdmin: boolean;
  onBack: () => void;
}) {
  const qc = useQueryClient();
  const [durationSec, setDurationSec] = useState<number>(60 * 60);
  const lang = useLang();
  const tr = useT();
  const muteMut = useMutation({
    mutationFn: () => {
      const body = anomalyEventSilenceBody(
        { id: event.id, kind: event.kind, pattern: event.pattern, service: event.service }, durationSec);
      if (!body) throw new Error(uiT('ui.m.anomalyIdMissing'));
      return api.createAnomalySilence(body);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.inbox.all });
      void qc.invalidateQueries({ queryKey: keys.anomalies.all });
      onBack();
    },
  });
  return (
    <div className="pd-triage" role="group" aria-label={t('pd.triage.aria', lang)}>
      {/* Operatör, 2026-12-31: CoSRE'ye sor başlığın hemen altında, ilk sırada. */}
      <AIExplainButton subject={{ kind: 'anomaly', id: event.id }} emphasis="strong" title={tr('ai.askCosre')}
        label={<><IconSparkles /> <span>{tr('ai.askCosre')}</span></>} />
      {isAdmin && (
        <>
          <select value={durationSec}
            onChange={e => setDurationSec(Number(e.target.value))}
            aria-label={t('aed.mute.dur', lang)}
            title={t('aed.mute.dur', lang)}
            style={{ fontSize: 12, padding: '4px 8px' }}>
            {DEFAULT_DURATIONS.map(d => (
              <option key={d.seconds} value={d.seconds}>{d.label}</option>
            ))}
          </select>
          <Button variant="secondary" size="sm" loading={muteMut.isPending} onClick={() => muteMut.mutate()}>
            {uiT('ui.m.mute')}
          </Button>
          {muteMut.isError && <span role="alert" className="field-error">{t('aed.mute.err', lang)}</span>}
          <span className="pd-triage__sep" aria-hidden="true">·</span>
        </>
      )}
      <ProblemVerdictActions subject={anomalyVerdictSubject(event)} compact
        onDone={next => { if (next === 'noise') onBack(); }} />
    </div>
  );
}
