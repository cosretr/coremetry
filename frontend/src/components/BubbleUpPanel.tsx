import { useEffect, useState } from 'react';
import type { BubbleUpResult, FilterExpr } from '@/lib/types';
import { api } from '@/lib/api';
import { encodeFilters } from '@/lib/urlState';
import { clusterRuleParam } from '@/lib/clusterRule';
import { Spinner } from './Spinner';
import { Chip } from './ui/Chip';
import { fmtNum, fmtPct } from '@/lib/utils';
import { t, useLang, tf, uiT } from '@/lib/i18n';
import { uiRich } from '@/lib/i18nRich';

// Örnekleme oranı (0..1) → "%"; küçük oranlar iki ondalıkla (24 sa ≈ %0.21).
function sampledPct(r: number): string {
  return fmtPct(r * 100, r >= 0.1 ? 0 : 2);
}

// BubbleUp panel — Honeycomb's "what's special about THESE
// spans" investigator. Caller hands in:
//   • baseline filter list (the wider population)
//   • selection filter list (additional predicates that
//                            narrow it down)
//   • from/to time range
// Panel runs the divergence query and surfaces top
// over-represented attribute values per key.
//
// Performance posture: fetched lazily on first mount only —
// the parent decides when to render the panel (e.g. behind a
// "Investigate selection" button). Subsequent same-input
// remounts hit the 60s server cache.

