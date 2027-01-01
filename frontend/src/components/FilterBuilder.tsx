import { useEffect, useMemo, useState } from 'react';
import { attrKeyWindowParams } from '@/lib/attrKeyWindow';
import { useEscLayer } from '@/lib/escLayer';
import { Combobox } from './Combobox';
import { Button, Chip, IconButton } from '@/components/ui';
import { ActionRow } from '@/components/coremetry/ActionRow';
import { api } from '@/lib/api';
import { metricLabelQ } from '@/lib/metricLabelQuery'; // v0.10.875
import type { FilterExpr, FilterOp } from '@/lib/types';
import { useAttributeKeys } from '@/lib/useAttributeKeys';
import { CLUSTER_RULE_KEY } from '@/lib/clusterRule';
import { t, useLang, uiT } from '@/lib/i18n';
import { useUrlRange } from '@/lib/useUrlRange';
import { timeRangeToNs, fmtNum } from '@/lib/utils';
import { fmtInt } from '@/lib/format/number';

const OPS: FilterOp[] = ['=', '!=', 'LIKE', 'NOT LIKE', 'IN', 'NOT IN', '>', '>=', '<', '<=', 'EXISTS', 'NOT EXISTS'];

const NEEDS_VALUE: Record<FilterOp, boolean> = {
  '=': true, '!=': true,
  'LIKE': true, 'NOT LIKE': true,
  'IN': true, 'NOT IN': true,
  // Trace-level exclusion — written by /traces (column filter / query box);
  // not offered in this builder's op list, but a chip that carries it renders.
  'NOT HAS': true,
  '>': true, '>=': true, '<': true, '<=': true,
  'EXISTS': false, 'NOT EXISTS': false,
};

