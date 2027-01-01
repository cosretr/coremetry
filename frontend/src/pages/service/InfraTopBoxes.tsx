import { useState, type ReactNode } from 'react';
import { LinkButton, Button } from '@/components/ui';
import { Empty, Spinner } from '@/components/Spinner';
import { MultiLineChart } from '@/components/MultiLineChart';
import { MiddleEllipsis } from '@/components/coremetry/DataTable';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { namedSeriesToSeries } from '@/pages/clusters/trendSeries';
import { t, tf, type Lang } from '@/lib/i18n';
import type { ClusterNamedSeries } from '@/lib/types';
import type { Threshold } from '@/lib/chart/thresholdLines';
import type { XPin } from '@/lib/chart/xRange';
import { ATTENTION_MAX, limitShare, pctOfLimit, podWord, usageTone, type AttentionItem } from './infraSummary';

// InfraTopBoxes — Altyapı › Pod'lar'ın üst kutuları: Dikkat isteyenler, CPU, Bellek
// (2027-01-01 operatör onayı, docs/frontend/mockups/servis-podlar-once-sonra.html).
// Grafikler eski "Kaynak kullanımı" bölümünün AYNI sorguları; kutu yeni istek atmaz.

/** Sapan pod'lar; rozet neden, ad tablodaki satırına götürür. Sapma yoksa çağıran çizmez. */
export function InfraAttentionBox({ items, showCluster, onPod, lang }: {
  items: AttentionItem[];
  /** Birden çok cluster varken pod'un cluster'ı yazılır. */
  showCluster: boolean;
  onPod: (item: AttentionItem) => void;
  lang: Lang;
}) {
  const [all, setAll] = useState(false);
  // Aynı cluster'da aynı adlı iki pod (iki namespace) namespace'iyle ayrılır.
  const twin = (it: AttentionItem) => items.some(x => x !== it && x.cluster === it.cluster && x.subject === it.subject);
  return (
    <section className="infra-box" data-testid="infra-attn">
      <h3 className="infra-box__t">{t('svcinfra.attn', lang)}</h3>
      <ul className="infra-attn__list">
        {(all ? items : items.slice(0, ATTENTION_MAX)).map(it => (
          <li key={`${it.cluster}:${it.namespace}:${it.subject}`}>
            <span className={`badge b-${it.tone}`} title={it.text}>{it.badge}</span>
            {showCluster && <span className="cell-faint">{it.cluster}</span>}
            {twin(it) && <span className="cell-faint">{it.namespace}</span>}
            <LinkButton onClick={() => onPod(it)}
              title={tf('svcinfra.attn.goTitle', lang, { text: it.text, p: it.subject })}>
              <MiddleEllipsis className="mono" text={it.subject} tail={16} title="" />
            </LinkButton>
          </li>
        ))}
      </ul>
      {items.length > ATTENTION_MAX && (
        <LinkButton onClick={() => setAll(v => !v)}>
          {all ? t('svcinfra.attn.less', lang) : tf('svcinfra.attn.more', lang, { n: items.length - ATTENTION_MAX })}
        </LinkButton>
      )}
    </section>
  );
}

/** Pod tablosunun sırası: varsayılan "önce sorunlular"; kullanıcı başka sıraya geçtiyse geri dönüş. */
export function PodOrderHint({ sorted, onReset, lang }: { sorted: boolean; onReset: () => void; lang: Lang }) {
  return sorted
    ? <LinkButton onClick={onReset}>{t('svcinfra.pods.sortBack', lang)}</LinkButton>
    : <>{t('svcinfra.pods.sorted', lang)}</>;
}

type QLike = { isError: boolean; error: unknown; refetch: () => unknown };
// ChartSlot — v0.10.718: okuma hatası grafiğin YERİNDE görünür.
export function ChartSlot({ q, children, lang }: { q: QLike; children: ReactNode; lang: Lang }) {
  if (!q.isError) return <>{children}</>;
  return (
    <Empty compact icon="⚠" title={t('svcinfra.chart.err', lang)}
      action={<Button variant="secondary" size="sm" onClick={() => { void q.refetch(); }}>{t('svcinfra.retry', lang)}</Button>}>
      {tf('svcinfra.chart.errBody', lang, { err: String(q.error) })}
    </Empty>
  );
}

const CHART_H = 120;

/** "6,58 / 28 çekirdek · limitin %24'ü" + o büyüklüğün grafiği. */
export function InfraUsageBox({ id, title, help, badges, used, usedText, usedUnit, limit, limitText, limited, pods, q, pending, blocked, series, thresholds, unit, lang, ...chart }: {
  id: string;
  title: string;
  /** Grafiğin ham kaynağı (? balonu). */
  help: string;
  badges?: ReactNode;
  used: number;
  usedText: string;
  /** Sayının birimi (CPU); limit yazılınca birimi limit taşır. */
  usedUnit?: string;
  limit: number | null;
  limitText: string;
  /** Limiti bilinen pod'lar ve kullanımları; pay yalnız onlardan. */
  limited: { pods: number; used: number };
  pods: number;
  q: QLike;
  pending: boolean;
  /** Grafik hiç sorulmadıysa nedeni; "veri yok" yalnız sorgu boş dönünce yazılır. */
  blocked?: string;
  series: ClusterNamedSeries[];
  thresholds?: Threshold[];
  unit?: string;
  lang: Lang;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  syncKey: string;
  xRange: XPin;
}) {
  const all = limited.pods === pods;
  const pct = pctOfLimit(all ? used : limited.used, limit);
  const share = pct == null ? t('svcinfra.use.unknown', lang)
    : all ? limitShare(pct, lang)
    : tf('svcinfra.use.partial', lang, { n: limited.pods, podW: podWord(limited.pods, lang), share: limitShare(pct, lang) });
  const none = pending ? <Spinner /> : <Empty compact icon="○" title={blocked || t('svcinfra.chart.none', lang)} />;
  return (
    <section id={id} className="infra-box">
      <h3 className="infra-box__t">{title}<HelpTip text={help} />{badges}</h3>
      <div className="infra-box__u">
        <b>{usedText}</b>{pct != null && all ? ` / ${limitText}` : usedUnit && ` ${usedUnit}`}
        {' · '}<span className={`cell-${usageTone(pct) ?? 'faint'}`}>{share}</span>
      </div>
      <ChartSlot q={q} lang={lang}>
        {series.length > 0 && !blocked
          ? <MultiLineChart series={namedSeriesToSeries(series, title)} height={CHART_H} unit={unit} thresholds={thresholds} {...chart} />
          : none}
      </ChartSlot>
    </section>
  );
}
