// @vitest-environment jsdom
// ServicePodInventory.tableStates — v0.10.973 (tablo standardı T12, tarif P6);
// v0.10.2145 (servis sekmeleri S6) yeniden yazıldı.
//
// NE ÇİVİLİYOR: pod envanteri YALNIZ "Nerede çalışıyor" tablosunun seçili
// cluster satırının altında (`cluster` zorunlu) çizilir; yükleniyor / hata /
// boş durumu pod tablosunun İÇİNDE (ServicePodsTable `state`), başlık durur:
//   • birleşik küme boşken ve entity / Thanos beklenirken → loading;
//   • cluster'lar yanıt vermedi VE entity kapalı → hata, cluster'lar adıyla;
//     entity açıkken aynı hata boş durumuna düşer (eski koşul);
//   • aksi hâlde "Eşleşen pod yok" + tanı cümlesi aynı hücrede (P-1);
//   • entity satırları Thanos hiçbir şey bulmasa da görünür (v0.10.145);
//   • S6: kaynak süzgeci / görünüm kipi YOK — eski linklerdeki ?psrc / ?pview
//     okunmaz (dolgu yok), URL'ye de dokunulmaz; yalnız verilen cluster'ın
//     pod'ları; varsayılan kolon seti dar, "Tüm kolonlar" hepsini getirir.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ClusterPodRow, ServicePodRow } from '@/lib/types';

const m = vi.hoisted(() => ({
  th: {} as Record<string, unknown>,
  entityEnabled: false,
  entityQ: {} as Record<string, unknown>,
}));

// 2026-12-14 — sekme arayüz dilini izler; bu test Türkçe metni çiviler (EN: ServiceInfraTab.lang.test).
const L = vi.hoisted(() => ({ lang: 'tr' as 'tr' | 'en' }));
vi.mock('@/lib/i18n', async (orig) => (await import('@/test/trLang')).langMock(await orig(), () => L.lang));
vi.mock('./useServicePods', () => ({ useServicePods: () => m.th }));
vi.mock('@/lib/queries', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    useEntityEnabled: () => ({ enabled: m.entityEnabled, loading: false, clusters: [] }),
    useEntityServicePods: () => m.entityQ,
  };
});
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>), serviceRuntime: async () => ({}) } };
});
vi.mock('./RuntimeCharts', () => ({ RuntimeCharts: () => null, familyOf: () => null }));
vi.mock('./HeapBaselineCard', () => ({ HeapBaselineCard: () => null }));
vi.mock('./PodResourceCharts', () => ({ PodResourceCharts: () => null }));

import { ServicePodInventory } from './ServicePodInventory';
import { PodAllColumnsContext } from './podAllColumns';

function thStub(over: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    podsUpdatedAt: 0, podsFetching: false, refetchPods: () => {},
    metaPending: false, ns: '', deploy: '', matched: ['c1'], rows: [] as ClusterPodRow[],
    clustersWithPods: [], effNs: '', effDeploy: '', from: 0, to: 1, cFrom: 0, cTo: 1, clamped: false,
    sourcesPending: false, noClusters: false, podsPending: false, podsBlocking: false, podsSettled: 1, podsTotal: 1,
    sourcesError: '', podErrors: [] as string[], depErrors: [] as string[], truncatedClusters: [] as string[],
    ...over,
  };
}
function entityStub(pods: ServicePodRow[] | undefined, over: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    data: pods ? { service: 'orders', pods } : undefined,
    isPending: pods === undefined, isError: false, isFetching: false, error: null,
    refetch: async () => ({}),
    ...over,
  };
}
const entityPod = (pod: string, cluster = 'c1'): ServicePodRow => ({
  cluster, namespace: 'ns1', pod, service: 'orders', spans: 10, errors: 0, avgMs: 5,
  firstSeen: '2026-09-27T00:00:00Z', lastSeen: '2026-09-27T00:05:00Z',
});
const thanosPod = (pod: string, cluster = 'c1'): ClusterPodRow => ({
  cluster, namespace: 'ns1', pod, cpuCores: 0.5, memBytes: 1024, service: 'orders',
});

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let qc: QueryClient;
// Konum sondası: envanter URL'yi yazmaz (?psrc / ?pview'a dokunulmaz).
function LocProbe() {
  const loc = useLocation();
  return <output data-testid="loc">{loc.search}</output>;
}
async function mount(url = '/service?name=orders&tab=infra', allColumns = false): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[url]}>
          <PodAllColumnsContext.Provider value={allColumns}>
            <ServicePodInventory service="orders" range={{ preset: '1h' }} cluster="c1" />
          </PodAllColumnsContext.Provider>
          <LocProbe />
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  return host!;
}

