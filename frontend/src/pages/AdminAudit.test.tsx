// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';

const ENTRY = {
  id: '1', time: 1_700_000_000e9, actorEmail: 'ops@example.com', actorRole: 'admin', action: 'status_page.component.delete',
  targetKind: 'status_page', targetId: '5f8911', details: '', ip: '10.0.0.1:51234',
};
const audit = vi.hoisted(() => vi.fn());
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: 'admin' } }) }));
vi.mock('@/lib/queries', async orig => ({ ...(await orig<typeof import('@/lib/queries')>()), useAuditLog: audit }));
import AuditPage from './AdminAudit';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root; let host: HTMLDivElement;
beforeEach(() => {
  audit.mockReturnValue({ isLoading: false, isError: false, data: [ENTRY] });
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => root.render(<MemoryRouter><AuditPage /></MemoryRouter>));
});
afterEach(() => { act(() => root.unmount()); host.remove(); });
const cell = (i: number) => host.querySelectorAll('tbody tr td')[i] as HTMLElement;

it('dar sütunda eylemin son kelimesi kırpılmaz', () => {
  expect(cell(2).textContent).toBe(ENTRY.action);
  expect(cell(2).querySelector('.mid-ellipsis__tail')!.textContent).toBe('.delete');
  act(() => { audit.mockReturnValue({ isLoading: false, isError: false, data: [{ ...ENTRY, action: 'status_page.component_create' }] }); root.render(<MemoryRouter key="2"><AuditPage /></MemoryRouter>); });
  expect(cell(2).querySelector('.mid-ellipsis__tail')!.textContent).toBe('_create'); // kaynak adı baştan okunur
  expect(cell(2).textContent).toBe('status_page.component_create');
});
it('ipucu tam adı ve süzme sözünü taşır', () => {
  expect(cell(2).querySelector('button')!.title).toBe(`${ENTRY.action}\nClick to filter by this value`);
});
it('hedef ve IP tam değeri ipucunda; tık yine süzer', () => {
  expect(cell(3).title).toBe('status_page · 5f8911');
  expect(cell(5).title).toBe(ENTRY.ip);
  act(() => cell(2).querySelector('button')!.click());
  expect(audit.mock.lastCall![1].action).toBe(ENTRY.action);
});
