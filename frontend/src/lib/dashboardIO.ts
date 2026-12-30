import type { Dashboard, Panel, DashboardVariable } from './types';
import { uiT } from '@/lib/i18n';

// Dashboard JSON export/import (v0.6.50). Pure functions so the
// validation is unit-testable and shared between the list page's
// Import button and the single-dashboard Export button.
//
// Wire format is deliberately the SUBSET of Dashboard that's
// portable across installs: name, description, tags, panels, variables.
// id / createdAt / updatedAt are install-specific and stripped on
// export (re-minted by the backend on import). A `schema` tag lets
// future format changes be detected + migrated rather than failing
// opaquely.
//
// Dashboards Faz 3 dilim 3.1: export etiketleri atlıyordu (audit §5.5
// "Export: etiketleri atlıyor — hata düzeltme"). `tags` artık yazılır ve
// okunur; alan isteğe bağlı, v1 şeması değişmez (eski dosyalar etiketsiz
// içe aktarılır).

const SCHEMA = 'coremetry.dashboard/v1';

export interface DashboardExport {
  schema: string;
  name: string;
  description: string;
  tags?: string[];
  panels: Panel[];
  variables: DashboardVariable[];
}

// serializeDashboard produces the pretty-printed JSON string written
// to the downloaded file. Strips install-specific fields.
export function serializeDashboard(d: Dashboard): string {
  const out: DashboardExport = {
    schema: SCHEMA,
    name: d.name,
    description: d.description ?? '',
    tags: d.tags ?? [],
    panels: d.panels ?? [],
    variables: d.variables ?? [],
  };
  return JSON.stringify(out, null, 2);
}

// suggestedFilename — "apm-overview.dashboard.json" from a name.
// Slugified so it's filesystem-safe across OSes.
export function suggestedFilename(name: string): string {
  const slug = (name || 'dashboard')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 60) || 'dashboard';
  return `${slug}.dashboard.json`;
}

// downloadDashboard — tarayıcıda dosya indirir (liste satır eylemi ve pano
// sayfası aynı yolu kullanır).
export function downloadDashboard(d: Dashboard): void {
  const blob = new Blob([serializeDashboard(d)], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = suggestedFilename(d.name);
  a.click();
  URL.revokeObjectURL(url);
}

// parseDashboardImport validates an uploaded file's text and returns
// the create-payload (name/description/tags/panels/variables). Throws an
// Error with an operator-readable message on any shape problem —
// the caller surfaces it via toast.
//
// Accepts BOTH the v1 export envelope AND a bare Dashboard object
// (so an operator who hand-edits or pulls a dashboard straight from
// the GET endpoint can still import it). Unknown `schema` values are
// rejected so a future-version file fails loud instead of importing
// a half-understood shape.
export function parseDashboardImport(text: string): {
  name: string; description: string; tags: string[]; panels: Panel[]; variables: DashboardVariable[];
} {
  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch {
    throw new Error(uiT('ui.m.notValidJson'));
  }
  if (raw === null || typeof raw !== 'object') {
    throw new Error(uiT('ui.m.expectedAJsonObject'));
  }
  const obj = raw as Record<string, unknown>;

  // Schema gate: present → must be a version we know. Absent → treat
  // as a bare/legacy dashboard object (best-effort).
  if (typeof obj.schema === 'string' && obj.schema !== SCHEMA) {
    throw new Error(uiT('ui.m.unsupportedSchemaThisBuildReads', { a: obj.schema, b: SCHEMA }));
  }

  const name = typeof obj.name === 'string' ? obj.name.trim() : '';
  if (!name) {
    throw new Error(uiT('ui.m.missingName'));
  }
  if (!Array.isArray(obj.panels)) {
    throw new Error(uiT('ui.m.panelsMustBeAnArray'));
  }
  const description = typeof obj.description === 'string' ? obj.description : '';
  const variables = Array.isArray(obj.variables) ? (obj.variables as DashboardVariable[]) : [];
  const tags = Array.isArray(obj.tags)
    ? obj.tags.filter((t): t is string => typeof t === 'string' && t.trim() !== '').map(t => t.trim())
    : [];
  return {
    name,
    description,
    tags,
    panels: obj.panels as Panel[],
    variables,
  };
}
