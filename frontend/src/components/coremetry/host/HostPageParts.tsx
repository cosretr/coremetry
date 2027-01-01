// HostPageParts — sunucu ve node sayfasının ortak parçaları: ilk cümle, açık
// problem satırı, kapalı bölüm, toplam çizgili grafik kartı (operatör onayı
// 2026-12-25; docs/frontend/mockups/hostlar-sayfasi.html).
import { useMemo, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { t, tf, useLang } from '@/lib/i18n';
import { problemDescription } from '@/lib/metricRuleProblem';
import { count } from '@/lib/format/number';
import { hostProblemRule } from '@/pages/host/hostAttentionText';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { SpanMetricSeries } from '@/lib/types';
import { isTopProblem } from '@/components/coremetry/HealthDot';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { MultiLineChart } from '@/components/MultiLineChart';
import { problemsAt, type PodAt } from '@/pages/host/hostAttention';
import { hasData, type PageSentence } from '@/pages/host/serverPage';
import { problemHref } from '@/pages/messaging/queueProblems';
import type { OpenProblems } from './openProblems';

export interface ChartFrame {
  xRange: { from: number; to: number };
  syncKey: string;
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
  /** Olay işaretleri. */
  regions?: ChartTimeRegion[];
}

export interface ChartItem {
  id: string;
  title: string;
  series: SpanMetricSeries[];
  unit?: string;
  /** Kesik çizgi: toplam bellek / çekirdek ya da dikkat sınırı. */
  line?: { value: number; label: string };
}

function HostChartCard({ item, frame }: { item: ChartItem; frame: ChartFrame }) {
  const { id, title, series, unit, line } = item;
  const value = line?.value;
  const label = line?.label;
  // Sabit kimlik şart: her çizimde yeni dizi grafiği baştan kurdurur.
  const thresholds = useMemo(() => (value == null ? undefined : [{ value, label, severity: 'warn' as const }]), [value, label]);
  return (
    <div className="card" data-testid={`host-chart-${id}`}>
      <div className="field-hint">{title}</div>
      <MultiLineChart series={series} height={180} unit={unit} xRange={frame.xRange} syncKey={frame.syncKey} regions={frame.regions} thresholds={thresholds}
        legendStorageKey={`host-page-${id}`} onZoom={frame.onZoom} onZoomReset={frame.onZoomReset} zeroBase />
    </div>
  );
}

/** Kartlı grafikler; verisi olmayan kart çizilmez. */
export function HostChartCards({ items, frame }: { items: ChartItem[]; frame: ChartFrame }) {
  return <>{items.filter(c => hasData(c.series)).map(c => <HostChartCard key={c.id} item={c} frame={frame} />)}</>;
}

/** Sayfanın ilk cümlesi; null = kaynaklar henüz okunuyor. */
export function SentenceLine({ sentence }: { sentence: PageSentence | null }) {
  const lang = useLang();
  if (!sentence) return <div className="pod-cap" data-testid="host-sentence">{t('hostsrv.checking', lang)}</div>;
  const tone = sentence.tone === 'err' ? 'text-(--err)' : sentence.tone === 'warn' ? 'text-(--warn)' : undefined;
  return (
    <p data-testid="host-sentence" className="my-2 text-[length:var(--fs-lg)]">
      <strong className={tone}>{sentence.lead}</strong>
      {sentence.rest.length > 0 && ` ${sentence.rest.join(' ')}`}
    </p>
  );
}

const PROBLEMS_SHOWN = 3;

/** Üstteki "Açık problem: …" satırı. "yok" yalnız gerçekten bakıldıysa yazılır. */
export function ProblemLine({ problems, pods, services, known, noneText, unknownText, note }: {
  problems: OpenProblems;
  pods: readonly PodAt[];
  services: readonly string[];
  /** Aranacak servis ya da pod biliniyor mu; false → unknownText, "yok" değil. */
  known: boolean;
  noneText: string;
  unknownText: string;
  note?: string;
}) {
  const lang = useLang();
  const found = useMemo(() => {
    const { own, inherited, nameOnly } = problemsAt(problems.index, { pods, services });
    // Listedeki "Dikkat" hücresi gibi: P1 önce.
    const items = [...own, ...inherited].sort((a, b) => Number(isTopProblem(b)) - Number(isTopProblem(a)));
    return { items, nameOnly: nameOnly.length > 0 };
  }, [problems, pods, services]);
  let body: ReactNode;
  if (problems.state === 'loading') body = t('hostsrv.checking', lang);
  else if (problems.state === 'failed') body = t('hostsrv.prob.failed', lang);
  else if (found.items.length > 0) {
    const more = found.items.length - PROBLEMS_SHOWN;
    body = (
      <>
        {t('hostsrv.prob.open', lang)}
        {found.items.slice(0, PROBLEMS_SHOWN).map((p, i) => (
          <span key={p.id}>
            {i > 0 ? ' · ' : ' '}
            <Link to={problemHref(p.id)} title={problemDescription(p, lang) || undefined}>{`${p.pod || p.service}, ${hostProblemRule(p, lang)} →`}</Link>
          </span>
        ))}
        {more > 0 && ` · ${tf('hostsrv.prob.more', lang, { n: more })}`}
        {found.nameOnly && ` · ${t('hosts.att.nameOnly', lang)}`}
      </>
    );
  } else if (!known) body = unknownText;
  else body = problems.truncated ? tf('hostsrv.prob.partial', lang, { n: count(problems.read, lang) }) : noneText;
  return <div className="pod-cap" data-testid="host-problems">{body}{note && ` ${note}`}</div>;
}

/** Açılıp kapanan bölüm, varsayılan kapalı; gövde açıkken çizilir (ve okunur). */
export function ClosedSection({ id, title, summary, meta, defaultOpen = false, children }: {
  id: string; title: string; summary?: string; meta?: string; defaultOpen?: boolean; children: ReactNode;
}) {
  const [open, setOpen] = useState(defaultOpen);
  return (
    <div className="pod-sec" data-testid={id}>
      <CollapsedSection id={id} title={title} summary={summary} meta={meta ?? summary} open={open} onOpenChange={setOpen}>{children}</CollapsedSection>
    </div>
  );
}
