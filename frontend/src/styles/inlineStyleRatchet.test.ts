import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { resolve, join, relative, sep } from 'node:path';
import { stripTsComments } from './zLayers.test';
import { PAGE_FILES, inPage, type Page } from './pageFiles';

// inlineStyleRatchet — v0.10.1614 (shadcn Faz 1 R6, plan §3.2, audit §11 n).
//
// Birim: yorumları ayıklanmış .tsx'te `style={{` literal'i (`style={expr}`
// SAYILMAZ). Kapsam: testler, components/ui (dondurulmuş atomlar) ve
// components/shadcn (üretilen) hariç. Sayfa başına tavan + bütün ağaç için
// TOTAL (listede olmayan sayfa da büyüyemesin). Geçirilmiş sayfa = tavanı 0
// VE MIGRATED'da; ikisi birlikte doğrulanır. Hesaplanan değer kaçışı
// (`lib/cssVars.ts`) ilk sayfa diliminde gelir (kullanımı olmayan yardımcı
// yok). Yalnız AŞAĞI iner; tavanı geçirilen dilim düşürür. Göç dışı süpürme
// YOK (karar n) — yalnız geçirilmiş sayfalar sıfıra iner.
const SRC = resolve(__dirname, '..');

// Taban: R6 commit'inde ölçüldü.
const CEILINGS: Record<Page, number> = {
  Settings: 0, // Faz 2 dilim 1 R18 (Settings kapanışı, shared.tsx): 16 → 0, MIGRATED; Faz 2 dilim 1 R15 (Argo CD): 18 → 16; Faz 2 dilim 1 R17 (Anomaly): 240 → 18; Faz 2 dilim 1 R16 (Oracle): 254 → 240; Faz 2 dilim 1 R14 (işletim): 383 → 254; Faz 2 dilim 1 R13 (DevOps + MCP): 508 → 383; Faz 2 dilim 1 R12 (AI SRE + Knowledge): 612 → 508; Faz 2 dilim 1 R11 (CoSRE): 703 → 612; Faz 2 dilim 1 R10 (erişim): 845 → 703; 63 dosya — Faz 2 dilim 1 R7: 1182 → 1132 (Remote Cluster 50 → 0); CoSRE 2b B1: 1132 → 1131 (CosreV2StatusLine); R8 (backends): 1131 → 950; R9 (bildirim): 950 → 845
  RemoteCluster: 0, // 2 dosya (Settings alt kümesi) — Faz 2 dilim 1 R7: 50 → 0, MIGRATED
  Logs: 61, // v0.10.1854 (dilim 2.3, LogPillEditor silindi + LogsFilterRow shadcn): 65 → 61; v0.10.1853 (Faz 2 dilim 2.2, LogFieldsPanel → coremetry/logs/FieldSidebar): 87 → 65; v0.10.1821 (Log Search Faz 1 dilim 1.5): 94 → 87 (KqlSearchInput → coremetry/logs/LogQueryInput, 0 stil)
  Trace: 147, // v0.10.2208: 148 → 147; v0.10.2207: 150 → 148; 17
  Traces: 21, // filtre çubuğu FAZ 3 (görünüm anahtarının satır içi marginLeft boşluğu → FilterBar actions yuvası): 22 → 21; v0.10.2467 TraceMinimap silindi: 23 → 22; Traces shadcn S6: 44 → 23 (grafik sarmalayıcıları TracesCharts'a ayrıldı −15; shared + ShapesView statik 6 blok sınıfa); S3b: 71 → 44 (Traces.tsx 30 → 3: kalan üçü testle çivili — spacer, sticky left, k8s hücresi); S3a: 103 → 71 (Traces.tsx liste + başlık bölgesi 62 → 30); 13 — Traces shadcn S0 tabanı (2026-11-13, mandalın KENDİ sayımı): 103 = tavan; pages/Traces.tsx 62 + components/traces 41 (LatencyScatter 10, TraceLogList 6, ServiceTimeline 5, TraceHonesty 5, VolumeChart 5, shared 5, ShapesView 4, TraceMinimap 1) + pages/traces 0. Plandaki 105 test dosyalarını da sayan grep'ti; S3 bu sayıdan iner
  TracesCharts: 15, // Traces shadcn S6 — VolumeChart 5 + LatencyScatter 10; operatör: kapsam DIŞI, tavan kalır
  Explore: 132, // v0.10.1867 (eski Metrics/Logs panelleri silindi): 141 → 132
  Metrics: 38, // v0.10.1865 (Metrics Explorer 2.5, katalog → Keşif): 49 → 38; v0.10.1863 (2.3, editör anahtarı kalktı): 50 → 49
  Shell: 16, // 5 — etkileşim P2: 43 → 16 (⌘K cmdk)
  Clusters: 1, // Clusters S12: 10 → 1 (üç tablo coremetry/DataTable'a); Clusters S9: 12 → 10 (eski iş yükü tablosu namespace detayına taşındı); Clusters S7: 27 → 12 (Overview kutuları + alarm paneli sınıfa); Clusters S6: 29 → 27 (Nodes hücreleri kolon kimliğiyle); Clusters S5: 53 → 29 (detay başlığı + süzgeç/sekme satırı + çekmece + alarm başlığı; NamespaceCombobox 9 → 0; kalan Clusters.tsx 29); Clusters S4: 77 → 53 (liste görünümü + Overview kart boşlukları; kalan Clusters.tsx 44 + NamespaceCombobox 9); Clusters S2: 123 → 77 (pages/clusters çizimleri sınıfa; kalan Clusters.tsx 68 + NamespaceCombobox 9). TOTAL bu dilimde inmedi: paralel dilimlerle aynı satır, Parti A sonunda tek seferde düşer
};
const TOTAL = 3383; // v0.10.2671 (External dilim 4: liste satır içi stilleri sınıfa; tavan ölçülen ağaç toplamına çekildi): 3413 → 3383; liste şablonu K24 / K27 Problemler (toplu çubuk ve satır eylemleri coremetry/problems'a, Inbox.tsx 22 → 16): 3419 → 3413; dar kontrol hücreleri .cell-ctl (Inbox 24 → 22, Endpoints 28 → 26): 3423 → 3419; liste şablonu FAZ 4 Inbox (Inbox.tsx 29 → 24): tavan ÖLÇÜLEN ağaç toplamına çekildi (önceki elle düşümler ölçümün 106 üstünde kalmıştı, Messaging sonrası ölçülen 3428): 3534 → 3423; liste şablonu FAZ 4 Messaging (Messaging.tsx 3 → 2): 3535 → 3534; liste şablonu FAZ 4 Endpoints (Endpoints.tsx 41 → 28): 3548 → 3535; filtre çubuğu FAZ 3 (Traces marginLeft boşluğu): 3549 → 3548; liste şablonu FAZ 4 Databases (Databases.tsx 13 → 8): 3554 → 3549; services-ui FAZ 3 (Services.tsx 14 → 1; kalan refreshing opaklığı hesaplanmış): 3567 → 3554; v0.10.2467 (TraceMinimap silindi): 3568 → 3567; v0.10.2208 (span Ask CoSRE düğmesi): 3569 → 3568; v0.10.2207 (Trace Metrics sadeleşti, iki swatch): 3571 → 3569; Clusters S12 (ölçüldü): 3580 → 3571; Clusters S10 (ölçüldü, /pod 7 → 3): 3584 → 3580; Clusters S9 (ölçüldü): 3586 → 3584; Clusters S7 (ölçüldü): 3601 → 3586; Clusters S6 (ölçüldü): 3638 → 3601; Clusters Parti A sonu (S5, ölçüldü): 3881 → 3638 (Clusters S2/S4/S5 + düşürülmemiş paralel dilimler); Traces shadcn S6: 3887 → 3881; Traces shadcn S3b: 3914 → 3887; Traces shadcn S3a: 3946 → 3914; v0.10.1906 (Login shadcn + Tailwind, 30 satır içi stil silindi): 3976 → 3946; v0.10.1867 (Explore eski panelleri + ExploreViz silindi): 3999 → 3976; v0.10.1865 (Metrics Explorer 2.5): 4010 → 3999; v0.10.1863 (Metrics Explorer 2.3): 4011 → 4010; v0.10.1854 (Logs süzgeç satırı): 4015 → 4011; v0.10.1853 (Logs alan kenar çubuğu): 4037 → 4015; v0.10.1821 (Logs sorgu çubuğu): 4044 → 4037; Faz 2 dilim 1 R18 (Settings kapanışı): 4060 → 4044; Faz 2 dilim 1 R15 (Argo CD): 4062 → 4060; Faz 2 dilim 1 R17 (Anomaly): 4284 → 4062; Faz 2 dilim 1 R16 (Oracle): 4298 → 4284; Faz 2 dilim 1 R14 (işletim): 4427 → 4298; Faz 2 dilim 1 R13 (DevOps + MCP): 4557 → 4427; Faz 2 dilim 1 R12 (AI SRE + Knowledge): 4661 → 4557; Faz 2 dilim 1 R11 (CoSRE): 4752 → 4661; Faz 2 dilim 1 R10 (erişim): 4894 → 4752; 449 dosya (plan §3.2 v0.10.1604 ölçümü 5,244; aradaki sürümler +15) — Faz 2 dilim 1 R7: 5259 → 5209; CoSRE 2b B1: 5209 → 5208; etkileşim P2: 5180 (⌘K −27, aradaki sürümler −1); R8: 5180 → 4999; R9: 4999 → 4894
const MIGRATED: Page[] = ['RemoteCluster', 'Settings']; // Faz 2 dilim 1 R7 — pilot; R18 — Settings (her dosya 0)