const podsTable = (el: HTMLElement) => el.querySelector('table') as HTMLTableElement | null;
const stateRow = (el: HTMLElement) => el.querySelector('tbody tr[data-dt-state]') as HTMLElement | null;

beforeEach(() => {
  Element.prototype.scrollIntoView = () => {}; // jsdom'da yok; ?jpod= 80 ms sonra kaydırır, test o ana denk gelebilir
  L.lang = 'tr';
  m.th = thStub();
  m.entityEnabled = false;
  m.entityQ = entityStub([]);
  try { localStorage.clear(); } catch { /* jsdom */ }
});
afterEach(() => {
  act(() => { root?.unmount(); });
  qc?.clear();
  host?.remove();
  host = null; root = null;
});

describe('ServicePodInventory — durumlar pod tablosunun içinde (v0.10.973)', () => {
  it('Thanos beklenirken ve satır yokken: başlık durur, tek loading satırı, dışarıda Spinner yok', async () => {
    m.th = thStub({ metaPending: true });
    const el = await mount();
    expect(podsTable(el)?.querySelector('thead')).not.toBeNull();
    expect(stateRow(el)?.dataset.dtState).toBe('loading');
    expect(el.querySelectorAll('tbody tr').length).toBe(1);
    expect(el.querySelector('.spinner')).toBeNull();
  });

  it('entity açık ve bekleniyorsa da loading (eski `entityPending`)', async () => {
    m.entityEnabled = true;
    m.entityQ = entityStub(undefined);
    const el = await mount();
    expect(stateRow(el)?.dataset.dtState).toBe('loading');
  });

  it('cluster\'lar yanıt vermedi ve entity kapalı: hata satırı cluster adlarıyla, "boş" değil', async () => {
    m.th = thStub({ podErrors: ['c1', 'c2'] });
    const el = await mount();
    const row = stateRow(el)!;
    expect(row.dataset.dtState).toBe('error');
    expect(row.textContent).toContain("Pod metrikleri okunamadı: c1, c2 cluster'ları sorguya yanıt vermedi");
    expect(row.textContent).toContain('liste bu yüzden boş olabilir, workload yok demek değil');
    expect(row.querySelectorAll('td').length).toBe(1);
    // Yeniden deneme eskiden de yoktu (başlıktaki ↻ sekmenin denemesi).
    expect(row.textContent).not.toContain('Retry');
  });

  it('tek cluster yanıt vermedi: tekil ek', async () => {
    m.th = thStub({ podErrors: ['c1'] });
    const el = await mount();
    expect(stateRow(el)?.textContent).toContain("c1 cluster'ı sorguya yanıt vermedi");
  });

  it('sıra eskisi gibi: bir cluster düştü ama diğeri hâlâ taranıyorsa önce loading', async () => {
    m.th = thStub({ podErrors: ['c1'], podsPending: true, podsSettled: 1, podsTotal: 2 });
    const el = await mount();
    expect(stateRow(el)?.dataset.dtState).toBe('loading');
  });

  it('entity açıkken aynı cluster hatası boş durumuna düşer (eski koşul: yalnız entity kapalıyken hata)', async () => {
    m.entityEnabled = true;
    m.th = thStub({ podErrors: ['c1'] });
    const el = await mount();
    const row = stateRow(el)!;
    expect(row.dataset.dtState).toBe('empty');
    expect(row.textContent).toContain('Entity katmanı bu pencerede pod görmedi');
  });

  it('eşleşme yok: "Eşleşen pod yok" + tanı cümlesi aynı hücrede, kalıp mono', async () => {
    m.th = thStub({ matched: ['c1', 'c2'] });
    const el = await mount();
    const row = stateRow(el)!;
    expect(row.dataset.dtState).toBe('empty');
    expect(row.textContent).toContain('Eşleşen pod yok');
    expect(row.textContent).toContain('Entity katmanı kapalı.');
    expect(row.textContent).toContain("2 cluster'da denendi — eşleşme yok.");
    expect(row.querySelector('.mono')?.textContent).toBe('(orders)-.*');
    expect(row.querySelectorAll('td').length).toBe(1);
  });

  it('k8s metadata eşlemesi varsa cümle onu söyler', async () => {
    m.th = thStub({ ns: 'shop', deploy: 'orders-api' });
    const el = await mount();
    expect(stateRow(el)?.textContent).toContain('Thanos: k8s.namespace=shop · orders-api');
  });

  it('Thanos cluster\'ı tanımlı değilse bunu söyler', async () => {
    m.th = thStub({ noClusters: true, matched: [] });
    const el = await mount();
    expect(stateRow(el)?.textContent).toContain("Thanos cluster'ı tanımlı değil (Settings → Remote clusters).");
  });

  // v0.10.2145 (S6, operatör onayı 2026-11-13) — kipler kalktı; eski link.
  it('eski linkteki ?psrc / ?pview yok sayılır: süzülmez, no-match yok, URL\'ye dokunulmaz', async () => {
    m.entityEnabled = true;
    m.entityQ = entityStub([entityPod('orders-7f9-abc')]);
    m.th = thStub({ rows: [thanosPod('orders-1')] });
    const el = await mount('/service?name=orders&tab=infra&psrc=thanos&pview=flat');
    // psrc=thanos eskiden yalnız-entity satırını gizlerdi; artık ikisi de görünür.
    expect(el.querySelector('[id="pod-row-orders-7f9-abc"]')).not.toBeNull();
    expect(el.querySelector('[id="pod-row-orders-1"]')).not.toBeNull();
    expect(el.textContent).not.toContain('Kaynak süzgeci');
    const search = el.querySelector('[data-testid="loc"]')?.textContent ?? '';
    expect(search).toContain('psrc=thanos');
    expect(search).toContain('pview=flat');
  });

  it('?psrc ile boş küme de "empty" (no-match / "Filtreleri temizle" yok)', async () => {
    const el = await mount('/service?name=orders&tab=infra&psrc=entity');
    const row = stateRow(el)!;
    expect(row.dataset.dtState).toBe('empty');
    expect(row.textContent).toContain('Eşleşen pod yok');
    expect(row.textContent).not.toContain('Filtreleri temizle');
  });

  it('kip düğmeleri, `runs in:` şeridi ve bölüm başlığı yok', async () => {
    m.entityEnabled = true;
    m.entityQ = entityStub([entityPod('orders-7f9-abc')], {
      data: { service: 'orders', pods: [entityPod('orders-7f9-abc')], chain: [{ id: 'wl:c1/ns1/Deployment/orders', type: 'workload', name: 'orders', namespace: 'ns1', clusterId: 'c1', pods: 1 }] },
    });
    const el = await mount();
    expect(el.querySelector('.segmented, [role="radiogroup"]')).toBeNull();
    expect(el.textContent).not.toContain('runs in:');
    expect(el.querySelector('.sec-head')).toBeNull();
    expect(el.querySelector('#pods-sec')).toBeNull();
  });

  it('yalnız verilen cluster\'ın pod\'ları', async () => {
    m.th = thStub({ rows: [thanosPod('orders-1'), thanosPod('orders-2', 'c2')] });
    const el = await mount();
    expect(el.querySelector('[id="pod-row-orders-1"]')).not.toBeNull();
    expect(el.querySelector('[id="pod-row-orders-2"]')).toBeNull();
  });

  const heads = (el: HTMLElement) => [...el.querySelectorAll('thead th')].map(th => th.textContent?.trim() ?? '');
  // 2027-01-01 (operatör onaylı yerleşim) — cluster satırı grup başlığı; Cluster "Tüm kolonlar"da.
  it('varsayılan kolonlar dar: Kaynak / Cluster / Node / Workload / Net gizli', async () => {
    m.th = thStub({ rows: [thanosPod('orders-1')] });
    const el = await mount();
    const h = heads(el).join('|');
    for (const want of ['Pod', 'Durum', 'CPU', 'Bellek', 'Span']) expect(h).toContain(want);
    for (const gone of ['Kaynak', 'Cluster', 'Node', 'İş yükü', 'Ağ gelen / giden']) expect(h).not.toContain(gone);
    // Hücre sayısı başlıkla aynı (gizli kolonun hücresi de çizilmez).
    expect(el.querySelectorAll('[id="pod-row-orders-1"] > td').length).toBe(el.querySelectorAll('thead th').length);
  });

  it('"Tüm kolonlar" (üst tablonun düğmesi, bağlam): hepsi gelir, kaynak rozeti görünür', async () => {
    m.th = thStub({ rows: [thanosPod('orders-1')] });
    const el = await mount(undefined, true);
    const h = heads(el).join('|');
    for (const want of ['Kaynak', 'Cluster', 'Node', 'İş yükü', 'Ağ gelen / giden']) expect(h).toContain(want);
    expect(el.querySelector('[id="pod-row-orders-1"] .badge.b-gray')?.textContent).toBe('T');
  });

  it('entity satırları Thanos hiçbir şey bulmasa da görünür; durum satırı yok', async () => {
    m.entityEnabled = true;
    m.entityQ = entityStub([entityPod('orders-7f9-abc')]);
    m.th = thStub({ rows: [], matched: ['c1'] });
    const el = await mount();
    expect(stateRow(el)).toBeNull();
    expect(el.querySelector('[id="pod-row-orders-7f9-abc"]')).not.toBeNull();
  });

  it('satırlar varken Thanos hâlâ taranıyor olsa da satırlar kazanır (loading satırı yok)', async () => {
    m.th = thStub({ rows: [thanosPod('orders-1')], podsPending: true, podsSettled: 1, podsTotal: 2 });
    const el = await mount();
    expect(stateRow(el)).toBeNull();
    expect(el.querySelector('[id="pod-row-orders-1"]')).not.toBeNull();
  });

  // v0.10.2367 — /clusters/deployments hatası bu cluster'da: kırmızı durum yok,
  // sessiz tek satır not; tablo ve satırlar çizilir.
  it('iş yükü ucu hatası: sessiz not, hata durumu yok, tablo durur', async () => {
    m.th = thStub({ depErrors: ['c1'], rows: [thanosPod('orders-1')] });
    const el = await mount();
    expect(el.querySelector('[data-testid="workload-info-note"]')?.textContent).toContain('Bu kümenin iş yükü bilgisi şu an alınamadı');
    expect(podsTable(el)).not.toBeNull();
    expect(el.querySelector('[data-dt-state="error"]')).toBeNull();
  });
  it('başka cluster\'ın iş yükü hatası bu envantere not düşmez', async () => {
    m.th = thStub({ depErrors: ['c2'] });
    const el = await mount();
    expect(el.querySelector('[data-testid="workload-info-note"]')).toBeNull();
  });
});

