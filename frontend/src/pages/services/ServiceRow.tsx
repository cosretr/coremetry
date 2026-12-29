// ServiceRow — /services tablosunun bir satırı ve hücre yardımcıları.
import type { ComponentType, ReactNode } from 'react';
import { Link } from 'react-router';
import { Star } from 'lucide-react';
import { TrendDelta } from '@/components/TrendDelta';
import { Sparkline } from '@/components/Sparkline';
import { formatRuntime, friendlyLanguageName } from '@/components/ServiceRuntimeBadge';
import { LanguageIcon } from '@/components/RuntimeIcons';
import { IconButton } from '@/components/ui/IconButton';
import { Badge } from '@/components/ui/Badge';
import { HealthDot, healthFromServer } from '@/components/coremetry/HealthDot';
import { ServiceOpenProblemsLink } from '@/components/ServiceAttentionStrip';
import { encodeRolloutParam, shortRevision } from '@/lib/rolloutRow';
import { relTime } from '@/lib/format/time';
import { errorTone } from '@/lib/format/tone';
import { healthDotTitle } from '@/lib/healthDotTitle';
import { t, tf, useLang } from '@/lib/i18n';
import { rowSpark } from '@/lib/servicesMetricRed';
import { fmtNum, fmtFixed, rowClickHandlers, tsLong, fmtAgoNs, fmtMs, fmtPct } from '@/lib/utils';
import type { TableNav } from '@/lib/useTableNav';
import type { Service, ServiceRedMetricRow, ServiceRedSparkRow, ServiceRuntime, SparklineBucket, WorkloadRollout } from '@/lib/types';

export type SparkAgg = 'rate' | 'error_rate' | 'avg' | 'p99';

/** Hücre sınıfı + ipucu (dt.cellProps; yapısal — ui içe aktarılmaz). */
export type ServiceCellProps = (row: Service, colId: string, value?: unknown) => { className?: string; title?: string };
/** Ortadan kırpan ad (DataTable barrel'ının MiddleEllipsis'i, sayfadan gelir). */
export type MiddleEllipsisLike = ComponentType<{ text: string; title?: string; className?: string }>;

