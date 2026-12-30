// TraceHonesty.tsx — honest trace provenance strip.
//
// A trace is only as trustworthy as its instrumentation. This strip tells the
// operator the truth about THIS trace before they reason about it:
//   • W3C tracecontext linkage — how many spans have a parent that's actually
//     present in the trace vs. orphans (a broken/un-propagated context chain),
//     and whether a single root landed.
//   • Sampling — the head-sampling decision recorded on the root span
//     (sampling.priority / otel sampler attributes) when present.
//   • Dropped counts — OTel's dropped_attributes_count / dropped_events_count /
//     dropped_links_count surfaced so truncated spans are visible.
//   • Source — clickhouse vs tempo-fallback vs mv_only (aged out).
//
// Everything is best-effort: a field only renders when the underlying signal is
// present. Pure derivation from the span list; no fetch.
//
// v0.10.922 (sade palet adım 1) — K5: sağlıklı/normal hâl NÖTR ve sessiz.
// v0.10.2556 — "W3C tracecontext: complete" çipi tümüyle kalktı (operatör);
// şerit yalnız sapmayı (kesik, kök yok / çok kök, orphan, dropped, fallback
// kaynak) ve nötr örnekleme bilgisini söyler. Hiç çip kalmazsa Provenance
// satırı çizilmez.

import { useMemo } from 'react';
import type { SpanRow } from '@/lib/types';
import { t, useLang, useT, uiT } from '@/lib/i18n';
import { count } from '@/lib/format/number';

export function TraceHonesty({
  spans, source, capped, totalSpans,
}: {
  spans: SpanRow[];
  source?: 'clickhouse' | 'tempo' | 'mv_only' | 'clickhouse_all_replicas';
  // v0.9.457 (dürüstlük A2) — 50k yükleme tavanı doldu: orphan/parent
  // istatistikleri KISMİ listeden türetilir; kesikte şerit önce bunu
  // söyler ki eksik parent'lar instrumentation suçlaması gibi okunmasın.
  capped?: boolean;
  totalSpans?: number;
}) {
  const tr = useT();
  const lang = useLang();
  const facts = useMemo(() => {
    const ids = new Set(spans.map(s => s.spanId));
    let roots = 0;
    let orphans = 0;       // has a parentSpanId, but the parent isn't in the trace
    let droppedAttrs = 0;
    let droppedEvents = 0;
    let droppedLinks = 0;
    let withParent = 0;
    for (const s of spans) {
      if (!s.parentSpanId) roots++;
      else if (!ids.has(s.parentSpanId)) { orphans++; }
      else withParent++;
      const a = s.attributes ?? {};
      droppedAttrs += toNum(a['otel.dropped_attributes_count'] ?? a['dropped_attributes_count']);
      droppedEvents += toNum(a['otel.dropped_events_count'] ?? a['dropped_events_count']);
      droppedLinks += toNum(a['otel.dropped_links_count'] ?? a['dropped_links_count']);
    }
    // Head-sampling decision on the root span, if the SDK recorded it.
    const root = spans.find(s => !s.parentSpanId) ?? spans[0];
    const ra = root?.attributes ?? {};
    const samplerName = ra['otel.sampler.name'] ?? ra['sampling.rule'];
    const samplerRatio = ra['otel.sampler.ratio'] ?? ra['sampling.probability'];
    const samplingPriority = ra['sampling.priority'];
    return {
      total: spans.length, roots, orphans, withParent,
      droppedAttrs, droppedEvents, droppedLinks,
      samplerName, samplerRatio, samplingPriority,
    };
  }, [spans]);

  if (spans.length === 0) return null;

  const chips: Array<{ label: string; tone: ChipTone; title: string }> = [];

  // v0.9.457 — kesik trace ÖNCE söylenir: aşağıdaki orphan/root
  // istatistikleri kısmi listeden türetilir; kesikte instrumentation
  // suçlaması gibi okunmasınlar.
  if (capped) {
    // v0.10.2546 — ürün metni TR + EN katalogda, sayılar lib/format (arayüz
    // İngilizceyken de Türkçe çıkıyordu).
    chips.push({
      label: totalSpans && totalSpans > spans.length
        ? tr('traceD.honesty.capped').replace('{n}', count(spans.length, lang)).replace('{total}', count(totalSpans, lang))
        : tr('traceD.honesty.cappedNoTotal').replace('{n}', count(spans.length, lang)),
      tone: 'err',
      title: tr('traceD.honesty.cappedTip'),
    });
  }

  // tracecontext integrity
  // v0.10.2556 (operatör: "trace complete yazmasına gerek yok") — tek kök +
  // orphan yok sağlıklı hâldir ve SESSİZDİR: çip yok. Başka çip de yoksa
  // Provenance satırı hiç çizilmez; şerit yalnız sapmayı ve kaydı söyler.
  if (facts.roots === 0) {
    chips.push({ label: uiT('ui.m.noRootSpan'), tone: 'warn', title: uiT('ui.m.noSpanWithoutAParentThe') });
  } else if (facts.roots > 1) {
    chips.push({ label: uiT('ui.m.roots', { a: facts.roots }), tone: 'warn', title: uiT('ui.m.moreThanOneRootContextWasnt') });
  }
  if (facts.orphans > 0) {
    chips.push({ label: uiT('ui.m.orphanSpan', { a: facts.orphans, b: facts.orphans === 1 ? '' : 's' }), tone: 'warn', title: uiT('ui.m.spansWhoseParentSpanIdPoints') });
  }

  // sampling
  // v0.10.922 (sade palet adım 1) — örnekleme kaydı sapma değil, bilgi:
  // mavi 'info' yerine nötr çip (metin --text2, --border çizgi, noktasız).
  if (facts.samplingPriority != null) {
    chips.push({ label: `sampling.priority ${facts.samplingPriority}`, tone: 'neutral', title: uiT('ui.m.headSamplingPriorityRecordedOnThe') });
  }
  if (facts.samplerName) {
    chips.push({ label: `sampler ${facts.samplerName}${facts.samplerRatio ? ` @ ${facts.samplerRatio}` : ''}`, tone: 'neutral', title: uiT('ui.m.otelHeadSamplerRecordedOnThe') });
  }

  // dropped counts
  if (facts.droppedAttrs > 0) chips.push({ label: uiT('ui.m.droppedAttrs', { a: facts.droppedAttrs }), tone: 'err', title: uiT('ui.m.otelDroppedAttributesCountSpanAttribute') });
  if (facts.droppedEvents > 0) chips.push({ label: uiT('ui.m.droppedEvents', { a: facts.droppedEvents }), tone: 'err', title: uiT('ui.m.otelDroppedEventsCountSpanEvent') });
  if (facts.droppedLinks > 0) chips.push({ label: uiT('ui.m.droppedLinks', { a: facts.droppedLinks }), tone: 'err', title: uiT('ui.m.otelDroppedLinksCountSpanLink') });

  // source provenance
  if (source === 'tempo') chips.push({ label: uiT('ui.m.sourceTempoFallback'), tone: 'info', title: uiT('ui.m.coremetrySampledThisTraceOutThe') });
  else if (source === 'mv_only') chips.push({ label: uiT('ui.m.sourceAggregatesOnly'), tone: 'warn', title: uiT('ui.m.rawSpansAgedOutOfRetention') });
  // v0.10.810 — Distributed okuma 0 span döndü, tüm replikalardan toplandı: replikalar aynı veriyi taşımıyor.
  else if (source === 'clickhouse_all_replicas') chips.push({ label: tr('ui.g.sourceAllReplicas'), tone: 'warn', title: t('ui.g.theDistributedReadReturned0', lang) });

  if (chips.length === 0) return null;

  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center', marginBottom: 10 }}>
      <span style={{ fontSize: 10, fontWeight: 700, letterSpacing: '0.4px', color: 'var(--text3)', textTransform: 'uppercase', marginRight: 2 }}>
        {uiT('ui.m.provenance')}
      </span>
      {chips.map((c, i) => <Chip key={i} {...c} />)}
    </div>
  );
}

