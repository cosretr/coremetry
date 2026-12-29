// coremetry/metrics/LabelPick — v0.10.1862 (Metrics Explorer Faz 2 dilim 2.2).
//
// Etiket ADI ve etiket DEĞERİ seçicileri: sunucu araması (`/api/metrics/
// discover/labels|label-values?match=<metrik>&q=&cluster=`; VM'de limit
// ≤ 200, pencere ≤ 24 sa, 60 sn önbellek). ClickHouse'ta uç
// {supported:false, reason} döner → liste yerine nedeni yazılır, elle
// yazım (↵) yine çalışır (desteklenmeyen kapalı, yol kapanmaz).
import { useState } from 'react';
import { api } from '@/lib/api';
import type { MetricSourceParam } from '@/lib/metricSource';
import type { MetricsDiscoverLabels, MetricsDiscoverLabelValues } from '@/lib/types';
import { PickList } from './PickList';
import { useServerSearch } from './useServerSearch';
import { LABEL_PICK_LIMIT, labelMatch } from './labels';
import { t, tf, useLang } from '@/lib/i18n';
import { serverText } from '@/lib/serverText';

export interface LabelNamePickProps {
  metric: string;
  cluster?: string;
  /** Zaten seçili adlar (listede soluk değil, gizli). */
  exclude?: string[];
  /** Öneriler hangi depodan; yoksa sayfanın / kurulumun kaynağı. */
  src?: MetricSourceParam;
  onPick(name: string): void;
  label?: string;
}

export function LabelNamePick({ metric, cluster, exclude, src, onPick, label }: LabelNamePickProps) {
  const lang = useLang();
  const [q, setQ] = useState('');
  const match = labelMatch(metric);
  const res = useServerSearch<MetricsDiscoverLabels>(true, `${match ?? ''}\u0000${q}\u0000${cluster ?? ''}\u0000${src ?? ''}`,
    signal => api.metricsDiscoverLabels({ match, q: q.trim() || undefined, limit: LABEL_PICK_LIMIT, cluster, src }, signal));
  const d = res.data;
  const rows = d && d.supported ? d.labels.filter(l => l.name !== '__name__' && !(exclude ?? []).includes(l.name)) : [];
  const footer = d && !d.supported
    ? <span>{tf('mx.x.noSuggestName', lang, { reason: serverText(d.reason, d.reasonMsg, lang) ?? '' })}</span>
    : d && d.supported
      ? <span>{t('mx.x.serverSearch', lang)}{metric ? t('mx.x.inMetric', lang) : ''} · {tf('mx.x.nLabels', lang, { n: `${rows.length}${d.hasMore ? '+' : ''}` })}{d.partial ? t('mx.x.partialDot', lang) : ''}</span>
      : null;
  return (
    <PickList label={label ?? t('mx.x.labelSearch', lang)} placeholder={t('mx.x.labelName', lang)} query={q} onQuery={setQ} allowFree
      loading={res.loading} error={res.error ? tf('mx.x.labelsUnread', lang, { e: res.error }) : null}
      items={rows.map(l => ({ value: l.name, label: l.name, aside: l.valueCount != null ? tf('mx.x.nValues', lang, { n: l.valueCount }) : undefined }))}
      footer={footer} onPick={onPick} />
  );
}

export interface LabelValuePickProps {
  metric: string;
  labelName: string;
  cluster?: string;
  src?: MetricSourceParam;
  onPick(value: string): void;
  initial?: string;
}

export function LabelValuePick({ metric, labelName, cluster, src, onPick, initial = '' }: LabelValuePickProps) {
  const lang = useLang();
  const [q, setQ] = useState(initial);
  const match = labelMatch(metric);
  const res = useServerSearch<MetricsDiscoverLabelValues>(!!labelName, `${labelName}\u0000${match ?? ''}\u0000${q}\u0000${cluster ?? ''}\u0000${src ?? ''}`,
    signal => api.metricsDiscoverLabelValues({ label: labelName, match, q: q.trim() || undefined, limit: LABEL_PICK_LIMIT, cluster, src }, signal));
  const d = res.data;
  const rows = d && d.supported ? d.values : [];
  const footer = d && !d.supported
    ? <span>{tf('mx.x.noSuggestValue', lang, { reason: serverText(d.reason, d.reasonMsg, lang) ?? '' })}</span>
    : d && d.supported
      ? <span>{t('mx.x.valueSuggest', lang)}{metric ? t('mx.x.inMetric', lang) : ''}{tf('mx.x.lastHours', lang, { h: Math.round(d.windowSec / 3600) })} · {tf('mx.x.nValues', lang, { n: `${rows.length}${d.hasMore ? '+' : ''}` })}</span>
      : null;
  return (
    <PickList label={tf('mx.x.searchValueOf', lang, { label: labelName })} placeholder={t('mx.x.valuePh', lang)} query={q} onQuery={setQ} allowFree
      loading={res.loading} error={res.error ? tf('mx.x.valuesUnread', lang, { e: res.error }) : null}
      items={rows.map(v => ({ value: v, label: v }))} footer={footer} onPick={onPick} />
  );
}