export function ServiceRow({
  s, i, tableNav, pinned, togglePin, prefetchService, href, onOpen, rt, rm, spanSpark, metricSpark, namespace, showDelta, sparkClick,
  cellProps, Mid, deploy, rangeNs, team, langIcon,
}: {
  s: Service;
  i: number;
  tableNav: TableNav<Service>;
  pinned: boolean;
  togglePin: (name: string) => void;
  prefetchService: (name: string) => void;
  href: string;
  onOpen: () => void;
  rt: ServiceRuntime | undefined;
  /** Sade kabuk: dil adının önünde tek renk simge. */
  langIcon?: boolean;
  /** Örneklenmemiş RED (yoksa span değeri). */
  rm: ServiceRedMetricRow | undefined;
  spanSpark: SparklineBucket[];
  metricSpark: ServiceRedSparkRow | undefined;
  namespace: string;
  showDelta: boolean;
  sparkClick: (svc: string, agg: SparkAgg) => void;
  /** Liste şablonu FAZ 3 — hiza/font kolon türünden (lib/servicesTable.ts). */
  cellProps: ServiceCellProps;
  Mid: MiddleEllipsisLike;
  /** 2026-12-18 — servisin en son rollout'u (/api/services-last-deploy); yoksa "—". */
  deploy?: WorkloadRollout;
  /** Seçili aralık (unix ns): rollout bu aralıkta başladıysa bilgi noktası. */
  rangeNs?: { from: number; to: number };
  /** 2026-12-18 — sahip takım (servis kataloğu); yoksa "—". */
  team?: string;
}) {
  // Mini-grafik metrik eğrisinden (varsa), yoksa span kovalarından; hata serisi hem çizilir hem rengi belirler.
  const sp = rowSpark(spanSpark, metricSpark);
  const errSeries = sp.err;
  const lang = useLang(); // S4 hata hücresi ipucu + S8 nokta ipucu
  // Sunucu servisi istek saymaz: 0 değil "—".
  const noRed = !!s.serverOnly && !rm;
  const isSelected = tableNav.selected === i;
  // Nokta açık Problem'den; ipucu Problem'siz yüksek hatayı "kronik" diye söyler (audit S8).
  const dotLevel = healthFromServer(s.health);
  return (
    <tr data-row-idx={i}
        // Kendi <tr>'sini basan tablo: oto-kaydırma ve j/k arbitrajı bu kimliği arar.
        data-table-id={tableNav.pageId}
        className={isSelected ? 'row-selected' : undefined}
        onMouseEnter={() => {
          tableNav.setSelected(i);
          prefetchService(s.name);
        }}
        {...rowClickHandlers(href, onOpen)}>
      <td {...cellProps(s, 'name')}>
        <div className="svc-name">
        <IconButton
          aria-label={pinned
            ? tf('ui.g.unpin', lang, { a: s.name })
            : tf('ui.g.pinToTheTopOf', lang, { a: s.name })}
          active={pinned}
          variant="bare" size="xs" className="ib-star svc-pin"
          onClick={e => { e.stopPropagation(); togglePin(s.name); }}
          tooltip={pinned
            ? 'Unpin — service falls back into the sorted list'
            : 'Pin — float to top of the list'}
          icon={<Star size={14} strokeWidth={1.75}
            fill={pinned ? 'currentColor' : 'none'} />} />
        {/* Sağlık noktası yalnız açık Problem'den; title sunucunun nedenini taşır. */}
        <HealthDot level={dotLevel} data-tour="services-health-dot"
          title={dotLevel ? healthDotTitle(dotLevel, lang, { errorRatePct: rm?.errorRate ?? s.errorRate, openProblems: s.openProblems }) : undefined}
          className="svc-health-dot" />
        {/* Ad ortadan kırpılır (entity türü, 24 kar.); tam ad ipucunda. */}
        <Mid text={s.name} className="svc-name__text cell-strong cell-link-tone"
          title={noRed ? tf('services.serverOnly.tip', lang, { name: s.name }) : s.metricOnly ? `${s.name} — ${METRIC_ONLY_TIP}` : undefined} />
        {/* Yalnız dil; runtime sürümü ipucunda ve servis sayfasında. */}
        {rt && (
          <span className="cell-hint svc-lang" title={formatRuntime(rt)}>
            {langIcon && <LanguageIcon lang={rt.language} size={16} aria-hidden="true" />}
            {friendlyLanguageName((rt.language || '').toLowerCase()) || rt.runtimeName || formatRuntime(rt)}
          </span>
        )}
        {/* service_summary_5m'de namespace boyutu yok: çok namespace'li servisin metrikleri toplamdır. */}
        {namespace && (s.namespaceCount ?? 0) > 1 && (
          <Badge tone="neutral" className="svc-ns-badge"
            title={tf('ui.g.thisServiceRunsInNamespaces', lang, { n: s.namespaceCount ?? 0, ns: namespace })}>
            {tf('ui.g.nsTotal', lang, { n: s.namespaceCount ?? 0 })}
          </Badge>
        )}
        </div>
      </td>
      {/* Problem: en yüksek açık öncelik + sayı; hücre Problems sayfasına (servis süzgeci). */}
      <td {...cellProps(s, 'problems')}>
        <ServiceOpenProblemsLink service={s.name} worst={s.worstPriority} count={s.openProblems} />
      </td>
      <td {...cellProps(s, 'spanCount')}>
        {noRed ? NO_VALUE : <SparkCell value={rm ? fmtNum(Math.round(rm.requests)) : fmtNum(s.spanCount)}
                   title={sp.metric ? `Requests per step for ${s.name} (unsampled metric)` : `Spans/5m for ${s.name} (sampled spans)`}
                   onClick={() => sparkClick(s.name, 'rate')} />}
      </td>
      <td {...cellProps(s, 'errorRate')}>
        {noRed ? NO_VALUE : <SparkCell value={<ErrRateValue pct={rm?.errorRate ?? s.errorRate} />}
        spark={errSeries}
        color={errSparkColor(rm?.errorRate ?? s.errorRate)}
        title={`${t(rm?.errorRate == null ? 'err.name.span' : rm.source.startsWith('grpc') ? 'err.name.metricGrpc' : 'err.name.metric', lang)} — ${s.name}`}
        onClick={() => sparkClick(s.name, 'error_rate')} />}
      </td>
      <td {...cellProps(s, 'avg')}>
        {noRed ? NO_VALUE : <SparkCell value={fmtMs(rm?.avgMs ?? s.avgDurationMs)}
                   title={`Avg latency (ms) for ${s.name}`}
                   onClick={() => sparkClick(s.name, 'avg')} />}
      </td>
      {/* P50 yalnız span'den (metrik sorgusu yok); metrik-yalnız ya da alanı olmayan satır "—". */}
      <td {...cellProps(s, 'p50')}>
        {!s.metricOnly && s.p50DurationMs != null
          ? <span title={`P50 latency (ms) for ${s.name} (sampled spans)`}>{fmtMs(s.p50DurationMs)}</span>
          : <span className="cell-faint">—</span>}
      </td>
      <td {...cellProps(s, 'p99')}>
        {noRed ? NO_VALUE : <SparkCell value={fmtMs(rm?.p99Ms ?? s.p99DurationMs)}
                   title={`P99 latency (ms) for ${s.name}`}
                   onClick={() => sparkClick(s.name, 'p99')} />}
      </td>
      {showDelta && (
        <td {...cellProps(s, 'p99Delta')}>
          {noRed ? NO_VALUE : <TrendDelta cur={s.p99DurationMs} prior={s.priorP99Ms} kind="lowerBetter" />}
        </td>
      )}
      <td {...cellProps(s, 'apdex')}>
        <ApdexBadge value={s.metricOnly ? NaN : s.apdex} />
      </td>
      <td {...cellProps(s, 'lastDeploy')}>
        <LastDeployCell deploy={deploy} rangeNs={rangeNs} />
      </td>
      <td {...cellProps(s, 'team')}>
        {team ? <span title={team}>{team}</span> : <span className="cell-faint">—</span>}
      </td>
      {/* firstSeen yoksa "unknown": MV yalnız ileri dolduğundan doğumu görülmemiş servis var, tarih uydurulmaz. */}
      <td {...cellProps(s, 'lastSeen')}>
        {s.lastSeen
          ? <span title={`Last seen: ${tsLong(s.lastSeen)}\nFirst seen: ${
              s.firstSeen ? tsLong(s.firstSeen) : 'unknown (this service was already running before we started recording)'}`}>
              {fmtAgoNs(s.lastSeen)}
            </span>
          : <span className="cell-faint"
              title="No lifecycle record yet — the service_seen MV fills in from a service's first span onward">—</span>}
      </td>
    </tr>
  );
}