export function FilterBuilder({ value, onChange, suggestedValues, metricName, metricService }: {
  value: FilterExpr[];
  onChange: (next: FilterExpr[]) => void;
  /** Optional value-suggestions per key (e.g. service names). */
  suggestedValues?: Record<string, string[]>;
  /**
   * v0.9.1200 — metrik-kaynak modu. Verilince anahtar/değer önerileri span
   * attribute TARAMASINDAN değil, o metrikte fiilen GÖRÜLMÜŞ etiketlerden
   * gelir (metricAttrKeys/metricLabels — ikisi de metricsource seam'inde,
   * yani VM backend'inde VM'in /api/v1/labels'ına gider). Span anahtarı
   * (`http.route` gibi noktalı) VM'de etiket olarak var olmayabilir ve
   * sessizce hiç eşleşmezdi — önerinin kaynağı sorgunun kaynağıyla aynı
   * olmak zorunda.
   */
  metricName?: string;
  metricService?: string;
}) {
  const [draft, setDraft] = useState<FilterExpr | null>(null);
  const lang = useLang();
  const metricMode = !!metricName?.trim();

  // Metrik modunda anahtarlar metrikte görülmüş etiketler. Sunucu 60 sn
  // cache'li; fetch metrik/servis değişince tazelenir.
  const [metricKeys, setMetricKeys] = useState<string[]>([]);
  const [metricKeysFailed, setMetricKeysFailed] = useState(false);
  useEffect(() => {
    setMetricKeysFailed(false);
    if (!metricMode) { setMetricKeys([]); return; }
    let cancelled = false;
    api.metricAttrKeys(metricName!.trim(), metricService ?? '')
      .then(keys => { if (!cancelled) setMetricKeys(keys ?? []); })
      .catch(() => { if (!cancelled) { setMetricKeys([]); setMetricKeysFailed(true); } });
    return () => { cancelled = true; };
  }, [metricMode, metricName, metricService]);

  // v0.9.933 — keşif `useAttributeKeys`e taşındı: /traces'in aggregate
  // "group by attribute" kutusu da AYNI listeyi kullanabilsin diye (Ö14).
  // İki kopya olsaydı biri er geç bayatlardı — ve bayatlayanın belirtisi
  // "bazı anahtarlar bir kutuda var, diğerinde yok" gibi açıklanamaz bir
  // tutarsızlık olurdu.
  // v0.9.953 (F3/Ö14c) — ANAHTAR keşfi de sayfanın penceresinden.
  //
  // DEĞER autocomplete'i bunu v0.8.x'te (trace-query gap-1) zaten
  // yapıyordu — aşağıdaki DraftEditor'ın useUrlRange çağrısı ve yorumu
  // ("not a hard-coded 1h, so a value picked on a 24h/7d view matches
  // the rows actually shown") birebir bu gerekçeyi yazıyor. ANAHTAR
  // tarafı geride kalmıştı: aynı kutuda değerler doğru pencereden,
  // anahtarlar sabit 1 saatten geliyordu.
  //
  // Pencere BASAMAKLI (attrKeyWindow): ham geçirmek sunucunun 60 sn'lik
  // cache anahtarını her dokunuşta ıskalatırdı (v0.8.270).
  const [keyRange] = useUrlRange();
  const attrWindow = useMemo(() => attrKeyWindowParams(keyRange), [keyRange]);
  const { keys: spanKeys, observed: observedKeys, failed: spanKeysFailed } = useAttributeKeys(value, attrWindow, !metricMode);
  const allKeys = metricMode ? metricKeys : spanKeys;
  // Top-5 hint surfaced under the picker so the operator sees
  // "what's heavy right now" without scrolling the dropdown.
  // (Metrik etiket ucu sayı taşımaz — metrik modunda ipucu satırı yok.)
  const topHints = metricMode ? [] : observedKeys.slice(0, 5);

  const addOrUpdate = (next: FilterExpr) => {
    if (!next.k.trim()) return;
    const out = [...value];
    const i = out.findIndex(f => f.k === next.k && f.op === next.op);
    if (i >= 0) out[i] = next;
    else out.push(next);
    onChange(out);
    setDraft(null);
  };

  const removeAt = (i: number) => onChange(value.filter((_, j) => j !== i));

  return (
    <div className="fb">
      <div className="fb-chips">
        {value.map((f, i) => (
          <span key={i} className="fb-chip"
            title={t(f.k === CLUSTER_RULE_KEY ? 'filter.clusterRuleTip' : 'filter.removeTip', lang)}
            onClick={() => setDraft({ ...f })}>
            <b>{f.k === CLUSTER_RULE_KEY ? 'cluster' : f.k}</b>
            <span className="fb-chip-op"> {f.op} </span>
            {NEEDS_VALUE[f.op] && (
              <span className="fb-chip-val">{formatValues(f.v, f.op)}</span>
            )}
            {/* v0.10.924 — buton bütünlüğü Faz 2: ham `fb-chip-x` /
                `fb-add` yerine IconButton ghost + kesikli "ekle" çipi
                (`ch-dashed`, `.fb-add`in atomdaki halefi). */}
            <IconButton variant="ghost" size="xs"
              onClick={e => { e.stopPropagation(); removeAt(i); }}
              aria-label={uiT('ui.m.removeFilter')} icon="✕" />
          </span>
        ))}
        {!draft && (
          <Chip pill className="ch-dashed"
            onClick={() => setDraft({ k: '', op: '=', v: [''] })}>
            {uiT('ui.m.addFilter')}
          </Chip>
        )}
      </div>
      {draft && (
        <DraftEditor
          draft={draft}
          onSave={addOrUpdate}
          onCancel={() => setDraft(null)}
          suggestedValues={suggestedValues}
          keyOptions={allKeys}
          keysFailed={metricMode ? metricKeysFailed : spanKeysFailed}
          topHints={topHints}
          metricName={metricMode ? metricName!.trim() : undefined}
        />
      )}
    </div>
  );
}

