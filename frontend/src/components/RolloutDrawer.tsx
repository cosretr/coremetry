// RolloutDrawer — v0.10.203 (ROLLOUTS Faz 4b; audit §4.2). Satır çekmecesi:
// rollout kimliği URL'de (?rollout=<codec> — rolloutRow.ts encode/decode,
// rolloutHref.test.ts pinler); içerik /api/rollout/detail (30 s sunucu
// cache'i, staleTime aynı). Eski Deployment Report gövdesinin tek-rollout
// daraltması: servis başına health verdict + önce/sonra RED + deploy'dan
// beri problem / anomali / yeni hata. Sinyal listeleri 20'de kesilir ve
// ilgili sayfaya köprü verir.
// v0.10.943 — tablo standardı T1: Geçiş öznitelik paneli KeyValue, servis
// listesi (sunucu en çok 200) useDataTable; sinyal önizlemesi statik tablo.
// v0.10.984 (Rollouts v2 P2.3) — 6 parçalı kimlik (rollout_events) de açılır;
// v2 satırında Geçiş paneli nesil, replika, tam imaj listesi ve takılma
// nedenini ekler; durum ipucu KSM anlamıyla (statusTitle v2).
import { QueryError } from '@/components/QueryError';
import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { Drawer, DrawerSection, Badge } from '@/components/ui';
import { KeyValue, KeyValueRow } from '@/components/coremetry/KeyValue';
import { RecurringMarker } from '@/features/anomalies/RecurringMarker'; // v0.10.1049
import { Spinner } from '@/components/Spinner';
import { serviceHref } from '@/lib/serviceHref';
import { SvcBadge } from '@/components/traces/shared'; // v0.10.1328 — Traces Service kolonuyla aynı hap
import { fmtDateTime, fmtNum, fmtDurShort, fmtMs, fmtFixed } from '@/lib/utils';
import { percent } from '@/lib/format/percent';
import { useRolloutDetail, useEntityClusters } from '@/lib/queries';
import { CopyButton } from '@/components/CopyButton';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef } from '@/components/ui/DataTable';
import { statusTone, statusLabel, statusTitle, shortRevision, imageDiff, rolloutChangeKind, changeKindLabel, changeKindHint, changeKindTitle, changeKindTone, rolloutPlaceLabel, isV2Rollout, replicaSummary, rolloutTimeline, imageLines, notablyWorse, originLabel, originTitle, originAppLine } from '@/lib/rolloutRow';
import type { RolloutIdParam } from '@/lib/rolloutRow';
import type { ServiceReportSection } from '@/lib/types';
import { useMemo } from 'react';
import { t, tf, useLang, type Lang, uiT } from '@/lib/i18n'; // v0.10.2304 — çekmece metinleri arayüz dilinde (TR aynı)
import { MsgText, OrigLang } from '@/features/anomalies/OrigLang';
import { serverText } from '@/lib/serverText';

function pct(n: number, lang: Lang = 'tr') { return percent(n, lang, { from: 'pct', digits: 1 }); }
function rps(n: number) { return `${fmtFixed(n, 2)}/s`; }
const CAP = 20;

// v0.10.943 — initialSort yok: satırlar sunucunun sırasında. Önce/sonra
// hücreleri iki değer taşır; sıralama yalnız ad ve sağlıkta anlamlı. Sabit
// genişlikte (ve dar ekranda fit küçültünce) "…" sonraki değeri keserdi —
// hücre ok'tan sarar (truncate 'wrap').
const HEALTH_RANK: Record<ServiceReportSection['health'], number> = { red: 3, yellow: 2, green: 1, '': 0 };
const SVC_COLS = (lang: Lang): ColumnDef<ServiceReportSection>[] => [
  { id: 'service', label: t('search.facet.service', lang), sortValue: s => s.service,             naturalDir: 'asc',  flex: true, mono: true },
  { id: 'health',  label: t('aiToolsets.col.health', lang), sortValue: s => HEALTH_RANK[s.health], naturalDir: 'desc', width: 90, keepWidth: true },
  { id: 'err',     label: t('rod.col.err', lang), numeric: true, width: 130, truncate: 'wrap' },
  { id: 'p99',     label: t('rod.col.p99', lang), numeric: true, width: 140, truncate: 'wrap' },
  { id: 'rps',     label: t('rod.col.rps', lang), numeric: true, width: 160, truncate: 'wrap' },
];