// Son deploy: imaj etiketi (sürüm = imaj etiketi kuralı; etiket yoksa kısa
// revizyon) + göreli yaş; Deploys sayfasında o rollout'un çekmecesine gider.
// Rollout seçili aralıkta başladıysa bilgi renginde nokta (ipucuyla).
function LastDeployCell({ deploy, rangeNs }: { deploy?: WorkloadRollout; rangeNs?: { from: number; to: number } }) {
  const lang = useLang();
  if (!deploy?.startedAt) return <span className="cell-faint">—</span>;
  const tag = deploy.imageTag || shortRevision(deploy.revision || '', deploy.workload);
  const startedNs = deploy.startedAt * 1e6;
  const inRange = !!rangeNs && inNsRange(startedNs, rangeNs.from, rangeNs.to);
  return (
    <Link to={`/rollouts?rollout=${encodeRolloutParam(deploy)}`} className="cell-link cell-link--block svc-deploy"
      title={`${tag ? `${tag} — ` : ''}${t('services.deploy.tip', lang)} — ${deploy.workload}`}>
      {/* Nokta başta: uzun etiket kırpılsa da görünür kalır. */}
      {inRange && (
        <span className="svc-deploy-new" role="img" data-testid="svc-deploy-new"
          title={t('services.deploy.inRange', lang)} aria-label={t('services.deploy.inRange', lang)} />
      )}
      <span className="mono svc-deploy-tag">{tag || '—'}</span>
      <span className="cell-faint svc-deploy-age"> · {relTime(startedNs, lang)}</span>
    </Link>
  );
}