export function BubbleUpPanel({
  baseline, selection, baselineDsl, selectionDsl, from, to, onApplyFilter, baseWindow, clusterRule,
}: {
  baseline: FilterExpr[];
  selection: FilterExpr[];
  // Optional free-form DSL predicates AND-joined with the FilterExpr lists on
  // each side. The Explore heatmap box-select passes query A's advanced DSL as
  // baselineDsl so the baseline population matches what the heatmap rendered.
  baselineDsl?: string;
  selectionDsl?: string;
  from: number;
  to: number;
  // When the operator clicks an attribute value chip, we add
  // it as a real filter to the parent's URL state. The parent
  // wires what "apply" means in its context.
  onApplyFilter?: (f: FilterExpr) => void;
  // Dalga 3 (fırça → karşılaştır) — verilirse ZAMAN kıyası: from/to SEÇİM
  // dilimi, baseWindow TABAN penceresi; iki taraf aynı `baseline` süzgeci
  // (+ baselineDsl). `selection` / `selectionDsl` bu kipte yok sayılır.
  // Uç: /api/spans/bubbleup/compare.
  baseWindow?: { from: number; to: number };
  // Explore cluster adı kuralı (lib/clusterRule); yalnız spanBubbleUp kipinde.
  clusterRule?: boolean;
}) {
  const lang = useLang();
  const [data, setData] = useState<BubbleUpResult | null | undefined>(undefined);

  useEffect(() => {
    setData(undefined);
    const req = baseWindow
      ? api.spanBubbleUpCompare({
        selFrom: from, selTo: to, baseFrom: baseWindow.from, baseTo: baseWindow.to,
        filters: baseline.length ? encodeFilters(baseline) : undefined,
        dsl: baselineDsl?.trim() || undefined,
      })
      : api.spanBubbleUp({
        from, to,
        filters: baseline.length ? encodeFilters(baseline) : undefined,
        selFilters: selection.length ? encodeFilters(selection) : undefined,
        dsl: baselineDsl?.trim() || undefined,
        selDsl: selectionDsl?.trim() || undefined,
        clusterRule: clusterRule
          ? clusterRuleParam(JSON.stringify(baseline), JSON.stringify(selection), baselineDsl, selectionDsl) : undefined,
      });
    req
      .then(r => setData(r ?? null))
      .catch(() => setData(null));
  }, [
    // Stringify both sides so the deps shape is stable.
    JSON.stringify(baseline), JSON.stringify(selection), baselineDsl, selectionDsl, from, to,
    baseWindow?.from, baseWindow?.to, clusterRule,
  ]);

  if (data === undefined) {
    return (
      <div style={panelBox}>
        <PanelHeader />
        <div style={{ minHeight: 100, display: 'grid', placeItems: 'center' }}>
          <Spinner />
        </div>
      </div>
    );
  }
  if (data === null) {
    return (
      <div style={panelBox}>
        <PanelHeader />
        <div style={{ fontSize: 12, color: 'var(--err)' }}>
          {uiT('ui.m.bubbleupQueryFailed')}
        </div>
      </div>
    );
  }
  if (data.selectionTotal === 0) {
    return (
      <div style={panelBox}>
        <PanelHeader />
        <div style={{ fontSize: 12, color: 'var(--text3)', fontStyle: 'italic' }}>
          {uiT('ui.m.noSpansMatchedTheSelectionTry')}
        </div>
      </div>
    );
  }

  return (
    <div style={panelBox}>
      <PanelHeader />
      <div style={{
        fontSize: 11, color: 'var(--text3)', marginBottom: 8,
      }}>
        {uiRich('ui.m.bubbleCompare', {
          a: <b style={{ color: 'var(--text)' }}>{fmtNum(data.selectionTotal)}</b>,
          b: <b style={{ color: 'var(--text)' }}>{fmtNum(data.baselineTotal)}</b>,
        })}
        {/* 2026-11-21 — compare yolu zaman-dilimi örneklemeli: sayılar ≈ (1/oran ile ölçekli). */}
        {(data.baselineSampleRate ?? 1) < 1 && (
          <span data-testid="bubbleup-sampled">
            {' '}{uiT('ui.m.bubbleSampled', { a: sampledPct(data.selectionSampleRate ?? 1), b: sampledPct(data.baselineSampleRate ?? 1) })}
          </span>
        )}
        {uiT('ui.m.scoreSelectionBaselineValuesOverRepresen')}
      </div>
      {/* v0.9.472 (dürüstlük A7) — örneklemeli okuma bunu SÖYLER: anahtar
          seti occurrence'a göre ilk 30, anahtar başına 6 değer, toplamı
          <5 olan değerler elenir, panel ilk 10 anahtarı çizer. Nadir ama
          açıklayıcı bir anahtar bu kapılardan geçmemiş olabilir — boş
          sonuç "hiçbir şey ayırt etmiyor" kanıtı DEĞİLDİR. */}
      <div style={{ fontSize: 10.5, color: 'var(--text3)', marginBottom: 8 }}
        title={t('ui.t.limitsThatKeepQuery', lang)}>
        {t('ui.t.sampledReadFirst30', lang)}
      </div>
      {data.attributes.length === 0 ? (
        <div style={{ fontSize: 12, color: 'var(--text3)', fontStyle: 'italic' }}>
          {t('ui.t.noKeySeparatedSelection', lang)}
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {data.attributes.slice(0, 10).map(attr => (
            <AttributeBlock key={attr.key} attr={attr}
              onApply={onApplyFilter} />
          ))}
          {data.attributes.length > 10 && (
            <div style={{ fontSize: 11, color: 'var(--text3)' }}>
              {tf('ui.f.moreKeys', lang, { c: data.attributes.length - 10 })}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

function PanelHeader() {
  return (
    <div style={{
      fontSize: 11, fontWeight: 600,
      letterSpacing: '0.5px', textTransform: 'uppercase',
      color: 'var(--text2)', marginBottom: 8,
    }}>
      {uiT('ui.m.bubbleupWhatsSpecialAboutTheseSpans')}
    </div>
  );
}

function AttributeBlock({ attr, onApply }: {
  attr: BubbleUpResult['attributes'][number];
  onApply?: (f: FilterExpr) => void;
}) {
  return (
    <div>
      <div style={{
        fontSize: 11, fontFamily: 'var(--font-mono)',
        color: 'var(--text2)', marginBottom: 4,
      }}>
        {attr.key}
      </div>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
        {attr.values.map(v => {
          const score = v.score;
          const positive = score >= 0;
          // Bar widths — selection vs baseline, normalised
          // to a fixed canvas width so the eye can compare
          // pairs of rows directly. Always show at least 2px
          // for non-zero values.
          const sel = Math.max(score > 0 ? 2 : 0, v.selectionPct * 100);
          const base = Math.max(v.baselinePct > 0 ? 2 : 0, v.baselinePct * 100);
          const onClick = onApply
            ? () => onApply({ k: attr.key, op: '=', v: [v.value] })
            : undefined;
          // v0.10.924 — buton bütünlüğü Faz 2: "bu değeri filtre yap" bir
          // filtre çipi → Chip (kenarlık/zemin/hover atomdan, font .mono'dan).
          // Satır-içi stil YALNIZ yerleşim: üç kolonlu ızgara + tam genişlik.
          return (
            <Chip key={v.value} className="mono"
              onClick={onClick}
              disabled={!onClick}
              title={onClick ? uiT('ui.m.filter', { a: attr.key, b: v.value }) : undefined}
              style={{
                display: 'grid',
                gridTemplateColumns: '1fr 90px 60px',
                alignItems: 'center', gap: 8,
                textAlign: 'left',
                width: '100%',
              }}>
              {/* Value label — truncate gracefully if very long */}
              <span style={{
                overflow: 'hidden', textOverflow: 'ellipsis',
                whiteSpace: 'nowrap', minWidth: 0,
              }}>
                {v.value || <em style={{ color: 'var(--text3)' }}>{uiT('ui.m.empty')}</em>}
              </span>
              {/* Bar pair: selection on top, baseline below */}
              <span style={{ display: 'inline-flex', flexDirection: 'column', gap: 2 }}>
                <span title={uiT('ui.m.selection', { a: fmtPct(v.selectionPct * 100, 1), b: v.selectionCount })}
                      style={{ height: 5, background: 'var(--accent2)',
                               width: `${sel}%`, borderRadius: 2 }} />
                <span title={uiT('ui.m.baseline2', { a: fmtPct(v.baselinePct * 100, 1), b: v.baselineCount })}
                      style={{ height: 5, background: 'var(--text3)',
                               width: `${base}%`, borderRadius: 2, opacity: 0.5 }} />
              </span>
              {/* Score */}
              <span style={{
                textAlign: 'right',
                color: positive ? 'var(--err)' : 'var(--text3)',
                fontWeight: 600,
              }}>
                {positive ? '+' : ''}{fmtPct(score * 100, 1)}
              </span>
            </Chip>
          );
        })}
      </div>
    </div>
  );
}

const panelBox: React.CSSProperties = {
  background: 'var(--bg1)',
  border: '1px solid var(--border)',
  borderRadius: 8,
  padding: 14,
  marginTop: 14,
};
