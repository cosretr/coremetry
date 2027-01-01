import { usePivotCtx, withPivotCtx } from '@/lib/pivotContext';
import { MiddleEllipsis } from '@/components/coremetry/DataTable';
import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react';
import { Link, useSearchParams } from 'react-router';
import { DataTableHead, DataTableColgroup, DataTableState, type DataTable, type DataTableStateProps } from '@/components/ui/DataTable';
import { Badge } from '@/components/ui/Badge';
import { PodJmxInline } from './PodJmxInline';
import { rowActivation } from '@/lib/a11y';
import { fmtBps, podPhaseBadge, restartToneClass } from '@/pages/clusters/thresholds';
import { fmtNum, fmtDateTime, fmtMs } from '@/lib/utils';
import { bytes, bytesShort } from '@/lib/format/bytes';
import { fixed, upTo } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { termReasonTone } from '@/lib/podTerm';
import { entityLiveness } from '@/lib/entityHref';
import { logsHref } from '@/lib/logsUrl';
import { podDetailPath } from './podDetailPath';
import { isPodRef, isTraceOnly, type MergedPodRow } from './podsMerge';
import { coresText, limitShare, pctOfLimit, podWord, usageTone } from './infraSummary';
import type { TimeRange } from '@/lib/types';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { t, tf, useLang, uiT } from '@/lib/i18n';
import { podReadyTimeText, podStatusText } from '@/pages/clusters/podUsage';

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

/** `title` katalog anahtarı. */
const SRC_LABEL: Record<MergedPodRow['source'], { text: string; title: string }> = {
  both: { text: 'E+T', title: 'ui.g.seenByBothTheEntity' },
  entity: { text: 'E', title: 'ui.g.entityLayerOnlySeenIn' },
  thanos: { text: 'T', title: 'ui.g.thanosInventoryOnlyNoSpans' },
};

