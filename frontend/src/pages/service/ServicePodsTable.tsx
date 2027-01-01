import { usePivotCtx, withPivotCtx } from '@/lib/pivotContext';
import { MiddleEllipsis } from '@/components/coremetry/DataTable';
import { TableViewBar } from '@/components/coremetry/TableViewBar';
import { foldPods } from './podFold';
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link, useSearchParams } from 'react-router';
import { DataTableHead, DataTableColgroup, DataTableState, type DataTable, type DataTableStateProps } from '@/components/ui/DataTable';
import { Badge } from '@/components/ui/Badge';
import { PodJmxInline } from './PodJmxInline';
import { rowActivation } from '@/lib/a11y';
import { fmtCores, fmtBps, podPhaseBadge, restartToneClass } from '@/pages/clusters/thresholds';
import { fmtBytes, fmtNum, fmtDateTime, fmtFixed } from '@/lib/utils';
import { termReasonTone } from '@/lib/podTerm';
import { entityLiveness } from '@/lib/entityHref';
import { logsHref } from '@/lib/logsUrl';
import { podDetailPath } from './podDetailPath';
import type { MergedPodRow } from './podsMerge';
import type { TimeRange } from '@/lib/types';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { t, tf, useLang, uiT } from '@/lib/i18n';
import { podReadyTimeText } from '@/pages/clusters/podUsage';

// ServicePodsTable — v0.10.720 (servis sekmeleri etüdü, Pods dilimi; mockup
// 3b03fe22 Pods şerh 1; operatör onayı 2026-09-13). Entity tablosu
// (ServiceEntityPods, 15 sütun, sabit sütunsuz) + Thanos akordeonu
// (ServiceClusterPods) TEK tabloya indi: yapışık Pod sütunu, ↻/OOM ayrı
// sütun, Kaynak rozeti (entity / Thanos / ikisi), Cluster · Node · Workload
// entity linkleri, Traffic (Spans · Err % · P95) ve satır eylemleri Traces ·
// Logs · /pod →. Kip: düz ya da cluster'a göre grupla (grup başlığı ara
// toplam + Traces/Infra →). Satır tıkı: Thanos'ta görülen pod'da YERİNDE
// JVM/JBoss JMX (PodJmxInline) — aynı anda tek satır açık; yalnız-entity
// satırında (Thanos eşleşmesi yok) tık /pod sayfasına gider.
//
// ?jpod= derin linki (Problems → "pod'a bak", v0.9.533): ilgili satırı
// otomatik açar + kaydırır; TEK SEFERLİK ve TÜKETİLİR (replace:true, yabancı
// paramlar korunur). Pod envanterde yoksa param yine temizlenir.
//
// Sıralama/genişlik TEK dt (üstte; "Kolonları sıfırla" tablo başlığının ⋯
// menüsünde, v0.10.939). Satır > 100: content-visibility.
//
// v0.10.2145 (servis sekmeleri S6, mockup operatör onayı 2026-11-13): tablo
// yalnız Infrastructure'ın seçili cluster satırının altında yaşar — "cluster'a
// göre grupla" kipi ve grup başlığı kalktı (grup artık üst tablonun satırı).
// Hücreler kolon kimliğiyle çizilir: Kaynak / Cluster / Node / Workload / Net
// varsayılan gizli, "Tüm kolonlar" ile gelir (columnModel, çağıranda).

function ms(v?: number): string {
  if (v === undefined || v <= 0) return '—';
  return v < 10 ? fmtFixed(v, 1) : fmtFixed(v, 0);
}

/** `title` katalog anahtarı. */
const SRC_LABEL: Record<MergedPodRow['source'], { text: string; title: string }> = {
  both: { text: 'E+T', title: 'ui.g.seenByBothTheEntity' },
  entity: { text: 'E', title: 'ui.g.entityLayerOnlySeenIn' },
  thanos: { text: 'T', title: 'ui.g.thanosInventoryOnlyNoSpans' },
};