function DraftEditor({ draft, onSave, onCancel, suggestedValues, keyOptions, keysFailed, topHints, metricName }: {
  draft: FilterExpr;
  onSave: (f: FilterExpr) => void;
  onCancel: () => void;
  suggestedValues?: Record<string, string[]>;
  keyOptions: string[];
  keysFailed: boolean;
  // v0.5.261 — top-5 observed-by-count attribute keys, used as a
  // one-click hint row above the picker so the operator doesn't
  // have to scroll the dropdown to find what's heavy.
  topHints: { key: string; count: number }[];
  // v0.9.1200 — verilince değer autocomplete'i metricLabels'tan.
  metricName?: string;
}) {
  const [local, setLocal] = useState<FilterExpr>(draft);
  // v0.8.x (trace-query gap-1) — bind value autocomplete to the page's active
  // window (the URL range source of truth), not a hard-coded 1h, so a value
  // picked on a 24h/7d view matches the rows actually shown.
  const [range] = useUrlRange();
  const rangeNs = useMemo(() => timeRangeToNs(range), [range]);
  const needsValue = NEEDS_VALUE[local.op];
  const isList = local.op === 'IN' || local.op === 'NOT IN' || local.op === 'NOT HAS';

  // Esc cancels the inline editor — matches Modal.tsx / TimeRangePicker
  // muscle memory. Registered while the editor is mounted; the parent
  // controls mounting via `draft && <DraftEditor>` so this listener
  // only lives during an active edit.
  // v0.9.950 (E2/Ö28) — KATMAN. Editör yalnız aktif düzenleme sırasında
  // mount, yani `true` doğru koşul; üstünde açılan bir öneri popover'ı
  // ilk Esc'i alır.
  useEscLayer(true, onCancel);

  // Live value autocomplete. As soon as the operator picks an
  // attribute key, fetch the top-N observed values (server-
  // cached 60s) and merge with anything the parent already
  // pre-supplied via `suggestedValues`.
  //
  // v0.5.182 — additionally re-queries with a `q` substring as
  // the operator types in the value field so a long-tail value
  // (a specific http.url, db.statement fragment, etc.) becomes
  // pickable at high cardinality. Empty typed value falls back
  // to the top-N-by-count default. Debounced 200ms so a fast
  // typist doesn't fan out N requests per keystroke.
  const [liveValues, setLiveValues] = useState<string[]>([]);
  const [liveLoading, setLiveLoading] = useState(false);
  const [liveFailed, setLiveFailed] = useState(false);
  // Substring the operator is currently typing in the value
  // field. We don't use `local.v[0]` directly because that
  // double-fires on every keystroke; the debounced effect
  // mirrors it into a separate state.
  const typedValue = (local.v[0] ?? '').trim();
  useEffect(() => {
    const k = local.k.trim();
    setLiveFailed(false);
    if (!k) { setLiveValues([]); setLiveLoading(false); return; }
    let cancelled = false;
    setLiveLoading(true);
    const handle = setTimeout(() => {
      // v0.9.1200 — metrik modunda değerler metriğin ETİKET uzayından
      // (metricLabels; VM'de /api/v1/label/<k>/values). v0.10.868 — yazılan
      // metin sunucuya q olarak gider (uzun kuyruk ulaşılır); istemci süzgeci
      // ikinci katman.
      const fetchValues: Promise<string[]> = metricName
        ? api.metricLabels(metricName, k, '24h', metricLabelQ(typedValue)).then(vals => { // v0.10.875 — ≥3 karakter rungu
            const t = typedValue.toLowerCase();
            const all = vals ?? [];
            return t ? all.filter(v => v.toLowerCase().includes(t)) : all;
          })
        : api.attributeValues(k === CLUSTER_RULE_KEY ? 'cluster' : k, '1h', 200, typedValue || undefined, rangeNs)
            .then(rows => (rows ?? []).map(r => r.value));
      fetchValues
        .then(vals => { if (!cancelled) setLiveValues(vals); })
        .catch(() => { if (!cancelled) { setLiveValues([]); setLiveFailed(true); } })
        .finally(() => { if (!cancelled) setLiveLoading(false); });
    }, 200);
    return () => { cancelled = true; clearTimeout(handle); };
  }, [local.k, typedValue, rangeNs, metricName]);

  // Combine: parent-provided suggestions first (services /
  // operations tend to be richer than the 1h fast-cache),
  // then live observed values, deduped. When the operator
  // typed a substring filter the live side already narrowed,
  // so dedup just merges in whatever seed entries also match.
  const valueOptions = useMemo(() => {
    const seed = suggestedValues?.[local.k] ?? [];
    if (seed.length === 0) return liveValues;
    if (liveValues.length === 0) return seed;
    const seen = new Set<string>();
    const out: string[] = [];
    for (const v of [...seed, ...liveValues]) {
      if (!seen.has(v)) { seen.add(v); out.push(v); }
    }
    return out;
  }, [local.k, suggestedValues, liveValues]);

  const submit = () => {
    const v = needsValue
      ? (isList
          ? local.v.flatMap(x => x.split(',').map(s => s.trim()).filter(Boolean))
          : local.v.map(x => x.trim()).filter(Boolean))
      : [];
    if (needsValue && v.length === 0) return;
    onSave({ k: local.k.trim(), op: local.op, v });
  };

  // v0.10.1424 — hint chip counts go through the shared fmtNum (K/M/B/T);
  // the local K/M copy is gone.

  return (
    <div className="fb-form">
      <div className="fb-form-grid">
        <label>
          <span>{uiT('ui.m.attribute')}</span>
          <Combobox value={local.k} onChange={k => setLocal({ ...local, k })}
            options={keyOptions} status={keysFailed ? 'error' : undefined} placeholder={uiT('ui.m.eGHttpStatusCodeOr')} width={260}
            onEnter={submit} />
        </label>
        {/* v0.5.261 — context-aware top-5 hint row. Click → instant
            key pick. Counts are scoped to the filter set currently
            on the chips, so the operator sees "what's heaviest in
            THIS slice" not the global top-N. */}
        {topHints.length > 0 && !local.k && (
          <div style={{
            gridColumn: '1 / -1', display: 'flex', flexWrap: 'wrap',
            gap: 6, alignItems: 'center', marginTop: -2, marginBottom: 2,
          }}>
            <span style={{ fontSize: 10, color: 'var(--text3)' }}>{uiT('ui.m.topInThisSlice')}</span>
            {topHints.map(h => (
              <Chip key={h.key} size="xs" className="mono"
                onClick={() => setLocal({ ...local, k: h.key })}
                title={uiT('ui.m.spansCarryThisAttributeUnderThe', { a: fmtInt(h.count) })}>
                {h.key}
                <span style={{ color: 'var(--text3)' }}>{fmtNum(h.count)}</span>
              </Chip>
            ))}
          </div>
        )}
        <label>
          <span>{uiT('ui.m.op')}</span>
          <select value={local.op}
            onChange={e => setLocal({ ...local, op: e.target.value as FilterOp })}>
            {OPS.map(o => <option key={o} value={o}>{o}</option>)}
          </select>
        </label>
        {needsValue && (
          <label style={{ flex: 1 }}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              {isList ? uiT('ui.m.valuesCommaSep') : uiT('ui.m.value')}
              {liveLoading && (
                <span style={{ fontSize: 10, color: 'var(--text3)', fontStyle: 'italic' }}>
                  {uiT('ui.m.loadingValues')}
                </span>
              )}
              {!liveLoading && local.k.trim() && valueOptions.length > 0 && (
                <span style={{ fontSize: 10, color: 'var(--text3)' }}>
                  {valueOptions.length} {uiT('ui.m.observed')}
                </span>
              )}
            </span>
            <Combobox value={local.v[0] ?? ''}
              onChange={v => setLocal({ ...local, v: [v] })}
              options={valueOptions}
              status={liveLoading ? 'loading' : liveFailed ? 'error' : undefined}
              placeholder={isList ? 'a, b, c' : uiT('ui.m.value2')}
              width={'100%'} onEnter={submit} />
          </label>
        )}
      </div>
      {/* v0.9.1007 (M5/O8) — sıra TERSTİ (Add solda, Cancel sağda) ve
          kapsayıcı `justify-content` bile tanımlamadığı için satır
          ayrıca sola yaslıydı. ActionRow ikisini de yapıyor. */}
      <ActionRow
        secondary={<Button variant="secondary" onClick={onCancel}>{uiT('ui.m.cancel')}</Button>}
        confirm={<Button variant="primary" onClick={submit}>{uiT('ui.m.add')}</Button>} />
    </div>
  );
}

function formatValues(v: string[], op: string): string {
  if (op === 'IN' || op === 'NOT IN' || op === 'NOT HAS') return v.join(', ');
  return v[0] ?? '';
}