function inNsRange(ns: number, from: number, to: number): boolean {
  return from <= ns && ns <= to;
}

// Değer + mini-grafik tek tık hedefi (grafiği açar); stopPropagation satırın servis
// gezinmesini engeller. Tık Sparkline'ın kendisinde: SVG imleci kendi taşır.
function SparkCell({
  value, spark, color, title, onClick, mode, threshold,
}: {
  value: ReactNode;
  spark?: (number | null)[]; // null = veri yok (Sparkline sözleşmesi)
  color?: string;
  title: string;
  onClick: () => void;
  mode?: 'area' | 'bars' | 'count';
  threshold?: number;
}) {
  return (
    <span className="svc-spark-cell"
      onClick={(e) => { e.stopPropagation(); onClick(); }}>
      <span title={spark ? undefined : `${title} — click to chart in Explore`}>{value}</span>
      {spark && (
        <Sparkline
          values={spark}
          color={color ?? SPARK_NEUTRAL}
          title={`${title} — click to chart in Explore`}
          onClick={onClick}
          mode={mode}
          threshold={threshold}
        />
      )}
    </span>
  );
}

// Mini-grafiğin tek nötr çizgisi: renk sütun kategorisini değil yalnız sapmayı kodlar.
const SPARK_NEUTRAL = 'var(--text3)';

// Denetim 2026-12-19 S11 (B13): renk yalnız SAPAN değere — hücre metniyle aynı
// kural (lib/format/tone errorTone: ≥5 err, ≥1 warn). %0.33 gibi sapmayan
// sabit oran ve onun mini-grafiği nötr kalır (eskiden >0 kova = kırmızı).
function errSparkColor(pct: number): string {
  const tone = errorTone(pct);
  return tone === 'err' ? 'var(--err)' : tone === 'warn' ? 'var(--warn)' : SPARK_NEUTRAL;
}

// Err%: 0 soluk; sapmayan (<%1) nötr; ≥%1 warn, ≥%5 err — renk yalnız metinde,
// dolgu yok; sayı her durumda yazılı.
function ErrRateValue({ pct }: { pct: number }) {
  if (!(pct > 0)) return <span className="cell-faint">{fmtPct(pct, 2)}</span>;
  const tone = errorTone(pct);
  return <span className={tone ? `cell-${tone}` : undefined}>{fmtPct(pct, 2)}</span>;
}

const NO_VALUE = <span className="cell-faint">—</span>;

// Metrik-yalnız satırın ad ipucu (görünür rozet yok).
const METRIC_ONLY_TIP = 'No traces in this window — this service is seen only in VictoriaMetrics RED (upstream tail sampling dropped its traces, or it is not traced). Values are unsampled metric; span columns (Apdex, lifecycle) are empty.';

// Apdex: yalnız zayıf skor renk alır (≥0.85 nötr, ≥0.70 warn, altı err); bant adı title'da.
function ApdexBadge({ value }: { value: number }) {
  if (value == null || isNaN(value)) return <span className="cell-faint">—</span>;
  const band = value >= 0.94 ? 'Excellent'
             : value >= 0.85 ? 'Good'
             : value >= 0.70 ? 'Fair'
             : 'Poor';
  const title = `Apdex ${fmtFixed(value, 2)} — ${band}`;
  if (value >= 0.85) {
    return <span className="cell-muted" title={title}>{fmtFixed(value, 2)}</span>;
  }
  return <span className={value >= 0.70 ? 'cell-warn' : 'cell-err'} title={title}>{fmtFixed(value, 2)}</span>;
}
