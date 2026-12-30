// @vitest-environment jsdom
// v0.10.2529 (operatör: "Cluster kısmında bir cluster yazıyor. Owner iki defa gözüküyor vs.") —
// yeni görünüm başlığının meta satırı: sahip düzenlenebilir çipte varsa tekrarlanmaz; cluster
// ilk pod'unki değil kapsamdaki TÜM cluster'lar (ilk iki + "+N", tam liste ipucunda), kapsam
// tek cluster'a daraltırsa o; cluster'dan sonraki etiketsiz kelime (namespace) artık etiketli.
import { afterEach, describe, expect, it } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { Header, HeadMeta, type HeadInfo } from './frame';
import { trioNavFrom } from './nav';
import { scopedClusters } from './model';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

const nav = trioNavFrom('service', new URLSearchParams('name=svc-alpha'), () => {})!;
const base: HeadInfo = { name: 'svc-alpha', kpis: [], stack: [], health: { state: 'none', problems: [] } as unknown as HeadInfo['health'], owner: 'team-orbit' };

function mount(head: HeadInfo, n = nav): HTMLElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><HeadMeta nav={n} head={head} env="" /></MemoryRouter>); });
  return host;
}
const field = (h: HTMLElement, label: string) => [...h.querySelectorAll('.trio-eh__r2 > span')].find(sp => sp.querySelector('b')?.textContent === label);

describe('başlık meta satırı', () => {
  it('tek cluster: adı, cluster sayfasına bağlı; namespace etiketli', () => {
    const h = mount({ ...base, clusters: ['c-north'], namespaces: ['ns-shop'] });
    const c = field(h, 'Cluster')!;
    expect(c.textContent).toBe('Clusterc-north');
    expect(c.querySelector('a')?.getAttribute('href')).toBe('/clusters?cluster=c-north');
    expect(field(h, 'Namespace')?.textContent).toBe('Namespacens-shop');
  });

  it('namespace tek cluster biliniyorsa cluster detayına bağlı, aralık taşınır; çok cluster\'da düz metin', () => {
    const h = mount({ ...base, clusters: ['c-north'], namespaces: ['ns-shop'] }, trioNavFrom('service', new URLSearchParams('name=svc-alpha&range=6h'), () => {})!);
    expect(field(h, 'Cluster')!.querySelector('a')?.getAttribute('href')).toBe('/clusters?cluster=c-north&range=6h');
    expect(field(h, 'Namespace')!.querySelector('a')?.getAttribute('href')).toBe('/clusters?range=6h&cluster=c-north&section=namespaces&namespace=ns-shop');
    act(() => { root?.unmount(); }); host?.remove();
    expect(field(mount({ ...base, clusters: ['c-a', 'c-b'], namespaces: ['ns-shop'] }), 'Namespace')!.querySelector('a')).toBeNull();
  });

  it('birden çok cluster: ilk iki + "+N", tam liste title\'da', () => {
    const h = mount({ ...base, clusters: ['c-a', 'c-b', 'c-c', 'c-d'] });
    const c = field(h, 'Cluster')!;
    expect([...c.querySelectorAll('a')].map(a => a.textContent)).toEqual(['c-a', 'c-b']);
    expect(c.textContent).toContain('+2');
    expect(c.querySelector('[title]')?.getAttribute('title')).toBe('c-a, c-b, c-c, c-d');
  });

  it('sahip çipte görünüyorsa meta satırında tekrar yok; çip yoksa kalır', () => {
    expect(field(mount({ ...base, ownerInChip: true }), 'Owner')).toBeUndefined();
    act(() => { root?.unmount(); }); host?.remove();
    expect(field(mount(base), 'Owner')?.textContent).toBe('Ownerteam-orbit');
  });

  it('cluster bilinmiyorsa alan çizilmez (boş etiket yok)', () => {
    const h = mount({ ...base, clusters: [], namespaces: [] });
    expect(field(h, 'Cluster')).toBeUndefined();
    expect(field(h, 'Namespace')).toBeUndefined();
  });

  it('scopedClusters: daraltan kapsam tek cluster; yoksa tümü tekil + sıralı', () => {
    expect(scopedClusters(['c-b', 'c-a', 'c-b', ''], [])).toEqual(['c-a', 'c-b']);
    expect(scopedClusters(['c-a', 'c-b'], [undefined, 'c-b'])).toEqual(['c-b']);
    expect(scopedClusters(['c-a', 'c-b'], ['c-pod', 'c-b'])).toEqual(['c-pod']);
  });
});

describe('katalog etiketleri düğme grubunda değil', () => {
  // Operatör 2026-12-29: ekip adı uzun serviste düğmeler alt satıra düşüyordu.
  it('etiketler bilgi satırında, eylem grubu yalnız düğmeleri taşır', () => {
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
    const head: HeadInfo = { ...base, catalog: <i data-cat /> , actions: <i data-act /> };
    act(() => { root!.render(<MemoryRouter><Header nav={nav} head={head} env="" /></MemoryRouter>); });
    expect(host.querySelector('.trio-eh__r3 [data-cat]')).toBeTruthy();
    expect(host.querySelector('.trio-eh__act [data-cat]')).toBeNull();
    expect(host.querySelector('.trio-eh__act [data-act]')).toBeTruthy();
  });
});