// 2027-01-01 — onaylı Pod'lar yerleşimi: varsayılan sıra, limit payı, yalnız trace'te görülenler.
describe('ServicePodInventory — sıra, limit payı, yalnız trace grubu', () => {
  const ids = (el: HTMLElement) => [...el.querySelectorAll('[id^="pod-row-"]')].map(r => r.id.slice(8));
  const rows = [
    { ...thanosPod('a-ok'), phase: 'Running', restarts: 0, cpuCores: 0.2, cpuLimitCores: 2 },
    { ...thanosPod('b-busy'), phase: 'Running', restarts: 0, cpuCores: 0.9 },
    { ...thanosPod('c-rst3'), phase: 'Running', restarts: 3, cpuCores: 0.5 },
    { ...thanosPod('d-rst9'), phase: 'Running', restarts: 9, cpuCores: 0.1 },
    { ...thanosPod('e-hot'), phase: 'Running', restarts: 0, cpuCores: 1.9, cpuLimitCores: 2 },
    { ...thanosPod('f-pend'), phase: 'Pending', restarts: 0, cpuCores: 0 },
  ] as ClusterPodRow[];
  it('önce sorunlular (Dikkat sırasıyla), sonra CPU; kayıtlı kullanıcı sırası korunur', async () => {
    m.th = thStub({ rows });
    let el = await mount();
    expect(ids(el)).toEqual(['f-pend', 'e-hot', 'd-rst9', 'c-rst3', 'b-busy', 'a-ok']);
    expect(el.querySelector('[data-testid="pod-order"]')?.textContent).toContain('önce sorunlular, sonra CPU');
    await act(async () => { ([...el.querySelectorAll('thead th button')].find(b => b.textContent?.includes('Pod')) as HTMLElement ?? el.querySelector('thead th')!).click(); });
    const own = ids(el);
    expect(own).toEqual([...own].sort());
    act(() => { root?.unmount(); }); host?.remove();
    el = await mount();
    expect(ids(el)).toEqual(own);
    await act(async () => { (el.querySelector('[data-testid="pod-order"] button') as HTMLElement).click(); });
    expect(ids(el)[0]).toBe('f-pend');
  });
  it('CPU hücresi limitin payı + çubuk; limit bilinmiyorsa yalnız sayı; Running düz yazı, Pending rozet', async () => {
    m.th = thStub({ rows });
    const el = await mount();
    const row = (n: string) => el.querySelector(`[id="pod-row-${n}"]`)!;
    expect(row('e-hot').textContent).toContain('1,90 · %95');
    expect(row('e-hot').querySelector('.cell-err .tpm-bar-fill')).not.toBeNull();
    expect(row('b-busy').textContent).toContain('0,90');
    expect(row('b-busy').textContent).not.toContain('%');
    expect(row('b-busy').querySelector('.tpm-bar')).toBeNull();
    expect(row('a-ok').querySelector('.badge')).toBeNull();
    expect(row('a-ok').textContent).toContain('Çalışıyor');
    expect(row('f-pend').querySelector('.badge.b-err')?.textContent).toBe('Pending');
  });
  it('yalnız trace\'te görülen pod\'lar altta açık grup; kapanır; ?jpod= kapalı grubu açar', async () => {
    m.entityEnabled = true;
    m.entityQ = entityStub([entityPod('z-seen')]);
    m.th = thStub({ rows: rows.slice(0, 2) });
    const el = await mount();
    expect(ids(el)).toEqual(['b-busy', 'a-ok', 'z-seen']);
    const grp = el.querySelector('td.infra-grp') as HTMLElement;
    expect(grp.textContent).toContain("Yalnız trace'lerde görülen 1 pod");
    expect(grp.textContent).not.toMatch(/eski|kapan/);
    await act(async () => { grp.click(); });
    expect(ids(el)).toEqual(['b-busy', 'a-ok']);
  });
  it('iki namespace\'te aynı adlı pod: iki satır, ayrı kimlik, namespace yazılı; ?jpod=ns/ad doğrusunu açar', async () => {
    m.th = thStub({ rows: [{ ...thanosPod('orders-0'), phase: 'Running' }, { ...thanosPod('orders-0'), namespace: 'ns2', phase: 'Pending' }] });
    const el = await mount('/service?name=orders&tab=infra&jpod=ns2%2Forders-0');
    expect(ids(el)).toEqual(['ns2-orders-0', 'ns1-orders-0']);
    expect(el.querySelector('#pod-row-ns2-orders-0')?.textContent).toContain('ns2');
    expect([...el.querySelectorAll('[id^="pod-row-"][aria-expanded="true"]')].map(r => r.id)).toEqual(['pod-row-ns2-orders-0']);
  });
  it('hepsi yalnız trace\'te: ayrı grup başlığı yok', async () => {
    m.entityEnabled = true;
    m.entityQ = entityStub([entityPod('z-seen')]);
    const el = await mount();
    expect(el.querySelector('td.infra-grp')).toBeNull();
    expect(ids(el)).toEqual(['z-seen']);
  });
});