// v0.10.922 (sade palet adım 1) — 'ok' tonu kalktı (sağlıklı hâl nötr
// çiple söylenir); 'neutral' renksiz bilgi çipi: --text2 metin, --border çizgi.
type ChipTone = 'warn' | 'err' | 'info' | 'neutral';

function Chip({ label, tone, title }: { label: string; tone: ChipTone; title: string }) {
  if (tone === 'neutral') {
    return (
      <span title={title} style={{
        display: 'inline-flex', alignItems: 'center',
        fontSize: 10.5, padding: '2px 8px', borderRadius: 12,
        color: 'var(--text2)', border: '1px solid var(--border)',
        whiteSpace: 'nowrap',
      }}>
        {label}
      </span>
    );
  }
  const color = tone === 'warn' ? 'var(--warn)' : tone === 'err' ? 'var(--err)' : 'var(--info)';
  return (
    <span title={title} style={{
      display: 'inline-flex', alignItems: 'center', gap: 5,
      fontSize: 10.5, padding: '2px 8px', borderRadius: 12,
      background: `color-mix(in srgb, ${color} 12%, transparent)`,
      color, border: `1px solid color-mix(in srgb, ${color} 35%, transparent)`,
      whiteSpace: 'nowrap',
    }}>
      <span style={{ width: 6, height: 6, borderRadius: 6, background: color }} />
      {label}
    </span>
  );
}

function toNum(v: string | undefined): number {
  if (v == null) return 0;
  const n = parseInt(v, 10);
  return Number.isFinite(n) ? n : 0;
}
