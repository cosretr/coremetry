import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { resolve, join, dirname, relative, sep } from 'node:path';
import { stripTsComments } from './zLayers.test';

// uiImportRatchet — v0.10.1614 (shadcn Faz 1 R6, plan §3.1).
//
// components/ui DONDURULDU (DECISIONS 2026-10-30): yeni dosya yok, yeni
// içe aktaran yok; Faz 2 dilimleri atomları sayfa sayfa siler. Sayılan şey
// atom BAŞINA içe aktaran DOSYA sayısı (CEILINGS) + başlık toplamı
// (dosya×atom çifti). Neden dosya, ifade değil: tek barrel importunu ikiye
// bölen bir düzenleme göç olmadan ifade sayısını oynatır. Neden atom başına:
// yalnız toplam tavanı `+5 Button / −5 Badge`i geçirir. CEILINGS'te olmayan
// atomun tavanı 0 (ui/ donmuş). Tavanlar yalnız AŞAĞI iner; göç eden commit
// düşürür.
//
// Popülasyon: src/**/*.{ts,tsx}, testler ve components/ui/** HARİÇ
// (atomların birbirini içe aktarması benimseme değil). `import type` sayılır
// (tip importu da dosyayı atoma bağlar). Barrel (`components/ui`,
// `components/ui/index`) adları atom DOSYASINA, barrel'ın KENDİ
// `export … from './X'` satırları test anında ayrıştırılarak eşlenir — elle
// harita yok, barrel düzenlemesi mandalı kaydıramaz. DataTable/* tek atom.
const SRC = resolve(__dirname, '..');
const UI = join(SRC, 'components', 'ui');

function walk(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir)) {
    const p = join(dir, e);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.(ts|tsx)$/.test(p) && !/\.test\.tsx?$/.test(p)) out.push(p);
  }
  return out;
}
const files = walk(SRC).filter(p => !p.startsWith(UI + sep));

/** './Button' → 'Button'; './DataTable/VirtualTable' → 'DataTable'. */
const atomOf = (subpath: string) => subpath.replace(/^\.\//, '').split('/')[0].replace(/\.(tsx?|js)$/, '');

/** Barrel: dışa aktarılan ad → atom dosyası. */
export function parseBarrel(src: string): Map<string, string> {
  const map = new Map<string, string>();
  for (const m of stripTsComments(src).matchAll(/export\s+(?:type\s+)?\{([^}]*)\}\s*from\s*['"]([^'"]+)['"]/g)) {
    for (const raw of m[1].split(',')) {
      const name = raw.trim().replace(/^type\s+/, '').split(/\s+as\s+/).pop()!.trim();
      if (name) map.set(name, atomOf(m[2]));
    }
  }
  return map;
}
const BARREL = parseBarrel(readFileSync(join(UI, 'index.ts'), 'utf8'));

