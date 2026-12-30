// @vitest-environment jsdom
//
// Dil düğmesiyle dil değişince sayfanın TÜM metni değişir: sayfa açıkken
// TR → EN geçişinin metni, baştan İngilizce açılan sayfanınkiyle aynıdır
// (EN → TR de öyle). uiT kanca olmadığı için useLang çağırmayan sayfa ya da
// derleyicinin önbelleğe aldığı uiT(…) eski dilde kalıyordu.
import '@/test/pageJsdom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter, Route, Routes } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { ConfirmGate } from '@/components/coremetry/Confirm/ConfirmGate';
import { setUserLang, type Lang } from '@/lib/i18n';
import Logs from './Logs';
import Users from './Users';
import UserDetail from './settings/UserDetail';

vi.mock('@/lib/api', () => {
  const now = Date.now() * 1e6;
  const user = { id: 'u-2', email: 'a@ornek.local', role: 'viewer', authProvider: 'local', disabled: true, createdAt: now - 9e13, lastSeenAt: now - 9e11 };
  const stub: Record<string, () => unknown> = {
    logs: () => ({ total: 3637531, logs: [] }),
    logsTimeseries: () => [{ time: now - 6e11, count: 1500, level: 'info' }],
    clusters: () => ({ clusters: [] }),
    logsFields: () => ({ fields: [], total: 0, types: {} }),
    logsPatterns: () => ({ groups: [], sampled: 0, total: 0, cap: 2000, truncated: false, distinct: 0 }),
    logsTemplates: () => [], getKibanaSettings: () => null, savedViews: () => [], customRoles: () => [], listCustomRoles: () => [],
    serviceNames: () => ({ names: [], total: 0 }),
    listUsers: () => [user], users: () => [user],
    getUser: () => ({ user, groups: [], groupSyncEnabled: false, online: false, lastSeenAt: now - 9e11 }),
    userDetail: () => ({ user, groups: [], groupSyncEnabled: false, online: false, lastSeenAt: now - 9e11 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => () => Promise.resolve(stub[k] ? stub[k]() : {}) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { id: 'u-1', username: 'op', role: 'admin' }, loading: false }),
}));
// Üst çubuk bu testin konusu değil (kendi istekleri var); başlığı yeter.
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: ReactNode }) => <h1>{title}</h1> }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root | null = null;
const settle = async () => { for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); }); };
const unmount = () => { act(() => root?.unmount()); root = null; document.body.innerHTML = ''; };
beforeEach(() => { localStorage.clear(); sessionStorage.clear(); });
afterEach(() => { unmount(); act(() => setUserLang(null)); });

// Görünen metin + ipuçları + erişilebilir adlar.
function texts(): string[] {
  const out: string[] = [];
  const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (w.nextNode()) out.push(w.currentNode.textContent!.trim());
  for (const a of ['title', 'aria-label', 'placeholder']) {
    document.querySelectorAll(`[${a}]`).forEach(e => out.push(`${a}=${e.getAttribute(a)}`));
  }
  // Saat her açılışta değişir; dille ilgisi yok.
  return out.filter(Boolean).map(x => x.replace(/\d{2}:\d{2}(:\d{2})?/g, '#'));
}
async function open(url: string, el: ReactNode, path: string, lang: Lang) {
  unmount();
  setUserLang(lang);
  window.history.replaceState(null, '', url);
  const host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root!.render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <BrowserRouter><ConfirmProvider><ConfirmGate><Routes><Route path={path} element={el} /></Routes></ConfirmGate></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  await settle();
}

describe('dil değişince sayfada eski dil kalmaz', () => {
  it.each([
    ['/users', '/users', <Users />, 'Kullanıcılar', 'Users'],
    ['/users/u-2', '/users/:id', <UserDetail />, 'Hesap ve oturum', 'Account and session'],
    ['/logs', '/logs', <Logs />, 'Log seviyesine göre süz', 'Filter by log level'],
  ])('%s', async (url, path, el, trText, enText) => {
    await open(url, el, path, 'tr');
    const tr = texts();
    expect(tr.join('\n')).toContain(trText);
    await open(url, el, path, 'en');
    const en = texts();
    expect(en.join('\n')).toContain(enText);
    const only = (a: string[], b: string[]) => new Set(a.filter(x => !b.includes(x)));

    // EN açık → TR
    await act(async () => { setUserLang('tr'); });
    await settle();
    const onlyEn = only(en, tr);
    expect(texts().filter(x => onlyEn.has(x))).toEqual([]);

    // TR açık → EN
    await act(async () => { setUserLang('en'); });
    await settle();
    const onlyTr = only(tr, en);
    expect(texts().filter(x => onlyTr.has(x))).toEqual([]);
  }, 20_000);
});