export function ServicePodsTable({ dt, service, range, effNs, effDeploy, cFrom, cTo, rangeParam, state, jmx = true, onRowOpen, onZoom, onZoomReset }: {
  /** 2026-11-21 — JMX (JVM/JBoss) yalnız JVM ya da runtime'ı bilinmeyen serviste;
   *  .NET / Go / Node / Python satırı yalnız pod kaynak kullanımını açar. */
  jmx?: boolean;
  /** Bir satır açıldı (runtime tespiti bundan sonra başlar). */
  onRowOpen?: () => void;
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
  const [traceOpen, setTraceOpen] = useState(true);
  useEffect(() => { if (openKey) onRowOpen?.(); }, [openKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const colCount = dt.visibleColumns.length;

  // ?jpod= — derin link ve "Dikkat isteyenler"deki pod adı: satırı açar, kaydırır, parametreyi
  // siler. Tablo bağlıyken yeni bir ?jpod= gelebilir; aynı parametre iki kez işlenmez.
  // Aynı adlı pod iki namespace'teyse satır kimliği namespace'i de taşır, adın yanında yazılır.
  const nameCount = new Map<string, number>();
  for (const r of dt.sortedRows) nameCount.set(r.pod, (nameCount.get(r.pod) ?? 0) + 1);
  const twin = (r: MergedPodRow) => (nameCount.get(r.pod) ?? 0) > 1;
  const rowId = (r: MergedPodRow) => `pod-row-${twin(r) ? `${r.namespace}-` : ''}${r.pod}`;
  const jpodSeen = useRef('');
  useEffect(() => {
    const jpod = (params.get('jpod') ?? '').trim();
    if (!jpod) { jpodSeen.current = ''; return; }
    if (jpodSeen.current === jpod || dt.sortedRows.length === 0) return; // envanter henüz yüklenmedi
    jpodSeen.current = jpod;
    const r = dt.sortedRows.find(x => isPodRef(x, jpod));
    if (r) {
      if (r.thanos) setOpenKey(r.key);
      if (isTraceOnly(r)) setTraceOpen(true);
      const id = rowId(r);
      setTimeout(() => {
        document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      }, 80);
    }
    setParams(prev => {
      const next = new URLSearchParams(prev);
      next.delete('jpod');
      if (r) next.set('icluster', r.cluster); // parametre silinince cluster kapanmasın
      return next;
    }, { replace: true });
  }, [params, dt.sortedRows, setParams]);

  const many = dt.sortedRows.length > 100;

  const podHref = (r: MergedPodRow) => podDetailPath({
    pod: r.pod, cluster: r.cluster, namespace: r.namespace || undefined, service, deploy: effDeploy, range: rangeParam, from: 'pods',
  });
  const podFilters = (r: MergedPodRow) => JSON.stringify([{ k: 'k8s.pod.name', op: '=', v: [r.pod] }]);
  // v0.10.1233 — env ekrandan taşınır (cluster satırın kendisinden).
  const tracesHref = (r: MergedPodRow) => withPivotCtx(
    `/traces?service=${encodeURIComponent(service)}&filters=${encodeURIComponent(podFilters(r))}` +
    `${r.entity?.cluster ? `&cluster=${encodeURIComponent(r.entity.cluster)}` : ''}${rangeParam ? `&range=${encodeURIComponent(rangeParam)}` : ''}`,
    pctx, { carry: ['env'] });
  // Kullanım · limitin payı + küçük çubuk; limit bilinmiyorsa yalnız sayı (0 / %0 yazılmaz).
  const usageTd = (id: string, used: number | undefined, limit: number | undefined, text: (v: number) => string, full: (v: number) => string) => {
    if (used == null) return <td key={id} className="num cell-faint">—</td>;
    const pct = pctOfLimit(used, limit);
    if (pct == null) return <td key={id} className="num" title={`${full(used)} · ${t('svcinfra.use.unknown', lang)}`}>{text(used)}</td>;
    const tone = usageTone(pct);
    return (
      <td key={id} className={`num ${tone ? `cell-${tone}` : ''}`}
        title={tf('svcinfra.pods.ofLimit', lang, { used: full(used), limit: full(limit!), share: limitShare(pct, lang) })}>
        <span className="tpm-crit">
          <span>{text(used)} · {percent(pct, lang, { from: 'pct', digits: 0 })}</span>
          <span className="tpm-bar" aria-hidden="true"><span className="tpm-bar-fill" style={{ width: `${Math.min(100, pct)}%`, background: tone && 'currentColor' }} /></span>
        </span>
      </td>
    );
  };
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
            {twin(r) && <span className="cell-faint">{r.namespace || '?'}</span>}
            {live === 'gone' && <Badge tone="danger" className="pods-live" title={tf('ui.g.noLongerExistsLastSeen', lang, { a: fmtDateTime(new Date(r.entity!.entity!.lastSeen)) })}>gone</Badge>}
            {live === 'stale' && <Badge tone="warning" className="pods-live" title={t('ui.t.notSeenLastSync', lang)}>stale</Badge>}
            </span>
          </td>
        );
      }
      // "Çalışıyor" düz soluk yazı; rozet yalnız sapan fazda (2027-01-01).
      case 'status': return (
        <td key={id}>{r.statusKnown && r.phase
          ? r.phase === 'Running' || r.phase === 'Succeeded'
            ? <span className="cell-faint">{podStatusText(r, lang)}</span>
            : <span className={`badge ${r.phase === 'Pending' ? 'b-err' : podPhaseBadge(r.phase)}`} title={tf('svcinfra.attn.notRunning', lang, { phase: r.phase })}>{r.phase}</span>
          : <span className="cell-faint" title={t('ui.t.thanosHasNoSeries', lang)}>{t('svcinfra.st.unknownShort', lang)}</span>}</td>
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
              {r.lastTermReason === 'OOMKilled' ? 'OOM' : r.lastTermReason}</span>
          )}
        </td>
      );
      case 'readyTime': {
        const txt = podReadyTimeText(r.thanos?.readySeconds, lang);
        return <td key={id} className={`num${txt ? '' : ' cell-faint'}`} title={txt ? undefined : t('clusters.pod.readyTimeUnknown', lang)}>{txt || '—'}</td>;
      }
      case 'src': {
        const src = SRC_LABEL[r.source];
        return <td key={id}><span className="badge b-gray" title={t(src.title, lang)}>{src.text}</span></td>;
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
      case 'cpu': return usageTd(id, r.cpuCores, r.thanos?.cpuLimitCores, v => coresText(v, lang), v => `${upTo(v, 3, lang)} ${t('clusters.cores', lang)}`);
      case 'mem': return usageTd(id, r.memBytes, r.thanos?.memLimitBytes, v => bytes(v, lang), v => bytesShort(v, lang));
      case 'net': return (
        <td key={id} className="num">{(r.netInBps ?? 0) > 0 || (r.netOutBps ?? 0) > 0
          ? `${fmtBps(r.netInBps ?? 0)} / ${fmtBps(r.netOutBps ?? 0)}` : '—'}</td>
      );
      case 'spans': return <td key={id} className="num" title={r.spans == null ? t('ui.g.noSpansInThisWindow', lang) : undefined}>{r.spans == null ? '—' : fmtNum(r.spans)}</td>;
      case 'err': {
        const errPct = r.spans ? (100 * (r.errors ?? 0)) / r.spans : null;
        return <td key={id} className={`num ${errPct != null && errPct >= 5 ? 'cell-err' : ''}`}>{fixed(errPct, 1, lang)}</td>;
      }
      case 'p95': return <td key={id} className="num">{r.p95Ms ? fmtMs(r.p95Ms) : '—'}</td>;
      case 'act': return (
        <td key={id} className="pods-act" onClick={e => e.stopPropagation()}>
          {r.spans != null && <Link to={tracesHref(r)} title={uiT('ui.m.traces2')}>{t('signalKind.trace', lang)}</Link>}{' '}
          <Link to={logsHref({ window: rangeParam ?? range, service, filters: podFilters(r) })} title={uiT('ui.m.logs')}>{t('signalKind.log', lang)}</Link>
        </td>
      );
      default: return <td key={id} />;
    }
  };

  // Yalnız trace'lerde görülen pod'lar altta ayrı grup; sıralama her grubun içinde.
  const main = dt.sortedRows.filter(r => !isTraceOnly(r));
  const seenOnly = dt.sortedRows.filter(isTraceOnly);
  const podRow = (r: MergedPodRow) => {
    const open = openKey === r.key;
    const expandable = !!r.thanos;
    const onRow = expandable ? () => setOpenKey(open ? null : r.key) : () => { window.location.assign(podHref(r)); };
    return (
      <Fragment key={r.key}>
        <tr id={rowId(r)} {...rowActivation(onRow)}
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
  };

  return (
    <div className="table-wrap infra-pods">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} renderLabel={c => (c.id === 'readyTime'
          ? <span title={t('clusters.pod.readyTimeTip', lang)}>{c.label}</span>
          : c.label)} />
        <tbody>
          {dt.sortedRows.length === 0 && <DataTableState dt={dt} {...(state ?? { kind: 'empty' })} />}
          {main.map(podRow)}
          {main.length > 0 && seenOnly.length > 0 && (
            <tr {...rowActivation(() => setTraceOpen(v => !v))} aria-expanded={traceOpen}>
              <td colSpan={colCount} className="infra-grp">
                <span className="pods-caret" aria-hidden="true">{traceOpen ? '▾' : '▸'}</span>
                <b>{tf('svcinfra.pods.traceOnly', lang, { n: seenOnly.length, podW: podWord(seenOnly.length, lang) })}</b>
                <span className="cell-faint"> · {t('svcinfra.pods.traceOnlyWhy', lang)}</span>
              </td>
            </tr>
          )}
          {(traceOpen || main.length === 0) && seenOnly.map(podRow)}
        </tbody>
      </table>
    </div>
  );
}