function walk(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir)) {
    const p = join(dir, e);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (p.endsWith('.tsx') && !p.endsWith('.test.tsx')) out.push(p);
  }
  return out;
}
const EXEMPT = ['ui', 'shadcn'].map(d => join(SRC, 'components', d) + sep);
const counts = new Map<string, number>();
for (const p of walk(SRC).filter(p => !EXEMPT.some(d => p.startsWith(d)))) {
  const n = stripTsComments(readFileSync(p, 'utf8')).split('style={{').length - 1;
  counts.set(relative(SRC, p).split(sep).join('/'), n);
}
const pageCount = (page: Page) => [...counts].reduce((a, [f, n]) => a + (inPage(page, f) ? n : 0), 0);

describe('inline style={{ mandalı (sayfa başına)', () => {
  it('her PAGE_FILES girdisi var olan bir dosya/dizine işaret ediyor', () => {
    const rels = [...counts.keys()];
    for (const [page, entries] of Object.entries(PAGE_FILES)) {
      for (const e of entries) expect(rels.some(r => (e.endsWith('/') ? r.startsWith(e) : r === e)), `${page}: ${e}`).toBe(true);
    }
  });

  for (const page of Object.keys(PAGE_FILES) as Page[]) {
    it(`${page}: style={{ tavanı aşmaz`, () => {
      expect(pageCount(page), 'geçirilmiş sayfada inline stil yok — Tailwind / token / cssVars').toBeLessThanOrEqual(CEILINGS[page]);
    });
  }

  it('TOTAL: bütün ağaç tavanı aşmaz', () => {
    const total = [...counts.values()].reduce((a, n) => a + n, 0);
    expect(total).toBeLessThanOrEqual(TOTAL);
  });

  it('MIGRATED sayfaların tavanı 0 ve ölçülen 0', () => {
    for (const p of MIGRATED) {
      expect(CEILINGS[p]).toBe(0);
      expect(pageCount(p)).toBe(0);
    }
  });

  it('inPage: dosya tam eşleşir, dizin önek eşleşir', () => {
    expect(inPage('Trace', 'pages/Trace.tsx')).toBe(true);
    expect(inPage('Trace', 'pages/Traces.tsx')).toBe(false);
    expect(inPage('Settings', 'pages/settings/ClustersTab.tsx')).toBe(true);
    expect(inPage('RemoteCluster', 'pages/settings/ClustersTab.tsx')).toBe(true);
  });
});
