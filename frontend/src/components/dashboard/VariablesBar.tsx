import { ServicePicker } from '../ServicePicker';
// v0.10.2001 (Faz 3 dilim 3.8) — database değişkeninin eager katalog
// <select>'i (v0.9.759) kalktı: sunucu aramalı DatabaseVarPicker. Yeni tip
// 'label': metrik etiketi değeri, sunucu aramalı, çoklu seçim.
import { DatabaseVarPicker, LabelVarPicker } from '@/components/coremetry/dashboard/VariablePickers';
import { Button } from '@/components/ui';
import type { DashboardVariable } from '@/lib/types';
import { uiT } from '@/lib/i18n';

// VariablesBar renders one picker per dashboard variable above the
// dashboard's panel grid. Selected values are URL-persisted by the
// parent (so reloads + share links keep the choice). Empty value =
// "all" — the renderer drops the predicate line entirely.
//
// Each variable's UI:
//   - type=service  → ServicePicker (auto-loads from /api/service-names)
//   - type=custom   → <select> over the variable's options list
//
// Looks like Grafana's variable bar: small label + picker, sits above
// the dashboard toolbar, no border-heavy chrome.
export function VariablesBar({ variables, values, selected, onChange }: {
  variables: DashboardVariable[];
  values: Record<string, string>;
  /** Değişken başına URL'deki seçili değerler (çoklu seçim dahil). */
  selected: (name: string) => string[];
  onChange: (name: string, values: string[]) => void;
}) {
  if (variables.length === 0) return null;
  return (
    <div style={{
      display: 'flex', alignItems: 'center', gap: 14, flexWrap: 'wrap',
      padding: '6px 0', marginBottom: 10,
    }}>
      {variables.map(v => (
        <div key={v.name} style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <span style={{ fontSize: 12, color: 'var(--text2)' }}>
            {v.label || v.name}:
          </span>
          {v.type === 'service' ? (
            <ServicePicker
              value={values[v.name] ?? ''}
              onChange={x => onChange(v.name, x ? [x] : [])}
              placeholder={uiT('ui.m.all2')}
              width={220}
            />
          ) : v.type === 'database' ? (
            <DatabaseVarPicker def={v} values={selected(v.name)} onChange={xs => onChange(v.name, xs)} />
          ) : v.type === 'label' ? (
            <LabelVarPicker def={v} values={selected(v.name)} onChange={xs => onChange(v.name, xs)} />
          ) : (
            <select
              value={values[v.name] ?? ''}
              onChange={e => onChange(v.name, e.target.value ? [e.target.value] : [])}
              style={{ minWidth: 160 }}
            >
              <option value="">{uiT('ui.m.all2')}</option>
              {(v.options ?? []).map(o => (
                <option key={o} value={o}>{o}</option>
              ))}
            </select>
          )}
          {values[v.name] && (v.type === 'service' || v.type === 'custom') && (
            <Button
              variant="secondary"
              size="sm"
              onClick={() => onChange(v.name, [])}
              title={uiT('ui.m.clear')}
            >✕</Button>
          )}
        </div>
      ))}
    </div>
  );
}
