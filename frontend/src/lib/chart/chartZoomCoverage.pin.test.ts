// 2026-12-21 (operatör: "grafiklerin üzerinde taralı alan seçtiğimde ilgili zaman aralığını
// göstersin; bazı grafiklerde o özellik yok") — zaman ekseni olan her grafik ya `onZoom` /
// `onBrush` alır ya da aşağıda gerekçesiyle durur. Yeni bir grafik sessizce seçimsiz kalmaz.
import { describe, expect, it } from 'vitest';

const FILES = import.meta.glob<string>('/src/**/*.tsx', { query: '?raw', import: 'default', eager: true });

/** Sayfa zaman aralığına bağlı OLMAYAN grafikler. */
const EXEMPT: Record<string, string> = {
  'components/CosreChart.tsx': 'sohbet kartı, cevabın penceresi',
  'components/ai/EvidenceChips.tsx': 'sohbet kanıtı, sabit pencere',
  'components/cosre/CosreErrorRateCard.tsx': 'sohbet kartı, cevabın penceresi',
  'components/cosre/CosreRouteChart.tsx': 'sohbet kartı, cevabın penceresi',
  'features/anomalies/AlertMetricChartSection.tsx': 'sabit olay penceresi',
  'features/anomalies/CpuThrottlePanel.tsx': 'sabit olay penceresi',
  'features/anomalies/LogPatternCountSection.tsx': 'sabit olay penceresi',
  'features/anomalies/ProblemRedRow.tsx': 'sabit olay penceresi',
  'features/dependencies/DetailDrawer.tsx': 'liste çekmecesi; tam grafik /messaging/topic sayfasında',
  'components/CorrelationContextDrawer.tsx': 'sabit olay penceresi (çekmece)',
  'components/ai/LogSpikeCard.tsx': 'sohbet kartı, sabit pencere',
  'components/coremetry/admin/EsRequestsPanel.tsx': 'yönetim ekranı, kendi penceresi',
  'components/coremetry/anomalies/MLEventPlayer.tsx': 'sabit olay penceresi (oynatıcı)',
  'components/coremetry/anomalies/MLRecordChart.tsx': 'sabit olay penceresi',
  'components/coremetry/anomalies/MLSignalEvidence.tsx': 'sabit olay penceresi',
  'components/coremetry/anomalies/MLSourceChart.tsx': 'sabit olay penceresi',
  'components/coremetry/anomalies/MLTraceDots.tsx': 'sabit olay penceresi',
  'features/anomalies/ExternalEvidencePanel.tsx': 'sabit olay penceresi',
  'components/coremetry/alerts/MetricRulePreview.tsx': 'kural önizlemesi, sabit pencere',
  'components/coremetry/alerts/TraceRulePreview.tsx': 'kural önizlemesi, sabit pencere',
  'pages/AdminQuery.tsx': 'sorgu sonucu; pencere sorgunun içinde',
  'pages/ai/LoopHealthPanel.tsx': 'yönetim ekranı, sabit pencere',
  'pages/alerts/ConditionPreview.tsx': 'kural önizlemesi, sabit pencere',
  'pages/login/LoginHttpCard.tsx': 'giriş ekranı, sabit 24 sa',
  'pages/trace/TraceJvmPanel.tsx': 'trace anına sabit pencere',
};
const CHART = /<(MultiLineChart|CorePanelMulti(?:Lazy)?|TimeChart|TimeSeriesPanel|HttpChartPanel|MetricTile|MetricArea)\s/g;

function openingTag(src: string, at: number): string {
  let depth = 0;
  for (let i = at; i < src.length; i++) {
    const c = src[i];
    if (c === '{') depth++;
    else if (c === '}') depth--;
    else if (c === '>' && depth === 0) return src.slice(at, i);
  }
  return src.slice(at);
}

describe('grafiklerde alan seçimi', () => {
  it('her grafik onZoom / onBrush alır ya da gerekçeli muaftır', () => {
    const missing: string[] = [];
    const used = new Set<string>();
    for (const [path, src] of Object.entries(FILES)) {
      const rel = path.replace(/^\/src\//, '');
      if (rel.includes('.test.')) continue;
      for (const m of src.matchAll(CHART)) {
        // Yorum satırındaki ad geçişi çizim değildir.
        const line = src.slice(src.lastIndexOf('\n', m.index) + 1, m.index);
        if (/^\s*(\/\/|\*|\{?\/\*)/.test(line)) continue;
        const tag = openingTag(src, m.index);
        if (/onZoom|onBrush|\{\.\.\./.test(tag)) continue;
        if (EXEMPT[rel]) used.add(rel); else missing.push(`${rel}: ${m[1]}`);
      }
    }
    expect(missing).toEqual([]);
    expect(Object.keys(EXEMPT).filter(k => !used.has(k))).toEqual([]);
  });
});
