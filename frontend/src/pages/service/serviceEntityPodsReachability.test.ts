// v0.10.145 — entity pod'ları her kapıdan ÖNCE görünür (kaynak taraması).
// v0.10.149 — tek yer (Pods), ikinci pod listesi yok.
// v0.10.720 — entity tablosu + Thanos akordeonu TEK tabloya indi
// (ServicePodsTable). Kural aynı, biçimi değişti: entity satırları Thanos
// keşfinden BAĞIMSIZ hook'tan gelir ve birleşik kümeye girer; hiçbir Thanos
// boş-durumu entity satırlarını yutamaz (boş durum yalnız rows.length === 0
// iken); Infra sekmesi tabloyu mount etmez, Pods'a işaret eder.
// v0.10.973 — tablo standardı T12 (tarif P6): boş durum artık tablonun
// İÇİNDE (`state={podsState}`, "Eşleşen pod yok"). Aynı niyet yeni biçimde
// çivili: tablo her durumda bağlanır, dt birleşik kümeden (rows) kurulur ve
// durum satırı YALNIZ o küme boşken çizilir — Thanos'un kendi boşluğu
// (th.rows / th.matched) tabloyu ya da entity satırlarını gizleyemez.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const read = (f: string) => readFileSync(join(__dirname, f), 'utf8');
const strip = (s: string) => s.replace(/^\s*\/\/.*$/gm, '').replace(/\{\/\*[\s\S]*?\*\/\}/g, '');

describe('Pods tek tablo — entity erişilebilirliği (v0.10.145 → 149 → 720 → 972)', () => {
  // v0.10.1206 — Pods sekmesi kalktı: envanter Infrastructure'da seçili cluster
  // satırının altında. v0.10.2145 (S6) — Thanos dışı (yalnız span'lerin
  // gördüğü) pod'lar artık alttaki ayrı liste değil: cluster'ları AYNI tabloda
  // satır (whereRows birleşik kümeden), pod'ları o satırın altında.
  it('Infra tab mounts the pod inventory inline per cluster; entity-only clusters are rows of the same table', () => {
    const src = strip(read('ServiceInfraTab.tsx'));
    expect(src).not.toContain('<ServicePodsTable');
    expect(src).not.toContain('<ServiceEntityPods');
    expect(src).toContain('<ServicePodInventory service={service} range={range} cluster={r.cluster} onZoom={onZoom} onZoomReset={onZoomReset} />'); // 2026-12-21 — alan seçimi
    // Entity host'u olan örnek (k8s.* yok, host_name) pod sayılmaz — 2026-12-16 fikstür bulgusu.
    expect(src).toContain('const entPods = dropHostInstances(entityEnabled ? (entityQ.data?.pods ?? []) : [], svcHosts.names);');
    expect(src).toContain('return mergePods(entPods, rows, nameOf);');
    expect(src).toContain('whereRows(clusterRows, merged, podErrors)');
    expect(src).not.toContain('excludeClusters');
    expect(src).not.toMatch(/tab: 'pods'/);
  });
  it("Pods tab: entity hook Thanos'tan bağımsız, birleşik küme, boş durum yalnız birleşik küme boşken", () => {
    const src = strip(read('ServicePodInventory.tsx'));
    const tbl = strip(read('ServicePodsTable.tsx'));
    expect(src).toContain("useEntityServicePods(service, '', win, entityEnabled)");
    expect(src).toContain('mergePods(dropHostInstances(entityEnabled ? (entityQ.data?.pods ?? []) : [], hosts), th.rows, nameOf)');
    // dt birleşik kümenin o cluster'a düşen satırlarından kurulur (S6: kaynak süzgeci yok).
    expect(src).toContain('const rows = useMemo(() => problemsFirst(merged.filter(p => p.cluster === cluster)), [merged, cluster]);');
    expect(src).toMatch(/useDataTable<MergedPodRow>\(\{\s*storageKey: 'service-pods-v2', columns, rows,/); // 2026-12-14 — podCols(lang)
    // Boş durum tablonun içinde, eski "No pods matched" kutusunun yerine.
    expect(src).toContain("message: t('svcinfra.empty', lang)"); // 2026-12-14 — 'Eşleşen pod yok' katalogda
    expect(src).not.toContain('title="No pods matched"');
    // Tablo HER durumda bağlanır: hiçbir satır-sayısı / bekleme koşulu onu
    // bir kutuyla değiştirmez; durum `state` prop'uyla içeri girer.
    expect(src).toMatch(/<ServicePodsTable dt=\{dt\}[^>]*state=\{podsState\}/);
    expect(src).not.toMatch(/\?\s*<Spinner|\?\s*\(\s*<ServicePodsTable|:\s*\(\s*<ServicePodsTable/);
    expect(src).not.toContain('rows.length === 0 ? (');
    // Thanos'un kendi boşluğu tabloyu ya da durumu seçmez.
    expect(src).not.toMatch(/th\.(rows|matched)\.length === 0 \?/);
    // Tablo tarafı: durum satırı YALNIZ birleşik küme boşken; satırlar kazanır.
    expect(tbl).toContain('{dt.sortedRows.length === 0 && <DataTableState dt={dt} {...(state ?? { kind: \'empty\' })} />}');
    // Eski iki liste ve yapışkan şerit yok.
    expect(src).not.toContain('ServiceEntityPods');
    expect(src).not.toContain('ServiceClusterPods');
    expect(src).not.toContain("position: 'sticky'");
  });
  it('tablo: yapışık Pod sütunu, kaynak rozeti, ?jpod tüketimi, satır eylemleri', () => {
    const tab = read('ServicePodInventory.tsx');
    const tbl = read('ServicePodsTable.tsx');
    expect(tab).toContain('stickyLeft: true');
    expect(tab).toContain("storageKey: 'service-pods-v2'");
    expect(tbl).toContain("next.delete('jpod')");
    expect(tbl).toContain('className="badge b-gray" title={t(src.title, lang)}');
    // 2027-01-01 — eylemdeki ikinci "/pod →" kalktı: pod adı aynı sayfaya gider (Thanos'un görmediği pod'da da).
    expect(tbl).toContain('<Link to={podHref(r)} className="row-link">');
    expect(tbl).toContain('to={tracesHref(r)}');
    expect(tbl).toContain('to={logsHref(');
  });
});