export function ServicePodsTable({ dt, service, range, effNs, effDeploy, cFrom, cTo, rangeParam, state, jmx = true, onZoom, onZoomReset }: {
  /** 2026-11-21 — JMX (JVM/JBoss) yalnız JVM ya da runtime'ı bilinmeyen serviste;
   *  .NET / Go / Node / Python satırı yalnız pod kaynak kullanımını açar. */
  jmx?: boolean;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  dt: DataTable<MergedPodRow>;
  service: string;
  range: TimeRange;
  effNs: string;
  effDeploy: string;
  cFrom: number;
  cTo: number;
  rangeParam: string | null;
  /**
   * v0.10.967 — tablo standardı T12 (tarif P6, VirtualTable emsali): satır
   * yokken tablonun İÇİNDE çizilen durum; başlık bu dosyada olduğu için durum
   * satırı da burada. Verilmezse `{ kind: 'empty' }`.
   * v0.10.973 — göç gerçek: ServicePodsTab tabloyu her durumda bağlıyor ve
   * yükleniyor / hata / boş zincirini (eski Spinner / Empty sırası) `state`le
   * veriyor. Satırlar kazanır: durum yalnız birleşik küme boşken.
   */
  state?: Omit<DataTableStateProps<MergedPodRow>, 'dt' | 'leading' | 'trailing'>;
}) {
  const pctx = usePivotCtx();
  const lang = useLang();
  const [params, setParams] = useSearchParams();
  const [openKey, setOpenKey] = useState<string | null>(null);
  const colCount = dt.visibleColumns.length;
  // "N daha, hepsi normal": oturumluk. Açık satır ve ?jpod= satırı her zaman görünür.
  const [allPods, setAllPods] = useState(false);
  const [jpodKey, setJpodKey] = useState<string | null>(null);
  const short = useMemo(() => foldPods(dt.sortedRows, [openKey, jpodKey]), [dt.sortedRows, openKey, jpodKey]);
  const shown = allPods ? dt.sortedRows : short;

  // ?jpod= — tek seferlik derin link (ServiceClusterPods'tan taşındı).
  const jpodConsumed = useRef(false);
  useEffect(() => {
    if (jpodConsumed.current) return;
    const jpod = (params.get('jpod') ?? '').trim();
    if (!jpod) { jpodConsumed.current = true; return; }
    if (dt.sortedRows.length === 0) return; // envanter henüz yüklenmedi
    jpodConsumed.current = true;
    const r = dt.sortedRows.find(x => x.pod === jpod);
    if (r) {
      setJpodKey(r.key); // kaydırmadan önce satır çizilmiş olmalı
      if (r.thanos) setOpenKey(r.key);
      setTimeout(() => {
        document.getElementById(`pod-row-${jpod}`)?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      }, 80);
    }
    setParams(prev => {
      const next = new URLSearchParams(prev);
      next.delete('jpod');
      return next;
    }, { replace: true });
  }, [params, dt.sortedRows, setParams]);

  const many = shown.length > 100;

  const podHref = (r: MergedPodRow) => podDetailPath({
    pod: r.pod, cluster: r.cluster, namespace: r.namespace || undefined, service, deploy: effDeploy, range: rangeParam, from: 'pods',
  });
  const podFilters = (r: MergedPodRow) => JSON.stringify([{ k: 'k8s.pod.name', op: '=', v: [r.pod] }]);
  // v0.10.1233 — env ekrandan taşınır (cluster satırın kendisinden).
  const tracesHref = (r: MergedPodRow) => withPivotCtx(
    `/traces?service=${encodeURIComponent(service)}&filters=${encodeURIComponent(podFilters(r))}` +
    `${r.entity?.cluster ? `&cluster=${encodeURIComponent(r.entity.cluster)}` : ''}${rangeParam ? `&range=${encodeURIComponent(rangeParam)}` : ''}`,
    pctx, { carry: ['env'] });
  const cell = (r: MergedPodRow, id: string, open: boolean, expandable: boolean): ReactNode => {
    switch (id) {
      case 'pod': {
        const live = r.entity?.entity ? entityLiveness(r.entity.entity) : null;
        return (
          <td key={id} className="mono sticky-left"
            title={`${r.cluster} / ${r.namespace || '?'} / ${r.pod}`}
            // v0.10.1210 (operatör: "üzerine basınca açılsın") — hücrenin boşluğu
            // ve ok da satırı açar; yalnız pod adı bağlantısı pod sayfasına gider.
            onClick={e => { if ((e.target as HTMLElement).closest('a')) e.stopPropagation(); }}>
            {/* v0.10.943 — satır title'ı (T7) kalktı; açılır satırın açıklaması işarete, durumu aria-expanded'a taşındı (§3.10). */}
            <span className="trio-nm">
            {expandable && <span className="pods-caret" aria-hidden="true"
              title={open ? t('ui.g.hideMetrics', lang) : t('ui.g.showMetrics', lang)}>{open ? '▾' : '▸'}</span>}
            <Link to={podHref(r)} className="row-link"><MiddleEllipsis text={r.pod} tail={11} title={`${r.cluster} / ${r.namespace || '?'} / ${r.pod}`} /></Link>
            {live === 'gone' && <Badge tone="danger" className="pods-live" title={tf('ui.g.noLongerExistsLastSeen', lang, { a: fmtDateTime(new Date(r.entity!.entity!.lastSeen)) })}>gone</Badge>}
            {live === 'stale' && <Badge tone="warning" className="pods-live" title={t('ui.t.notSeenLastSync', lang)}>stale</Badge>}
            </span>
          </td>
        );
      }
      case 'status': return (
        <td key={id}>{r.statusKnown && r.phase
          ? <span className={`badge ${podPhaseBadge(r.phase)}`}>{r.phase}</span>
          : <span className="field-hint" title={t('ui.t.thanosHasNoSeries', lang)}>{t('svcinfra.st.unknown', lang)}</span>}</td>
      );
      // v0.10.973 — tablo standardı T5/T9: ton satır içi renk yerine sınıf
      // (restartColor ile aynı eşik ve token; bilinmeyen = soluk).
      case 'restarts': return (
        <td key={id} className={`num ${r.restartsUnknown ? 'cell-faint' : restartToneClass(r.restarts ?? 0)}`}
          title={r.restartsUnknown ? t('ui.g.noRestartSeriesKSMMissing', lang) : undefined}>
          {r.restartsUnknown ? '—' : fmtNum(r.restarts ?? 0)}
          {r.lastTermReason && (
            <span className={`badge b-${termReasonTone(r.lastTermReason)} pods-term`}
              title={`${r.lastTermReason} · Son sonlanma sebebi (kube-state-metrics)`}>
              {r.lastTermReason}</span>
          )}
        </td>
      );
      case 'readyTime': {
        const txt = podReadyTimeText(r.thanos?.readySeconds, lang);
        return <td key={id} className={`num${txt ? '' : ' cell-faint'}`} title={txt ? undefined : t('clusters.pod.readyTimeUnknown', lang)}>{txt || '—'}</td>;
      }
      case 'src': {
        const src = SRC_LABEL[r.source];
        return <td key={id}><span className="badge b-gray" title={src.title}>{src.text}</span></td>;
      }
      case 'cluster': return (
        <td key={id} className="mono" onClick={e => e.stopPropagation()}>
          <EntityLink to={{ kind: 'record', rec: { type: 'cluster', id: r.cluster, name: r.cluster, clusterId: r.clusterId ?? r.cluster }, opts: { range } }} title={t('ui.t.clusterDetails', lang)}>{r.cluster}</EntityLink>
        </td>
      );
      case 'node': return (
        <td key={id} className="mono" onClick={e => e.stopPropagation()}>
          {r.node && r.clusterId
            ? <EntityLink to={{ kind: 'record', rec: { type: 'node', id: `node:${r.clusterId}/${r.node}`, name: r.node, clusterId: r.clusterId }, opts: { range } }} className="sec">{r.node}</EntityLink>
            : (r.node ?? '—')}
        </td>
      );
      case 'workload': return (
        <td key={id} className="mono" onClick={e => e.stopPropagation()}>
          {r.workload
            ? <EntityLink to={{ kind: 'record', rec: { type: 'workload', id: r.workload.id, name: r.workload.name, namespace: r.workload.namespace, clusterId: r.workload.clusterId }, opts: { range } }} className="sec" title={`${r.workload.kind}/${r.workload.name}`}>{r.workload.name}</EntityLink>
            : <span className="field-hint">{r.entity?.entity?.parentId?.startsWith('ns:') ? uiT('ui.m.noWorkload') : '—'}</span>}
        </td>
      );
      case 'cpu': return <td key={id} className="num">{r.cpuCores != null ? fmtCores(r.cpuCores) : '—'}</td>;
      case 'mem': return <td key={id} className="num">{r.memBytes != null ? fmtBytes(r.memBytes) : '—'}</td>;
      case 'net': return (
        <td key={id} className="num">{(r.netInBps ?? 0) > 0 || (r.netOutBps ?? 0) > 0
          ? `${fmtBps(r.netInBps ?? 0)} / ${fmtBps(r.netOutBps ?? 0)}` : '—'}</td>
      );
      case 'spans': return <td key={id} className="num" title={r.spans == null ? t('ui.g.noSpansInThisWindow', lang) : undefined}>{r.spans == null ? '—' : fmtNum(r.spans)}</td>;
      case 'err': {
        const errPct = r.spans ? (100 * (r.errors ?? 0)) / r.spans : null;
        return <td key={id} className={`num ${errPct != null && errPct >= 5 ? 'cell-err' : ''}`}>{errPct == null ? '—' : errPct.toFixed(1)}</td>;
      }
      case 'p95': return <td key={id} className="num">{ms(r.p95Ms)}</td>;
      case 'act': return (
        <td key={id} className="pods-act" onClick={e => e.stopPropagation()}>
          {r.spans != null && <Link to={tracesHref(r)} className="accent">{uiT('ui.m.traces2')}</Link>}
          <Link to={logsHref({ window: rangeParam ?? range, service, filters: podFilters(r) })} className="accent">{uiT('ui.m.logs')}</Link>
          <Link to={podHref(r)} className="accent" title={t('ui.t.podDetailsPage', lang)}>/pod →</Link>
        </td>
      );
      default: return <td key={id} />;
    }
  };

  return (
    <>
    <div className="table-wrap">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} renderLabel={c => (c.id === 'readyTime'
          ? <span title={t('clusters.pod.readyTimeTip', lang)}>{t('clusters.pod.readyTime', lang)}</span>
          : c.label)} />
        <tbody>
          {dt.sortedRows.length === 0 && <DataTableState dt={dt} {...(state ?? { kind: 'empty' })} />}
          {shown.map(r => {
            const open = openKey === r.key;
            const expandable = !!r.thanos;
            const onRow = expandable ? () => setOpenKey(open ? null : r.key) : () => { window.location.assign(podHref(r)); };
            return (
              <Fragment key={r.key}>
                <tr id={`pod-row-${r.pod}`} {...rowActivation(onRow)}
                  aria-expanded={expandable ? open : undefined}
                  className={many ? 'cv-row' : undefined}>
                  {dt.visibleColumns.map(col => cell(r, col.id, open, expandable))}
                </tr>
                {open && r.thanos && (
                  <tr>
                    {/* v0.10.973 — kenardan kenara (dolgusuz) JMX paneli; row-detail dolgulu ve --bg2. */}
                    <td colSpan={colCount} className="pods-jmx">
                      {/* ns = pod'un KENDİ namespace'i; çok-namespace serviste effNs yanlış olurdu. */}
                      <PodJmxInline cluster={r.cluster} ns={r.namespace || effNs} deploy={effDeploy}
                        pod={r.pod} cFrom={cFrom} cTo={cTo} jmx={jmx} onFull={() => { window.location.assign(podHref(r)); }} onZoom={onZoom} onZoomReset={onZoomReset} />
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
        </tbody>
      </table>
    </div>
    <TableViewBar foldable={dt.sortedRows.length - short.length} expanded={allPods} onExpandedChange={setAllPods} lang={lang} />
    </>
  );
}