/** Bir kaynağın bağlandığı ui atomları (bilinmeyen barrel adı → '?ad'). */
export function atomsImported(src: string, file: string): Set<string> {
  const out = new Set<string>();
  for (const m of stripTsComments(src).matchAll(/import\s+(type\s+)?([\s\S]*?)\s+from\s+['"]([^'"]+)['"]/g)) {
    const spec = m[3];
    let sub: string | null = null;
    if (spec === '@/components/ui' || spec.startsWith('@/components/ui/')) sub = spec.slice('@/components/ui'.length);
    else if (spec.startsWith('.')) {
      const abs = resolve(dirname(file), spec);
      if (abs === UI || abs.startsWith(UI + sep)) sub = abs.slice(UI.length).split(sep).join('/');
    }
    if (sub === null) continue;
    sub = sub.replace(/^\//, '');
    if (sub === '' || sub === 'index') {
      const names = /\{([\s\S]*)\}/.exec(m[2])?.[1] ?? '';
      for (const raw of names.split(',')) {
        const name = raw.trim().replace(/^type\s+/, '').split(/\s+as\s+/)[0].trim();
        if (name) out.add(BARREL.get(name) ?? `?${name}`);
      }
      if (!/\{/.test(m[2])) out.add('?barrel-default-or-namespace');
    } else out.add(atomOf(sub));
  }
  return out;
}

// Taban: R6 commit'inde ölçüldü — 342 dosya, 969 çift (plan §3.1 tablosu
// birebir). R8: 969 → 902 (PageShell 51 + PageControls 17 ayrıldı,
// DisclosureButton +1 taşınan PageControls'ten). R9: 902 → 904 (coremetry/
// DataTable sarmalayıcısının iki dosyası ui/DataTable'ı içe aktarıyor).
const CEILINGS: Record<string, number> = {
  Button: 151, // v0.10.1854 (Logs süzgeç satırı + LogPillEditor silindi): 153 → 151; v0.10.1853 (Logs alan kenar çubuğu): 154 → 153; v0.10.1830 (Logs tablo araç satırı): 155 → 154; v0.10.1821 (Logs sorgu çubuğu): 156 → 155; Faz 2 dilim 1 R15 (Argo CD): 162 → 156; Faz 2 dilim 1 R17 (Anomaly): 164 → 162; Faz 2 dilim 1 R16 (Oracle): 165 → 164; Faz 2 dilim 1 R14 (işletim): 169 → 165; Faz 2 dilim 1 R13 (DevOps + MCP): 171 → 169; Faz 2 dilim 1 R12 (AI SRE + Knowledge): 177 → 171; Faz 2 dilim 1 R11 (CoSRE): 184 → 177; Faz 2 dilim 1 R10 (erişim): 191 → 184; Faz 2 dilim 1 R7: 209 → 207 (Remote Cluster); etkileşim P2: 207 → 206 (⌘K); R8: 206 → 197; R9: 197 → 191
  // v0.10.1617 (R9): 126 → 128 — coremetry/DataTable dondurulmuş API'nin Faz 1
  // gövdesi ui/DataTable'ı SARIYOR (plan §6: "thin wrapper over today's
  // code"): DataTable.tsx (gövde) + types.ts (bugünkü tiplerin yeniden dışa
  // aktarımı). Benimseme değil, halef; gövde Traces diliminde değişince düşer.
  DataTable: 104, // v0.10.2671 (External liste → coremetry/DataTable; ölçülen 104, önceki dilimlerden düşürülmemiş −1 dahil): 106 → 104; Clusters S12 (Clusters.tsx → coremetry/DataTable): 107 → 106; Faz 2 dilim 1 R15 (Argo CD): 110 → 107; Faz 2 dilim 1 R14 (işletim): 111 → 110; R9 artığı (ChannelsTab → coremetry/DataTable renderHeader): 112 → 111; Faz 2 dilim 1 R12 (AI SRE + Knowledge): 114 → 112; Faz 2 dilim 1 R11 (CoSRE): 117 → 114; Faz 2 dilim 1 R10 (erişim): 121 → 117; Faz 2 dilim 1 R7: 128 → 127 (SpanClusterValuesPanel); R8: 127 → 124; R9: 124 → 121
  Badge: 49, // Faz 2 dilim 1 R15 (Argo CD): 52 → 49; Faz 2 dilim 1 R16 (Oracle): 53 → 52; Faz 2 dilim 1 R13 (DevOps + MCP): 54 → 53; Faz 2 dilim 1 R11 (CoSRE): 58 → 54; R7: 63 → 61; CoSRE 2b B1: 61 → 60 (CosreV2StatusLine → coremetry Field); R8: 60 → 58
  IconButton: 42, // Clusters S5 (NamespaceCombobox ✕ → shadcn Button): 45 → 42 (ölçüldü; fark −1 bu dilim, −2 önceki dilimlerden düşürülmemiş); Clusters S4 (namespace trend düğmesi → shadcn Button): 46 → 45; Traces shadcn S4 (kiosk + şerit katla → shadcn Button): 47 → 46; v0.10.1853 (Logs alan kenar çubuğu): 48 → 47; Faz 2 dilim 1 R15 (Argo CD): 50 → 48
  Field: 19, // Faz 2 dilim 1 R15 (Argo CD): 22 → 19; Faz 2 dilim 1 R16 (Oracle): 23 → 22; Faz 2 dilim 1 R14 (işletim): 24 → 23; Faz 2 dilim 1 R13 (DevOps + MCP): 25 → 24; Faz 2 dilim 1 R12 (AI SRE + Knowledge): 27 → 25; Faz 2 dilim 1 R11 (CoSRE): 29 → 27; Faz 2 dilim 1 R10 (erişim): 30 → 29; R7: 37 → 36; R8: 36 → 31; R9: 31 → 30
  Chip: 34, // Faz 2 dilim 1 R15 (Argo CD): 35 → 34; Faz 2 dilim 1 R11 (CoSRE): 36 → 35
  ConfirmDialog: 20, // Faz 2 dilim 1 R14 (işletim): 22 → 20; Faz 2 dilim 1 R13 (DevOps + MCP): 23 → 22; Faz 2 dilim 1 R12 (AI SRE + Knowledge): 25 → 23; Faz 2 dilim 1 R11 (CoSRE): 28 → 25; Faz 2 dilim 1 R10 (erişim): 31 → 28; R8: 35 → 34; R9: 34 → 31
  SegmentedControl: 32, // v0.10.1993 Traces dilimi 2: 33 → 32; Faz 2 dilim 1 R12 (AI SRE + Knowledge): 34 → 33; Faz 2 dilim 1 R11 (CoSRE): 35 → 34
  // v0.10.1616 (R8): 31 → 32 — ARTIŞ değil TAŞIMA: coremetry/PageControls
  // (ui/'den değişmeden taşındı, karar k) dar ekran "Filtreler (N)"
  // düğmesini hâlâ DisclosureButton ile çiziyor; ui/ içindeyken sayılmıyordu.
  // Düğmeyi shadcn'e çevirmek görünür değişiklik olur — PageControls'ü
  // geçiren dilimin işi; o commit bunu 31'e indirir.
  DisclosureButton: 27, // Clusters S10 (Pod Ek bölümü → CollapsedSection): 28 → 27; v0.10.1853 (Logs alan kenar çubuğu): 29 → 28; Faz 2 dilim 1 R15 (Argo CD): 30 → 29; Faz 2 dilim 1 R12 (AI SRE + Knowledge): 31 → 30; Faz 2 dilim 1 R10 (erişim): 32 → 31
  LinkButton: 24, // Clusters S4 ("All clusters" → shadcn Button): 25 → 24; v0.10.1854 (Logs süzgeç satırı): 26 → 25; Faz 2 dilim 1 R15 (Argo CD): 29 → 26; R7: 31 → 30; etkileşim P2: 30 → 29 (⌘K)
  Modal: 19, // Faz 2 dilim 1 R14 (işletim): 20 → 19; Faz 2 dilim 1 R11 (CoSRE): 21 → 20; Faz 2 dilim 1 R10 (erişim): 23 → 21
  Stack: 15, // Faz 2 dilim 1 R14 (işletim): 16 → 15; Faz 2 dilim 1 R10 (erişim): 18 → 16; R7: 23 → 21; R8: 21 → 18
  Card: 16, // Clusters S10 (Pod JMX kartları → ClusterCard): 17 → 16; Clusters S4 (liste + Overview kartları → .card / ClusterCard): 18 → 17; Faz 2 dilim 1 R11 (CoSRE): 19 → 18
  TabStrip: 14, // Clusters S5 (ayrıntı sekmeleri → shadcn Tabs): 15 → 14; Faz 2 dilim 1 R11 (CoSRE): 16 → 15; Faz 2 dilim 1 R10 (erişim): 17 → 16
  Drawer: 9, // Clusters S5 (namespace trend çekmecesi → coremetry/DetailSheet): 10 → 9; Faz 2 dilim 1 R11 (CoSRE): 15 → 14; etkileşim S2 (External + Hosts → DetailSheet): 14 → 12; S3 (Watchers + ExchangesPanel): 12 → 10
  Menu: 13, // Faz 2 dilim 1 R15 (Argo CD): 14 → 13
  StatTile: 13,
  SafeHref: 12,
  Popover: 8, // Traces shadcn S5 (ColumnFilterShell → coremetry Popover): 9 → 8; v0.10.1854 (Logs süzgeç satırı): 10 → 9; Faz 2 dilim 1 R15 (Argo CD): 11 → 10
  SearchField: 10, // Faz 2 dilim 1 R12 (AI SRE + Knowledge): 11 → 10
  PanelTitle: 10,
  PriorityBadge: 8,
  ButtonGroup: 3, // Faz 2 dilim 1 R14 (işletim): 4 → 3; Faz 2 dilim 1 R11 (CoSRE): 5 → 4; Faz 2 dilim 1 R10 (erişim): 6 → 5; Faz 2 dilim 1 R9: 7 → 6
  Tooltip: 6,
  OptionRow: 4,
  EnterHint: 2, // v0.10.1821 (Logs sorgu çubuğu): 3 → 2
  MethodBadge: 3,
  SectionUnavailable: 3,
  ColumnsPicker: 2,
  FacetMultiSelect: 2,
  PickerPopover: 2,
  useFocusTrap: 1, // etkileşim P2: 2 → 1 (⌘K → Radix Dialog)
  IdentityChip: 1,
  RouteSkeleton: 1,
  TileButton: 1,
  VirtualList: 1,
};

// 38 girdi (DataTable/ dizini ve index.ts dahil, testler hariç). v0.10.1616
// (R8): PageShell + PageControls coremetry/'e taşındı (45 → 43). Faz 2
// dilim 1 R4: KeyValue, SectionHead, ActionRow coremetry/'e taşındı (43 → 40).
// CoSRE v2 Faz 2b B1: saf drawerWidth + emptyAreaClose lib/'e taşındı (40 →
// 38) — v2 Sheet'i ui/'den hiçbir şey içe aktaramaz (tavanı olmayan atom = 0).
const FROZEN_UI_ENTRIES = [
  'Badge.tsx',
  'Button.tsx',
  'ButtonGroup.tsx',
  'Card.tsx',
  'Chip.tsx',
  'ColumnsPicker.tsx',
  'ConfirmDialog.tsx',
  'DataTable',
  'DisclosureButton.tsx',
  'Drawer.tsx',
  'EnterHint.tsx',
  'FacetMultiSelect.tsx',
  'Field.tsx',
  'IconButton.tsx',
  'IdentityChip.tsx',
  'LinkButton.tsx',
  'Menu.tsx',
  'MethodBadge.tsx',
  'Modal.tsx',
  'OptionRow.tsx',
  'PanelTitle.tsx',
  'PickerPopover.tsx',
  'Popover.tsx',
  'PriorityBadge.tsx',
  'RouteSkeleton.tsx',
  'SafeHref.tsx',
  'SearchField.tsx',
  'SectionUnavailable.tsx',
  'SegmentedControl.tsx',
  'Stack.tsx',
  'StatTile.tsx',
  'TabStrip.tsx',
  'TileButton.tsx',
  'Tooltip.tsx',
  'VirtualList.tsx',
  'buttonGroupContext.ts',
  'index.ts',
  'useFocusTrap.ts',
];

function measure() {
  const perAtom = new Map<string, Set<string>>();
  const importers = new Set<string>();
  for (const p of files) {
    const atoms = atomsImported(readFileSync(p, 'utf8'), p);
    for (const a of atoms) {
      if (!perAtom.has(a)) perAtom.set(a, new Set());
      perAtom.get(a)!.add(relative(SRC, p));
      importers.add(p);
    }
  }
  return { perAtom, importers };
}

describe('components/ui içe aktarma mandalı', () => {
  const { perAtom, importers } = measure();
  const pairs = [...perAtom.values()].reduce((a, s) => a + s.size, 0);

  it('tarama kaynak buluyor ve her barrel adı bir atoma çözülüyor', () => {
    expect(files.length).toBeGreaterThan(400);
    expect(BARREL.size).toBeGreaterThan(40);
    expect([...perAtom.keys()].filter(a => a.startsWith('?')), 'barrel\'da olmayan ad').toEqual([]);
  });

  it('atom başına içe aktaran dosya sayısı tavanı aşmaz (listede olmayan = 0)', () => {
    const over: string[] = [];
    for (const [atom, set] of perAtom) {
      const cap = CEILINGS[atom] ?? 0;
      if (set.size > cap) over.push(`${atom}: ${set.size} > ${cap} — yeni içe aktaran yerine coremetry/ ya da shadcn/ kullan (ui/ donmuş)`);
    }
    expect(over).toEqual([]);
  });

  it('başlık toplamı (dosya×atom) tavanların toplamını aşmaz', () => {
    const cap = Object.values(CEILINGS).reduce((a, n) => a + n, 0);
    expect(pairs).toBeLessThanOrEqual(cap);
    expect(importers.size).toBeGreaterThan(0);
  });

  it('components/ui girdi listesi donmuş: yeni dosya yok', () => {
    const now = readdirSync(UI).filter(e => !/\.test\.tsx?$/.test(e)).sort();
    expect(now).toEqual([...FROZEN_UI_ENTRIES].sort());
  });

  it('ayrıştırıcı: barrel, doğrudan yol, göreli yol, type importu, takma ad', () => {
    const f = join(SRC, 'pages', 'X.tsx');
    const a = (s: string) => [...atomsImported(s, f)].sort();
    expect(a("import { Button, Field as LabeledInput, type Tone } from '@/components/ui';")).toEqual(['Badge', 'Button', 'Field']);
    expect(a("import type { ColumnDef } from '../components/ui/DataTable/types';")).toEqual(['DataTable']);
    expect(a("import { Modal } from '@/components/ui/Modal';")).toEqual(['Modal']);
    expect(a("import { x } from '@/components/uix';")).toEqual([]);
    expect(a("import {\n  Chip,\n  Drawer,\n} from '../components/ui';")).toEqual(['Chip', 'Drawer']);
  });
});