const quiet = (s: ServiceReportSection) => s.problems.length + s.anomalies.length + s.newErrors.length === 0;

export function RolloutDrawer({ id, onClose }: { id: RolloutIdParam; onClose: () => void }) {
  const lang = useLang();
  const svcCols = useMemo(() => SVC_COLS(lang), [lang]);
  const q = useRolloutDetail(id);
  const d = q.data;
  // v0.10.338 — Operator-reported: aynı workload birden çok cluster'a çıkıyor,
  // çekmece hangisi olduğunu söylemiyordu. Küme adı entity listesinden
  // (Rollouts sayfasıyla aynı çözüm); liste yoksa/bayrak kapalıysa ID.
  const clustersQ = useEntityClusters();
  const clusterName = clustersQ.data?.clusters?.find(c => c.id === id.clusterId)?.name;
  const dt = useDataTable<ServiceReportSection>({ storageKey: 'rollout-drawer-services', columns: svcCols, rows: d?.services ?? [] });
  return (
    <Drawer onClose={onClose} width={760} header={
      <>
        <span style={{ fontFamily: 'var(--font-mono)', fontSize: 14, fontWeight: 600 }}>{id.workload}</span>
        <span className="field-hint" title={tf('rod.headTitle', lang, { c: clusterName || id.clusterId, ns: id.namespace })}>{clusterName || id.clusterId} · {id.namespace}</span>
        {d && <Badge tone={statusTone(d.rollout.status)}>{statusLabel(d.rollout.status)}</Badge>}
        {d && <span className="field-hint">{shortRevision(d.rollout.revision, d.rollout.workload)} · {imageDiff(d.rollout)} · {fmtDateTime(new Date(d.rollout.startedAt))}</span>}
      </>
    }>
      {q.isPending && <Spinner />}
      {q.isError && <QueryError error={q.error} noRange data onRetry={() => { void q.refetch(); }} />}
      {d && (d.rollout.note || d.note) && (
        <div className="field-hint" style={{ marginBottom: 8 }}>{d.rollout.note && <OrigLang>{d.rollout.note}</OrigLang>}{d.rollout.note && d.note ? ' · ' : ''}{d.note && <MsgText msg={d.noteMsg} text={d.note} />}</div>
      )}
      {d && (() => {
        // v0.10.234 — Operator-reported: "hangi versiyondan hangisine geçti
        // göremiyorum". Başlıktaki tek satır kısaltılmış revizyon + imaj
        // diff'iydi; tam kimlikler (revizyon, repo:tag) ve olayın TÜRÜ
        // (imaj değişti → Deployment / aynı → config rollout) burada.
        const r = d.rollout;
        const k = rolloutChangeKind(r);
        // v0.10.338 — Operator-reported: revizyon ve imaj "…" ile kırpılıyordu
        // (genel `tbody td` nowrap + 320px kuralı); tam kimlik yanında kopyalama
        // düğmesi. v0.10.943 — öznitelik paneli KeyValue: değer kırpılmaz, sarar.
        const v2 = isV2Rollout(r);
        return (
          <DrawerSection title={t('rod.sec.transition', lang)}>
            <KeyValue>
              <KeyValueRow k={t('rod.kv.kind', lang)} v={<><Badge tone={changeKindTone(k)}>{changeKindLabel(k, lang)}</Badge> <span className="field-hint">{[changeKindHint(r, lang), changeKindTitle(k, lang)].filter(Boolean).join(' · ')}</span></>} />
              {/* v0.10.1445 — git kaynağı (Argo CD senkron webhook'u): forward / unknown dahil hepsi burada; tabloda yalnız sapma. */}
              {r.origin && <KeyValueRow k={t('rod.kv.source', lang)} v={<><Badge tone={r.origin.kind === 'rollback' ? 'danger' : r.origin.kind === 'redeploy_older' ? 'warning' : 'neutral'}>{originLabel(r.origin.kind)}</Badge> <span className="field-hint">{originTitle(r.origin, lang)}{originAppLine(r.origin, lang) ? ` · ${originAppLine(r.origin, lang)}` : ''}</span></>} />}
              {/* v0.10.1262 (operatör 2026-10-17: "imaj eski/yeni aynı ya da farklı olduğunda iki satır yaz") —
                  `önceki → yeni` tek blob yerine iki etiketli satır, her biri kendi kopyalama düğmesiyle;
                  aynıysa "aynı" rozeti (config rollout'u: şablon değişti, imaj değişmedi). */}
              <KeyValueRow k={t('rod.kv.image', lang)} mono v={(() => {
                const im = imageLines(r);
                return (
                  <div style={{ display: 'grid', gap: 2 }}>
                    <div><span className="field-hint">{t('rod.img.prev', lang)}</span>{im.prev}{im.hasPrev && <> <CopyButton value={im.prev} title={t('rod.img.copyPrev', lang)} /></>}</div>
                    {/* v0.10.1421 — yeni imaj okunamadıysa "—" yerine açıkça "bilinmiyor". */}
                    <div><span className="field-hint">{t('rod.img.next', lang)}</span>{im.hasNext ? <b>{im.next}</b> : <span className="field-hint" title={t('rod.img.unknownTitle', lang)}>{t('rod.img.unknown', lang)}</span>}{im.hasNext && <> <CopyButton value={im.next} title={t('rod.img.copyNext', lang)} /></>}
                      {im.same && <> <Badge tone="neutral" title={t('rod.img.sameTitle', lang)}>{t('rod.img.same', lang)}</Badge></>}</div>
                  </div>
                );
              })()} />
              {(r.images?.length ?? 0) > 1 && <KeyValueRow k={t('rod.kv.images', lang)} mono v={(r.images ?? []).join(', ')} />}
              <KeyValueRow k={t('rod.kv.status', lang)} v={<><Badge tone={statusTone(r.status)}>{statusLabel(r.status)}</Badge> <span className="field-hint" title={statusTitle(r.status, v2, lang) || undefined}>{v2 && r.status === 'completed' && k !== 'initial' && (r.specReplicas ?? 0) > 0 && r.completedAt > r.startedAt
                ? tf('rod.done', lang, { d: fmtDurShort((r.completedAt - r.startedAt) / 1000) }) : statusTitle(r.status, v2, lang)}{r.stuckReason ? tf('rod.stuck', lang, { r: r.stuckReason }) : ''}</span></>} />
            </KeyValue>
          </DrawerSection>
        );
      })()}
      {d && (
        <>
          {/* v0.10.954 — tablo standardı T12: servis çözülemeyince bölüm + başlık
              durur, açıklama tablonun İÇİNDE boş satır. Çekmece düzeyindeki
              yükleniyor / hata yukarıda kalır (yanıt çekmecenin yapısını kurar). */}
          <DrawerSection title={tf('rod.sec.health', lang, { n: d.services.length })}>
            <div className="table-wrap">
              <table {...dt.tableProps}>
                <DataTableColgroup dt={dt} />
                <DataTableHead dt={dt} />
                <tbody>
                  {dt.sortedRows.length === 0 ? (
                    <DataTableState dt={dt} kind="empty"
                      message={tf('rod.noSvc', lang, { why: serverText(d.note, d.noteMsg, lang) || t('rod.noSvc.mv', lang) })} />
                  ) : dt.sortedRows.map(s => (
                    <tr key={s.service}>
                      <DataTableCell dt={dt} col="service" row={s} value={s.service}>
                        {/* v0.10.1328 (operatör-raporlu) — servis adı kutu düğme değil, Traces'in servis-renkli hapı. */}
                        <SvcBadge name={s.service} to={serviceHref(s.service, { params: { range: `custom:${Math.round(d.since / 1e6)}-${Math.round(d.generatedAt / 1e6)}` } })} />
                      </DataTableCell>
                      {/* v0.10.929 (K5) — green = sağlıklı durum, nötr; renk yalnız sapmada. */}
                      <DataTableCell dt={dt} col="health" row={s}><Badge tone={s.health === 'red' ? 'danger' : s.health === 'yellow' ? 'warning' : 'neutral'}>{t(`rod.health.${s.health || 'na'}`, lang)}</Badge></DataTableCell>
                      {s.after.throughput === 0 ? (
                        <>
                          {/* deploy'dan sonra hiç span yok: sahte %0.0/0ms basma */}
                          <DataTableCell dt={dt} col="err" row={s}>{pct(s.before.errorRate, lang)} → <span style={{ color: 'var(--warn)' }}>—</span></DataTableCell>
                          <DataTableCell dt={dt} col="p99" row={s}>{fmtMs(s.before.p99Ms)} → <span style={{ color: 'var(--warn)' }}>—</span></DataTableCell>
                          <DataTableCell dt={dt} col="rps" row={s}>{rps(s.before.throughput)} → <span style={{ color: 'var(--warn)' }} title={t('rod.noSpans', lang)}>{t('mlTab.none', lang)}</span></DataTableCell>
                        </>
                      ) : (
                        <>
                          <DataTableCell dt={dt} col="err" row={s}>{pct(s.before.errorRate, lang)} → <span style={notablyWorse(s.before.errorRate, s.after.errorRate, 0.5) ? { color: 'var(--err)' } : undefined}>{pct(s.after.errorRate, lang)}</span></DataTableCell>
                          <DataTableCell dt={dt} col="p99" row={s}>{fmtMs(s.before.p99Ms)} → <span style={notablyWorse(s.before.p99Ms, s.after.p99Ms, 20) ? { color: 'var(--err)' } : undefined}>{fmtMs(s.after.p99Ms)}</span></DataTableCell>
                          <DataTableCell dt={dt} col="rps" row={s}>{rps(s.before.throughput)} → {rps(s.after.throughput)}</DataTableCell>
                        </>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </DrawerSection>
          {/* v0.10.954 — sinyal önizlemeleri servislerden türer; servis yokken eskisi gibi çizilmez. */}
          {d.services.length > 0 && (d.services.every(quiet) ? (
            <DrawerSection title={t('rod.sec.since', lang)}><div className="field-hint">{t('rod.since.none', lang)}</div></DrawerSection>
          ) : (
            <>
              {/* v0.10.1054 — anomaliden terfi etmiş Problem de aynı kurala uyar:
                  kaynak olayı rollout'tan önce de düzenli görülüyorsa listede
                  KALIR, anomali satırıyla aynı nötr "yinelenen" işaretini taşır
                  (sunucu kararı: predatesDeploy — problemsSinceDeploy). */}
              <SignalSection title={t('rod.sig.problems', lang)} rows={d.services.flatMap(s => s.problems.map(p => ({
                key: p.id, svc: s.service, a: p.severity, b: p.ruleName, at: p.startedAt,
                mark: p.predatesDeploy ? <RecurringMarker episodeCount={p.episodeCount} firstStartedAt={p.firstStartedAt} /> : undefined,
              })))} moreHref="/problems" />
              {/* v0.10.1049 — rollout'tan önce de DÜZENLİ görülen anomali listede
                  KALIR, yalnız nötr "yinelenen" işareti taşır (sunucu kararı:
                  predatesDeploy — anomaliesSinceDeploy). Liste hiçbir satırı gizlemez. */}
              <SignalSection title={t('rod.sig.anomalies', lang)} rows={d.services.flatMap(s => s.anomalies.map(a => ({
                key: `${s.service}/${a.id}`, svc: s.service, a: a.kind, b: a.pattern, at: a.startedAt,
                mark: a.predatesDeploy ? <RecurringMarker episodeCount={a.episodeCount} firstStartedAt={a.firstStartedAt} /> : undefined,
              })))} moreHref="/inbox?tab=signals" />
              <SignalSection title={t('rod.sig.errors', lang)} rows={d.services.flatMap(s => s.newErrors.map(e => ({ key: `${s.service}/${e.fingerprint}`, svc: s.service, a: e.type, b: e.message, at: e.firstSeen })))} moreHref="/problems" />
            </>
          ))}
        </>
      )}
      {d && (() => {
        // v0.10.1223 — zaman çizelgesi: RS → pod'lar hazır → ilk span → bitiş.
        const steps = rolloutTimeline(d.rollout, lang);
        if (steps.length < 2) return null;
        return (
          <DrawerSection title={t('rod.sec.timeline', lang)}>
            <KeyValue>
              {steps.map(st => (
                <KeyValueRow key={st.key} k={st.label} v={<>
                  {fmtDateTime(new Date(st.at))}
                  {st.key !== 'start' && <span className="field-hint"> · +{fmtDurShort(st.offsetSec)}</span>}
                </>} />
              ))}
            </KeyValue>
          </DrawerSection>
        );
      })()}
      {d && (() => {
        const r = d.rollout;
        const v2 = isV2Rollout(r);
        const replicas = replicaSummary(r);
        return (
          <DrawerSection title={t('rod.sec.tech', lang)}>
            <KeyValue>
              <KeyValueRow k={t('rod.kv.cluster', lang)} mono title={uiT('ui.m.clusterId', { a: r.clusterId })} v={rolloutPlaceLabel(r, clusterName)} />
              <KeyValueRow k={t('rod.kv.revision', lang)} mono v={<>{r.prevRevision || '—'} → <b>{r.revision || '—'}</b> {r.revision && <CopyButton value={r.revision} title={t('rod.copyRev', lang)} />}</>} />
              {v2 && <KeyValueRow k={t('rod.kv.gen', lang)} mono v={<>{r.generation}{r.observedGeneration ? <span className="field-hint">{tf('rod.observed', lang, { n: r.observedGeneration })}</span> : null}</>} />}
              {replicas && <KeyValueRow k={t('rod.kv.replicas', lang)} mono title={t('rod.replicasTitle', lang)} v={replicas} />}
              <KeyValueRow k={t('rod.kv.time', lang)} v={<span className="field-hint">{tf('rod.time.start', lang, { t: fmtDateTime(new Date(r.startedAt)) })}{r.completedAt > 0 ? ` · ${tf('ro.completedAt', lang, { t: fmtDateTime(new Date(r.completedAt)) })}` : ''}{r.detectedBy ? ` · ${tf('rod.time.by', lang, { v: r.detectedBy })}` : ''}</span>} />
            </KeyValue>
          </DrawerSection>
        );
      })()}
    </Drawer>
  );
}

function SignalSection({ title, rows, moreHref }: { title: string; rows: { key: string | number; svc: string; a: string; b: string; at: number; mark?: ReactNode }[]; moreHref: string }) {
  const lang = useLang();
  return (
    <DrawerSection title={`${title} (${rows.length})`}>
      {rows.length === 0 ? (
        <div style={{ fontSize: 12, color: 'var(--text3)' }}>{t('mlTab.none', lang)}</div>
      ) : (
        <div className="table-wrap">
          {/* v0.10.943 — statik tablo (T1): başlıksız çekmece önizlemesi, en çok
              CAP satır, sıralanmaz; tam liste moreHref sayfasında. */}
          <table>
            <colgroup><col style={{ width: 160 }} /><col style={{ width: 120 }} /><col /><col style={{ width: 150 }} /></colgroup>
            <tbody>
              {rows.slice(0, CAP).map(r => (
                <tr key={r.key}>
                  <td className="mono">{r.svc}</td>
                  <td className="field-hint">{r.a}</td>
                  <td title={r.b}>{r.b}{r.mark && <> {r.mark}</>}</td>
                  <td className="num">{fmtDateTime(new Date(Math.round(r.at / 1e6)))}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {rows.length > CAP && <div className="field-hint">{tf('rod.more', lang, { n: fmtNum(rows.length - CAP) })}<Link to={moreHref} className="sec">{t('rod.fullList', lang)}</Link></div>}
        </div>
      )}
    </DrawerSection>
  );
}