// v0.10.2622 — hazır olma süresi: kolon + tablonun üstünde tek satır özet
// (medyan · en uzun · N pod); değeri olan satır yoksa özet çizilmez.
describe('ServicePodInventory — hazır olma süresi (v0.10.2622)', () => {
  const withReady = (pod: string, readySeconds?: number): ClusterPodRow => ({ ...thanosPod(pod), restarts: 0, readySeconds });
  it('özet satırı: medyan, en uzun, pod sayısı; kolon hücresi', async () => {
    L.lang = 'en';
    m.th = thStub({ rows: [withReady('orders-1', 30), withReady('orders-2', 130), withReady('orders-3', 40), withReady('orders-4')] });
    const el = await mount();
    const line = el.querySelector('[data-testid="pod-ready-summary"]');
    // Arayüz dili testte varsayılan (EN); TR metni podUsage.test'te.
    expect(line?.textContent).toBe('Time to Ready: median 40 s · longest 2 min 10 s (3 pods)');
    const heads = [...el.querySelectorAll('thead th')].map(th => th.textContent ?? '');
    expect(heads.some(h => h.includes('Ready in'))).toBe(true);
    expect(el.querySelector('[id="pod-row-orders-2"]')?.textContent).toContain('2 min 10 s');
    expect(el.querySelector('[id="pod-row-orders-4"]')?.textContent).toContain('—');
  });
  it('hiçbir satırda değer yoksa özet yok', async () => {
    m.th = thStub({ rows: [withReady('orders-1'), withReady('orders-2')] });
    const el = await mount();
    expect(el.querySelector('[data-testid="pod-ready-summary"]')).toBeNull();
  });
});
