// @vitest-environment jsdom
//
// ListPage — `/` kısayolu ÖNCELİĞİ (liste şablonu FAZ 2 ekleri E2).
//
// ORİJİNAL BELİRTİ: gerçek tarayıcıda /services'te `/` sayfa araması yerine Topbar'daki
// "All environments" kutusuna odaklanıyordu. Arama yuvası işaretsizdi; GlobalShortcuts'ın yedek
// yolu DOM'daki ilk görünür metin kutusunu seçiyor ve Topbar sayfadan ÖNCE geliyor.
// Services.fetchPin testi bunu göremiyordu: Topbar orada `() => null` ile mock'lu, sayfadaki ilk
// kutu zaten arama. Bu test Topbar'ın ortam kutusunu (EnvPicker ile aynı atom ve DOM biçimi:
// Combobox `.env-pick-wrap`, placeholder "All environments") sayfadan ÖNCE mount eder.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';

vi.mock('@/lib/api', () => ({
  api: new Proxy({}, {
    get: (_t, k: string) => (k === 'serviceNames'
      ? () => Promise.resolve({ names: [], total: 0 })
      : () => Promise.resolve({})),
  }),
  isCanceled: () => false,
}));

import { GlobalShortcuts } from '@/components/GlobalShortcuts';
import { Combobox } from '@/components/Combobox';
import { ServicePicker } from '@/components/ServicePicker';
import { ListPage } from './ListPage';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
window.matchMedia = ((q: string) => ({
  matches: false, media: q, onchange: null,
  addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;
Element.prototype.scrollIntoView = function scrollIntoView() {};

// jsdom yerleşim yapmaz (offsetParent hep null); GlobalShortcuts görünürlüğü ona bakar.
const desc = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'offsetParent');
beforeEach(() => {
  Object.defineProperty(HTMLElement.prototype, 'offsetParent', {
    configurable: true, get() { return (this as HTMLElement).parentElement; },
  });
});

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null;
  if (desc) Object.defineProperty(HTMLElement.prototype, 'offsetParent', desc);
});

// Topbar'ın ortam kutusu: EnvPicker'ın çizdiği atom ve sınıf (EnvPicker.tsx).
function TopbarEnv() {
  const [v, setV] = useState('');
  return (
    <header id="topbar">
      <Combobox className="env-pick-wrap" value={v} onChange={setV} options={[]} serverFiltered
        placeholder="All environments" ariaLabel="Environment filter" />
    </header>
  );
}

function ListBody() {
  const [v, setV] = useState('');
  return (
    <ListPage search={<ServicePicker value={v} onChange={setV} placeholder="Filter services…" width={220} />}
      filters={<input placeholder="other filter" />}>
      <table><tbody /></table>
    </ListPage>
  );
}

// ListPage olmayan sayfa: işaretsiz metin kutusu (yedek yolun eski davranışı).
function PlainBody() {
  return <main id="content"><input placeholder="page box" /></main>;
}

function mount(body: 'list' | 'plain') {
  host = document.createElement('div');
  document.body.appendChild(host);
  act(() => {
    root = createRoot(host!);
    root.render(
      <BrowserRouter>
        <GlobalShortcuts />
        <TopbarEnv />
        {body === 'list' ? <ListBody /> : <PlainBody />}
      </BrowserRouter>,
    );
  });
  return host!;
}

async function slash() {
  await act(async () => {
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: '/', bubbles: true, cancelable: true }));
  });
}

const focusedPlaceholder = () => (document.activeElement as HTMLInputElement | null)?.placeholder;

describe('`/` — Topbar ve liste sayfası birlikte', () => {
  it('Topbar ortam kutusu DOM\'da önce olsa da `/` liste aramasına gider', async () => {
    const el = mount('list');
    const env = el.querySelector('input[placeholder="All environments"]')!;
    const search = el.querySelector('[data-lp-slot="search"] input')!;
    expect(env.compareDocumentPosition(search) & Node.DOCUMENT_POSITION_FOLLOWING, 'ön koşul: env kutusu önce').toBeTruthy();
    await slash();
    expect(focusedPlaceholder()).toBe('Filter services…');
    expect(document.activeElement).toBe(search);
  });

  it('arama yuvası işareti taşır; içindeki seçici kendi işaretini basmaz (tek hedef)', () => {
    const el = mount('list');
    const marked = [...el.querySelectorAll('[data-shortcut-search]')];
    expect(marked).toHaveLength(1);
    expect(marked[0].getAttribute('data-lp-slot')).toBe('search');
  });

  it('ListPage olmayan sayfada yedek yol aynı: ilk görünür metin kutusu (Topbar env)', async () => {
    mount('plain');
    await slash();
    expect(focusedPlaceholder()).toBe('All environments');
  });
});
